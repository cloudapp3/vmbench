package checkup

import (
	"context"
	"fmt"
	"time"

	vmbench "github.com/cloudapp3/vmbench"
	"github.com/cloudapp3/vmbench/redact"
)

// forwardHardwareEvent translates RunCore's per-workload events into checkup
// item events, so the hardware section reports progress like the speed
// section's per-provider items instead of staying silent between section
// start and done. Iteration-level progress events stay untranslated — item
// granularity is per workload.
func forwardHardwareEvent(on EventHandler, ev vmbench.Event) {
	switch ev.Kind {
	case vmbench.EventCheckupStart:
		emitItem(on, SectionHardware, ev.Workload, "running", "")
	case vmbench.EventCheckupDone:
		emitItem(on, SectionHardware, ev.Workload, "done", ev.Message)
	case vmbench.EventCheckupFail:
		emitItem(on, SectionHardware, ev.Workload, "error", ev.Message)
	}
}

func runHardwareSection(ctx context.Context, opts Options, report *CheckupReport) {
	section := &report.Hardware
	section.Status = "running"
	section.StartedTime = time.Now().Unix()
	result := vmbench.RunCore(ctx, vmbench.Options{
		DiskPath:             opts.DiskPath,
		Timeout:              opts.Timeout,
		Iterations:           opts.Iterations,
		Filter:               opts.Filter,
		Engine:               "external",
		HardwareTools:        append([]string(nil), opts.HardwareTools...),
		GeekbenchVersion:     opts.GeekbenchVersion,
		AllowBuiltinFallback: !opts.ExplicitHardwareTools,
		OnEvent: func(ev vmbench.Event) {
			forwardHardwareEvent(opts.OnEvent, ev)
		},
		// The outer checkup.Run redacts the whole CheckupReport, including
		// this embedded run document, in one pass; skip the inner pass.
		Redact: redact.ModeNone,
	})
	section.Report = &result
	section.FinishTime = time.Now().Unix()
	if len(result.Results.Workloads) == 0 && len(result.Extensions.Workloads) == 0 {
		section.Status = "error"
		section.Message = "hardware benchmark produced no workloads"
	} else {
		okCount, failCount := 0, 0
		for _, item := range append(result.Results.Workloads, result.Extensions.Workloads...) {
			if item.Result == nil || item.Result.Error != "" {
				failCount++
				continue
			}
			okCount++
		}
		section.Message = fmt.Sprintf("%d ok/%d failed", okCount, failCount)
		section.Status = statusFromCounts(okCount, failCount)
	}
	report.Warnings = append(report.Warnings, result.Warnings...)
}
