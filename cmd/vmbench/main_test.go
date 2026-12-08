package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/cloudapp3/vmbench"
	"github.com/cloudapp3/vmbench/i18n"
	"github.com/cloudapp3/vmbench/sysinfo"
)

func TestRunRejectsRemovedLegacyAndInternalCommands(t *testing.T) {
	for _, command := range []string{"ecs-diff", "ecs-compare", "suite", "list", "nodes", "tools", "score", "serve-share"} {
		if code := run([]string{command}); code != 2 {
			t.Fatalf("run(%q) = %d, want unknown command exit 2", command, code)
		}
	}

	var output bytes.Buffer
	printUsage(&output)
	for _, removed := range []string{"ecs-diff", "ecs-compare", "serve-share", "nodes", "tools", "score", "vmbench list", "vmbench tui", "vmbench mcp", "vmbench checkup"} {
		if strings.Contains(output.String(), removed) {
			t.Fatalf("usage still advertises removed/hidden command %q:\n%s", removed, output.String())
		}
	}
}

func TestCompareSurfacesHiddenWhileFeatureCompareOff(t *testing.T) {
	if vmbench.FeatureCompare {
		t.Skip("compare surfaces exposed (FeatureCompare=true)")
	}
	for _, lang := range []string{"en", "zh-CN"} {
		t.Run(lang, func(t *testing.T) {
			withLangEnv(t, lang)
			withLang(t, lang)
			rootError := i18n.Tf("cli.error.unknownCommand", map[string]any{"Command": "compare"})
			historyError := i18n.Tf("cli.error.unknownHistoryCommand", map[string]any{"Command": "compare"})
			for _, tc := range []struct {
				argv []string
				want string
			}{
				{[]string{"compare", "a.json", "b.json"}, rootError},
				{[]string{"compare", "--help"}, rootError},
				{[]string{"help", "compare"}, rootError},
				{[]string{"history", "compare", "--last", "2"}, historyError},
				{[]string{"tui", "--compare-a", "a.json"}, "flag provided but not defined: -compare-a"},
				{[]string{"tui", "--compare-b", "b.json"}, "flag provided but not defined: -compare-b"},
			} {
				output, code := captureStderr(t, func() int { return run(tc.argv) })
				if code != 2 || !strings.HasPrefix(output, tc.want+"\n") || strings.Count(output, "compare") != 1 {
					t.Fatalf("run(%v) exit = %d, stderr = %q", tc.argv, code, output)
				}
			}
			var output bytes.Buffer
			printUsage(&output)
			printHistoryUsage(&output)
			if strings.Contains(output.String(), "compare") {
				t.Fatalf("usage still advertises comparison:\n%s", output.String())
			}
			tuiHelp, code := captureStderr(t, func() int { return run([]string{"tui", "--help"}) })
			if code != 0 || strings.Contains(tuiHelp, "compare") {
				t.Fatalf("tui --help exit = %d, stderr = %q", code, tuiHelp)
			}
		})
	}
}

func TestRunRejectsInvalidBenchmarkArguments(t *testing.T) {
	tests := [][]string{
		{"run", "--iterations", "0"},
		{"run", "--iterations", "10"},
		{"run", "--filter", "["},
		{"run", "--mode", "parallel"},
		{"run", "--scope", "internet"},
		{"run", "--hardware-tool", "openssl,unknown"},
		{"run", "--no-history", "--save-history"},
		{"run", "-q", "--preset", "full"},
		{"run", "-4", "-6"},
		{"--json", "out.json", "stray-positional"},
		{"--only", "hardware", "--speed-provider", "cloudflare,unknown"},
	}
	for _, args := range tests {
		if code := run(args); code != 2 {
			t.Fatalf("run(%v) = %d, want 2", args, code)
		}
	}
}

func TestRunRejectsInvalidSectionArguments(t *testing.T) {
	tests := [][]string{
		{"--ip-version", "v5"},
		{"--only", "hardware,unknown"},
		{"--skip", "media,unknown"},
	}
	for _, args := range tests {
		if code := run(args); code != 2 {
			t.Fatalf("run(%v) = %d, want 2", args, code)
		}
	}
}

func TestRedactFlagValidation(t *testing.T) {
	withLangEnv(t, "en")
	if code := run([]string{"--redact", "bogus"}); code != 2 {
		t.Fatalf("run(--redact bogus) = %d, want 2", code)
	}
	output, code := captureStderr(t, func() int { return run([]string{"--redact", "none", "--only", "unknown"}) })
	if code != 2 {
		t.Fatalf("run(--redact none --only unknown) = %d, want 2", code)
	}
	if !strings.Contains(output, "--redact none keeps real public IPs") {
		t.Errorf("stderr missing the none notice:\n%s", output)
	}
	output, code = captureStderr(t, func() int { return run([]string{"--redact", "IPS", "--only", "unknown"}) })
	if code != 2 {
		t.Fatalf("run(--redact IPS --only unknown) = %d, want 2", code)
	}
	if strings.Contains(output, "unknown redact mode") {
		t.Errorf("--redact IPS should validate:\n%s", output)
	}
}

func TestInvalidSectionNameResolvesAliases(t *testing.T) {
	for _, value := range []string{"network_info", "network-identity", "netinfo", "reachability", "website", "telegram"} {
		if got := invalidSectionName(value); got != "" {
			t.Fatalf("invalidSectionName(%q) = %q, want accepted", value, got)
		}
	}
	if got := invalidSectionName("bogus"); got != "bogus" {
		t.Fatalf("invalidSectionName(bogus) = %q, want bogus", got)
	}
}

func TestSectionAliasesAcceptedThroughRunAndRootFlags(t *testing.T) {
	for _, only := range []string{"network", "latency", "traceroute"} {
		args := []string{"run", "--only", only, "--node-revision", "missing-revision"}
		if code := run(args); code != 2 {
			t.Fatalf("run(%v) = %d, want catalog preflight exit 2", args, code)
		}
	}
}

func TestRunIperfWithoutHostExitsPartialFailure(t *testing.T) {
	t.Setenv("VMBENCH_HISTORY_DIR", t.TempDir())
	if code := run([]string{"run", "--only", "speed", "--speed-provider", "iperf3", "--quiet"}); code != 3 {
		t.Fatalf("run(iperf3 without host) = %d, want 3", code)
	}
}

func TestRunRejectsPinnedCatalogMismatchBeforeNetworkExecution(t *testing.T) {
	tests := [][]string{
		{"run", "--only", "ping", "--node-revision", "missing-revision"},
	}
	for _, args := range tests {
		if code := run(args); code != 2 {
			t.Fatalf("run(%v) = %d, want configuration error 2", args, code)
		}
	}
}

func TestAcceptsExpandedRoutePresetsWithoutStartingNetwork(t *testing.T) {
	if code := run([]string{
		"run", "--only", "route", "--route-presets", "cd,cernet,cstnet",
		"--dual", "--node-revision", "missing-revision",
	}); code != 2 {
		t.Fatalf("expanded route preset preflight code = %d, want 2", code)
	}
}

func TestWriteSysinfoConsoleShowsDMIAndMemorySpec(t *testing.T) {
	info := sysinfo.SystemInfo{
		OS:  sysinfo.OSInfo{Name: "Debian GNU/Linux 12", Kernel: "6.1", Hostname: "vps"},
		CPU: sysinfo.CPUInfo{Model: "EPYC", Arch: "amd64", PhysicalCores: 2, LogicalCores: 4},
		Memory: sysinfo.MemoryInfo{
			TotalBytes: 16 << 30, Type: "DDR4", FreqMHz: 2666, Channels: 2,
		},
		Virtualization: sysinfo.VirtualizationInfo{System: "kvm", Role: "guest"},
		DMI:            sysinfo.DMIInfo{ProductName: "Alibaba Cloud ECS", SysVendor: "Alibaba Cloud"},
	}
	var out bytes.Buffer
	writeSysinfoConsole(&out, info, nil)
	text := out.String()
	for _, want := range []string{
		"kvm (vm)",
		"Alibaba Cloud ECS (Alibaba Cloud)",
		"16.0 GB DDR4 2666 MT/s ×2",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("sysinfo console missing %q:\n%s", want, text)
		}
	}
}

func TestWriteSysinfoConsoleOmitsUnknownMemoryAndDMI(t *testing.T) {
	var out bytes.Buffer
	writeSysinfoConsole(&out, sysinfo.SystemInfo{}, nil)
	text := out.String()
	for _, banned := range []string{"MT/s", "×", i18n.T("cli.sysinfo.dmi")} {
		if !strings.Contains(text, banned) {
			continue
		}
		t.Fatalf("sysinfo console must omit unknown DMI/memory evidence, found %q:\n%s", banned, text)
	}
}

func TestAutoSwapFlagParses(t *testing.T) {
	if code := run([]string{"run", "--only", "ping", "--auto-swap", "--node-revision", "missing-revision"}); code != 2 {
		t.Fatalf("run(--auto-swap) = %d, want catalog preflight exit 2", code)
	}
}
