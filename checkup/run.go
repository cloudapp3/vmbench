package checkup

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/cloudapp3/vmbench/bench/netio"
	"github.com/cloudapp3/vmbench/sysinfo"
)

// Swappable section runners allow deterministic concurrency/pipeline unit tests
// without initiating real external network connections.
var (
	hardwareSectionRunner     = runHardwareSection
	networkInfoSectionRunner  = runNetworkInfoSection
	routeSectionRunner        = runRouteSection
	pingSectionRunner         = runPingSection
	speedSectionRunner        = runSpeedSection
	reachabilitySectionRunner = runReachabilitySection
	mediaSectionRunner        = runMediaSection
)

// sharedRunProbes coordinates shared network probes within one checkup.Run so
// concurrent Stage-2 sections (such as Mail and IPQuality) never open bursts of
// duplicate simultaneous connections to rate-limited endpoints like portquiz.net.
type sharedRunProbes struct {
	mailOnce    sync.Once
	mailResults []netio.PortProbe
}

func (s *sharedRunProbes) mailPorts(ctx context.Context) []netio.PortProbe {
	if s == nil {
		return netio.ProbeMailPorts(ctx, nil)
	}
	s.mailOnce.Do(func() {
		s.mailResults = netio.ProbeMailPorts(ctx, nil)
	})
	return append([]netio.PortProbe(nil), s.mailResults...)
}

func Run(ctx context.Context, opts Options) CheckupReport {
	if ctx == nil {
		ctx = context.Background()
	}

	// Serialize all OnEvent notifications behind a mutex so concurrent Stage-2
	// sections and sub-item events are 100% race-free for CLI printers, TUI
	// channels, and slice-appending test callbacks.
	var eventMu sync.Mutex
	rawOnEvent := opts.OnEvent
	var safeOnEvent EventHandler
	if rawOnEvent != nil {
		safeOnEvent = func(ev Event) {
			eventMu.Lock()
			defer eventMu.Unlock()
			rawOnEvent(ev)
		}
	}
	opts.OnEvent = safeOnEvent

	prepared := PrepareOptions(opts)
	prepared.OnEvent = safeOnEvent
	norm, configErr := NormalizeOptions(opts)
	if configErr != nil {
		norm = prepared
	}
	norm.OnEvent = safeOnEvent

	report := NewCheckupReport(norm)
	started := time.Now().UTC()
	report.StartedAt = started
	report.StartedTime = started.Unix()
	report.UpdatedTime = report.StartedTime
	report.Status = "running"
	report.Message = "running"
	if !norm.Sections.Hardware || configErr != nil {
		report.System, report.Warnings = sysinfo.Collect(ctx)
	}
	if norm.CatalogWarning != "" {
		report.Warnings = append(report.Warnings, norm.CatalogWarning)
	}

	emit := func(kind EventKind, sec SectionID, status, msg string) {
		if safeOnEvent == nil {
			return
		}
		safeOnEvent(Event{Kind: kind, Section: sec, Status: status, Message: msg, Time: time.Now()})
	}
	if configErr != nil {
		message := "configuration: " + configErr.Error()
		report.Warnings = append(report.Warnings, message)
		failCheckupPreflight(&report, message, emit)
		finished := time.Now().UTC()
		report.FinishedAt = finished
		report.DurationMS = finished.Sub(started).Milliseconds()
		report.UpdatedTime = finished.Unix()
		report.FinishedTime = report.UpdatedTime
		report.Status, report.Message = finalize(report)
		redactReport(&report, norm.Redact)
		emit(EventCheckupDone, "", report.Status, report.Message)
		return report
	}

	runOne := func(sec SectionID, enabled bool, fn func(context.Context), getState func() *SectionState) {
		if !enabled {
			emit(EventSectionSkip, sec, "skipped", "")
			return
		}
		emit(EventSectionStart, sec, "running", "")
		runSectionWithContext(ctx, norm.Timeout, sectionUsesTimeout(sec), fn, getState())
		st := getState()
		kind := EventSectionDone
		if !sectionStatusOK(st.Status) {
			kind = EventSectionFail
		}
		emit(kind, sec, st.Status, st.Message)
	}

	// Stage 1 (Compute & Disk Isolated): Run Hardware benchmarks alone so CPU,
	// memory bandwidth, and disk I/O measurements suffer zero interference.
	runOne(SectionHardware, norm.Sections.Hardware,
		func(runCtx context.Context) { hardwareSectionRunner(runCtx, norm, &report) },
		func() *SectionState { return &report.Hardware.SectionState })
	if report.Hardware.Report != nil {
		report.System = report.Hardware.Report.System
	}

	// Stage 2 (Low-Bandwidth Control-Plane Wave): Run NetworkInfo, Route, Ping,
	// IPQuality, Reachability, Mail, and Media concurrently. None of these
	// saturate NIC bandwidth or CPU, so running them in parallel collapses 7
	// sequential network waits into max(Stage 2) without inflating Ping/Route
	// latency via bufferbloat. When both Mail and IPQuality are enabled, share
	// one sequential portquiz.net sweep so portquiz.net never rate-limits bursts.
	var shared *sharedRunProbes
	if norm.Sections.Mail && norm.Sections.IPQuality {
		shared = &sharedRunProbes{}
	}

	type stage2Task struct {
		sec      SectionID
		enabled  bool
		fn       func(context.Context)
		getState func() *SectionState
	}
	stage2 := []stage2Task{
		{
			sec:      SectionNetworkInfo,
			enabled:  norm.Sections.NetworkInfo,
			fn:       func(runCtx context.Context) { networkInfoSectionRunner(runCtx, norm, &report) },
			getState: func() *SectionState { return &report.NetworkInfo.SectionState },
		},
		{
			sec:      SectionRoute,
			enabled:  norm.Sections.Route,
			fn:       func(runCtx context.Context) { routeSectionRunner(runCtx, norm, &report) },
			getState: func() *SectionState { return &report.Route.SectionState },
		},
		{
			sec:      SectionPing,
			enabled:  norm.Sections.Ping,
			fn:       func(runCtx context.Context) { pingSectionRunner(runCtx, norm, &report) },
			getState: func() *SectionState { return &report.Ping.SectionState },
		},
		{
			sec:      SectionIPQuality,
			enabled:  norm.Sections.IPQuality,
			fn:       func(runCtx context.Context) { runIPQualitySectionWithShared(runCtx, norm, &report, shared) },
			getState: func() *SectionState { return &report.IPQuality.SectionState },
		},
		{
			sec:      SectionReachability,
			enabled:  norm.Sections.Reachability,
			fn:       func(runCtx context.Context) { reachabilitySectionRunner(runCtx, norm, &report) },
			getState: func() *SectionState { return &report.Reachability.SectionState },
		},
		{
			sec:      SectionMail,
			enabled:  norm.Sections.Mail,
			fn:       func(runCtx context.Context) { runMailSectionWithShared(runCtx, norm, &report, shared) },
			getState: func() *SectionState { return &report.Mail.SectionState },
		},
		{
			sec:      SectionMedia,
			enabled:  norm.Sections.Media,
			fn:       func(runCtx context.Context) { mediaSectionRunner(runCtx, norm, &report) },
			getState: func() *SectionState { return &report.Media.SectionState },
		},
	}

	var stage2WG sync.WaitGroup
	for _, task := range stage2 {
		if !task.enabled {
			emit(EventSectionSkip, task.sec, "skipped", "")
			continue
		}
		t := task
		stage2WG.Add(1)
		go func() {
			defer stage2WG.Done()
			runOne(t.sec, true, t.fn, t.getState)
		}()
	}
	stage2WG.Wait()
	reconcileRouteSection(ctx, &report)

	// Stage 3 (Bandwidth-Saturating Isolated): Run Speed last on an idle NIC so
	// download/upload saturation never pollutes Ping/Route RTT or drops packets.
	runOne(SectionSpeed, norm.Sections.Speed,
		func(runCtx context.Context) { speedSectionRunner(runCtx, norm, &report) },
		func() *SectionState { return &report.Speed.SectionState })

	finished := time.Now().UTC()
	report.FinishedAt = finished
	report.DurationMS = finished.Sub(started).Milliseconds()
	report.UpdatedTime = finished.Unix()
	report.FinishedTime = report.UpdatedTime
	report.Status, report.Message = finalize(report)
	redactReport(&report, norm.Redact)
	emit(EventCheckupDone, "", report.Status, report.Message)
	return report
}

func failCheckupPreflight(report *CheckupReport, message string, emit func(EventKind, SectionID, string, string)) {
	now := time.Now().Unix()
	sections := []struct {
		id    SectionID
		state *SectionState
	}{
		{SectionHardware, &report.Hardware.SectionState},
		{SectionNetworkInfo, &report.NetworkInfo.SectionState},
		{SectionRoute, &report.Route.SectionState},
		{SectionPing, &report.Ping.SectionState},
		{SectionSpeed, &report.Speed.SectionState},
		{SectionIPQuality, &report.IPQuality.SectionState},
		{SectionReachability, &report.Reachability.SectionState},
		{SectionMail, &report.Mail.SectionState},
		{SectionMedia, &report.Media.SectionState},
	}
	for _, section := range sections {
		if !section.state.Enabled {
			emit(EventSectionSkip, section.id, "skipped", "")
			continue
		}
		section.state.Status = "error"
		section.state.Message = message
		section.state.StartedTime = now
		section.state.FinishTime = now
		emit(EventSectionFail, section.id, "error", message)
	}
}

func sectionUsesTimeout(section SectionID) bool {
	switch section {
	case SectionNetworkInfo, SectionRoute, SectionPing, SectionSpeed, SectionIPQuality, SectionReachability, SectionMail, SectionMedia:
		return true
	default:
		return false
	}
}

func runSectionWithContext(parent context.Context, timeout time.Duration, applyTimeout bool, run func(context.Context), state *SectionState) {
	runCtx := parent
	cancel := func() {}
	if applyTimeout {
		runCtx, cancel = context.WithTimeout(parent, timeout)
	}

	run(runCtx)
	contextErr := runCtx.Err()
	cancel()
	if !applyTimeout || contextErr == nil {
		return
	}

	state.Status = "error"
	switch {
	case errors.Is(contextErr, context.DeadlineExceeded):
		state.Message = "section timed out: " + contextErr.Error()
	default:
		state.Message = "section canceled: " + contextErr.Error()
	}
	if state.FinishTime == 0 {
		state.FinishTime = time.Now().Unix()
	}
}

func finalize(report CheckupReport) (string, string) {
	enabled := 0
	okCount := 0
	failures := make([]string, 0, 5)
	for _, item := range report.Sections() {
		if !item.Enabled {
			continue
		}
		enabled++
		if sectionStatusOK(item.Status) {
			okCount++
		} else {
			failures = append(failures, string(item.ID))
		}
	}
	if enabled == 0 {
		return "failed", "no sections enabled"
	}
	if len(failures) > 0 {
		return "failed", fmt.Sprintf("%d/%d sections ok; failed: %s", okCount, enabled, strings.Join(failures, ", "))
	}
	return "ok", fmt.Sprintf("%d/%d sections ok", okCount, enabled)
}

func sectionStatusOK(status string) bool {
	return strings.EqualFold(strings.TrimSpace(status), "ok")
}
