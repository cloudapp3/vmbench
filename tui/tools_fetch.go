package tui

import (
	"context"
	"regexp"
	"runtime"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/cloudapp3/vmbench"
	"github.com/cloudapp3/vmbench/catalog"
	"github.com/cloudapp3/vmbench/i18n"
	"github.com/cloudapp3/vmbench/toolbin"
	"github.com/cloudapp3/vmbench/tui/comp"
)

// The pre-start tool auto-fetch: when the configured selection needs fio or
// sysbench and they are missing, download the pinned static builds before the
// run starts so the whole flow completes. Failure is never fatal — the run
// proceeds and the affected workloads record structured errors, exactly like
// the CLI path. VMBENCH_NO_TOOLS_FETCH turns it off (there is deliberately no
// config-page toggle).

// toolsEnsuredMsg carries the outcome of one auto-fetch pass plus the start
// message that was pending when the pass began, so the normal launch chain
// resumes unchanged once the downloads settle.
type toolsEnsuredMsg struct {
	start  tea.Msg // hardwareStartMsg or checkupStartMsg
	report toolbin.EnsureReport
	seq    uint64
}

// startWithToolsFetch wraps a pending start message: when the selection needs
// fetchable tools that are missing it shows a toast and downloads them as a
// tea.Cmd, deferring the start until the pass finishes. Otherwise the start
// message is emitted directly. Network work must never run in Update.
func startWithToolsFetch(m Model, start tea.Msg, hardware bool, tools []string, filterExpr string) (tea.Model, tea.Cmd) {
	if !hardware || runtime.GOOS != "linux" || toolbin.AutoFetchDisabled() {
		return m, func() tea.Msg { return start }
	}
	fetchable := toolbin.FetchableNames(catalog.MissingHardwareToolsForFilter(tools, tuiCompileFilter(filterExpr)))
	if len(fetchable) == 0 {
		return m, func() tea.Msg { return start }
	}
	toast, toastCmd := comp.ShowToast(
		i18n.Tf("tui.tools.fetching", map[string]any{"Tools": strings.Join(fetchable, " ")}),
		comp.ToastInfo, 10*time.Second)
	m.toast = toast
	ctx, cancel := context.WithCancel(context.Background())
	m.toolsFetchSeq++
	m.toolsFetchPending = true
	m.toolsFetchCancel = cancel
	return m, tea.Batch(toastCmd, ensureToolsCmd(ctx, fetchable, start, m.toolsFetchSeq))
}

// ensureToolsCmd runs the download pass off the Update loop; Ensure applies
// its own timeout so an unreachable host cannot stall the launch forever.
func ensureToolsCmd(ctx context.Context, fetchable []string, start tea.Msg, seq uint64) tea.Cmd {
	return func() tea.Msg {
		report := toolbin.Ensure(ctx, fetchable, toolbin.EnsureOptions{
			Version: vmbench.Version,
		})
		return toolsEnsuredMsg{start: start, report: report, seq: seq}
	}
}

// tuiCompileFilter mirrors the runner's filter handling: an empty filter
// matches everything, an invalid one matches nothing — the run itself will
// surface the validation problem, and no download happens for a selection
// that cannot start.
func tuiCompileFilter(expr string) *regexp.Regexp {
	expr = strings.TrimSpace(expr)
	if expr == "" {
		return nil
	}
	if re, err := regexp.Compile(expr); err == nil {
		return re
	}
	re, _ := regexp.Compile("a^") // never matches: 'a' immediately before start-of-text
	return re
}
