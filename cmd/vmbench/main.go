package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"sort"
	"strings"
	"text/tabwriter"

	"github.com/cloudapp3/vmbench"
	"github.com/cloudapp3/vmbench/catalog"
	"github.com/cloudapp3/vmbench/checkup"
	"github.com/cloudapp3/vmbench/checkupcompare"
	"github.com/cloudapp3/vmbench/history"
	"github.com/cloudapp3/vmbench/i18n"
	"github.com/cloudapp3/vmbench/internal/termui"
	gbreport "github.com/cloudapp3/vmbench/report"
	"github.com/cloudapp3/vmbench/sysinfo"
	"github.com/cloudapp3/vmbench/tui"
)

// langFlag registers the shared --lang flag and applies it during parsing,
// so all subsequent output (usage included) follows the selected language.
func registerLangFlag(fs *flag.FlagSet) {
	fs.Var(new(langValue), "lang", i18n.T("cli.flag.lang"))
}

var langFlagSeen string

type langValue struct{}

func (l *langValue) String() string { return "" }

func (l *langValue) Set(v string) error {
	langFlagSeen = v
	if v == "auto" {
		i18n.Init("", "")
		return nil
	}
	i18n.ApplyLang(v)
	return nil
}

func printErr(err error) {
	fmt.Fprintf(os.Stderr, "%s\n", i18n.Tf("cli.error.wrap", map[string]any{"Err": err.Error()}))
}

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	i18n.Init("", tui.LoadConfig().Lang)
	if len(args) == 0 {
		if interactiveTTY() {
			return runTUI(nil)
		}
		return runBenchmarkWithEntry(nil, true)
	}
	switch args[0] {
	case "run", "checkup":
		return runBenchmarkWithEntry(args[1:], true)
	case "sysinfo":
		return runSysinfo(args[1:])
	case "share":
		return runShare(args[1:])
	case "history":
		return runHistory(args[1:])
	case "update":
		return runUpdate(args[1:])
	case "uninstall":
		return runUninstall(args[1:])
	case "version", "--version", "-v":
		fmt.Printf("vmbench %s\n", vmbench.Version)
		return 0
	case "tui":
		// Silent alias for `vmbench` (not cluttered in primary --help).
		return runTUI(args[1:])
	case "mcp":
		// Silent stdio MCP entry point for AI coding agents.
		return runMCP(args[1:])
	case "compare":
		if vmbench.FeatureCompare {
			return runCompare(args[1:])
		}
		return unknownCommandExit(args[0])
	case "-h", "--help":
		printRootHelp(os.Stdout)
		return 0
	case "help":
		if len(args) > 1 {
			return helpTopic(args[1])
		}
		printRootHelp(os.Stdout)
		return 0
	default:
		if strings.HasPrefix(args[0], "-") {
			return runBenchmarkWithEntry(args, false)
		}
		return unknownCommandExit(args[0])
	}
}

func unknownCommandExit(name string) int {
	fmt.Fprintf(os.Stderr, "%s\n\n", i18n.Tf("cli.error.unknownCommand", map[string]any{"Command": name}))
	printUsage(os.Stderr)
	return 2
}

func helpTopic(topic string) int {
	if topic == "compare" && !vmbench.FeatureCompare {
		return unknownCommandExit(topic)
	}
	switch topic {
	case "run", "checkup", "sysinfo", "share", "history", "update", "uninstall", "tui", "mcp", "compare":
		return run([]string{topic, "--help"})
	default:
		return unknownCommandExit(topic)
	}
}

// usageRows renders the streamlined 6-command user surface (+ version).
func usageRows() []string {
	row := func(cmd, desc string) string { return fmt.Sprintf("  %-32s %s", cmd, desc) }
	rows := []string{
		row("vmbench", i18n.T("cli.usage.cmdNoArgs")),
		row("vmbench run [flags]", i18n.T("cli.usage.cmdBench")),
		row("vmbench sysinfo [--json]", i18n.T("cli.usage.cmdSysinfo")),
	}
	if vmbench.FeatureCompare {
		rows = append(rows, row("vmbench compare <a.json> <b.json>", i18n.T("cli.usage.cmdCompare")))
	}
	return append(rows,
		row("vmbench share [report.json]", i18n.T("cli.usage.cmdShare")),
		row("vmbench history [id | rm <id>]", i18n.T("cli.usage.cmdHistory")),
		row("vmbench update [--check]", i18n.T("cli.usage.cmdUpdate")),
		row("vmbench uninstall [--yes]", i18n.T("cli.usage.cmdUninstall")),
		row("vmbench version", i18n.T("cli.usage.cmdVersion")),
	)
}

func printUsage(w io.Writer) {
	fmt.Fprintln(w, strings.Join([]string{
		i18n.T("cli.usage.tagline"),
		"",
		i18n.T("cli.usage.header"),
		strings.Join(usageRows(), "\n"),
		"",
		i18n.T("cli.usage.examples"),
		"",
		i18n.T("cli.usage.detailHint"),
	}, "\n"))
}

func printRootHelp(w io.Writer) {
	fmt.Fprintln(w, strings.Join([]string{
		i18n.T("cli.usage.tagline"),
		"",
		i18n.T("cli.usage.header"),
		strings.Join(usageRows(), "\n"),
		"",
		i18n.T("cli.usage.examples"),
		"",
		i18n.T("cli.usage.benchDetail"),
		"",
	}, "\n"))
	printBenchDetails(w)
}

func printBenchUsage(w io.Writer, _ *flag.FlagSet) {
	fmt.Fprintln(w, strings.Join([]string{
		i18n.T("cli.usage.header") + " vmbench run [flags]",
		"",
		i18n.T("cli.usage.benchDetail"),
		"",
	}, "\n"))
	printBenchDetails(w)
}

// printBenchDetails renders the concise, human-friendly preset and flag table
// without dumping 35 internal/legacy flags onto the terminal.
func printBenchDetails(w io.Writer) {
	zh := i18n.Lang() == "zh-CN"
	row := func(flagSpec, desc string) string {
		return fmt.Sprintf("  %-28s %s", flagSpec, desc)
	}
	var coreFlags []string
	if zh {
		coreFlags = []string{
			row("-q, --quick", "快速全能测评 (~18s: 硬件 + 原生IP + 测速 + IP质量 + 流媒体解锁)"),
			row("--only <sections>", "仅跑指定模块 (逗号分隔: hw,netinfo,route,ping,speed,ip,reach,mail,media)"),
			row("--skip <sections>", "跳过指定模块"),
			row("--share", "跑完直接上传至 VPSHub 生成论坛晒单 Markdown 与高清 PNG 卡片"),
			row("--tag <name>", "为本次历史记录与分享报告附加标签"),
			row("-4 / -6 / --dual", "指定探测网络协议栈 (默认 v4)"),
			row("--speed-provider <list>", "测速源 (cloudflare,global,china_isp,speedtest_net,iperf3)"),
			row("--route-presets <list>", "回程路由目标 (gz,bj,sh,cd,cernet,cstnet)"),
			row("--media-set <set>", "流媒体解锁区域集 (默认 globe，可选 all,hk,tw,jp,kr,na,eu,ai)"),
			row("--json-out <file>", "导出完整 JSON 报告"),
			row("--md <file>", "导出可贴论坛的折叠 Markdown 报告"),
			row("--html <file>", "导出双主题自包含 HTML 报告"),
			row("--quiet", "静默运行，隐藏实时进度面板"),
			row("--lang <zh-CN|en>", "指定界面与报告语言"),
		}
	} else {
		coreFlags = []string{
			row("-q, --quick", "fast benchmark (~18s: hardware + native IP + speed + IP quality + streaming)"),
			row("--only <sections>", "run only selected sections (hw,netinfo,route,ping,speed,ip,reach,mail,media)"),
			row("--skip <sections>", "skip selected sections"),
			row("--share", "upload completed report to VPSHub for forum Markdown & PNG share card"),
			row("--tag <name>", "attach a tag to local history and shared report"),
			row("-4 / -6 / --dual", "select network IP stack (default v4)"),
			row("--speed-provider <list>", "speed providers (cloudflare,global,china_isp,speedtest_net,iperf3)"),
			row("--route-presets <list>", "China return-route targets (gz,bj,sh,cd,cernet,cstnet)"),
			row("--media-set <set>", "streaming unlock region set (default globe; all,hk,tw,jp,kr,na,eu,ai)"),
			row("--json-out <file>", "write structured JSON report to file"),
			row("--md <file>", "write forum-pasteable collapsible Markdown report to file"),
			row("--html <file>", "write dual-theme standalone HTML report to file"),
			row("--quiet", "suppress live progress output"),
			row("--lang <zh-CN|en>", "set interface and report language"),
		}
	}

	fmt.Fprintln(w, strings.Join([]string{
		i18n.T("cli.usage.presets"),
		formatPresetHelp(),
		"",
		i18n.T("cli.usage.flags"),
		strings.Join(coreFlags, "\n"),
	}, "\n"))
}

func formatPresetHelp() string {
	var b strings.Builder
	for i, spec := range checkup.Presets() {
		if i > 0 {
			b.WriteByte('\n')
		}
		fmt.Fprintf(&b, "  %-10s %s (%s)", spec.ID, spec.LocalizedDescription(), spec.Sections.String())
	}
	return b.String()
}

func checkupProgressPrinterTo(w io.Writer, enabled bool) checkup.EventHandler {
	if !enabled || w == nil {
		return nil
	}
	return func(event checkup.Event) {
		section := strings.TrimSpace(string(event.Section))
		status := i18n.StatusLabel(firstNonEmpty(event.Status, "unknown"))
		switch event.Kind {
		case checkup.EventSectionStart:
			fmt.Fprintf(w, "  [checkup] %s %s\n", i18n.PadCells(section, 16), i18n.T("cli.progress.running"))
		case checkup.EventSectionDone, checkup.EventSectionFail:
			fmt.Fprintf(w, "  [checkup] %s %s %s\n", i18n.PadCells(section, 16), i18n.PadCells(status, 7), strings.TrimSpace(event.Message))
		case checkup.EventItemStart:
			fmt.Fprintf(w, "      %s %s\n", i18n.PadCells(event.Item, 24), i18n.T("cli.progress.running"))
		case checkup.EventItemDone, checkup.EventItemFail:
			fmt.Fprintf(w, "      %s %s %s\n", i18n.PadCells(event.Item, 24), i18n.PadCells(status, 7), strings.TrimSpace(event.Message))
		case checkup.EventCheckupDone:
			fmt.Fprintf(w, "  [checkup] %s %s %s\n", i18n.PadCells(i18n.T("cli.progress.complete"), 16), i18n.PadCells(status, 7), strings.TrimSpace(event.Message))
		}
	}
}

func printHardwareToolPreflight(w io.Writer, tools []string, filter *regexp.Regexp) {
	if w == nil {
		return
	}
	missing := catalog.MissingHardwareToolsForFilter(tools, filter)
	if len(missing) == 0 {
		return
	}
	fmt.Fprintf(w, "%s\n", i18n.Tf("cli.notice.missingHardwareTools", map[string]any{"Tools": strings.Join(missing, ", ")}))
	if runtime.GOOS == "linux" {
		packages := linuxHardwarePackages(missing)
		if len(packages) > 0 {
			fmt.Fprintf(w, "%s\n", i18n.Tf("cli.notice.installHint", map[string]any{"Packages": strings.Join(packages, " ")}))
		}
	}
}

func linuxHardwarePackages(tools []string) []string {
	packages := make([]string, 0, len(tools))
	seen := make(map[string]struct{}, len(tools))
	for _, tool := range tools {
		var pkg string
		switch tool {
		case catalog.HardwareToolSysbench:
			pkg = "sysbench"
		case catalog.HardwareToolOpenSSL:
			pkg = "openssl"
		case catalog.HardwareToolFio:
			pkg = "fio"
		case catalog.HardwareToolDD:
			pkg = "coreutils"
		case catalog.HardwareToolMBW:
			pkg = "mbw"
		}
		if pkg == "" {
			continue
		}
		if _, ok := seen[pkg]; ok {
			continue
		}
		seen[pkg] = struct{}{}
		packages = append(packages, pkg)
	}
	return packages
}

func runSysinfo(args []string) int {
	fs := flag.NewFlagSet("sysinfo", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	registerLangFlag(fs)

	var asJSON bool
	fs.BoolVar(&asJSON, "json", false, i18n.T("cli.flag.jsonSysinfo"))
	fs.Usage = func() {
		fmt.Fprintln(fs.Output(), strings.Join([]string{
			"Usage: vmbench sysinfo [--json]",
			"",
			i18n.T("cli.usage.sysinfoDetail"),
		}, "\n"))
	}

	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			fs.SetOutput(os.Stdout)
			fs.Usage()
			return 0
		}
		fs.SetOutput(os.Stderr)
		fmt.Fprintln(os.Stderr, err)
		fs.Usage()
		return 2
	}

	info, warnings := sysinfo.Collect(context.Background())

	if asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(struct {
			System   sysinfo.SystemInfo `json:"system"`
			Warnings []string           `json:"warnings,omitempty"`
		}{System: info, Warnings: warnings})
		return 0
	}

	writeSysinfoConsole(os.Stdout, info, warnings)
	return 0
}

func writeSysinfoConsole(w io.Writer, info sysinfo.SystemInfo, warnings []string) {
	st := termui.ForWriter(w)
	sysLabel := func(value string) string { return st.Bold(i18n.PadCells(i18n.T("cli.sysinfo."+value), 11)) }

	var coreRows []string
	addCore := func(key, val string) {
		coreRows = append(coreRows, fmt.Sprintf("%s : %s", sysLabel(key), val))
	}
	addCore("host", firstNonEmpty(info.OS.Hostname, "-"))
	addCore("os", fmt.Sprintf("%s (%s)", firstNonEmpty(info.OS.Name, "-"), firstNonEmpty(info.OS.Kernel, "-")))
	addCore("cpu", fmt.Sprintf("%s (%s, %dC/%dT)", firstNonEmpty(info.CPU.Model, "-"), firstNonEmpty(info.CPU.Arch, "-"), info.CPU.PhysicalCores, info.CPU.LogicalCores))
	addCore("memory", fmt.Sprintf("%.1f GB %s", float64(info.Memory.TotalBytes)/(1024*1024*1024), strings.TrimSpace(strings.Join([]string{firstNonEmpty(info.Memory.Type, ""), memorySpeedText(info.Memory)}, " "))))
	if info.Virtualization.System != "" || info.Virtualization.Role != "" {
		addCore("virtual", fmt.Sprintf("%s (%s)", firstNonEmpty(info.Virtualization.System, i18n.Unknown()), firstNonEmpty(info.Virtualization.RoleDisplay(), i18n.Unknown())))
	}
	if product := firstNonEmpty(info.DMI.ProductName, info.DMI.BoardName); product != "" {
		addCore("dmi", fmt.Sprintf("%s (%s)", product, firstNonEmpty(info.DMI.SysVendor, info.DMI.BoardVendor, "-")))
	}
	if len(info.CPU.Features) > 0 {
		features := slices.Clone(info.CPU.Features)
		sort.Strings(features)
		addCore("features", strings.Join(features, ", "))
	}
	if info.GPU != nil {
		addCore("gpu", firstNonEmpty(info.GPU.Model, "-"))
	}
	addCore("go", fmt.Sprintf("%s (%s/%s)", runtime.Version(), runtime.GOOS, runtime.GOARCH))

	fmt.Fprintln(w, st.RoundedCard(i18n.T("cli.sysinfo.title"), "", coreRows, 72))

	if platform := info.Platform; platformHasEvidence(platform) {
		fmt.Fprint(w, st.SectionBar(i18n.T("cli.sysinfo.platformTitle"), "", 76))
		if platform.UptimeSeconds > 0 {
			fmt.Fprintf(w, "  %s : %s\n", sysLabel("uptime"), formatDuration(platform.UptimeSeconds))
		}
		if platform.Load1 > 0 || platform.Load5 > 0 || platform.Load15 > 0 {
			fmt.Fprintf(w, "  %s : %.2f %.2f %.2f\n", sysLabel("load"), platform.Load1, platform.Load5, platform.Load15)
		}
		if platform.Timezone != "" {
			fmt.Fprintf(w, "  %s : %s\n", sysLabel("timezone"), platform.Timezone)
		}
		if platform.SwapTotalBytes > 0 {
			fmt.Fprintf(w, "  %s : %s\n", sysLabel("swap"), i18n.Tf("cli.sysinfo.swapUsed", map[string]any{"Used": formatBytesAmount(platform.SwapUsedBytes), "Total": formatBytes(platform.SwapTotalBytes)}))
		}
		if platform.VirtioBalloon != "" {
			fmt.Fprintf(w, "  %s : %s\n", sysLabel("balloon"), platform.VirtioBalloon)
		}
		if platform.KSM != "" {
			if platform.KSMPagesShared > 0 {
				fmt.Fprintf(w, "  %s : %s\n", sysLabel("ksm"), i18n.Tf("cli.sysinfo.ksmPages", map[string]any{"Value": platform.KSM, "Pages": platform.KSMPagesShared}))
			} else {
				fmt.Fprintf(w, "  %s : %s\n", sysLabel("ksm"), platform.KSM)
			}
		}
		if platform.TCPCongestion != "" || platform.TCPQDisc != "" {
			fmt.Fprintf(w, "  %s : %s / %s\n", sysLabel("tcp"), firstNonEmpty(platform.TCPCongestion, "-"), firstNonEmpty(platform.TCPQDisc, "-"))
		}
		if platform.TCPRmemMax > 0 {
			fmt.Fprintf(w, "  %s : %s / %s / %s\n", sysLabel("tcpRmem"), formatBytesInt64(platform.TCPRmemMin), formatBytesInt64(platform.TCPRmemDefault), formatBytesInt64(platform.TCPRmemMax))
		}
		if platform.TCPWmemMax > 0 {
			fmt.Fprintf(w, "  %s : %s / %s / %s\n", sysLabel("tcpWmem"), formatBytesInt64(platform.TCPWmemMin), formatBytesInt64(platform.TCPWmemDefault), formatBytesInt64(platform.TCPWmemMax))
		}
		if platform.NestedVirtualization != "" {
			fmt.Fprintf(w, "  %s : %s\n", sysLabel("nestedVirt"), platform.NestedVirtualization)
		}
		if platform.HugePagesTotal > 0 {
			fmt.Fprintf(w, "  %s : %s\n", sysLabel("hugePages"), i18n.Tf("cli.sysinfo.hugePagesCount", map[string]any{"Total": platform.HugePagesTotal, "Free": platform.HugePagesFree, "Each": formatBytesInt64(platform.HugePageSizeBytes)}))
		}
		if platform.BootDisk != "" {
			fmt.Fprintf(w, "  %s : %s\n", sysLabel("bootDisk"), platform.BootDisk)
		}
	}

	if len(info.Disks) > 0 {
		fmt.Fprint(w, st.SectionBar(i18n.T("cli.sysinfo.disksTitle"), "", 76))
		tw := tabwriter.NewWriter(w, 0, 2, 2, ' ', 0)
		fmt.Fprintln(tw, "  "+strings.Join([]string{i18n.T("cli.sysinfo.device"), i18n.T("cli.sysinfo.mountpoint"), i18n.T("cli.sysinfo.fs"), i18n.T("cli.sysinfo.total")}, "\t"))
		disks := slices.Clone(info.Disks)
		sort.Slice(disks, func(i, j int) bool { return disks[i].Mountpoint < disks[j].Mountpoint })
		for _, d := range disks {
			fmt.Fprintf(tw, "  %s\t%s\t%s\t%s\n", firstNonEmpty(d.Device, "-"), firstNonEmpty(d.Mountpoint, "-"), firstNonEmpty(d.FSType, "-"), formatBytes(d.TotalBytes))
		}
		_ = tw.Flush()
	}

	if len(info.Network.ActiveNames) > 0 {
		names := slices.Clone(info.Network.ActiveNames)
		sort.Strings(names)
		fmt.Fprintf(w, "\n  %s : %s\n", sysLabel("network"), i18n.Tf("cli.sysinfo.ifaceCount", map[string]any{"Count": info.Network.InterfaceCount, "Names": strings.Join(names, ", ")}))
	}

	if len(warnings) > 0 {
		fmt.Fprintf(w, "\n%s:\n", st.Warn(i18n.T("cli.sysinfo.warnings")))
		for _, warning := range warnings {
			fmt.Fprintf(w, "  - %s\n", strings.TrimSpace(warning))
		}
	}
}

func runCompare(args []string) int {
	fs := flag.NewFlagSet("compare", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	registerLangFlag(fs)
	fs.Usage = func() {
		fmt.Fprintln(fs.Output(), "Usage: vmbench compare <report1.json> <report2.json>\n\n"+i18n.T("cli.usage.compareDetail"))
	}
	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			fs.SetOutput(os.Stdout)
			fs.Usage()
			return 0
		}
		fs.SetOutput(os.Stderr)
		fmt.Fprintln(os.Stderr, err)
		fs.Usage()
		return 2
	}
	if fs.NArg() < 2 {
		fmt.Fprintln(os.Stderr, i18n.T("cli.error.compareNeedsTwo"))
		return 2
	}

	rawReports := make([][]byte, fs.NArg())
	for i, path := range fs.Args() {
		data, err := os.ReadFile(path)
		if err != nil {
			fmt.Fprintf(os.Stderr, "%s\n", i18n.Tf("cli.error.readingReport", map[string]any{"Path": path, "Err": err.Error()}))
			return 1
		}
		rawReports[i] = data
	}

	if err := writeReportComparison(os.Stdout, rawReports); err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return 2
	}
	return 0
}

func writeReportComparison(w io.Writer, rawReports [][]byte) error {
	if len(rawReports) < 2 {
		return fmt.Errorf("at least 2 reports required for comparison")
	}
	kind := history.Kind("")
	for i, raw := range rawReports {
		meta, err := history.Inspect(raw)
		if err != nil {
			return fmt.Errorf("report %d: %w", i+1, err)
		}
		if kind == "" {
			kind = meta.Kind
			continue
		}
		if meta.Kind != kind {
			return fmt.Errorf("cannot compare mixed report kinds: report 1 is %s, report %d is %s", kind, i+1, meta.Kind)
		}
	}
	if kind == history.KindCheckup {
		return checkupcompare.WriteCompare(w, rawReports)
	}
	docs := make([]gbreport.Document, len(rawReports))
	for i, raw := range rawReports {
		if err := json.Unmarshal(raw, &docs[i]); err != nil {
			return fmt.Errorf("parse run report %d: %w", i+1, err)
		}
	}
	return gbreport.WriteCompare(w, docs)
}

func saveHistoryReport(value any, tag string) (history.Record, error) {
	data, err := json.Marshal(value)
	if err != nil {
		return history.Record{}, fmt.Errorf("encode report: %w", err)
	}
	store, err := history.Open("")
	if err != nil {
		return history.Record{}, err
	}
	return store.Add(data, tag)
}

func writeNodeJSON(w io.Writer, value any) int {
	encoder := json.NewEncoder(w)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(value); err != nil {
		printErr(err)
		return 1
	}
	return 0
}

func writeFile(path string, fn func(io.Writer) error) (returnErr error) {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+".tmp-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	committed := false
	defer func() {
		if !committed {
			_ = os.Remove(tmpPath)
		}
	}()
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := fn(tmp); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return err
	}
	committed = true
	return os.Chmod(path, 0o600)
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v = strings.TrimSpace(v); v != "" {
			return v
		}
	}
	return ""
}

func memorySpeedText(mem sysinfo.MemoryInfo) string {
	var parts []string
	if mem.FreqMHz > 0 {
		parts = append(parts, fmt.Sprintf("%d MT/s", mem.FreqMHz))
	}
	if mem.Channels > 0 {
		parts = append(parts, fmt.Sprintf("×%d", mem.Channels))
	}
	return strings.Join(parts, " ")
}

func formatBytes(value uint64) string {
	if value == 0 {
		return "-"
	}
	const unit = 1024
	if value < unit {
		return fmt.Sprintf("%d B", value)
	}
	div, exp := uint64(unit), 0
	for n := value / unit; n >= unit; n /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %ciB", float64(value)/float64(div), "KMGTPE"[exp])
}

func formatBytesInt64(value int64) string {
	if value <= 0 {
		return "-"
	}
	return formatBytes(uint64(value))
}

func formatBytesAmount(value uint64) string {
	if value == 0 {
		return "0 B"
	}
	return formatBytes(value)
}

func formatDuration(seconds uint64) string {
	if seconds == 0 {
		return "-"
	}
	days := seconds / 86400
	hours := (seconds % 86400) / 3600
	minutes := (seconds % 3600) / 60
	switch {
	case days > 0:
		return fmt.Sprintf("%dd %dh %dm", days, hours, minutes)
	case hours > 0:
		return fmt.Sprintf("%dh %dm", hours, minutes)
	default:
		return fmt.Sprintf("%dm", minutes)
	}
}

func platformHasEvidence(p sysinfo.PlatformDiagnostics) bool {
	return p.UptimeSeconds > 0 || p.Load1 > 0 || p.Timezone != "" || p.SwapTotalBytes > 0 ||
		p.VirtioBalloon != "" || p.KSM != "" || p.TCPCongestion != "" || p.TCPRmemMax > 0 ||
		p.NestedVirtualization != "" || p.HugePagesTotal > 0 || p.BootDisk != ""
}

func parseHosts(s string) []string {
	if s == "" {
		return nil
	}
	parts := strings.Split(s, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

func invalidCSVValue(raw string, normalize func([]string) []string) string {
	for _, value := range parseHosts(raw) {
		if len(normalize([]string{value})) == 0 {
			return value
		}
	}
	return ""
}
