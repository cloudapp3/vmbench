package main

import (
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/cloudapp3/vmbench"
	"github.com/cloudapp3/vmbench/checkup"
	"github.com/cloudapp3/vmbench/i18n"
	"github.com/cloudapp3/vmbench/internal/termui"
	"github.com/cloudapp3/vmbench/textgrid"
)

var ttyFrames = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

// liveProgressSession manages an in-place multi-line ANSI progress panel on an
// interactive TTY, cleanly erasing itself when Finish() is called so final
// report output starts cleanly without dozens of scrollback log lines.
type liveProgressSession struct {
	Finish func()
}

type checkupSecSlot struct {
	id     checkup.SectionID
	short  string
	status string // waiting | running | done | fail
}

func shortSectionTag(id checkup.SectionID, zh bool) string {
	if zh {
		switch id {
		case checkup.SectionHardware:
			return "硬件"
		case checkup.SectionNetworkInfo:
			return "网络"
		case checkup.SectionRoute:
			return "回程"
		case checkup.SectionPing:
			return "延迟"
		case checkup.SectionSpeed:
			return "测速"
		case checkup.SectionIPQuality:
			return "风控"
		case checkup.SectionReachability:
			return "连通"
		case checkup.SectionMail:
			return "邮局"
		case checkup.SectionMedia:
			return "解锁"
		}
	}
	switch id {
	case checkup.SectionHardware:
		return "HW"
	case checkup.SectionNetworkInfo:
		return "Net"
	case checkup.SectionRoute:
		return "Route"
	case checkup.SectionPing:
		return "Ping"
	case checkup.SectionSpeed:
		return "Speed"
	case checkup.SectionIPQuality:
		return "IPQ"
	case checkup.SectionReachability:
		return "Reach"
	case checkup.SectionMail:
		return "Mail"
	case checkup.SectionMedia:
		return "Media"
	}
	return string(id)
}

func useLiveProgress(w io.Writer) bool {
	if !termui.IsTerminal(w) || !termui.IsTerminal(os.Stdout) {
		return false
	}
	width := textgrid.StdoutWidth(w)
	return width == 0 || width >= 46
}

func newCheckupProgressHandler(w io.Writer, enabled bool, sel checkup.SectionSelector) (checkup.EventHandler, *liveProgressSession) {
	if !enabled || w == nil {
		return nil, &liveProgressSession{Finish: func() {}}
	}
	if !useLiveProgress(w) {
		return checkupProgressPrinterTo(w, true), &liveProgressSession{Finish: func() {}}
	}

	st := termui.ForWriter(w)
	zh := i18n.Lang() == "zh-CN"

	order := []struct {
		id checkup.SectionID
		on bool
	}{
		{checkup.SectionHardware, sel.Hardware},
		{checkup.SectionNetworkInfo, sel.NetworkInfo},
		{checkup.SectionRoute, sel.Route},
		{checkup.SectionPing, sel.Ping},
		{checkup.SectionSpeed, sel.Speed},
		{checkup.SectionIPQuality, sel.IPQuality},
		{checkup.SectionReachability, sel.Reachability},
		{checkup.SectionMail, sel.Mail},
		{checkup.SectionMedia, sel.Media},
	}

	var slots []checkupSecSlot
	for _, o := range order {
		if o.on {
			slots = append(slots, checkupSecSlot{
				id:     o.id,
				short:  shortSectionTag(o.id, zh),
				status: "waiting",
			})
		}
	}

	var (
		mu          sync.Mutex
		startedAt   = time.Now()
		frameIdx    int
		rendered    int
		closed      bool
		activeItems = make(map[checkup.SectionID]string)
		lastNote    string
		stopCh      = make(chan struct{})
		doneCh      = make(chan struct{})
	)

	panelInnerWidth := func() int {
		tw := textgrid.StdoutWidth(w)
		if tw <= 0 {
			return 68
		}
		iw := tw - 6
		if iw < 40 {
			iw = 40
		}
		if iw > 74 {
			iw = 74
		}
		return iw
	}

	drawLocked := func() {
		if closed {
			return
		}
		iw := panelInnerWidth()
		doneCount := 0
		runningCount := 0
		var pills []string
		spin := ttyFrames[frameIdx%len(ttyFrames)]
		for _, sl := range slots {
			switch sl.status {
			case "done":
				doneCount++
				pills = append(pills, st.Good("✓")+sl.short)
			case "fail":
				doneCount++
				pills = append(pills, st.Warn("!")+sl.short)
			case "running":
				runningCount++
				pills = append(pills, st.Accent(spin)+st.Bold(sl.short))
			default:
				pills = append(pills, st.Muted("·"+sl.short))
			}
		}
		total := len(slots)
		ratio := 0.0
		if total > 0 {
			ratio = float64(doneCount) / float64(total)
		}
		elapsed := fmt.Sprintf("%.1fs", time.Since(startedAt).Seconds())

		barW := 22
		if iw < 54 {
			barW = 14
		}
		bar := st.Accent(termui.Bar(barW, ratio))
		var line1 string
		if zh {
			parText := ""
			if runningCount > 0 {
				parText = fmt.Sprintf(" · 并发 %d 项", runningCount)
			}
			line1 = fmt.Sprintf("%s  %s%s", bar, st.Bold(fmt.Sprintf("%d/%d 阶段完成", doneCount, total)), st.Muted(parText))
		} else {
			parText := ""
			if runningCount > 0 {
				parText = fmt.Sprintf(" · %d active", runningCount)
			}
			line1 = fmt.Sprintf("%s  %s%s", bar, st.Bold(fmt.Sprintf("%d/%d stages", doneCount, total)), st.Muted(parText))
		}

		line2 := strings.Join(pills, "  ")
		if i18n.CellWidth(line2) > iw {
			line2 = i18n.TruncateStyled(line2, iw)
		}

		activity := lastNote
		if len(activeItems) > 0 {
			items := make([]string, 0, len(activeItems))
			for _, slot := range slots {
				if item, ok := activeItems[slot.id]; ok {
					items = append(items, item)
				}
			}
			activity = strings.Join(items, " · ")
		}
		if activity == "" {
			if zh {
				activity = "初始化探测任务..."
			} else {
				activity = "Starting probes..."
			}
		}
		prefix := "当前: "
		if !zh {
			prefix = "Active: "
		}
		line3 := st.Muted(prefix) + i18n.TruncateCells(activity, iw-i18n.StringWidth(prefix))

		title := "vmbench Live Benchmark"
		if zh {
			title = "vmbench 实时测评"
		}
		card := st.RoundedCard(title, elapsed, []string{i18n.TruncateStyled(line1, iw), line2, line3}, iw)
		cardLines := strings.Split(card, "\n")

		var out strings.Builder
		if rendered > 0 {
			fmt.Fprintf(&out, "\x1b[%dA", rendered)
		}
		for _, cl := range cardLines {
			out.WriteString("\r\x1b[2K")
			out.WriteString(cl)
			out.WriteByte('\n')
		}
		rendered = len(cardLines)
		_, _ = io.WriteString(w, out.String())
	}

	clearLocked := func() {
		if rendered > 0 {
			var out strings.Builder
			fmt.Fprintf(&out, "\x1b[%dA", rendered)
			for i := 0; i < rendered; i++ {
				out.WriteString("\r\x1b[2K\n")
			}
			fmt.Fprintf(&out, "\x1b[%dA\r", rendered)
			_, _ = io.WriteString(w, out.String())
			rendered = 0
		}
	}

	_, _ = io.WriteString(w, "\x1b[?25l")
	mu.Lock()
	drawLocked()
	mu.Unlock()

	go func() {
		defer close(doneCh)
		tk := time.NewTicker(180 * time.Millisecond)
		defer tk.Stop()
		for {
			select {
			case <-stopCh:
				return
			case <-tk.C:
				mu.Lock()
				if !closed {
					frameIdx++
					drawLocked()
				}
				mu.Unlock()
			}
		}
	}()

	var finishOnce sync.Once
	finish := func() {
		finishOnce.Do(func() {
			close(stopCh)
			<-doneCh
			mu.Lock()
			closed = true
			clearLocked()
			_, _ = io.WriteString(w, "\x1b[?25h")
			mu.Unlock()
		})
	}

	handler := func(ev checkup.Event) {
		mu.Lock()
		defer mu.Unlock()
		if closed {
			return
		}
		secLabel := i18n.SectionLabel(string(ev.Section))
		switch ev.Kind {
		case checkup.EventSectionStart:
			for i := range slots {
				if slots[i].id == ev.Section {
					slots[i].status = "running"
				}
			}
			activeItems[ev.Section] = secLabel
		case checkup.EventSectionDone:
			for i := range slots {
				if slots[i].id == ev.Section {
					slots[i].status = "done"
				}
			}
			delete(activeItems, ev.Section)
			lastNote = secLabel + " ✓"
		case checkup.EventSectionFail:
			for i := range slots {
				if slots[i].id == ev.Section {
					slots[i].status = "fail"
				}
			}
			delete(activeItems, ev.Section)
			lastNote = secLabel + " !"
		case checkup.EventItemStart:
			if item := strings.TrimSpace(ev.Item); item != "" {
				activeItems[ev.Section] = secLabel + " › " + item
			}
		case checkup.EventItemDone, checkup.EventItemFail:
			if item := strings.TrimSpace(ev.Item); item != "" && strings.TrimSpace(ev.Message) != "" {
				activeItems[ev.Section] = item + ": " + strings.TrimSpace(ev.Message)
			}
		}
		drawLocked()
	}

	return handler, &liveProgressSession{Finish: finish}
}

func newHardwareProgressHandler(w io.Writer, enabled bool) (vmbench.EventHandler, *liveProgressSession) {
	if !enabled || w == nil {
		return nil, &liveProgressSession{Finish: func() {}}
	}
	if !useLiveProgress(w) {
		return progressPrinterTo(w, true), &liveProgressSession{Finish: func() {}}
	}

	st := termui.ForWriter(w)
	zh := i18n.Lang() == "zh-CN"

	var (
		mu         sync.Mutex
		startedAt  = time.Now()
		frameIdx   int
		rendered   int
		closed     bool
		curName    string
		lastMetric string
		doneCount  int
		totalCount int
		stopCh     = make(chan struct{})
		doneCh     = make(chan struct{})
	)

	drawLocked := func() {
		if closed {
			return
		}
		tw := textgrid.StdoutWidth(w)
		iw := 64
		if tw > 0 && tw-6 < iw {
			iw = tw - 6
		}
		if iw < 38 {
			iw = 38
		}
		ratio := 0.0
		if totalCount > 0 {
			ratio = float64(doneCount) / float64(totalCount)
		}
		spin := ttyFrames[frameIdx%len(ttyFrames)]
		elapsed := fmt.Sprintf("%.1fs", time.Since(startedAt).Seconds())

		countLabel := fmt.Sprintf("%d", doneCount)
		if totalCount > 0 {
			countLabel = fmt.Sprintf("%d/%d", doneCount, totalCount)
		}
		line1 := fmt.Sprintf("%s  %s", st.Accent(termui.Bar(20, ratio)), st.Bold(countLabel))
		if lastMetric != "" {
			line1 += "  " + st.Muted(i18n.TruncateCells(lastMetric, iw-32))
		}

		active := curName
		if active == "" {
			if zh {
				active = "准备硬件测试负载..."
			} else {
				active = "Preparing workloads..."
			}
		}
		line2 := st.Accent(spin) + " " + i18n.TruncateCells(active, iw-4)

		title := "vmbench Hardware"
		if zh {
			title = "vmbench 硬件跑分"
		}
		card := st.RoundedCard(title, elapsed, []string{line1, line2}, iw)
		cardLines := strings.Split(card, "\n")

		var out strings.Builder
		if rendered > 0 {
			fmt.Fprintf(&out, "\x1b[%dA", rendered)
		}
		for _, cl := range cardLines {
			out.WriteString("\r\x1b[2K")
			out.WriteString(cl)
			out.WriteByte('\n')
		}
		rendered = len(cardLines)
		_, _ = io.WriteString(w, out.String())
	}

	clearLocked := func() {
		if rendered > 0 {
			var out strings.Builder
			fmt.Fprintf(&out, "\x1b[%dA", rendered)
			for i := 0; i < rendered; i++ {
				out.WriteString("\r\x1b[2K\n")
			}
			fmt.Fprintf(&out, "\x1b[%dA\r", rendered)
			_, _ = io.WriteString(w, out.String())
			rendered = 0
		}
	}

	_, _ = io.WriteString(w, "\x1b[?25l")
	mu.Lock()
	drawLocked()
	mu.Unlock()

	go func() {
		defer close(doneCh)
		tk := time.NewTicker(180 * time.Millisecond)
		defer tk.Stop()
		for {
			select {
			case <-stopCh:
				return
			case <-tk.C:
				mu.Lock()
				if !closed {
					frameIdx++
					drawLocked()
				}
				mu.Unlock()
			}
		}
	}()

	var finishOnce sync.Once
	finish := func() {
		finishOnce.Do(func() {
			close(stopCh)
			<-doneCh
			mu.Lock()
			closed = true
			clearLocked()
			_, _ = io.WriteString(w, "\x1b[?25h")
			mu.Unlock()
		})
	}

	handler := func(ev vmbench.Event) {
		mu.Lock()
		defer mu.Unlock()
		if closed {
			return
		}
		switch ev.Kind {
		case vmbench.EventCheckupStart:
			curName = ev.Workload
		case vmbench.EventCheckupProgress:
			doneCount = ev.Current
			if ev.Total > totalCount {
				totalCount = ev.Total
			}
		case vmbench.EventCheckupDone:
			lastMetric = ev.Workload + ": " + ev.Metric
		case vmbench.EventCheckupFail:
			if ev.Err != nil {
				lastMetric = ev.Workload + ": " + ev.Err.Error()
			}
		}
		drawLocked()
	}

	return handler, &liveProgressSession{Finish: finish}
}

func progressPrinterTo(w io.Writer, enabled bool) vmbench.EventHandler {
	if !enabled || w == nil {
		return nil
	}
	var prev string
	return func(ev vmbench.Event) {
		switch ev.Kind {
		case vmbench.EventCheckupStart:
			fmt.Fprintf(w, "  %s ", i18n.PadCells(ev.Workload, 28))
		case vmbench.EventCheckupDone:
			fmt.Fprintf(w, "%s %s\n", i18n.PadCells(i18n.T("cli.progress.done"), 5), ev.Metric)
		case vmbench.EventCheckupFail:
			fmt.Fprintf(w, "%s %s\n", i18n.PadCells(i18n.T("cli.progress.fail"), 5), ev.Err)
		case vmbench.EventBenchDone:
			if prev != "" {
				fmt.Fprintln(w)
			}
			fmt.Fprintln(w, "  "+i18n.T("cli.progress.benchmarkComplete"))
		}
		if ev.Message != "" {
			prev = ev.Message
		}
	}
}
