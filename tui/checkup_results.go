package tui

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	osc52 "github.com/aymanbagabas/go-osc52/v2"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"golang.org/x/term"

	"github.com/cloudapp3/vmbench"
	"github.com/cloudapp3/vmbench/bench/netio"
	"github.com/cloudapp3/vmbench/checkup"
	"github.com/cloudapp3/vmbench/i18n"
	"github.com/cloudapp3/vmbench/internal/termui"
	"github.com/cloudapp3/vmbench/redact"
	"github.com/cloudapp3/vmbench/share"
	"github.com/cloudapp3/vmbench/tui/comp"
	"github.com/cloudapp3/vmbench/tui/theme"
)

// tuiShareUploadClient allows unit tests to point TUI share uploads at an
// in-process httptest server; nil uses share.Upload's default client.
var tuiShareUploadClient *http.Client

type checkupSaveDoneMsg struct {
	path   string
	format string
	copied bool
	err    error
}

type checkupShareDoneMsg struct {
	url string
	err error
}

func checkupFileName(ext string, now time.Time) string {
	return fmt.Sprintf("vmbench-checkup-%s.%s", now.Format("20060102-150405"), strings.TrimPrefix(ext, "."))
}

func writeExclusiveFile(name string, writeFn func(*os.File) error) (string, error) {
	path, err := filepath.Abs(name)
	if err != nil {
		path = name
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		if errors.Is(err, os.ErrExist) {
			return path, fmt.Errorf("%s", i18n.Tf("tui.toast.saveExists", map[string]any{"Path": path}))
		}
		return path, err
	}
	defer f.Close()
	if err := writeFn(f); err != nil {
		return path, err
	}
	return path, nil
}

func tryCopyClipboardOSC52(text string) bool {
	if strings.TrimSpace(text) == "" {
		return false
	}
	if !term.IsTerminal(int(os.Stderr.Fd())) {
		return false
	}
	_, err := osc52.New(text).WriteTo(os.Stderr)
	return err == nil
}

func saveCheckupBundleCmd(report checkup.CheckupReport) tea.Cmd {
	return func() tea.Msg {
		now := time.Now()
		jsonPath, err := writeExclusiveFile(checkupFileName("json", now), func(f *os.File) error {
			enc := json.NewEncoder(f)
			enc.SetIndent("", "  ")
			return enc.Encode(report)
		})
		if err != nil {
			return checkupSaveDoneMsg{path: jsonPath, format: "json", err: err}
		}
		htmlPath, htmlErr := writeExclusiveFile(checkupFileName("html", now), func(f *os.File) error {
			return checkup.WriteHTML(f, report)
		})
		if htmlErr != nil {
			return checkupSaveDoneMsg{path: jsonPath, format: "json", err: nil}
		}
		return checkupSaveDoneMsg{path: jsonPath + " / " + filepath.Base(htmlPath), format: "bundle"}
	}
}

func saveCheckupMarkdownCmd(report checkup.CheckupReport) tea.Cmd {
	return func() tea.Msg {
		var buf bytes.Buffer
		if err := checkup.WriteMarkdown(&buf, report); err != nil {
			return checkupSaveDoneMsg{format: "markdown", err: err}
		}
		mdBytes := buf.Bytes()
		mdPath, err := writeExclusiveFile(checkupFileName("md", time.Now()), func(f *os.File) error {
			_, wErr := f.Write(mdBytes)
			return wErr
		})
		if err != nil {
			return checkupSaveDoneMsg{path: mdPath, format: "markdown", err: err}
		}
		copied := tryCopyClipboardOSC52(string(mdBytes))
		return checkupSaveDoneMsg{path: mdPath, format: "markdown", copied: copied}
	}
}

func shareCheckupReportCmd(report checkup.CheckupReport) tea.Cmd {
	return func() tea.Msg {
		raw, err := json.Marshal(report)
		if err != nil {
			return checkupShareDoneMsg{err: err}
		}
		chain, err := share.ParseProviders(share.DefaultProviders, "")
		if err != nil {
			return checkupShareDoneMsg{err: err}
		}
		uaStr := fmt.Sprintf("vmbench/%s (+https://github.com/cloudapp3/vmbench)", vmbench.Version)

		prepared, err := share.Prepare(raw, share.Options{
			Format: share.FormatText,
			Redact: redact.Default,
		})
		if err != nil {
			return checkupShareDoneMsg{err: err}
		}
		structured, _ := share.Prepare(raw, share.Options{Format: share.FormatJSON, Redact: redact.Default})
		receipt, _, err := share.UploadWithReceipt(context.Background(), prepared.Payload, share.UploadOptions{
			Providers:    chain,
			Client:       tuiShareUploadClient,
			UserAgent:    uaStr,
			BenchHubJSON: structured.Payload,
		})
		if err != nil {
			return checkupShareDoneMsg{err: err}
		}
		snippets := share.BuildForumSnippets(receipt, i18n.Lang() == "zh-CN")
		copyText := snippets.NodeSeekMarkdown
		if copyText == "" {
			copyText = receipt.URL
		}
		_ = tryCopyClipboardOSC52(copyText)
		return checkupShareDoneMsg{url: snippets.PrimaryURL}
	}
}

// checkupShowingCards decides whether to render full detail cards or the
// 1-screen overview tab. Tall terminals (>= 36 rows) open directly on detail
// cards; compact SSH windows (< 36 rows) open on the 1-screen overview and
// let the user press Tab or Enter at any time to view all scrollable cards!
func checkupShowingCards(m Model) bool {
	if m.checkupViewSet {
		return m.checkupDetailView
	}
	return m.height >= 36
}

func updateCheckupResults(m Model, msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.KeyMsg:
		if m.checkupShareConfirm {
			switch strings.ToLower(msg.String()) {
			case "y", "enter":
				m.checkupShareConfirm = false
				if m.checkupReport != nil && !m.checkupSharing {
					m.checkupSharing = true
					return m, shareCheckupReportCmd(*m.checkupReport)
				}
				return m, nil
			case "n", "esc", "q":
				m.checkupShareConfirm = false
				return m, nil
			}
			return m, nil
		}
		enabledSecs := enabledCheckupSectionSummaries(m.checkupReport)
		switch msg.String() {
		case "tab", "enter":
			m.checkupDetailView = !checkupShowingCards(m)
			m.checkupViewSet = true
			m.scroll.offset = 0
			return clampScroll(m), nil
		case "left", "h", "[":
			if len(enabledSecs) > 0 {
				m.checkupSecCur = (m.checkupSecCur - 1 + len(enabledSecs)) % len(enabledSecs)
				m.scroll.offset = 0
			}
			return clampScroll(m), nil
		case "right", "]":
			if len(enabledSecs) > 0 {
				m.checkupSecCur = (m.checkupSecCur + 1) % len(enabledSecs)
				m.scroll.offset = 0
			}
			return clampScroll(m), nil
		case "1", "2", "3", "4", "5", "6", "7", "8", "9":
			idx := int(msg.String()[0] - '1')
			if idx >= 0 && idx < len(enabledSecs) {
				m.checkupSecCur = idx
				m.scroll.offset = 0
			}
			return clampScroll(m), nil
		case "up", "k":
			if !checkupShowingCards(m) && m.width >= 90 && len(enabledSecs) > 0 && m.scroll.offset == 0 {
				m.checkupSecCur = (m.checkupSecCur - 1 + len(enabledSecs)) % len(enabledSecs)
				return clampScroll(m), nil
			}
			m = syncScrollPage(m)
			m.scroll.offset -= 3
			return clampScroll(m), nil
		case "down", "j":
			if !checkupShowingCards(m) && m.width >= 90 && len(enabledSecs) > 0 && maxScrollOffset(pageContent(m), contentViewportHeight(m)) == 0 {
				m.checkupSecCur = (m.checkupSecCur + 1) % len(enabledSecs)
				return clampScroll(m), nil
			}
			m = syncScrollPage(m)
			m.scroll.offset += 3
			return clampScroll(m), nil
		case "s":
			if m.checkupReport != nil {
				return m, saveCheckupBundleCmd(*m.checkupReport)
			}
		case "m":
			if m.checkupReport != nil {
				return m, saveCheckupMarkdownCmd(*m.checkupReport)
			}
		case "u":
			if m.checkupReport != nil && !m.checkupSharing {
				m.checkupShareConfirm = true
				return m, nil
			}
		case "esc", "q":
			m.checkupShareConfirm = false
			m.checkupSharing = false
			m.checkupShareURL = ""
			m.checkupViewSet = false
			if m.reportFrom != pageDashboard {
				from := m.reportFrom
				m.reportFrom = pageDashboard
				m.page = from
				return m, nil
			}
			m.page = pageDashboard
			m.checkupReport = nil
			return m, nil
		}
	}
	return m, nil
}

func renderCheckupTabStrip(showingCards bool, width int) string {
	t := theme.Active
	zh := i18n.Lang() == "zh-CN"
	ovLabel := "Overview"
	dtLabel := "Detail Cards"
	hint := "(1-9/←→ section · Tab view · ↑↓ scroll)"
	if zh {
		ovLabel = "一屏总览"
		dtLabel = "分项详情卡"
		hint = "(1-9/←→ 切章节 · Tab 切视图 · ↑↓ 滚动)"
	}
	activeStyle := lipgloss.NewStyle().Bold(true).Foreground(t.Primary)
	inactiveStyle := lipgloss.NewStyle().Foreground(t.Muted)
	var tab1, tab2 string
	if !showingCards {
		tab1 = activeStyle.Render("▸ " + ovLabel)
		tab2 = inactiveStyle.Render("  " + dtLabel)
	} else {
		tab1 = inactiveStyle.Render("  " + ovLabel)
		tab2 = activeStyle.Render("▸ " + dtLabel)
	}
	line := "  " + tab1 + "   " + tab2 + "  " + lipgloss.NewStyle().Foreground(t.Subtle).Render(hint)
	return truncStr(line, cardWidth(width))
}

func renderTUIVerdictCard(r checkup.CheckupReport, width int) string {
	t := theme.Active
	items := checkup.BuildVerdictItems(r)
	if len(items) == 0 {
		return ""
	}
	zh := i18n.Lang() == "zh-CN"
	cardTitle := "Benchmark Summary"
	if zh {
		cardTitle = "测评核心结论"
	}
	valBudget := cardWidth(width) - 18
	if valBudget < 16 {
		valBudget = 16
	}
	var lines []string
	for _, it := range items {
		lbl := lipgloss.NewStyle().Foreground(t.Muted).Bold(true).Width(10).Render(it.Label)
		dotColor := t.Secondary
		switch it.Tone {
		case "good":
			dotColor = t.Success
		case "warn":
			dotColor = t.Warning
		case "bad":
			dotColor = t.Danger
		}
		dot := "· "
		switch it.Tone {
		case "good":
			dot = "● "
		case "warn":
			dot = "◐ "
		case "bad":
			dot = "○ "
		}
		styledDot := lipgloss.NewStyle().Foreground(dotColor).Bold(true).Render(dot)
		styledText := lipgloss.NewStyle().Foreground(t.Fg).Render(truncStr(it.Text, valBudget))
		lines = append(lines, lbl+styledDot+styledText)
	}
	return comp.Card{
		Title:  cardTitle,
		Body:   strings.Join(lines, "\n"),
		Accent: t.Primary,
		Width:  cardWidth(width),
	}.Render()
}

func viewCheckupResults(m Model) string {
	if m.checkupReport == nil {
		return lipgloss.NewStyle().Foreground(theme.Active.Muted).Render("  " + i18n.T("tui.checkupResults.noResults"))
	}
	t := theme.Active
	width := m.width
	r := *m.checkupReport
	showingCards := checkupShowingCards(m)

	headerTitle := lipgloss.NewStyle().Bold(true).Foreground(t.Primary).Render(i18n.T("tui.checkupResults.title"))

	statusColor := t.Success
	statusIcon := "✓"
	zh := i18n.Lang() == "zh-CN"
	statusWord := "测评完成"
	if !zh {
		statusWord = "COMPLETED"
	}
	if !strings.EqualFold(r.Status, "ok") {
		statusColor = t.Warning
		statusIcon = "!"
		if zh {
			statusWord = "部分项目异常"
		} else {
			statusWord = strings.ToUpper(firstStr(r.Status, "PARTIAL"))
		}
	}

	var actionBanner string
	if m.checkupShareConfirm {
		actionBanner = lipgloss.NewStyle().Bold(true).Foreground(t.Warning).Render("  " + i18n.T("tui.checkupResults.shareConfirmPrompt"))
	} else if m.checkupSharing {
		actionBanner = lipgloss.NewStyle().Foreground(t.Accent).Render("  " + i18n.T("tui.checkupResults.sharingNow"))
	} else if m.checkupShareURL != "" {
		actionBanner = lipgloss.NewStyle().Bold(true).Foreground(t.Success).Render(
			"  " + i18n.Tf("tui.checkupResults.shareReady", map[string]any{"URL": m.checkupShareURL}),
		)
	}

	if !showingCards {
		return viewCheckupResultsOverview(m, r, headerTitle, statusIcon, statusWord, statusColor, actionBanner)
	}

	statusLine := lipgloss.NewStyle().Foreground(statusColor).Bold(true).Render(
		fmt.Sprintf("  %s %s", statusIcon, statusWord),
	) + "  " + renderCheckupTabStrip(true, width-18)

	cards := []string{}
	if verdictCard := renderTUIVerdictCard(r, width); verdictCard != "" {
		cards = append(cards, verdictCard)
	}
	if r.Hardware.Enabled {
		cards = append(cards, hardwareResultCard(r, width))
	}
	if r.NetworkInfo.Enabled {
		cards = append(cards, networkInfoResultCard(r, width))
	}
	if r.Speed.Enabled {
		cards = append(cards, speedResultCard(r, width))
	}
	if r.Ping.Enabled {
		cards = append(cards, pingResultCard(r, width))
	}
	if r.Route.Enabled {
		cards = append(cards, routeResultCard(r, width))
	}
	if r.IPQuality.Enabled {
		cards = append(cards, ipQualityResultCard(r, width))
	}
	if r.Reachability.Enabled {
		cards = append(cards, reachabilityResultCard(r, width))
	}
	if r.Mail.Enabled {
		cards = append(cards, mailResultCard(r, width))
	}
	if r.Media.Enabled {
		cards = append(cards, mediaResultCard(r, width))
	}

	parts := []string{headerTitle, statusLine}
	if actionBanner != "" {
		parts = append(parts, actionBanner)
	}
	parts = append(parts, "", strings.Join(cards, "\n"))
	return strings.Join(parts, "\n")
}

func enabledCheckupSectionSummaries(r *checkup.CheckupReport) []checkup.SectionSummary {
	if r == nil {
		return nil
	}
	var out []checkup.SectionSummary
	for _, s := range r.Sections() {
		if s.Enabled {
			out = append(out, s)
		}
	}
	return out
}

func renderSingleCheckupSectionCard(r checkup.CheckupReport, id checkup.SectionID, width int) string {
	switch id {
	case checkup.SectionHardware:
		return hardwareResultCard(r, width)
	case checkup.SectionNetworkInfo:
		return networkInfoResultCard(r, width)
	case checkup.SectionRoute:
		return routeResultCard(r, width)
	case checkup.SectionPing:
		return pingResultCard(r, width)
	case checkup.SectionSpeed:
		return speedResultCard(r, width)
	case checkup.SectionIPQuality:
		return ipQualityResultCard(r, width)
	case checkup.SectionReachability:
		return reachabilityResultCard(r, width)
	case checkup.SectionMail:
		return mailResultCard(r, width)
	case checkup.SectionMedia:
		return mediaResultCard(r, width)
	default:
		return ""
	}
}

func viewCheckupResultsOverview(
	m Model,
	r checkup.CheckupReport,
	title, statusIcon, statusWord string,
	statusColor lipgloss.AdaptiveColor,
	actionBanner string,
) string {
	t := theme.Active
	zh := i18n.Lang() == "zh-CN"
	lineWidth := m.width - 4
	statusLine := lipgloss.NewStyle().Bold(true).Foreground(statusColor).Render(
		truncStr(fmt.Sprintf("  %s %s", statusIcon, statusWord), lineWidth),
	) + "  " + renderCheckupTabStrip(false, m.width-20)

	enabled := enabledCheckupSectionSummaries(&r)

	// Split-pane Cockpit Browser on standard/wide terminals (>= 90 cols):
	// Top pinned 5-row Verdict Card + Left [1-9] Section Navigator + Right Focused Detail Card!
	if m.width >= 90 && len(enabled) > 0 {
		parts := []string{title, statusLine}
		if actionBanner != "" {
			parts = append(parts, actionBanner)
		}
		if verdict := renderTUIVerdictCard(r, m.width); verdict != "" {
			parts = append(parts, verdict)
		}
		cur := m.checkupSecCur
		if cur < 0 || cur >= len(enabled) {
			cur = 0
		}

		navW := 28
		if m.width >= 116 {
			navW = 32
		}
		detailW := m.width - navW - 2

		var navRows []string
		for idx, sec := range enabled {
			band := "  "
			if idx == cur {
				band = lipgloss.NewStyle().Foreground(t.Primary).Bold(true).Render("▎ ")
			}
			dot := "●"
			dotColor := t.Success
			switch strings.ToLower(strings.TrimSpace(sec.Status)) {
			case "ok":
			case "partial":
				dot = "◐"
				dotColor = t.Warning
			default:
				dot = "○"
				dotColor = t.Danger
			}
			numStr := lipgloss.NewStyle().Foreground(t.Muted).Render(fmt.Sprintf("%d ", idx+1))
			dotStr := lipgloss.NewStyle().Foreground(dotColor).Bold(true).Render(dot + " ")
			lblMax := navW - 10
			lbl := truncStr(checkupSectionLabel(sec.ID), lblMax)
			lblStyle := lipgloss.NewStyle().Foreground(t.Fg)
			if idx == cur {
				lblStyle = lblStyle.Bold(true).Foreground(t.Primary)
			}
			navRows = append(navRows, band+numStr+dotStr+lblStyle.Render(lbl))
		}
		navTitle := "Sections [1-9]"
		if zh {
			navTitle = "分项导航 [1-9]"
		}
		navCard := comp.Card{
			Title:   navTitle,
			Body:    strings.Join(navRows, "\n"),
			Accent:  t.Secondary,
			Width:   navW,
			Focused: true,
		}.Render()

		rightCard := renderSingleCheckupSectionCard(r, enabled[cur].ID, detailW)
		parts = append(parts, lipgloss.JoinHorizontal(lipgloss.Top, navCard, "  ", rightCard))
		return strings.Join(parts, "\n")
	}

	// Narrow fallback (< 90 cols): compact 1-line summary list
	tabLine := renderCheckupTabStrip(false, m.width)
	parts := []string{title, lipgloss.NewStyle().Bold(true).Foreground(statusColor).Render(truncStr(fmt.Sprintf("%s %s", statusIcon, statusWord), lineWidth)), tabLine}
	if actionBanner != "" {
		parts = append(parts, actionBanner)
	} else if summary := strings.TrimSpace(checkup.OneLineDigest(r)); summary != "" {
		parts = append(parts, lipgloss.NewStyle().Foreground(t.Secondary).Render(truncStr(summary, lineWidth)))
	}
	parts = append(parts, "")
	if len(enabled) == 0 {
		parts = append(parts, lipgloss.NewStyle().Foreground(t.Muted).Render(i18n.T("tui.checkupResults.noSections")))
	} else {
		for _, section := range enabled {
			parts = append(parts, checkupResultCompactLine(r, section, lineWidth))
		}
	}
	return strings.Join(parts, "\n")
}

func humanSectionBrief(r checkup.CheckupReport, id checkup.SectionID, fallback string) string {
	zh := i18n.Lang() == "zh-CN"
	switch id {
	case checkup.SectionNetworkInfo:
		if r.NetworkInfo.Result != nil && r.NetworkInfo.Result.OriginVerdict != nil && r.NetworkInfo.Result.OriginVerdict.Kind != "" {
			return r.NetworkInfo.Result.OriginVerdict.DisplayLabel()
		}
	case checkup.SectionSpeed:
		if r.Speed.Result != nil && r.Speed.Result.Summary != nil && r.Speed.Result.Summary.DownloadMbps > 0 {
			return fmt.Sprintf("↓ %s / ↑ %s",
				termui.FormatBandwidthMbps(r.Speed.Result.Summary.DownloadMbps),
				termui.FormatBandwidthMbps(r.Speed.Result.Summary.UploadMbps))
		}
	case checkup.SectionIPQuality:
		if r.IPQuality.Result != nil {
			var tags []string
			for _, db := range r.IPQuality.Result.Databases {
				if db.Database == "Scamalytics" && db.Status == "ok" && db.Score != "" {
					tags = append(tags, "Scamalytics "+db.Score)
					break
				}
			}
			if r.IPQuality.Result.Score != nil {
				if zh {
					tags = append(tags, fmt.Sprintf("纯净度 %d/100", r.IPQuality.Result.Score.Total))
				} else {
					tags = append(tags, fmt.Sprintf("Score %d/100", r.IPQuality.Result.Score.Total))
				}
			}
			if len(tags) > 0 {
				return strings.Join(tags, " · ")
			}
		}
	case checkup.SectionMedia:
		if r.Media.Result != nil && len(r.Media.Result.Items) > 0 {
			if zh {
				return fmt.Sprintf("解锁 %d/%d 项", r.Media.Result.Summary.Available, len(r.Media.Result.Items))
			}
			return fmt.Sprintf("Unlocked %d/%d", r.Media.Result.Summary.Available, len(r.Media.Result.Items))
		}
	}
	if strings.EqualFold(fallback, "complete") || strings.HasSuffix(fallback, "sections ok") {
		if zh {
			return "已完成"
		}
	}
	return fallback
}

func checkupResultCompactLine(r checkup.CheckupReport, section checkup.SectionSummary, width int) string {
	label := checkupSectionLabel(section.ID)
	labelWidth := comp.ColWidth(label, 18)
	styledLabel := lipgloss.NewStyle().Bold(true).Foreground(sectionAccent(section.ID)).Width(labelWidth).
		Render(truncStr(label, labelWidth))
	statusText := truncStr(humanStatusBadgeText(section.Status), 10)
	status := comp.StatusPill(comp.StatusFromString(section.Status), statusText)
	remaining := width - labelWidth - lipgloss.Width(status) - 2
	brief := humanSectionBrief(r, section.ID, section.Message)
	if brief == "" || remaining <= 0 {
		return styledLabel + status
	}
	detail := lipgloss.NewStyle().Foreground(theme.Active.Muted).Render("  " + truncStr(brief, remaining))
	return styledLabel + status + detail
}

func humanStatusBadgeText(status string) string {
	zh := i18n.Lang() == "zh-CN"
	if !zh {
		return firstStr(status, "unknown")
	}
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "ok":
		return "正常"
	case "partial":
		return "部分"
	case "error", "failed":
		return "异常"
	case "skipped":
		return "跳过"
	default:
		return firstStr(status, "未知")
	}
}

func checkupSectionLabel(id checkup.SectionID) string {
	return i18n.SectionLabel(string(id))
}

func cardWidth(width int) int {
	w := width - 4
	if w < 30 {
		w = 30
	}
	return w
}

func hardwareResultCard(r checkup.CheckupReport, width int) string {
	t := theme.Active
	zh := i18n.Lang() == "zh-CN"
	if r.Hardware.Report == nil {
		return sectionStateCard(checkup.SectionHardware, r.Hardware.SectionState, width)
	}
	doc := *r.Hardware.Report
	var lines []string
	for _, w := range doc.Results.Workloads {
		nameW := width - 44
		if nameW < 16 {
			nameW = 16
		}
		if nameW > 30 {
			nameW = 30
		}
		dispName := w.Name
		if zh {
			dispName = strings.NewReplacer(
				"CPU Single-Core (sysbench)", "CPU 单核算力",
				"CPU Multi-Core (sysbench)", "CPU 多核算力",
				"CPU Single-Core (builtin-go)", "CPU 单核算力 (Go)",
				"CPU Multi-Core (builtin-go)", "CPU 多核算力 (Go)",
				"CPU Steal (/proc/stat)", "CPU 邻居抢占",
				"CPU Steal", "CPU 邻居抢占",
				"OpenSSL AES-256-CBC", "AES-256 加密",
				"OpenSSL SHA256", "SHA-256 哈希",
				"Memory Read Bandwidth (sysbench)", "内存顺序读",
				"Memory Write Bandwidth (sysbench)", "内存顺序写",
				"Memory Sequential Read (sysbench)", "内存顺序读",
				"Memory Sequential Write (sysbench)", "内存顺序写",
				"Memory Random Read Latency (sysbench)", "内存随机访存",
				"Memory Read Bandwidth (builtin-go)", "内存顺序读 (Go)",
				"Memory Write Bandwidth (builtin-go)", "内存顺序写 (Go)",
				"Memory Random Read Latency (builtin-go)", "内存随机访存 (Go)",
				"Disk 4K Random Read (builtin-go)", "磁盘 4K 随机读 (Go)",
				"Disk 4K Random Write (builtin-go)", "磁盘 4K 随机写 (Go)",
				"Disk 1M Sequential Read (builtin-go)", "磁盘 1M 顺序读 (Go)",
				"Disk 1M Sequential Write (builtin-go)", "磁盘 1M 顺序写 (Go)",
				"Disk 4K Random Read Q1 (fio)", "磁盘 4K 随机读 Q1",
				"Disk 4K Random Write Q1 (fio)", "磁盘 4K 随机写 Q1",
				"Disk 4K Random Read Q32 (fio)", "磁盘 4K 随机读 Q32",
				"Disk 4K Random Write Q32 (fio)", "磁盘 4K 随机写 Q32",
				"Disk 1M Sequential Read Q1 (fio)", "磁盘 1M 顺序读 Q1",
				"Disk 1M Sequential Write Q1 (fio)", "磁盘 1M 顺序写 Q1",
				"Disk 1M Sequential Read Q8 (fio)", "磁盘 1M 顺序读 Q8",
				"Disk 1M Sequential Write Q8 (fio)", "磁盘 1M 顺序写 Q8",
			).Replace(dispName)
		}
		name := lipgloss.NewStyle().Foreground(t.Fg).Width(nameW).Render(truncStr(dispName, nameW))
		var metric string
		if w.Result == nil {
			metric = "—"
		} else if w.Result.Error != "" {
			metric = lipgloss.NewStyle().Foreground(t.Danger).Render(truncStr(w.Result.Error, width-nameW-10))
		} else {
			thr := termui.FormatThroughputHuman(w.Result.ThroughputPerSec, w.Result.ThroughputUnit)
			if thr == "-" {
				thr = tuiTime(w.Result)
			}
			valStyled := lipgloss.NewStyle().Foreground(t.Success).Bold(true).Width(14).Render(truncStr(thr, 14))
			tierStr := ""
			if tier, ok := termui.AssessWorkload(w.Name, w.Result.ThroughputPerSec, w.Result.ThroughputUnit, zh); ok && width >= 72 {
				barColor := t.Success
				if tier.Tone == "warn" {
					barColor = t.Warning
				} else if tier.Tone == "bad" {
					barColor = t.Danger
				}
				tierStr = " " + lipgloss.NewStyle().Foreground(barColor).Render(termui.Bar(8, tier.Ratio)+" "+tier.Label)
			}
			metric = valStyled + tierStr
		}
		lines = append(lines, name+" "+metric)
	}
	return comp.Card{
		Title:    checkupSectionLabel(checkup.SectionHardware),
		Subtitle: humanStatusBadgeText(r.Hardware.Status),
		Body:     strings.Join(lines, "\n"),
		Accent:   sectionAccent(checkup.SectionHardware),
		Width:    cardWidth(width),
	}.Render()
}

func networkInfoResultCard(r checkup.CheckupReport, width int) string {
	t := theme.Active
	zh := i18n.Lang() == "zh-CN"
	if r.NetworkInfo.Result == nil {
		return sectionStateCard(checkup.SectionNetworkInfo, r.NetworkInfo.SectionState, width)
	}
	result := r.NetworkInfo.Result
	lines := make([]string, 0, 8)
	appendPublic := func(label string, identity *checkup.PublicIPIdentity) {
		if identity == nil {
			return
		}
		lines = append(lines,
			lipgloss.NewStyle().Foreground(t.Muted).Width(10).Render(label)+
				lipgloss.NewStyle().Foreground(t.Fg).Render(truncStr(publicIdentityValue(identity), width-18)),
		)
	}
	appendPublic("IPv4", result.PublicIPv4)
	appendPublic("IPv6", result.PublicIPv6)
	if result.OriginVerdict != nil && result.OriginVerdict.Kind != "" {
		vColor := t.Fg
		switch result.OriginVerdict.Kind {
		case netio.IPOriginNative:
			vColor = t.Success
		case netio.IPOriginBroadcast, netio.IPOriginAnycast:
			vColor = t.Warning
		}
		lbl := "Origin"
		if zh {
			lbl = "归属判定"
		}
		lines = append(lines,
			lipgloss.NewStyle().Foreground(t.Muted).Width(10).Render(lbl)+
				lipgloss.NewStyle().Foreground(vColor).Bold(true).Render(result.OriginVerdict.DisplayLabel())+
				lipgloss.NewStyle().Foreground(t.Muted).Render("  "+truncStr(result.OriginVerdict.Reason, width-28)),
		)
	}
	for _, nat := range result.NAT {
		color := t.Warning
		natVal := nat.Status
		if nat.Status == "direct" {
			color = t.Success
			if zh {
				natVal = "公网直连"
			}
		} else if nat.Status == "translated" && zh {
			natVal = "NAT 转发"
		}
		lines = append(lines,
			lipgloss.NewStyle().Foreground(t.Muted).Width(10).Render("NAT "+nat.IPVersion)+
				lipgloss.NewStyle().Foreground(color).Bold(true).Render(natVal),
		)
	}
	if len(lines) == 0 {
		lines = append(lines, lipgloss.NewStyle().Foreground(t.Muted).Render(i18n.T("tui.checkupResults.noIdentityEvidence")))
	}
	return comp.Card{Title: checkupSectionLabel(checkup.SectionNetworkInfo), Subtitle: humanStatusBadgeText(r.NetworkInfo.Status), Body: strings.Join(lines, "\n"), Accent: sectionAccent(checkup.SectionNetworkInfo), Width: cardWidth(width)}.Render()
}

func speedResultCard(r checkup.CheckupReport, width int) string {
	t := theme.Active
	if r.Speed.Result == nil {
		return sectionStateCard(checkup.SectionSpeed, r.Speed.SectionState, width)
	}
	var lines []string
	for _, g := range r.Speed.Result.Groups {
		label := firstStr(g.ProviderLabel, g.Provider)
		dl := g.SummaryValue("download")
		ul := g.SummaryValue("upload")
		lat := g.SummaryValue("latency")
		nameStyled := lipgloss.NewStyle().Foreground(t.Fg).Bold(true).Width(22).Render(truncStr(label, 22))
		val := fmt.Sprintf("%s↓  %s↑  %s",
			fmtBandwidth(dl), fmtBandwidth(ul), fmtMs(lat))
		statusColor := t.Success
		if !strings.EqualFold(g.Status, "ok") {
			statusColor = t.Danger
		}
		lines = append(lines, nameStyled+" "+lipgloss.NewStyle().Foreground(statusColor).Bold(true).Render(val))

		// Show per-region breakdown for Global Interconnect and China ISP!
		if (g.Provider == checkup.SpeedProviderGlobal || g.Provider == checkup.SpeedProviderChinaISP) && len(g.Providers) > 0 {
			for _, p := range g.Providers {
				reg := firstStr(p.Region, p.Node)
				regCell := lipgloss.NewStyle().Foreground(t.Muted).Width(22).Render("  · " + truncStr(reg, 18))
				if p.Status == "ok" {
					pMetric := fmt.Sprintf("%s↓", fmtBandwidth(p.DownloadMbps))
					if p.LatencyMs > 0 {
						pMetric += fmt.Sprintf("  %s", fmtMs(p.LatencyMs))
					}
					lines = append(lines, regCell+" "+lipgloss.NewStyle().Foreground(t.Fg).Render(pMetric))
				} else {
					lines = append(lines, regCell+" "+lipgloss.NewStyle().Foreground(t.Danger).Render("fail"))
				}
			}
		}
	}
	if len(lines) == 0 {
		lines = append(lines, lipgloss.NewStyle().Foreground(t.Muted).Render(i18n.T("tui.checkupResults.noProviders")))
	}
	return comp.Card{
		Title:    checkupSectionLabel(checkup.SectionSpeed),
		Subtitle: humanStatusBadgeText(r.Speed.Status),
		Body:     strings.Join(lines, "\n"),
		Accent:   sectionAccent(checkup.SectionSpeed),
		Width:    cardWidth(width),
	}.Render()
}

func pingResultCard(r checkup.CheckupReport, width int) string {
	t := theme.Active
	if len(r.Ping.Results) == 0 && r.Ping.ProvinceMatrix == nil {
		return sectionStateCard(checkup.SectionPing, r.Ping.SectionState, width)
	}
	var lines []string
	for _, p := range r.Ping.Results {
		name := firstStr(p.Name, "?")
		nameStyled := lipgloss.NewStyle().Foreground(t.Fg).Width(28).Render(truncStr(name, 28))
		connectionState := strings.ToLower(strings.TrimSpace(p.ConnectionState))
		icmpFallback := strings.Contains(strings.ToLower(p.ProbeProtocol), "icmp")
		var metric string
		if strings.EqualFold(p.Status, "ok") {
			color := t.Success
			if connectionState == netio.PingConnectionStateRefused || connectionState == netio.PingConnectionStateMixed || icmpFallback {
				color = t.Warning
			}
			text := fmt.Sprintf("%s  %.0f%% loss", fmtMs(p.AvgLatencyMs), p.PacketLoss)
			if connectionState != "" {
				text += "  " + connectionState
			}
			if icmpFallback {
				text += "  icmp"
			}
			metric = lipgloss.NewStyle().Foreground(color).Render(text)
		} else {
			text := firstStr(p.Status, "fail")
			if connectionState != "" {
				text += "  " + connectionState
			}
			metric = lipgloss.NewStyle().Foreground(t.Danger).Render(text)
		}
		lines = append(lines, nameStyled+" "+metric)
	}
	if r.Ping.ProvinceMatrix != nil {
		var matrix strings.Builder
		_ = checkup.WriteProvinceMatrixWithWidth(&matrix, r.Ping.ProvinceMatrix, cardWidth(width)-4)
		lines = append(lines, strings.TrimSpace(matrix.String()))
	}
	return comp.Card{
		Title:    checkupSectionLabel(checkup.SectionPing),
		Subtitle: humanStatusBadgeText(r.Ping.Status),
		Body:     strings.Join(lines, "\n"),
		Accent:   sectionAccent(checkup.SectionPing),
		Width:    cardWidth(width),
	}.Render()
}

func routeResultCard(r checkup.CheckupReport, width int) string {
	t := theme.Active
	if len(r.Route.Results) == 0 {
		return sectionStateCard(checkup.SectionRoute, r.Route.SectionState, width)
	}
	cardW := cardWidth(width)
	nameW := cardW / 4
	if nameW > 18 {
		nameW = 18
	}
	if nameW < 10 {
		nameW = 10
	}
	var lines []string
	for _, item := range r.Route.Results {
		name := firstStr(item.Target.Name, strings.TrimSpace(item.Target.City+" "+item.Target.Carrier))
		nameStyled := lipgloss.NewStyle().Foreground(t.Fg).Width(nameW).Render(truncStr(name, nameW))
		ip := firstStr(item.ResolvedTarget, "-")
		ipW := 15
		if strings.Contains(ip, ":") {
			ipW = 22
		}
		ipStyled := lipgloss.NewStyle().Foreground(t.Muted).Width(ipW).Render(truncStr(ip, ipW))
		lineW := cardW - nameW - ipW - 14
		if lineW < 10 {
			lineW = 10
		}
		color := t.Fg
		switch checkup.RouteLineTone(item) {
		case "ok":
			color = t.Success
		case "err":
			color = t.Danger
		case "warn":
			color = t.Warning
		}
		lineStyled := lipgloss.NewStyle().Foreground(color).Width(lineW).Render(truncStr(checkup.RouteLineText(item), lineW))
		status := tuiTraceStatus(item.EffectiveStatus())
		lines = append(lines, nameStyled+" "+ipStyled+"  "+lineStyled+"  "+status)
	}
	return comp.Card{
		Title:    checkupSectionLabel(checkup.SectionRoute),
		Subtitle: humanStatusBadgeText(r.Route.Status),
		Body:     strings.Join(lines, "\n"),
		Accent:   sectionAccent(checkup.SectionRoute),
		Width:    cardWidth(width),
	}.Render()
}

func tuiTraceStatus(status string) string {
	t := theme.Active
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "ok":
		return lipgloss.NewStyle().Foreground(t.Success).Bold(true).Render("✓ OK")
	case "partial":
		return lipgloss.NewStyle().Foreground(t.Warning).Bold(true).Render("! PARTIAL")
	default:
		return lipgloss.NewStyle().Foreground(t.Danger).Bold(true).Render("✗ ERROR")
	}
}

func ipQualityResultCard(r checkup.CheckupReport, width int) string {
	t := theme.Active
	zh := i18n.Lang() == "zh-CN"
	pick := func(z, e string) string {
		if zh {
			return z
		}
		return e
	}
	if r.IPQuality.Result == nil {
		return sectionStateCard(checkup.SectionIPQuality, r.IPQuality.SectionState, width)
	}
	res := r.IPQuality.Result
	var lines []string
	valueWidth := cardWidth(width) - 16
	if valueWidth < 12 {
		valueWidth = 12
	}
	if message := strings.TrimSpace(r.IPQuality.Message); message != "" && !strings.EqualFold(r.IPQuality.Status, "ok") {
		lines = append(lines, lipgloss.NewStyle().Foreground(t.Danger).Render(truncStr(message, valueWidth+10)))
	}
	if res.BasicInfo != nil {
		info := res.BasicInfo
		lines = append(lines,
			lipgloss.NewStyle().Foreground(t.Muted).Width(10).Render(pick("出口 IP", "IP"))+
				lipgloss.NewStyle().Foreground(t.Fg).Render(info.IP+" ("+firstStr(info.CountryCode, info.Country)+")"),
			lipgloss.NewStyle().Foreground(t.Muted).Width(10).Render("ASN")+
				lipgloss.NewStyle().Foreground(t.Fg).Render(truncStr(fmt.Sprintf("AS%d %s", info.ASN, firstStr(info.Org, info.ISP)), valueWidth)),
		)
	}
	if res.OriginVerdict != nil && res.OriginVerdict.Kind != "" {
		vColor := t.Fg
		switch res.OriginVerdict.Kind {
		case netio.IPOriginNative:
			vColor = t.Success
		case netio.IPOriginBroadcast, netio.IPOriginAnycast:
			vColor = t.Warning
		}
		lines = append(lines,
			lipgloss.NewStyle().Foreground(t.Muted).Width(10).Render(pick("归属判定", "Origin"))+
				lipgloss.NewStyle().Foreground(vColor).Bold(true).Render(res.OriginVerdict.DisplayLabel())+
				lipgloss.NewStyle().Foreground(t.Muted).Render("  "+truncStr(res.OriginVerdict.Reason, valueWidth-14)),
		)
	}
	if res.Usage != nil || len(res.Databases) > 0 {
		var evidence strings.Builder
		_ = checkup.WriteIPQualityMultiDB(&evidence, res)
		lines = append(lines, strings.TrimSpace(evidence.String()))
	}
	if res.Score != nil {
		score := res.Score
		ratio := 0.0
		if score.MaxTotal > 0 {
			ratio = float64(score.Total) / float64(score.MaxTotal)
		}
		bar := comp.ProgressBar(16, ratio, t.Success)
		lines = append(lines,
			lipgloss.NewStyle().Foreground(t.Muted).Width(10).Render(pick("纯净度分", "Score"))+
				bar+
				lipgloss.NewStyle().Bold(true).Foreground(t.Success).Render(
					fmt.Sprintf(" %d/%d (%s)", score.Total, score.MaxTotal, score.Level),
				),
		)
	}
	if res.RiskSummary != nil {
		if summary := strings.TrimSpace(res.RiskSummary.Summary); summary != "" && (!strings.EqualFold(r.IPQuality.Status, "ok") || !zh) {
			lines = append(lines,
				lipgloss.NewStyle().Foreground(t.Muted).Width(10).Render(pick("核验依据", "Evidence"))+
					lipgloss.NewStyle().Foreground(t.Fg).Render(truncStr(summary, valueWidth)),
			)
		}
	}
	port25 := res.Port25
	if port25 == nil {
		for i := range res.MailPorts {
			if res.MailPorts[i].Port == 25 {
				port25 = &res.MailPorts[i]
				break
			}
		}
	}
	if port25 != nil {
		detail := firstStr(port25.Status, "unknown")
		if zh && strings.EqualFold(detail, "open") {
			detail = "已放行 (可直连发信)"
		} else if zh && (strings.EqualFold(detail, "timeout") || strings.EqualFold(detail, "refused")) {
			detail = "已封禁 (" + detail + ")"
		}
		if message := strings.TrimSpace(port25.Message); message != "" {
			detail += ": " + message
		}
		color := t.Warning
		if strings.EqualFold(port25.Status, "open") {
			color = t.Success
		} else if strings.EqualFold(port25.Status, "error") {
			color = t.Danger
		}
		lines = append(lines,
			lipgloss.NewStyle().Foreground(t.Muted).Width(10).Render(pick("25 端口", "Port 25"))+
				lipgloss.NewStyle().Foreground(color).Render(truncStr(detail, valueWidth)),
		)
	}
	return comp.Card{
		Title:    checkupSectionLabel(checkup.SectionIPQuality),
		Subtitle: humanStatusBadgeText(r.IPQuality.Status),
		Body:     strings.Join(lines, "\n"),
		Accent:   sectionAccent(checkup.SectionIPQuality),
		Width:    cardWidth(width),
	}.Render()
}

func reachabilityResultCard(r checkup.CheckupReport, width int) string {
	t := theme.Active
	if len(r.Reachability.Results) == 0 {
		return sectionStateCard(checkup.SectionReachability, r.Reachability.SectionState, width)
	}
	lines := make([]string, 0, len(r.Reachability.Results))
	for _, item := range r.Reachability.Results {
		name := lipgloss.NewStyle().Foreground(t.Fg).Width(24).Render(truncStr(item.ID, 24))
		ok := strings.EqualFold(item.Status, "reachable")
		status := tuiCellStatus(ok)
		detail := item.Status
		if ok {
			detail = fmtMs(item.LatencyMs)
		}
		lines = append(lines, name+" "+status+"  "+lipgloss.NewStyle().Foreground(t.Muted).Render(detail))
	}
	return comp.Card{Title: checkupSectionLabel(checkup.SectionReachability), Subtitle: humanStatusBadgeText(r.Reachability.Status), Body: strings.Join(lines, "\n"), Accent: sectionAccent(checkup.SectionReachability), Width: cardWidth(width)}.Render()
}

func mailResultCard(r checkup.CheckupReport, width int) string {
	t := theme.Active
	zh := i18n.Lang() == "zh-CN"
	if len(r.Mail.Results) == 0 {
		return sectionStateCard(checkup.SectionMail, r.Mail.SectionState, width)
	}
	var lines []string
	for _, p := range r.Mail.Results {
		name := firstStr(p.Title, fmt.Sprintf("%d", p.Port))
		nameStyled := lipgloss.NewStyle().Foreground(t.Fg).Width(24).Render(truncStr(name, 24))
		isOpen := strings.EqualFold(p.Status, "open") || strings.EqualFold(p.Status, "ok")
		status := tuiCellStatus(isOpen)
		stWord := p.Status
		if zh {
			if isOpen {
				stWord = "放行"
			} else if strings.EqualFold(stWord, "timeout") {
				stWord = "超时拦截"
			} else if strings.EqualFold(stWord, "refused") {
				stWord = "拒绝连接"
			}
		}
		lines = append(lines, nameStyled+" "+status+"  "+lipgloss.NewStyle().Foreground(t.Muted).Render(stWord))
	}
	return comp.Card{
		Title:    checkupSectionLabel(checkup.SectionMail),
		Subtitle: humanStatusBadgeText(r.Mail.Status),
		Body:     strings.Join(lines, "\n"),
		Accent:   sectionAccent(checkup.SectionMail),
		Width:    cardWidth(width),
	}.Render()
}

const mediaCardLimit = 24

func mediaResultCard(r checkup.CheckupReport, width int) string {
	t := theme.Active
	if r.Media.Result == nil || len(r.Media.Result.Items) == 0 {
		return sectionStateCard(checkup.SectionMedia, r.Media.SectionState, width)
	}
	cw := cardWidth(width)
	twoCol := cw >= 62
	cellNameW := 24
	if twoCol {
		cellNameW = (cw - 24) / 2
		if cellNameW > 18 {
			cellNameW = 18
		}
		if cellNameW < 12 {
			cellNameW = 12
		}
	}

	var cells []string
	items := r.Media.Result.Items
	limit := mediaCardLimit
	if twoCol {
		limit = 36
	}
	for idx, item := range items {
		if idx >= limit {
			break
		}
		name := firstStr(item.Title, item.ID)
		nameStyled := lipgloss.NewStyle().Foreground(t.Fg).Width(cellNameW).Render(truncStr(name, cellNameW))
		stLower := strings.ToLower(strings.TrimSpace(item.Status))
		if strings.EqualFold(strings.TrimSpace(item.Message), "timeout") && stLower == "blocked" {
			stLower = "timeout"
		}
		status := tuiCellStatus(stLower == "available")
		if item.RawStatus == "Restricted" && stLower == "available" {
			status = lipgloss.NewStyle().Foreground(t.Warning).Render("~")
		} else if stLower == "timeout" || stLower == "unknown" {
			status = lipgloss.NewStyle().Foreground(t.Muted).Render("·")
		}
		regTxt := strings.ToUpper(firstStr(item.Region, "-"))
		region := lipgloss.NewStyle().Foreground(t.Muted).Width(4).Render(truncStr(regTxt, 4))
		cells = append(cells, status+" "+nameStyled+" "+region)
	}

	var lines []string
	if twoCol {
		colW := (cw - 6) / 2
		for i := 0; i < len(cells); i += 2 {
			left := lipgloss.NewStyle().Width(colW).Render(cells[i])
			if i+1 < len(cells) {
				lines = append(lines, left+"  "+cells[i+1])
			} else {
				lines = append(lines, left)
			}
		}
	} else {
		lines = cells
	}
	if len(items) > limit {
		lines = append(lines, lipgloss.NewStyle().Foreground(t.Muted).
			Render(i18n.Tf("tui.checkupResults.moreItems", map[string]any{"Count": len(items) - limit})))
	}
	return comp.Card{
		Title:    checkupSectionLabel(checkup.SectionMedia),
		Subtitle: humanStatusBadgeText(r.Media.Status),
		Body:     strings.Join(lines, "\n"),
		Accent:   sectionAccent(checkup.SectionMedia),
		Width:    cw,
	}.Render()
}

func sectionStateCard(id checkup.SectionID, st checkup.SectionState, width int) string {
	t := theme.Active
	body := lipgloss.NewStyle().Foreground(t.Muted).Render(firstStr(st.Message, i18n.T("tui.checkupResults.noData")))
	if !strings.EqualFold(st.Status, "ok") && st.Status != "" {
		body = lipgloss.NewStyle().Foreground(t.Danger).Render(st.Status + ": " + st.Message)
	}
	return comp.Card{
		Title:    checkupSectionLabel(id),
		Subtitle: humanStatusBadgeText(st.Status),
		Body:     body,
		Accent:   sectionAccent(id),
		Width:    cardWidth(width),
	}.Render()
}

func fmtBandwidth(v float64) string {
	if v <= 0 {
		return "—"
	}
	return termui.FormatBandwidthMbps(v)
}

func fmtMs(v float64) string {
	if v <= 0 {
		return "—"
	}
	return fmt.Sprintf("%.1f ms", v)
}

func tuiCellStatus(ok bool) string {
	t := theme.Active
	if ok {
		return lipgloss.NewStyle().Foreground(t.Success).Bold(true).Render("✓")
	}
	return lipgloss.NewStyle().Foreground(t.Danger).Bold(true).Render("✗")
}
