package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/cloudapp3/vmbench"
	"github.com/cloudapp3/vmbench/catalog"
	"github.com/cloudapp3/vmbench/checkup"
	"github.com/cloudapp3/vmbench/i18n"
	"github.com/cloudapp3/vmbench/nodecatalog"
	"github.com/cloudapp3/vmbench/redact"
	gbreport "github.com/cloudapp3/vmbench/report"
	"github.com/cloudapp3/vmbench/share"
	"github.com/cloudapp3/vmbench/toolbin"
	"github.com/cloudapp3/vmbench/tui"
)

// benchmarkFlags carries the CLI benchmark flags for `vmbench run [flags]`
// (and root `vmbench [flags]`). By default `vmbench run` executes the full
// 9-section checkup (including hardware and streaming unlock) and saves the
// completed report to local history automatically.
type benchmarkFlags struct {
	quick           bool
	ipv4Only        bool
	ipv6Only        bool
	dualStack       bool
	iterations      int
	iterationsSet   bool
	filter          string
	diskPath        string
	timeout         time.Duration
	jsonOut         string
	jsonLegacyFlag  string
	htmlOut         string
	markdownOut     string
	mdShort         string
	preset          string
	routePreset     string
	pingScope       string
	speedProvider   string
	hardwareTool    string
	geekbenchVer    string
	iperfHost       string
	only            string
	skip            string
	ipVersion       string
	ipVersionSet    bool
	mediaSet        string
	ipSource        string
	redact          string
	share           bool
	shareProvider   string
	shareEndpoint   string
	shareTag        string
	sessionToken    string
	saveHistory     bool
	saveHistorySet  bool
	noHistory       bool
	historyTag      string
	catalogSource   string
	catalogRevision string
	catalogCache    string
	quiet           bool
	verbose         bool
	autoSwap        bool
	noToolsFetch    bool
}

func newBenchmarkFlags() *benchmarkFlags {
	return &benchmarkFlags{
		ipVersion:     "v4",
		mediaSet:      checkup.DefaultMediaSet(),
		ipSource:      "builtin",
		redact:        string(redact.Default),
		shareProvider: share.DefaultProviders,
		catalogSource: nodecatalog.SourceEmbedded,
	}
}

func newBenchmarkFlagSet(bf *benchmarkFlags) *flag.FlagSet {
	fs := flag.NewFlagSet("vmbench run", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	registerLangFlag(fs)
	fs.BoolVar(&bf.quick, "q", false, "fast checkup (hardware + network + speed + IP quality + streaming)")
	fs.BoolVar(&bf.quick, "quick", false, "fast checkup (hardware + network + speed + IP quality + streaming)")
	fs.BoolVar(&bf.ipv4Only, "4", false, "IPv4 only")
	fs.BoolVar(&bf.ipv6Only, "6", false, "IPv6 only")
	fs.BoolVar(&bf.dualStack, "dual", false, "dual-stack IPv4 + IPv6")
	fs.IntVar(&bf.iterations, "iterations", 1, i18n.T("cli.flag.iterations"))
	fs.StringVar(&bf.filter, "filter", "", i18n.T("cli.flag.filter"))
	fs.StringVar(&bf.diskPath, "disk-path", "", i18n.T("cli.flag.diskPath"))
	fs.Var(durationValue{&bf.timeout}, "timeout", i18n.T("cli.flag.timeout"))
	fs.StringVar(&bf.jsonOut, "json-out", "", i18n.T("cli.flag.jsonOut"))
	fs.StringVar(&bf.jsonLegacyFlag, "json", "", i18n.T("cli.flag.jsonLegacy"))
	fs.StringVar(&bf.htmlOut, "html", "", i18n.T("cli.flag.html"))
	fs.StringVar(&bf.markdownOut, "markdown", "", i18n.T("cli.flag.markdown"))
	fs.StringVar(&bf.mdShort, "md", "", i18n.T("cli.flag.markdown"))
	fs.StringVar(&bf.preset, "preset", "", i18n.T("cli.flag.preset"))
	fs.StringVar(&bf.routePreset, "route-presets", "", i18n.T("cli.flag.routePresets"))
	fs.StringVar(&bf.pingScope, "ping-scope", "", i18n.T("cli.flag.pingScope"))
	fs.StringVar(&bf.speedProvider, "speed-provider", "", i18n.T("cli.flag.speedProvider"))
	fs.StringVar(&bf.hardwareTool, "hardware-tool", "", i18n.T("cli.flag.hardwareTool"))
	fs.StringVar(&bf.geekbenchVer, "geekbench-version", "", i18n.T("cli.flag.geekbenchVersion"))
	fs.StringVar(&bf.iperfHost, "iperf-host", "", i18n.T("cli.flag.iperfHost"))
	fs.StringVar(&bf.only, "only", "", i18n.T("cli.flag.only"))
	fs.StringVar(&bf.skip, "skip", "", i18n.T("cli.flag.skip"))
	fs.StringVar(&bf.ipVersion, "ip-version", bf.ipVersion, i18n.T("cli.flag.ipVersion"))
	fs.StringVar(&bf.mediaSet, "media-set", bf.mediaSet, i18n.T("cli.flag.mediaSet"))
	fs.StringVar(&bf.ipSource, "ip-quality-source", bf.ipSource, i18n.T("cli.flag.ipQualitySource"))
	fs.StringVar(&bf.redact, "redact", bf.redact, i18n.T("cli.flag.redact"))
	fs.BoolVar(&bf.share, "share", false, i18n.T("cli.flag.benchShare"))
	fs.StringVar(&bf.shareProvider, "share-provider", bf.shareProvider, i18n.T("cli.flag.shareProvider"))
	fs.StringVar(&bf.shareEndpoint, "share-endpoint", "", i18n.T("cli.flag.shareEndpoint"))
	fs.StringVar(&bf.shareTag, "tag", "", i18n.T("cli.flag.tag"))
	fs.BoolVar(&bf.saveHistory, "save-history", true, i18n.T("cli.flag.saveHistory"))
	fs.BoolVar(&bf.noHistory, "no-history", false, "do not save report to local history")
	fs.StringVar(&bf.historyTag, "history-tag", "", i18n.T("cli.flag.historyTag"))
	fs.BoolVar(&bf.quiet, "quiet", false, i18n.T("cli.flag.quiet"))
	fs.BoolVar(&bf.verbose, "verbose", false, i18n.T("cli.flag.verbose"))
	fs.BoolVar(&bf.autoSwap, "auto-swap", false, i18n.T("cli.flag.autoSwap"))
	fs.BoolVar(&bf.noToolsFetch, "no-tools-fetch", false, i18n.T("cli.flag.noToolsFetch"))
	fs.StringVar(&bf.catalogSource, "node-catalog", bf.catalogSource, i18n.T("cli.flag.nodeCatalog"))
	fs.StringVar(&bf.catalogRevision, "node-revision", "", i18n.T("cli.flag.nodeRevision"))
	fs.StringVar(&bf.catalogCache, "node-cache", "", i18n.T("cli.flag.nodeCache"))
	fs.Usage = func() {
		printBenchUsage(fs.Output(), fs)
	}
	return fs
}

type durationValue struct{ d *time.Duration }

func (v durationValue) String() string {
	if v.d == nil {
		return "0s"
	}
	return v.d.String()
}

func (v durationValue) Set(s string) error {
	d, err := time.ParseDuration(s)
	if err != nil {
		return errors.New(i18n.Tf("cli.error.badDuration", map[string]any{"Value": s}))
	}
	if d < 0 {
		return errors.New(i18n.T("cli.error.timeoutNegative"))
	}
	*v.d = d
	return nil
}

func (bf *benchmarkFlags) resolveOutputAliases() int {
	if bf.mdShort != "" {
		if bf.markdownOut != "" && bf.markdownOut != bf.mdShort {
			fmt.Fprintln(os.Stderr, "error: --md and --markdown cannot point to different paths")
			return 2
		}
		bf.markdownOut = bf.mdShort
	}
	if bf.jsonLegacyFlag == "" {
		return 0
	}
	if bf.jsonOut != "" {
		fmt.Fprintln(os.Stderr, i18n.T("cli.error.jsonBothFlags"))
		return 2
	}
	bf.jsonOut = bf.jsonLegacyFlag
	return 0
}

func runBenchmark(args []string) int {
	return runBenchmarkWithEntry(args, true)
}

func runBenchmarkWithEntry(args []string, explicitRun bool) int {
	bf := newBenchmarkFlags()
	fs := newBenchmarkFlagSet(bf)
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
	sawLang := false
	sawOther := false
	fs.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "iterations":
			bf.iterationsSet = true
		case "ip-version":
			bf.ipVersionSet = true
		case "save-history":
			bf.saveHistorySet = true
		}
		if f.Name == "lang" {
			sawLang = true
		} else {
			sawOther = true
		}
	})
	if !explicitRun && sawLang && !sawOther {
		if !interactiveTTY() {
			cfg := tui.LoadConfig()
			if langFlagSeen == "auto" {
				cfg.Lang = ""
			} else {
				cfg.Lang = langFlagSeen
			}
			if err := tui.SaveConfig(cfg); err != nil {
				printErr(err)
				return 1
			}
			fmt.Fprintln(os.Stderr, i18n.Tf("cli.notice.langSet", map[string]any{"Lang": i18n.Lang()}))
			return 0
		}
		return runTUI(nil)
	}

	if code := bf.resolveOutputAliases(); code != 0 {
		return code
	}
	if code := bf.resolveIPStackShorthands(); code != 0 {
		return code
	}
	filterRE, code := bf.validate(fs)
	if code != 0 {
		return code
	}
	sections, routePresets, ipVersion, code := bf.resolveSections()
	if code != 0 {
		return code
	}
	if sections.HardwareOnly() {
		return bf.runHardwareOnly(filterRE)
	}
	return bf.runCheckupSections(sections, routePresets, ipVersion, filterRE)
}

func (bf *benchmarkFlags) resolveIPStackShorthands() int {
	count := 0
	picked := ""
	if bf.ipv4Only {
		count++
		picked = "v4"
	}
	if bf.ipv6Only {
		count++
		picked = "v6"
	}
	if bf.dualStack {
		count++
		picked = "dual"
	}
	if count > 1 || (count == 1 && bf.ipVersionSet && !strings.EqualFold(bf.ipVersion, picked)) {
		fmt.Fprintln(os.Stderr, i18n.T("cli.error.badIPVersion"))
		return 2
	}
	if count == 1 {
		bf.ipVersion = picked
	}
	return 0
}

func (bf *benchmarkFlags) validate(fs *flag.FlagSet) (*regexp.Regexp, int) {
	if fs.NArg() > 0 {
		fmt.Fprintln(os.Stderr, i18n.T("cli.error.noPositionalArgs"))
		return nil, 2
	}
	if bf.iterations < 1 || bf.iterations > 9 {
		fmt.Fprintln(os.Stderr, i18n.T("cli.error.iterationsRange"))
		return nil, 2
	}
	if bf.timeout < 0 {
		fmt.Fprintln(os.Stderr, i18n.T("cli.error.timeoutNegative"))
		return nil, 2
	}
	if gbv := strings.TrimSpace(bf.geekbenchVer); gbv != "" && gbv != "4" && gbv != "5" && gbv != "6" {
		fmt.Fprintf(os.Stderr, "%s\n", i18n.Tf("cli.error.badGeekbenchVersion", map[string]any{"Value": gbv}))
		return nil, 2
	}
	var filterRE *regexp.Regexp
	bf.filter = strings.TrimSpace(bf.filter)
	if bf.filter != "" {
		var err error
		if filterRE, err = regexp.Compile(bf.filter); err != nil {
			fmt.Fprintf(os.Stderr, "%s\n", i18n.Tf("cli.error.badFilterRegex", map[string]any{"Err": err.Error()}))
			return nil, 2
		}
	}
	if bf.noHistory && bf.saveHistorySet && bf.saveHistory {
		fmt.Fprintln(os.Stderr, "error: --no-history conflicts with --save-history")
		return nil, 2
	}
	if bf.share {
		if _, err := share.ParseProviders(bf.shareProvider, bf.shareEndpoint); err != nil {
			fmt.Fprintf(os.Stderr, "%s\n", i18n.Tf("cli.error.wrap", map[string]any{"Err": err.Error()}))
			return nil, 2
		}
	} else if strings.TrimSpace(bf.shareEndpoint) != "" {
		fmt.Fprintln(os.Stderr, i18n.T("cli.error.shareEndpointRequiresShare"))
		return nil, 2
	}
	switch strings.ToLower(strings.TrimSpace(bf.ipVersion)) {
	case "v4", "v6", "dual":
	default:
		fmt.Fprintln(os.Stderr, i18n.T("cli.error.badIPVersion"))
		return nil, 2
	}
	redactMode, err := redact.Parse(bf.redact)
	if err != nil {
		fmt.Fprintf(os.Stderr, "%s\n", i18n.Tf("cli.error.badRedact", map[string]any{"Value": bf.redact}))
		return nil, 2
	}
	bf.redact = string(redactMode)
	if redactMode == redact.ModeNone {
		fmt.Fprintln(os.Stderr, i18n.T("cli.notice.redactDisabled"))
	}
	if bad := invalidSectionName(bf.only); bad != "" {
		fmt.Fprintf(os.Stderr, "%s\n", i18n.Tf("cli.error.unknownSectionOnly", map[string]any{"Value": bad}))
		return nil, 2
	}
	if bad := invalidSectionName(bf.skip); bad != "" {
		fmt.Fprintf(os.Stderr, "%s\n", i18n.Tf("cli.error.unknownSectionSkip", map[string]any{"Value": bad}))
		return nil, 2
	}
	if bad := invalidCSVValue(bf.routePreset, checkup.StandardizeRoutePresets); bad != "" {
		fmt.Fprintf(os.Stderr, "%s\n", i18n.Tf("cli.error.unknownRoutePreset", map[string]any{"Value": bad}))
		return nil, 2
	}
	if _, ok := checkup.NormalizePingScope(bf.pingScope); !ok {
		fmt.Fprintf(os.Stderr, "%s\n", i18n.Tf("cli.error.badPingScope", map[string]any{"Value": bf.pingScope}))
		return nil, 2
	}
	if bad := invalidCSVValue(bf.speedProvider, checkup.StandardizeSpeedProviders); bad != "" {
		fmt.Fprintf(os.Stderr, "%s\n", i18n.Tf("cli.error.unknownSpeedProvider", map[string]any{"Value": bad}))
		return nil, 2
	}
	if bad := invalidCSVValue(bf.hardwareTool, catalog.StandardizeHardwareTools); bad != "" {
		fmt.Fprintf(os.Stderr, "%s\n", i18n.Tf("cli.error.unknownHardwareTool", map[string]any{"Value": bad}))
		return nil, 2
	}
	if strings.TrimSpace(bf.mediaSet) != "" {
		if _, err := checkup.StandardizeMediaSet(bf.mediaSet); err != nil {
			fmt.Fprintf(os.Stderr, "%s\n", i18n.Tf("cli.error.unknownMediaSet", map[string]any{"Value": bf.mediaSet, "Available": strings.Join(checkup.MediaSets(), ", ")}))
			return nil, 2
		}
	}
	if bad := invalidCSVValue(bf.ipSource, checkup.StandardizeIPSources); bad != "" {
		fmt.Fprintf(os.Stderr, "%s\n", i18n.Tf("cli.error.unknownIPSource", map[string]any{"Value": bad, "Available": strings.Join(checkup.IPSourceIDs(), ", ")}))
		return nil, 2
	}
	speedProviders := parseHosts(bf.speedProvider)
	if strings.TrimSpace(bf.speedProvider) != "" && len(checkup.StandardizeSpeedProviders(speedProviders)) == 0 {
		fmt.Fprintf(os.Stderr, "%s\n", i18n.Tf("cli.error.noValidSpeedProviders", map[string]any{"Value": bf.speedProvider, "Available": strings.Join(checkup.SpeedProviderIDs(), ", ")}))
		return nil, 2
	}
	hardwareTools := parseHosts(bf.hardwareTool)
	if strings.TrimSpace(bf.hardwareTool) != "" && len(catalog.StandardizeHardwareTools(hardwareTools)) == 0 {
		fmt.Fprintf(os.Stderr, "%s\n", i18n.Tf("cli.error.noValidHardwareTools", map[string]any{"Value": bf.hardwareTool, "Available": strings.Join(catalog.HardwareToolIDs(), ", ")}))
		return nil, 2
	}
	return filterRE, 0
}

// resolveSections turns -q/--quick, --preset, --only, and --skip into the
// effective section selection. Unlike the old CLI that silently defaulted to
// hardware-only, `vmbench run` defaults to `full` (all 9 sections) unless the
// user passed hardware-specific workload flags (--hardware-tool/--filter/--disk-path).
func (bf *benchmarkFlags) resolveSections() (checkup.SectionSelector, []string, string, int) {
	routePresets := parseHosts(bf.routePreset)
	ipVersion := bf.ipVersion

	if bf.quick {
		if strings.TrimSpace(bf.preset) != "" && !strings.EqualFold(strings.TrimSpace(bf.preset), "quick") {
			fmt.Fprintln(os.Stderr, "error: -q/--quick conflicts with --preset")
			return checkup.SectionSelector{}, nil, "", 2
		}
		bf.preset = "quick"
	}
	if strings.TrimSpace(bf.preset) != "" && strings.TrimSpace(bf.only) != "" {
		fmt.Fprintln(os.Stderr, i18n.T("cli.error.presetOnlyConflict"))
		return checkup.SectionSelector{}, nil, "", 2
	}

	var sections checkup.SectionSelector
	if strings.TrimSpace(bf.preset) == "" && strings.TrimSpace(bf.only) == "" {
		hwSpecific := strings.TrimSpace(bf.hardwareTool) != "" ||
			strings.TrimSpace(bf.filter) != "" ||
			strings.TrimSpace(bf.diskPath) != "" ||
			strings.TrimSpace(bf.geekbenchVer) != ""
		if hwSpecific {
			sections = checkup.SectionSelector{Hardware: true}
		} else {
			bf.preset = "full"
		}
	}

	if strings.TrimSpace(bf.preset) != "" {
		spec, ok := checkup.LookupPreset(bf.preset)
		if !ok {
			fmt.Fprintf(os.Stderr, "%s\n", i18n.Tf("cli.error.unknownPreset", map[string]any{"Value": bf.preset, "Available": strings.Join(checkup.PresetIDs(), ", ")}))
			return checkup.SectionSelector{}, nil, "", 2
		}
		sections = spec.Sections
		if !bf.ipVersionSet && !bf.ipv4Only && !bf.ipv6Only && !bf.dualStack && spec.IPVersion != "" {
			ipVersion = spec.IPVersion
		}
		if len(routePresets) == 0 && len(spec.RoutePresets) > 0 {
			routePresets = spec.RoutePresets
		}
	}
	if strings.TrimSpace(bf.only) != "" {
		var err error
		sections, err = checkup.ApplySectionNames(checkup.SectionSelector{}, parseHosts(bf.only), true)
		if err != nil {
			fmt.Fprintf(os.Stderr, "error: %v\n", err)
			return checkup.SectionSelector{}, nil, "", 2
		}
	}
	if strings.TrimSpace(bf.skip) != "" {
		var err error
		sections, err = checkup.ApplySectionNames(sections, parseHosts(bf.skip), false)
		if err != nil {
			fmt.Fprintf(os.Stderr, "error: %v\n", err)
			return checkup.SectionSelector{}, nil, "", 2
		}
	}
	if !sections.AnyEnabled() {
		fmt.Fprintln(os.Stderr, i18n.T("cli.error.noSectionsEnabled"))
		return checkup.SectionSelector{}, nil, "", 2
	}
	return sections, routePresets, ipVersion, 0
}

func (bf *benchmarkFlags) runHardwareOnly(filterRE *regexp.Regexp) int {
	iters := bf.iterations
	if !bf.iterationsSet {
		iters = 3
	}
	explicitTools := parseHosts(bf.hardwareTool)
	runOptions, err := vmbench.NormalizeOptions(vmbench.Options{
		DiskPath:             bf.diskPath,
		Timeout:              bf.timeout,
		Iterations:           iters,
		Filter:               bf.filter,
		Engine:               "external",
		HardwareTools:        explicitTools,
		GeekbenchVersion:     strings.TrimSpace(bf.geekbenchVer),
		AllowBuiltinFallback: len(explicitTools) == 0,
		Redact:               redact.Mode(bf.redact),
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return 2
	}
	ensureFetchTools(os.Stderr, catalog.MissingHardwareToolsForFilter(runOptions.HardwareTools, filterRE),
		toolbin.EnsureOptions{Disable: bf.noToolsFetch, Version: vmbench.Version})
	printHardwareToolPreflight(os.Stderr, runOptions.HardwareTools, filterRE)
	defer maybeSetupTempSwap(bf, runOptions.HardwareTools, filterRE)()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	bf.startLiveShareSessionIfNeeded(ctx, []string{"hardware"})
	hwHandler, hwLive := newHardwareProgressHandler(os.Stderr, !bf.quiet)
	runOptions.OnEvent = hwHandler
	runOptions.AllowBuiltinFallback = len(explicitTools) == 0
	report := vmbench.RunCore(ctx, runOptions)
	hwLive.Finish()
	interrupted := ctx.Err() != nil
	if !bf.saveHistoryIfRequested(report) {
		return 1
	}
	code := bf.writeRunReport(report)
	if interrupted {
		fmt.Fprintln(os.Stderr, i18n.T("cli.notice.interrupted"))
		return 130
	}
	if code != 1 && bf.share {
		if shareCode := bf.shareReportIfRequested(report); shareCode != 0 {
			return shareCode
		}
	}
	return code
}

func (bf *benchmarkFlags) runCheckupSections(sections checkup.SectionSelector, routePresets []string, ipVersion string, filterRE *regexp.Regexp) int {
	iters := 1
	if bf.iterationsSet {
		iters = bf.iterations
	}
	explicitTools := parseHosts(bf.hardwareTool)
	checkupOptions, err := checkup.NormalizeOptions(checkup.Options{
		Iterations:            iters,
		Filter:                bf.filter,
		DiskPath:              bf.diskPath,
		Timeout:               bf.timeout,
		Preset:                bf.preset,
		RoutePresets:          routePresets,
		PingScope:             strings.TrimSpace(bf.pingScope),
		SpeedProviders:        parseHosts(bf.speedProvider),
		HardwareTools:         explicitTools,
		ExplicitHardwareTools: len(explicitTools) > 0,
		GeekbenchVersion:      strings.TrimSpace(bf.geekbenchVer),
		Sections:              sections,
		IperfHosts:            parseHosts(bf.iperfHost),
		IPVersion:             ipVersion,
		MediaSet:              bf.mediaSet,
		IPSources:             parseHosts(bf.ipSource),
		Redact:                redact.Mode(bf.redact),
		CatalogSource:         bf.catalogSource,
		CatalogRevision:       bf.catalogRevision,
		CatalogCachePath:      bf.catalogCache,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return 2
	}
	checkupOptions.ExplicitHardwareTools = len(explicitTools) > 0
	if checkupOptions.Sections.Hardware {
		ensureFetchTools(os.Stderr, catalog.MissingHardwareToolsForFilter(checkupOptions.HardwareTools, filterRE),
			toolbin.EnsureOptions{Disable: bf.noToolsFetch, Version: vmbench.Version})
		printHardwareToolPreflight(os.Stderr, checkupOptions.HardwareTools, filterRE)
		defer maybeSetupTempSwap(bf, checkupOptions.HardwareTools, filterRE)()
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	bf.startLiveShareSessionIfNeeded(ctx, enabledSectionNames(checkupOptions.Sections))
	chkHandler, chkLive := newCheckupProgressHandler(os.Stderr, !bf.quiet, checkupOptions.Sections)
	checkupOptions.OnEvent = chkHandler
	report := checkup.Run(ctx, checkupOptions)
	chkLive.Finish()
	interrupted := ctx.Err() != nil
	if !bf.saveHistoryIfRequested(report) {
		return 1
	}
	code := bf.writeCheckupReport(report)
	if interrupted {
		fmt.Fprintln(os.Stderr, i18n.T("cli.notice.interrupted"))
		return 130
	}
	if code != 1 && bf.share {
		if shareCode := bf.shareReportIfRequested(report); shareCode != 0 {
			return shareCode
		}
	}
	return code
}

func enabledSectionNames(sel checkup.SectionSelector) []string {
	var out []string
	if sel.Hardware {
		out = append(out, "hardware")
	}
	if sel.NetworkInfo {
		out = append(out, "network_info")
	}
	if sel.Route {
		out = append(out, "route")
	}
	if sel.Ping {
		out = append(out, "ping")
	}
	if sel.Speed {
		out = append(out, "speed")
	}
	if sel.IPQuality {
		out = append(out, "ip_quality")
	}
	if sel.Reachability {
		out = append(out, "reachability")
	}
	if sel.Mail {
		out = append(out, "mail")
	}
	if sel.Media {
		out = append(out, "media")
	}
	return out
}

func (bf *benchmarkFlags) effectiveTag() string {
	if t := strings.TrimSpace(bf.shareTag); t != "" {
		return t
	}
	return strings.TrimSpace(bf.historyTag)
}

func (bf *benchmarkFlags) startLiveShareSessionIfNeeded(ctx context.Context, sectionNames []string) {
	if !bf.share {
		return
	}
	chain, err := share.ParseProviders(bf.shareProvider, bf.shareEndpoint)
	if err != nil || len(chain) == 0 || chain[0] != share.ProviderBenchHub {
		return
	}
	tok, err := share.StartLiveSession(ctx, share.SessionInitOptions{
		Preset:         bf.preset,
		Sections:       sectionNames,
		ReportEndpoint: share.ResolveBenchHubEndpoint(share.UploadOptions{}),
		UserAgent:      fmt.Sprintf("vmbench/%s (+https://github.com/cloudapp3/vmbench)", vmbench.Version),
		Client:         shareUploadClient,
	})
	if err == nil && tok != "" {
		bf.sessionToken = tok
	}
}

func (bf *benchmarkFlags) shareReportIfRequested(report any) int {
	data, err := json.Marshal(report)
	if err != nil {
		fmt.Fprintf(os.Stderr, "%s\n", i18n.Tf("cli.error.wrap", map[string]any{"Err": err.Error()}))
		return 1
	}
	chain, err := share.ParseProviders(bf.shareProvider, bf.shareEndpoint)
	if err != nil {
		fmt.Fprintf(os.Stderr, "%s\n", i18n.Tf("cli.error.wrap", map[string]any{"Err": err.Error()}))
		return 2
	}
	mode, _ := redact.Parse(bf.redact)
	receipt, code := executeShareUploadWithReceipt(context.Background(), data, share.FormatText,
		mode, false, chain, bf.shareEndpoint, false, "", true, bf.sessionToken, bf.effectiveTag())
	if code != 0 {
		return code
	}
	zh := i18n.Lang() == "zh-CN"
	snippets := share.BuildForumSnippets(receipt, zh)
	copyTarget := snippets.NodeSeekMarkdown
	if copyTarget == "" {
		copyTarget = snippets.PrimaryURL
	}
	copied := share.TryCopyOSC52(os.Stderr, copyTarget)
	share.WriteShareBox(os.Stdout, receipt, zh, copied)
	return 0
}

func (bf *benchmarkFlags) saveHistoryIfRequested(report any) bool {
	if bf.noHistory || !bf.saveHistory {
		return true
	}
	record, err := saveHistoryReport(report, bf.effectiveTag())
	if err != nil {
		if bf.saveHistorySet {
			fmt.Fprintf(os.Stderr, "%s\n", i18n.Tf("cli.error.savingHistory", map[string]any{"Err": err.Error()}))
			return false
		}
		return true
	}
	if !bf.quiet {
		fmt.Fprintf(os.Stderr, "%s\n", i18n.Tf("cli.notice.historySaved", map[string]any{"ID": record.ID}))
	}
	return true
}

func (bf *benchmarkFlags) writeRunReport(report vmbench.Report) int {
	if bf.jsonOut != "" {
		if err := writeFile(bf.jsonOut, func(w io.Writer) error {
			return gbreport.WriteJSON(w, report)
		}); err != nil {
			fmt.Fprintf(os.Stderr, "%s\n", i18n.Tf("cli.error.writingJSON", map[string]any{"Err": err.Error()}))
			return 1
		}
	}
	if bf.htmlOut != "" {
		if err := writeFile(bf.htmlOut, func(w io.Writer) error {
			return gbreport.WriteHTML(w, report)
		}); err != nil {
			fmt.Fprintf(os.Stderr, "%s\n", i18n.Tf("cli.error.writingHTML", map[string]any{"Err": err.Error()}))
			return 1
		}
	}
	if bf.markdownOut != "" {
		if err := writeFile(bf.markdownOut, func(w io.Writer) error {
			return gbreport.WriteMarkdown(w, report)
		}); err != nil {
			fmt.Fprintf(os.Stderr, "%s\n", i18n.Tf("cli.error.writingMarkdown", map[string]any{"Err": err.Error()}))
			return 1
		}
	}
	if err := gbreport.WriteConsoleWithOptions(os.Stdout, report, gbreport.ConsoleOptions{Verbose: bf.verbose}); err != nil {
		return 1
	}
	if gbreport.HasFailures(report) {
		return 3
	}
	return 0
}

func (bf *benchmarkFlags) writeCheckupReport(report checkup.CheckupReport) int {
	if bf.jsonOut != "" {
		if err := writeFile(bf.jsonOut, func(w io.Writer) error {
			enc := json.NewEncoder(w)
			enc.SetIndent("", "  ")
			return enc.Encode(report)
		}); err != nil {
			fmt.Fprintf(os.Stderr, "%s\n", i18n.Tf("cli.error.writingJSON", map[string]any{"Err": err.Error()}))
			return 1
		}
	}
	if bf.htmlOut != "" {
		if err := writeFile(bf.htmlOut, func(w io.Writer) error {
			return checkup.WriteHTML(w, report)
		}); err != nil {
			fmt.Fprintf(os.Stderr, "%s\n", i18n.Tf("cli.error.writingHTML", map[string]any{"Err": err.Error()}))
			return 1
		}
	}
	if bf.markdownOut != "" {
		if err := writeFile(bf.markdownOut, func(w io.Writer) error {
			return checkup.WriteMarkdown(w, report)
		}); err != nil {
			fmt.Fprintf(os.Stderr, "%s\n", i18n.Tf("cli.error.writingMarkdown", map[string]any{"Err": err.Error()}))
			return 1
		}
	}
	if err := checkup.WriteConsoleWithOptions(os.Stdout, report, checkup.ConsoleOptions{Verbose: bf.verbose}); err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return 1
	}
	if report.HasFailures() {
		return 3
	}
	return 0
}

func invalidSectionName(raw string) string {
	valid := checkup.SectionIDs()
	for _, value := range parseHosts(raw) {
		if !slices.Contains(valid, checkup.NormalizeSectionName(value)) {
			return value
		}
	}
	return ""
}
