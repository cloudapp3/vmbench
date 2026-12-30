package checkup

import (
	"context"
	"strings"
	"time"

	"github.com/cloudapp3/vmbench/bench/netio"
)

func runMediaSection(ctx context.Context, opts Options, report *CheckupReport) {
	section := &report.Media
	section.Status = "running"
	section.StartedTime = time.Now().Unix()
	result, err := netio.ProbeMedia(ctx, netio.MediaProbeOptions{
		Set:       opts.MediaSet,
		IPVersion: opts.IPVersion,
	})
	section.FinishTime = time.Now().Unix()
	// Keep partial evidence even when the probe reports an error.
	section.Result = result
	if err != nil {
		section.Status = "error"
		section.Message = err.Error()
		return
	}
	section.Status = "ok"
	set := strings.TrimSpace(result.Set)
	if set == "" {
		set = DefaultMediaSet()
	}
	section.Message = netio.FormatMediaSummaryMessage(set, result.Summary)
}
