package tui

import (
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/cloudapp3/vmbench"
	"github.com/cloudapp3/vmbench/checkup"
	"github.com/cloudapp3/vmbench/i18n"
	"github.com/cloudapp3/vmbench/nodecatalog"
	"github.com/cloudapp3/vmbench/tui/comp"
	"github.com/cloudapp3/vmbench/tui/theme"
)

// The config page is a flat, ECS-style checklist: a start row on top, one row
// per checkup section, and one collapsible advanced row. Quick single-key
// shortcuts (`p` preset cycle, `c` China ISP speed toggle) work anywhere on
// the page, while every parameter is also browsable in the advanced block.

type configRowKind int

const (
	rowStart configRowKind = iota
	rowSection
	rowAdvanced
	rowAdvSetting
)

type configRow struct {
	kind  configRowKind
	index int
}

// Advanced settings, in display order. Each cycles through a fixed value
// list with ←→ or enter.
const (
	advPreset = iota
	advSpeedMode
	advPingScope
	advMediaSet
	advIterations
	advIPVersion
	advTimeout
	advCatalogSource
	advCount
)

const (
	speedModeCloudflareAndGlobal = iota
	speedModeCloudflare
	speedModeCloudflareAndChinaISP
	speedModeCFChinaGlobal
	speedModeChinaISPOnly
	speedModeGlobalOnly
	speedModeCount
)

var (
	advPresets        = []string{"full", "quick", "website", "proxy", "mail"}
	advPingScopes     = []string{checkup.PingScopeAll, checkup.PingScopeCore, checkup.PingScopeProvinces}
	advMediaSets      = []string{"globe", "all", "hk", "tw", "jp", "kr", "na", "eu", "ai"}
	advIPVersions     = []string{"v4", "v6", "dual"}
	advCatalogSources = []string{nodecatalog.SourceEmbedded, nodecatalog.SourceAuto}
)

type configState struct {
	cursor       int
	preset       string
	speedMode    int
	pingScope    string
	mediaSet     string
	sections     checkup.SectionSelector
	sectionIDs   []checkup.SectionID
	advancedOpen bool

	iterations   int
	ipVersion    string
	timeoutIndex int
	timeouts     []time.Duration
	catalogIndex int
}

func newConfigState() configState {
	return configState{
		preset:    "full",
		speedMode: speedModeCloudflareAndGlobal,
		pingScope: checkup.PingScopeAll,
		mediaSet:  checkup.DefaultMediaSet(),
		sections:  checkup.DefaultSections(),
		sectionIDs: []checkup.SectionID{
			checkup.SectionHardware, checkup.SectionNetworkInfo, checkup.SectionRoute, checkup.SectionPing,
			checkup.SectionSpeed, checkup.SectionIPQuality, checkup.SectionReachability, checkup.SectionMail, checkup.SectionMedia,
		},
		iterations:   1,
		ipVersion:    "v4",
		timeoutIndex: 1,
		timeouts:     []time.Duration{time.Minute, 5 * time.Minute, 10 * time.Minute, 15 * time.Minute},
	}
}

func (s *configState) applyPreset(presetID string) {
	spec, ok := checkup.LookupPreset(presetID)
	if !ok {
		return
	}
	s.preset = spec.ID
	s.sections = spec.Sections
	if spec.PingScope != "" {
		s.pingScope = spec.PingScope
	} else {
		s.pingScope = checkup.PingScopeCore
	}
	hasGlobal := false
	hasChina := false
	for _, p := range spec.SpeedProviders {
		if p == checkup.SpeedProviderGlobal {
			hasGlobal = true
		}
		if p == checkup.SpeedProviderChinaISP {
			hasChina = true
		}
	}
	switch {
	case hasGlobal && hasChina:
		s.speedMode = speedModeCFChinaGlobal
	case hasGlobal:
		s.speedMode = speedModeCloudflareAndGlobal
	case hasChina:
		s.speedMode = speedModeCloudflareAndChinaISP
	default:
		s.speedMode = speedModeCloudflare
	}
}

func (s *configState) cyclePreset(delta int) {
	cur := s.preset
	if cur == "" || cur == "custom" {
		cur = "full"
	}
	next := cycleChoice(advPresets, cur, delta)
	s.applyPreset(next)
}

func (s *configState) toggleChinaISP() {
	switch s.speedMode {
	case speedModeCloudflareAndGlobal:
		s.speedMode = speedModeCFChinaGlobal
	case speedModeCFChinaGlobal:
		s.speedMode = speedModeCloudflareAndGlobal
	case speedModeCloudflare:
		s.speedMode = speedModeCloudflareAndChinaISP
	default:
		s.speedMode = speedModeCloudflare
	}
}

func (s *configState) toggleGlobalSpeed() {
	switch s.speedMode {
	case speedModeCloudflare:
		s.speedMode = speedModeCloudflareAndGlobal
	case speedModeCloudflareAndGlobal:
		s.speedMode = speedModeCloudflare
	case speedModeCloudflareAndChinaISP:
		s.speedMode = speedModeCFChinaGlobal
	case speedModeCFChinaGlobal:
		s.speedMode = speedModeCloudflareAndChinaISP
	default:
		s.speedMode = speedModeCloudflareAndGlobal
	}
}

func (s *configState) cyclePingScope(delta int) {
	s.pingScope = cycleChoice(advPingScopes, s.pingScopeValue(), delta)
}

func (s configState) pingScopeValue() string {
	if sc, ok := checkup.NormalizePingScope(s.pingScope); ok && sc != "" {
		return sc
	}
	return checkup.PingScopeAll
}

func (s configState) pingScopeLabel() string {
	return i18n.T("tui.config.pingScope." + s.pingScopeValue())
}

func (s configState) speedProviders() []string {
	switch s.speedMode {
	case speedModeCloudflareAndGlobal:
		return []string{checkup.SpeedProviderCloudflare, checkup.SpeedProviderGlobal}
	case speedModeCloudflareAndChinaISP:
		return []string{checkup.SpeedProviderCloudflare, checkup.SpeedProviderChinaISP}
	case speedModeCFChinaGlobal:
		return []string{checkup.SpeedProviderCloudflare, checkup.SpeedProviderChinaISP, checkup.SpeedProviderGlobal}
	case speedModeChinaISPOnly:
		return []string{checkup.SpeedProviderChinaISP}
	case speedModeGlobalOnly:
		return []string{checkup.SpeedProviderGlobal}
	default:
		return []string{checkup.SpeedProviderCloudflare}
	}
}

func (s configState) speedModeLabel() string {
	switch s.speedMode {
	case speedModeCloudflareAndGlobal:
		return i18n.T("tui.config.speedMode.cfAndGlobal")
	case speedModeCloudflareAndChinaISP:
		return i18n.T("tui.config.speedMode.cfAndChina")
	case speedModeCFChinaGlobal:
		return i18n.T("tui.config.speedMode.cfChinaGlobal")
	case speedModeChinaISPOnly:
		return i18n.T("tui.config.speedMode.chinaOnly")
	case speedModeGlobalOnly:
		return i18n.T("tui.config.speedMode.globalOnly")
	default:
		return i18n.T("tui.config.speedMode.cfOnly")
	}
}

func (s configState) presetDisplayLabel() string {
	if s.preset == "" || s.preset == "custom" {
		return i18n.T("tui.config.presetCustom")
	}
	return s.preset
}

func (s *configState) syncPresetAfterManualToggle() {
	for _, id := range advPresets {
		if spec, ok := checkup.LookupPreset(id); ok && spec.Sections == s.sections {
			s.preset = id
			return
		}
	}
	s.preset = "custom"
}

func (s *configState) sectionGet(i int) bool {
	switch s.sectionIDs[i] {
	case checkup.SectionHardware:
		return s.sections.Hardware
	case checkup.SectionNetworkInfo:
		return s.sections.NetworkInfo
	case checkup.SectionRoute:
		return s.sections.Route
	case checkup.SectionPing:
		return s.sections.Ping
	case checkup.SectionSpeed:
		return s.sections.Speed
	case checkup.SectionIPQuality:
		return s.sections.IPQuality
	case checkup.SectionReachability:
		return s.sections.Reachability
	case checkup.SectionMail:
		return s.sections.Mail
	case checkup.SectionMedia:
		return s.sections.Media
	}
	return false
}

func (s *configState) sectionToggle(i int) {
	switch s.sectionIDs[i] {
	case checkup.SectionHardware:
		s.sections.Hardware = !s.sections.Hardware
	case checkup.SectionNetworkInfo:
		s.sections.NetworkInfo = !s.sections.NetworkInfo
	case checkup.SectionRoute:
		s.sections.Route = !s.sections.Route
	case checkup.SectionPing:
		s.sections.Ping = !s.sections.Ping
	case checkup.SectionSpeed:
		s.sections.Speed = !s.sections.Speed
	case checkup.SectionIPQuality:
		s.sections.IPQuality = !s.sections.IPQuality
	case checkup.SectionReachability:
		s.sections.Reachability = !s.sections.Reachability
	case checkup.SectionMail:
		s.sections.Mail = !s.sections.Mail
	case checkup.SectionMedia:
		s.sections.Media = !s.sections.Media
	}
	s.syncPresetAfterManualToggle()
}

func (s configState) visibleRows() []configRow {
	rows := []configRow{{kind: rowStart}}
	for i := range s.sectionIDs {
		rows = append(rows, configRow{kind: rowSection, index: i})
	}
	rows = append(rows, configRow{kind: rowAdvanced})
	if s.advancedOpen {
		for j := 0; j < advCount; j++ {
			rows = append(rows, configRow{kind: rowAdvSetting, index: j})
		}
	}
	return rows
}

func (s configState) currentRow() configRow {
	rows := s.visibleRows()
	if s.cursor < 0 || s.cursor >= len(rows) {
		return rows[0]
	}
	return rows[s.cursor]
}

func (s *configState) cursorAt(kind configRowKind, index int) bool {
	for i, row := range s.visibleRows() {
		if row.kind == kind && (index < 0 || row.index == index) {
			s.cursor = i
			return true
		}
	}
	return false
}

func (s *configState) stepCursor(delta int) {
	rows := s.visibleRows()
	s.cursor = (s.cursor + delta + len(rows)) % len(rows)
}

func (s *configState) toggleAdvanced() {
	s.advancedOpen = !s.advancedOpen
	if rows := s.visibleRows(); s.cursor >= len(rows) {
		s.cursor = len(rows) - 1
	}
}

func (s *configState) cycleSetting(delta int) {
	switch s.currentRow().index {
	case advPreset:
		s.cyclePreset(delta)
	case advSpeedMode:
		s.speedMode = (s.speedMode + delta + speedModeCount) % speedModeCount
	case advPingScope:
		s.cyclePingScope(delta)
	case advMediaSet:
		s.mediaSet = cycleChoice(advMediaSets, s.mediaSet, delta)
	case advIterations:
		s.iterations += delta
		if s.iterations > 9 {
			s.iterations = 1
		}
		if s.iterations < 1 {
			s.iterations = 9
		}
	case advIPVersion:
		s.ipVersion = cycleChoice(advIPVersions, s.ipVersion, delta)
	case advTimeout:
		s.timeoutIndex = (s.timeoutIndex + delta + len(s.timeouts)) % len(s.timeouts)
	case advCatalogSource:
		s.catalogIndex = (s.catalogIndex + delta + len(advCatalogSources)) % len(advCatalogSources)
	}
}

func cycleChoice(values []string, current string, delta int) string {
	for i, v := range values {
		if v == current {
			return values[(i+delta+len(values))%len(values)]
		}
	}
	return values[0]
}

func (s configState) timeoutValue() time.Duration {
	if s.timeoutIndex >= 0 && s.timeoutIndex < len(s.timeouts) {
		return s.timeouts[s.timeoutIndex]
	}
	return 5 * time.Minute
}

func (s configState) catalogSource() string {
	if s.catalogIndex >= 0 && s.catalogIndex < len(advCatalogSources) {
		return advCatalogSources[s.catalogIndex]
	}
	return nodecatalog.SourceEmbedded
}

func (s configState) enabledCount() int {
	n := 0
	for i := range s.sectionIDs {
		if s.sectionGet(i) {
			n++
		}
	}
	return n
}

func (s configState) buildRunOptions() vmbench.Options {
	return vmbench.Options{
		Engine:     "external",
		Iterations: s.iterations,
	}
}

func (s configState) buildCheckupOptions() checkup.Options {
	preset := s.preset
	if preset == "custom" {
		preset = ""
	}
	return checkup.Options{
		Preset:         preset,
		Iterations:     s.iterations,
		Sections:       s.sections,
		PingScope:      s.pingScopeValue(),
		SpeedProviders: s.speedProviders(),
		MediaSet:       s.mediaSet,
		IPVersion:      s.ipVersion,
		Timeout:        s.timeoutValue(),
		CatalogSource:  s.catalogSource(),
	}
}

type hardwareStartMsg struct{ opts vmbench.Options }

func configToast(m Model, text string) (tea.Model, tea.Cmd) {
	var cmd tea.Cmd
	m.toast, cmd = comp.ShowToast(text, comp.ToastError, 4*time.Second)
	return m, cmd
}

func updateConfig(m Model, msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	s := &m.config
	switch msg.String() {
	case "esc", "q":
		m.page = pageDashboard
		return m, nil
	case "up", "k", "shift+tab":
		s.stepCursor(-1)
		return followFocus(m), nil
	case "down", "j", "tab":
		s.stepCursor(1)
		return followFocus(m), nil
	case "p":
		s.cyclePreset(1)
		return m, nil
	case "c":
		s.toggleChinaISP()
		return m, nil
	case "g":
		s.toggleGlobalSpeed()
		return m, nil
	case "d":
		s.cyclePingScope(1)
		return m, nil
	case "left":
		switch s.currentRow().kind {
		case rowAdvanced:
			if s.advancedOpen {
				s.toggleAdvanced()
			}
		case rowAdvSetting:
			s.cycleSetting(-1)
		}
		return m, nil
	case "right":
		switch s.currentRow().kind {
		case rowAdvanced:
			if !s.advancedOpen {
				s.toggleAdvanced()
			}
		case rowAdvSetting:
			s.cycleSetting(1)
		}
		return m, nil
	case " ", "x":
		if row := s.currentRow(); row.kind == rowSection {
			s.sectionToggle(row.index)
		}
		return m, nil
	case "enter":
		switch row := s.currentRow(); row.kind {
		case rowStart:
			return configStart(m)
		case rowSection:
			s.sectionToggle(row.index)
			return m, nil
		case rowAdvanced:
			s.toggleAdvanced()
			return followFocus(m), nil
		case rowAdvSetting:
			s.cycleSetting(1)
			return m, nil
		}
		return m, nil
	case "1", "2", "3", "4", "5", "6", "7", "8", "9":
		if idx := int(msg.String()[0] - '1'); idx < len(s.sectionIDs) {
			s.sectionToggle(idx)
		}
		return m, nil
	}
	return m, nil
}

func configStart(m Model) (tea.Model, tea.Cmd) {
	s := m.config
	if !s.sections.AnyEnabled() {
		return configToast(m, i18n.T("tui.config.needOneSection"))
	}
	if s.sections.HardwareOnly() {
		opts, err := vmbench.NormalizeOptions(s.buildRunOptions())
		if err != nil {
			return configToast(m, err.Error())
		}
		return startWithToolsFetch(m, hardwareStartMsg{opts: opts}, true, opts.HardwareTools, opts.Filter)
	}
	norm, err := checkup.NormalizeOptions(s.buildCheckupOptions())
	if err != nil {
		return configToast(m, err.Error())
	}
	return startWithToolsFetch(m, checkupStartMsg{opts: norm}, norm.Sections.Hardware, norm.HardwareTools, norm.Filter)
}

func viewConfig(m Model) string {
	t := theme.Active
	s := m.config
	cur := s.currentRow()

	title := lipgloss.NewStyle().Bold(true).Foreground(t.Primary).Render(i18n.T("tui.config.title"))
	desc := lipgloss.NewStyle().Foreground(t.Muted).Render(i18n.T("tui.config.description"))

	lines := []string{title, desc, "", configStartRow(m, cur.kind == rowStart), configSeparator(m.width)}
	for i := range s.sectionIDs {
		lines = append(lines, configSectionRow(s, i, cur))
	}
	lines = append(lines, configSeparator(m.width), configAdvancedRow(s, cur))
	if s.advancedOpen {
		for j := 0; j < advCount; j++ {
			lines = append(lines, configAdvSettingRow(s, j, cur))
		}
	}
	return strings.Join(lines, "\n")
}

func configFocusedLine(m Model) (int, bool) {
	s := m.config
	line := 3
	switch row := s.currentRow(); row.kind {
	case rowStart:
		return line, true
	case rowSection:
		return line + 2 + row.index, true
	case rowAdvanced:
		return line + 3 + len(s.sectionIDs), true
	case rowAdvSetting:
		return line + 4 + len(s.sectionIDs) + row.index, true
	}
	return 0, false
}

func configBand(focus bool) string {
	if focus {
		return lipgloss.NewStyle().Foreground(theme.Active.Primary).Render("▎")
	}
	return " "
}

func configSeparator(width int) string {
	n := width - 6
	if n > 64 {
		n = 64
	}
	if n < 8 {
		n = 8
	}
	return lipgloss.NewStyle().Foreground(theme.Active.Subtle).Render(strings.Repeat("─", n))
}

func configStartRow(m Model, focus bool) string {
	t := theme.Active
	s := m.config
	enabled := s.sections.AnyEnabled()

	label := i18n.T("tui.config.start")
	labelStyle := lipgloss.NewStyle().Bold(true).Foreground(t.Success)
	descStyle := lipgloss.NewStyle().Foreground(t.Muted)
	if enabled {
		desc := i18n.Tf("tui.config.startSummary", map[string]any{
			"Count":    s.enabledCount(),
			"Duration": formatDuration(estimateCheckupDuration(s, m.historyStats)),
		}) + " · " + s.presetDisplayLabel()
		return configBand(focus) + " " + labelStyle.Render(label) + "  " + descStyle.Render(desc)
	}
	return configBand(focus) + " " +
		lipgloss.NewStyle().Bold(true).Foreground(t.Muted).Render(i18n.T("tui.config.startDisabled")) + "  " +
		lipgloss.NewStyle().Foreground(t.Danger).Render(i18n.T("tui.config.needOneSection"))
}

func configSectionRow(s configState, i int, cur configRow) string {
	t := theme.Active
	on := s.sectionGet(i)
	focus := cur.kind == rowSection && cur.index == i

	iconStyle := lipgloss.NewStyle().Foreground(t.Subtle)
	labelStyle := lipgloss.NewStyle().Foreground(t.Fg)
	if on {
		iconStyle = iconStyle.Foreground(t.Success)
		labelStyle = labelStyle.Bold(true)
	}
	if focus {
		labelStyle = labelStyle.Foreground(t.Primary)
	}
	secID := s.sectionIDs[i]
	label := labelStyle.Render(i18n.SectionLabel(string(secID)))
	descText := i18n.T("tui.config.sectionDesc." + string(secID))
	descStyle := lipgloss.NewStyle().Foreground(t.Subtle)
	if secID == checkup.SectionSpeed && s.speedMode != speedModeCloudflare {
		descText = s.speedModeLabel()
		descStyle = lipgloss.NewStyle().Foreground(t.Accent)
	} else if secID == checkup.SectionPing && s.pingScopeValue() != checkup.PingScopeCore {
		descText = s.pingScopeLabel()
		descStyle = lipgloss.NewStyle().Foreground(t.Accent)
	} else if secID == checkup.SectionMedia && s.mediaSet != checkup.DefaultMediaSet() {
		descText = descText + " [" + s.mediaSet + "]"
	}
	return configBand(focus) + " " + iconStyle.Render(configCheckbox(on)) + " " + label + "  " + descStyle.Render(descText)
}

func configCheckbox(on bool) string {
	if on {
		return "☑"
	}
	return "☐"
}

func configAdvancedRow(s configState, cur configRow) string {
	t := theme.Active
	focus := cur.kind == rowAdvanced
	arrow := "▸"
	if s.advancedOpen {
		arrow = "▾"
	}
	summary := strings.Join([]string{
		i18n.Tf("tui.config.iterations", map[string]any{"Count": s.iterations}),
		i18n.Tf("tui.config.ipVersion", map[string]any{"Version": s.ipVersion}),
		i18n.Tf("tui.config.timeout", map[string]any{"Timeout": s.timeoutValue().String()}),
	}, " · ")
	labelStyle := lipgloss.NewStyle().Bold(true).Foreground(t.Secondary)
	if focus {
		labelStyle = labelStyle.Foreground(t.Primary)
	}
	return configBand(focus) + " " + lipgloss.NewStyle().Foreground(t.Secondary).Render(arrow) + " " +
		labelStyle.Render(i18n.T("tui.config.advanced")) + "  " +
		lipgloss.NewStyle().Foreground(t.Subtle).Render(summary)
}

func configAdvSettingRow(s configState, j int, cur configRow) string {
	t := theme.Active
	focus := cur.kind == rowAdvSetting && cur.index == j

	var label, value string
	switch j {
	case advPreset:
		label, value = i18n.T("tui.config.advPreset"), s.presetDisplayLabel()
	case advSpeedMode:
		label, value = i18n.T("tui.config.advSpeed"), s.speedModeLabel()
	case advPingScope:
		label, value = i18n.T("tui.config.advPingScope"), s.pingScopeLabel()
	case advMediaSet:
		label, value = i18n.T("tui.config.advMediaSet"), s.mediaSet
	case advIterations:
		label, value = i18n.T("tui.config.advIterations"), fmt.Sprintf("%d", s.iterations)
	case advIPVersion:
		label, value = i18n.T("tui.config.advIPVersion"), s.ipVersion
	case advTimeout:
		label, value = i18n.T("tui.config.advTimeout"), s.timeoutValue().String()
	case advCatalogSource:
		label = i18n.T("tui.config.advCatalog")
		value = i18n.T("tui.config.catalogSource." + s.catalogSource())
	}

	valueStyle := lipgloss.NewStyle().Bold(true).Foreground(t.Fg)
	if focus {
		valueStyle = valueStyle.Foreground(t.Primary)
	}
	return " " + configBand(focus) + "   " +
		lipgloss.NewStyle().Foreground(t.Muted).Render(i18n.PadCells(label, 12)) + "  " +
		valueStyle.Render("‹ "+value+" ›")
}
