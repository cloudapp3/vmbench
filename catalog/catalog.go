package catalog

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/cloudapp3/vmbench/bench"
	"github.com/cloudapp3/vmbench/bench/builtin"
	"github.com/cloudapp3/vmbench/sysinfo"
	"github.com/cloudapp3/vmbench/toolbin"
)

// MountDisk aliases sysinfo.DiskInfo for multi-mount discovery.
type MountDisk = sysinfo.DiskInfo

// BuildConfig extends ExternalHardwareDefinitionsForTools with Geekbench
// version pinning, multi-mount expansion, and automatic builtin-go fallback.
type BuildConfig struct {
	DiskPath             string
	HardwareTools        []string
	GeekbenchVersion     string
	AllowBuiltinFallback bool
	Disks                []sysinfo.DiskInfo
}

// Definition describes a workload without instantiating its heavy data payloads.
type Definition struct {
	Name        string
	Category    string
	Description string
	Factory     func(string) bench.Workload
}

// HardwareToolSpec describes a selectable external hardware benchmark tool.
type HardwareToolSpec struct {
	ID          string
	Name        string
	Description string
	Default     bool
}

const (
	ScopeHardware = "hardware"
)

const (
	HardwareToolSysbench  = "sysbench"
	HardwareToolOpenSSL   = "openssl"
	HardwareToolFio       = "fio"
	HardwareToolDD        = "dd"
	HardwareToolStream    = "stream"
	HardwareToolMBW       = "mbw"
	HardwareToolGeekbench = "geekbench"
	HardwareToolWinSAT    = "winsat"
	HardwareToolBuiltin   = "builtin"
)

var defaultHardwareToolOrder = []string{HardwareToolSysbench, HardwareToolOpenSSL, HardwareToolFio}

var hardwareToolOrder = []string{
	HardwareToolSysbench,
	HardwareToolOpenSSL,
	HardwareToolFio,
	HardwareToolDD,
	HardwareToolStream,
	HardwareToolMBW,
	HardwareToolGeekbench,
	HardwareToolWinSAT,
	HardwareToolBuiltin,
}

var hardwareToolSpecs = map[string]HardwareToolSpec{
	HardwareToolSysbench: {
		ID:          HardwareToolSysbench,
		Name:        "sysbench",
		Description: "CPU single/multi-core prime and memory bandwidth.",
		Default:     true,
	},
	HardwareToolOpenSSL: {
		ID:          HardwareToolOpenSSL,
		Name:        "OpenSSL",
		Description: "CPU crypto throughput via openssl speed.",
		Default:     true,
	},
	HardwareToolFio: {
		ID:          HardwareToolFio,
		Name:        "fio",
		Description: "Disk sequential and random 4K I/O.",
		Default:     true,
	},
	HardwareToolDD: {
		ID:          HardwareToolDD,
		Name:        "dd",
		Description: "Disk sequential write/read throughput.",
	},
	HardwareToolStream: {
		ID:          HardwareToolStream,
		Name:        "STREAM",
		Description: "Memory bandwidth from STREAM Copy/Scale/Add/Triad.",
	},
	HardwareToolMBW: {
		ID:          HardwareToolMBW,
		Name:        "mbw",
		Description: "Memory copy bandwidth via mbw.",
	},
	HardwareToolGeekbench: {
		ID:          HardwareToolGeekbench,
		Name:        "Geekbench",
		Description: "Optional upstream Geekbench CPU score; not enabled by default.",
	},
	HardwareToolWinSAT: {
		ID:          HardwareToolWinSAT,
		Name:        "WinSAT",
		Description: "Optional Windows System Assessment Tool CPU/memory/disk probes.",
	},
	HardwareToolBuiltin: {
		ID:          HardwareToolBuiltin,
		Name:        "Builtin-Go",
		Description: "Pure-Go CPU prime, memory bandwidth/latency, and disk I/O fallback.",
	},
}

// ExternalHardwareDefinitions returns hardware workloads that wrap external
// benchmark tools. Missing tools are reported by the workload itself; this
// registry intentionally does not fall back to in-process benchmark code.
func ExternalHardwareDefinitions(diskPath string) []Definition {
	return ExternalHardwareDefinitionsForTools(diskPath, nil)
}

// ExternalHardwareDefinitionsForTools returns hardware workloads that wrap the
// selected external tools. Missing tools are reported by workload execution.
func ExternalHardwareDefinitionsForTools(diskPath string, hardwareTools []string) []Definition {
	return HardwareDefinitionsWithConfig(BuildConfig{
		DiskPath:      diskPath,
		HardwareTools: hardwareTools,
	})
}

// HardwareDefinitionsWithConfig builds the full hardware workload definition
// list honoring multi-mount disk paths, Geekbench version pinning, and optional
// pure-Go builtin fallback when external binaries are absent on the platform.
func HardwareDefinitionsWithConfig(cfg BuildConfig) []Definition {
	diskPath := cfg.DiskPath
	hardwareTools := cfg.HardwareTools
	defs := []Definition{}
	tools := StandardizeHardwareTools(hardwareTools)
	if len(tools) == 0 && len(hardwareTools) == 0 {
		tools = DefaultHardwareTools()
	}
	enabled := make(map[string]bool, len(tools))
	for _, tool := range tools {
		enabled[tool] = true
	}

	fallbackSysbench := cfg.AllowBuiltinFallback && runtime.GOOS != "windows" && !hardwareToolAvailable(HardwareToolSysbench)
	fallbackFio := cfg.AllowBuiltinFallback && runtime.GOOS != "windows" && !hardwareToolAvailable(HardwareToolFio)

	// CPU + memory — sysbench from PATH or an optional local Linux binary.
	if enabled[HardwareToolSysbench] && !fallbackSysbench {
		defs = append(defs,
			Definition{Name: "CPU Single-Core (sysbench)", Category: "CPU", Description: "sysbench CPU prime, 1 thread", Factory: func(string) bench.Workload {
				return &sysbenchWorkload{threads: 1, maxPrime: 20000, durationSeconds: 3}
			}},
			Definition{Name: "CPU Multi-Core (sysbench)", Category: "CPU", Description: "sysbench CPU prime, all threads", Factory: func(string) bench.Workload {
				return &sysbenchWorkload{threads: runtime.NumCPU(), maxPrime: 20000, durationSeconds: 3, multi: true}
			}},
			Definition{Name: "Memory Read Bandwidth (sysbench)", Category: bench.CategoryMemory, Description: "sysbench sequential memory read bandwidth", Factory: func(string) bench.Workload {
				return &sysbenchMemoryWorkload{threads: 1, operation: "read", accessMode: "seq", blockSize: "1M", totalSize: "10G", durationSeconds: 2}
			}},
			Definition{Name: "Memory Write Bandwidth (sysbench)", Category: bench.CategoryMemory, Description: "sysbench sequential memory write bandwidth", Factory: func(string) bench.Workload {
				return &sysbenchMemoryWorkload{threads: 1, operation: "write", accessMode: "seq", blockSize: "1M", totalSize: "10G", durationSeconds: 2}
			}},
			Definition{Name: "Memory Random Read Latency (sysbench)", Category: bench.CategoryMemory, Description: "sysbench random memory read latency, 64B blocks", Factory: func(string) bench.Workload {
				return &sysbenchMemoryWorkload{threads: 1, operation: "read", accessMode: "rnd", blockSize: "64", totalSize: "10G", durationSeconds: 2}
			}},
		)
	}

	// CPU — openssl speed (16 KiB block size via EVP so hardware AES-NI/SHA
	// acceleration is measured directly without burning 5x2s on discarded sizes).
	if enabled[HardwareToolOpenSSL] {
		defs = append(defs,
			Definition{Name: "OpenSSL AES-256-CBC", Category: "CPU", Description: "openssl speed -bytes 16384 -evp aes-256-cbc", Factory: func(string) bench.Workload {
				return &opensslWorkload{algo: "aes-256-cbc", seconds: 2, blockBytes: 16384, useEVP: true}
			}},
			Definition{Name: "OpenSSL SHA256", Category: "CPU", Description: "openssl speed -bytes 16384 -evp sha256", Factory: func(string) bench.Workload {
				return &opensslWorkload{algo: "sha256", seconds: 2, blockBytes: 16384, useEVP: true}
			}},
		)
	}

	diskTargets := ResolveDiskTargets(diskPath, cfg.Disks)
	suffixLabel := func(base, mount string) string {
		if mount == "" {
			return base
		}
		return base + " [" + mount + "]"
	}

	// Disk — fio from PATH or an optional local Linux binary (multi-mount aware).
	// Share one pre-allocated scratch file per mount across all 8 passes so fio
	// lays out 256 MiB once instead of repeating 8 x 256 MiB = 2 GiB allocations.
	if enabled[HardwareToolFio] && !fallbackFio {
		for _, dt := range diskTargets {
			targetDir, targetMount := dt.Dir, dt.Label
			scratch := newFioSharedScratch(targetDir)
			defs = append(defs,
				Definition{Name: suffixLabel("Disk 4K Random Read Q1 (fio)", targetMount), Category: "Disk", Description: "fio 4K random read, iodepth=1", Factory: func(string) bench.Workload {
					return &fioWorkload{dir: targetDir, mountLabel: targetMount, rw: "randread", bs: "4k", size: "256M", iodepth: 1, runtimeSeconds: 2, sharedScratch: scratch}
				}},
				Definition{Name: suffixLabel("Disk 4K Random Read Q32 (fio)", targetMount), Category: "Disk", Description: "fio 4K random read, iodepth=32", Factory: func(string) bench.Workload {
					return &fioWorkload{dir: targetDir, mountLabel: targetMount, rw: "randread", bs: "4k", size: "256M", iodepth: 32, runtimeSeconds: 2, sharedScratch: scratch}
				}},
				Definition{Name: suffixLabel("Disk 4K Random Write Q1 (fio)", targetMount), Category: "Disk", Description: "fio 4K random write, iodepth=1", Factory: func(string) bench.Workload {
					return &fioWorkload{dir: targetDir, mountLabel: targetMount, rw: "randwrite", bs: "4k", size: "256M", iodepth: 1, runtimeSeconds: 2, sharedScratch: scratch}
				}},
				Definition{Name: suffixLabel("Disk 4K Random Write Q32 (fio)", targetMount), Category: "Disk", Description: "fio 4K random write, iodepth=32", Factory: func(string) bench.Workload {
					return &fioWorkload{dir: targetDir, mountLabel: targetMount, rw: "randwrite", bs: "4k", size: "256M", iodepth: 32, runtimeSeconds: 2, sharedScratch: scratch}
				}},
				Definition{Name: suffixLabel("Disk 1M Sequential Read Q1 (fio)", targetMount), Category: "Disk", Description: "fio 1M sequential read, iodepth=1", Factory: func(string) bench.Workload {
					return &fioWorkload{dir: targetDir, mountLabel: targetMount, rw: "read", bs: "1M", size: "256M", iodepth: 1, runtimeSeconds: 2, sharedScratch: scratch}
				}},
				Definition{Name: suffixLabel("Disk 1M Sequential Read Q8 (fio)", targetMount), Category: "Disk", Description: "fio 1M sequential read, iodepth=8", Factory: func(string) bench.Workload {
					return &fioWorkload{dir: targetDir, mountLabel: targetMount, rw: "read", bs: "1M", size: "256M", iodepth: 8, runtimeSeconds: 2, sharedScratch: scratch}
				}},
				Definition{Name: suffixLabel("Disk 1M Sequential Write Q1 (fio)", targetMount), Category: "Disk", Description: "fio 1M sequential write, iodepth=1", Factory: func(string) bench.Workload {
					return &fioWorkload{dir: targetDir, mountLabel: targetMount, rw: "write", bs: "1M", size: "256M", iodepth: 1, runtimeSeconds: 2, sharedScratch: scratch}
				}},
				Definition{Name: suffixLabel("Disk 1M Sequential Write Q8 (fio)", targetMount), Category: "Disk", Description: "fio 1M sequential write, iodepth=8", Factory: func(string) bench.Workload {
					return &fioWorkload{dir: targetDir, mountLabel: targetMount, rw: "write", bs: "1M", size: "256M", iodepth: 8, runtimeSeconds: 2, sharedScratch: scratch}
				}},
			)
		}
	}

	if enabled[HardwareToolDD] {
		for _, dt := range diskTargets {
			targetDir, targetMount := dt.Dir, dt.Label
			defs = append(defs,
				Definition{Name: suffixLabel("Disk Write (dd)", targetMount), Category: "Disk", Description: "dd sequential write, 256 MiB", Factory: func(string) bench.Workload {
					return &ddWorkload{dir: targetDir, mountLabel: targetMount, operation: "write", sizeMiB: 256}
				}},
				Definition{Name: suffixLabel("Disk Read (dd)", targetMount), Category: "Disk", Description: "dd sequential read, 256 MiB", Factory: func(string) bench.Workload {
					return &ddWorkload{dir: targetDir, mountLabel: targetMount, operation: "read", sizeMiB: 256}
				}},
			)
		}
	}

	if enabled[HardwareToolStream] {
		defs = append(defs, Definition{Name: "Memory Bandwidth (STREAM)", Category: bench.CategoryMemory, Description: "STREAM memory bandwidth best kernel", Factory: func(string) bench.Workload {
			return &streamWorkload{}
		}})
	}

	if enabled[HardwareToolMBW] {
		defs = append(defs, Definition{Name: "Memory Bandwidth (mbw)", Category: bench.CategoryMemory, Description: "mbw memory copy bandwidth, 256 MiB", Factory: func(string) bench.Workload {
			return &mbwWorkload{sizeMiB: 256}
		}})
	}

	if enabled[HardwareToolGeekbench] {
		gbVer := strings.TrimSpace(cfg.GeekbenchVersion)
		defs = append(defs, Definition{Name: "Geekbench CPU", Category: "CPU", Description: "Geekbench CPU benchmark, upstream score", Factory: func(string) bench.Workload {
			return &geekbenchWorkload{version: gbVer}
		}})
	}

	if enabled[HardwareToolWinSAT] {
		defs = append(defs,
			Definition{Name: "WinSAT CPU", Category: "CPU", Description: "winsat cpu external benchmark", Factory: func(string) bench.Workload {
				return &winsatWorkload{kind: "cpu"}
			}},
			Definition{Name: "WinSAT Memory", Category: bench.CategoryMemory, Description: "winsat mem external benchmark", Factory: func(string) bench.Workload {
				return &winsatWorkload{kind: "mem"}
			}},
			Definition{Name: "WinSAT Disk", Category: "Disk", Description: "winsat disk sequential read benchmark", Factory: func(dp string) bench.Workload {
				return &winsatWorkload{kind: "disk", dir: dp}
			}},
		)
	}

	// Pure-Go builtin workloads: either explicitly requested via --hardware-tool builtin
	// or auto-appended on non-Windows hosts (macOS, FreeBSD, 386/arm/riscv64, offline)
	// when default tools (sysbench / fio) are absent on the machine.
	needBuiltinCPU := enabled[HardwareToolBuiltin] || fallbackSysbench
	needBuiltinDisk := enabled[HardwareToolBuiltin] || fallbackFio

	if needBuiltinCPU {
		defs = append(defs,
			Definition{Name: "CPU Single-Core (builtin-go)", Category: "CPU", Description: "pure-Go CPU prime, 1 thread", Factory: func(string) bench.Workload {
				return builtin.NewCPUPrimeWorkload(false, 1500*time.Millisecond)
			}},
			Definition{Name: "CPU Multi-Core (builtin-go)", Category: "CPU", Description: "pure-Go CPU prime, all threads", Factory: func(string) bench.Workload {
				return builtin.NewCPUPrimeWorkload(true, 1500*time.Millisecond)
			}},
			Definition{Name: "Memory Read Bandwidth (builtin-go)", Category: bench.CategoryMemory, Description: "pure-Go sequential memory read", Factory: func(string) bench.Workload {
				return builtin.NewMemoryWorkload("read", 64, 1200*time.Millisecond)
			}},
			Definition{Name: "Memory Write Bandwidth (builtin-go)", Category: bench.CategoryMemory, Description: "pure-Go sequential memory write", Factory: func(string) bench.Workload {
				return builtin.NewMemoryWorkload("write", 64, 1200*time.Millisecond)
			}},
			Definition{Name: "Memory Random Read Latency (builtin-go)", Category: bench.CategoryMemory, Description: "pure-Go 64B cache-line random read latency", Factory: func(string) bench.Workload {
				return builtin.NewMemoryWorkload("randlat", 64, 1200*time.Millisecond)
			}},
		)
	}
	if needBuiltinDisk {
		for _, dt := range diskTargets {
			targetDir, targetMount := dt.Dir, dt.Label
			defs = append(defs,
				Definition{Name: suffixLabel("Disk 4K Random Read (builtin-go)", targetMount), Category: "Disk", Description: "pure-Go 4K random read", Factory: func(string) bench.Workload {
					return builtin.NewDiskIOWorkload(targetDir, targetMount, "rand4kread", 64, 1500*time.Millisecond)
				}},
				Definition{Name: suffixLabel("Disk 4K Random Write (builtin-go)", targetMount), Category: "Disk", Description: "pure-Go 4K random write (fsync)", Factory: func(string) bench.Workload {
					return builtin.NewDiskIOWorkload(targetDir, targetMount, "rand4kwrite", 64, 1500*time.Millisecond)
				}},
				Definition{Name: suffixLabel("Disk 1M Sequential Read (builtin-go)", targetMount), Category: "Disk", Description: "pure-Go 1M sequential read", Factory: func(string) bench.Workload {
					return builtin.NewDiskIOWorkload(targetDir, targetMount, "seqread", 64, 1500*time.Millisecond)
				}},
				Definition{Name: suffixLabel("Disk 1M Sequential Write (builtin-go)", targetMount), Category: "Disk", Description: "pure-Go 1M sequential write (fsync)", Factory: func(string) bench.Workload {
					return builtin.NewDiskIOWorkload(targetDir, targetMount, "seqwrite", 64, 1500*time.Millisecond)
				}},
			)
		}
	}

	_ = diskPath
	return defs
}

// PlatformProbeDefinitions returns built-in probe workloads that need no
// external tool, such as CPU steal sampling (Linux only). Callers assembling
// the full workload list for a run must append these; per-tool definition
// lists deliberately exclude them so missing-tool checks stay tool-scoped.
func PlatformProbeDefinitions() []Definition {
	if runtime.GOOS != "linux" {
		return nil
	}
	return []Definition{{
		Name:        "CPU Steal (/proc/stat)",
		Category:    "CPU",
		Description: "steal% sampled from /proc/stat over 2s",
		Factory: func(string) bench.Workload {
			return &cpuStealWorkload{}
		},
	}}
}

// HardwareTools returns selectable external hardware tool metadata in display order.
func HardwareTools() []HardwareToolSpec {
	out := make([]HardwareToolSpec, 0, len(hardwareToolOrder))
	defaults := make(map[string]struct{})
	for _, id := range DefaultHardwareTools() {
		defaults[id] = struct{}{}
	}
	for _, id := range hardwareToolOrder {
		spec := hardwareToolSpecs[id]
		_, spec.Default = defaults[id]
		out = append(out, spec)
	}
	return out
}

// HardwareToolIDs returns selectable external hardware tool IDs in display order.
func HardwareToolIDs() []string {
	return append([]string(nil), hardwareToolOrder...)
}

// MissingHardwareTools returns selected adapters whose executable cannot be
// resolved from PATH or the executable-adjacent binaries directory.
func MissingHardwareTools(tools []string) []string {
	return MissingHardwareToolsForFilter(tools, nil)
}

// MissingHardwareToolsForFilter returns missing adapters only when at least
// one of their workload definitions matches the same name/category filter used
// by the runner.
func MissingHardwareToolsForFilter(tools []string, filter *regexp.Regexp) []string {
	selected := StandardizeHardwareTools(tools)
	if len(selected) == 0 && len(tools) == 0 {
		selected = DefaultHardwareTools()
	}
	missing := make([]string, 0, len(selected))
	for _, tool := range selected {
		if !hardwareToolMatchesFilter(tool, filter) {
			continue
		}
		if hardwareToolAvailable(tool) {
			continue
		}
		missing = append(missing, tool)
	}
	return missing
}

func hardwareToolMatchesFilter(tool string, filter *regexp.Regexp) bool {
	if filter == nil {
		return true
	}
	for _, def := range ExternalHardwareDefinitionsForTools("", []string{tool}) {
		if filter.MatchString(def.Name) || filter.MatchString(def.Category) {
			return true
		}
	}
	return false
}

// HardwareToolActiveForFilter reports whether tool belongs to the effective
// selection (empty input meaning the defaults, like the runner) and at least
// one of its workload definitions matches the same name/category filter used
// by the runner — i.e. whether the tool will actually execute this run.
func HardwareToolActiveForFilter(tools []string, tool string, filter *regexp.Regexp) bool {
	selected := StandardizeHardwareTools(tools)
	if len(selected) == 0 && len(tools) == 0 {
		selected = DefaultHardwareTools()
	}
	for _, item := range selected {
		if item == tool {
			return hardwareToolMatchesFilter(item, filter)
		}
	}
	return false
}

func hardwareToolAvailable(tool string) bool {
	var err error
	switch tool {
	case HardwareToolSysbench, HardwareToolOpenSSL, HardwareToolFio, HardwareToolDD, HardwareToolMBW, HardwareToolWinSAT:
		_, err = resolveTool(tool)
	case HardwareToolStream:
		_, _, err = resolveAnyTool("stream", "stream_c")
	case HardwareToolGeekbench:
		_, _, err = resolveAnyTool("geekbench6", "geekbench5", "geekbench4", "geekbench")
	case HardwareToolBuiltin:
		return true
	default:
		return false
	}
	return err == nil
}

// DefaultHardwareTools returns the default hardware tools. Geekbench/WinSAT and
// auxiliary dd/STREAM/mbw probes are opt-in.
func DefaultHardwareTools() []string {
	return defaultHardwareTools(runtime.GOOS)
}

func defaultHardwareTools(goos string) []string {
	switch goos {
	case "darwin":
		return []string{HardwareToolOpenSSL}
	case "windows":
		return []string{HardwareToolWinSAT}
	default:
		return append([]string(nil), defaultHardwareToolOrder...)
	}
}

// StandardizeHardwareTools normalizes aliases, removes duplicates, and returns
// tools in stable display order. The special value "all" enables every adapter.
func StandardizeHardwareTools(raw []string) []string {
	seen := make(map[string]struct{}, len(raw))
	for _, item := range raw {
		value := normalizeHardwareToolID(item)
		if value == "" {
			continue
		}
		if value == "all" {
			for _, id := range hardwareToolOrder {
				seen[id] = struct{}{}
			}
			continue
		}
		if _, ok := hardwareToolSpecs[value]; !ok {
			continue
		}
		seen[value] = struct{}{}
	}
	out := make([]string, 0, len(seen))
	for _, id := range hardwareToolOrder {
		if _, ok := seen[id]; ok {
			out = append(out, id)
		}
	}
	return out
}

func normalizeHardwareToolID(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "":
		return ""
	case "all", "*":
		return "all"
	case "sysbench", "sb":
		return HardwareToolSysbench
	case "openssl", "ssl":
		return HardwareToolOpenSSL
	case "fio":
		return HardwareToolFio
	case "dd":
		return HardwareToolDD
	case "stream", "stream_c", "stream-c":
		return HardwareToolStream
	case "mbw":
		return HardwareToolMBW
	case "geekbench", "gb", "gb4", "gb5", "gb6", "geekbench4", "geekbench5", "geekbench6":
		return HardwareToolGeekbench
	case "winsat", "win-sat":
		return HardwareToolWinSAT
	default:
		return strings.ToLower(strings.TrimSpace(value))
	}
}

// DefaultDefinitions returns the external hardware workload catalog (for the
// list command and MCP capabilities). Network diagnostics are not run-scope
// workloads anymore; they live in the checkup sections.
func DefaultDefinitions() []Definition {
	return append(ExternalHardwareDefinitionsForTools("", nil), PlatformProbeDefinitions()...)
}

// --- helpers ---

func resolveTool(name string) (string, error) {
	if path, err := exec.LookPath(name); err == nil {
		return path, nil
	}
	for _, candidate := range localToolCandidates(name) {
		if isExecutable(candidate) {
			return candidate, nil
		}
	}
	return "", fmt.Errorf("%s not found in PATH or executable-adjacent binaries directory", name)
}

// ResolveTool reports the executable path a hardware tool resolves to, or an
// error describing why it is missing. Resolution order: PATH, the
// executable-adjacent binaries directory, then the user cache directory
// populated by `vmbench tools fetch`.
func ResolveTool(name string) (string, error) {
	return resolveTool(name)
}

func resolveAnyTool(names ...string) (string, string, error) {
	var errs []string
	for _, name := range names {
		path, err := resolveTool(name)
		if err == nil {
			return path, name, nil
		}
		errs = append(errs, err.Error())
	}
	return "", "", errors.New(strings.Join(errs, "; "))
}

func localToolCandidates(name string) []string {
	if runtime.GOOS != "linux" {
		return nil
	}
	arch := runtime.GOARCH
	switch arch {
	case "amd64":
		arch = "x64"
	case "arm64":
		arch = "arm64"
	default:
		return nil
	}
	bin := name + "_" + arch
	var candidates []string
	if exe, err := os.Executable(); err == nil {
		if resolved, resolveErr := filepath.EvalSymlinks(exe); resolveErr == nil {
			exe = resolved
		}
		dir := filepath.Dir(exe)
		candidates = append(candidates,
			filepath.Join(dir, "binaries", bin),
			filepath.Join(dir, bin),
		)
	}
	// Fetched binaries land in the user cache directory last: an admin-provided
	// adjacent binary takes precedence over a user's own `vmbench tools fetch`.
	// (bench/netio keeps a parallel lookup for its securityCheck tool; the two
	// lists are intentionally not shared.)
	if cache, err := toolbin.CacheDir(); err == nil {
		candidates = append(candidates, filepath.Join(cache, bin))
	}
	return candidates
}

func isExecutable(path string) bool {
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		return false
	}
	if runtime.GOOS == "windows" {
		return true
	}
	return info.Mode()&0111 != 0
}

func formatCommand(bin string, args []string) string {
	parts := make([]string, 0, len(args)+1)
	parts = append(parts, filepath.Base(bin))
	parts = append(parts, args...)
	return strings.Join(parts, " ")
}

func runExternalCommand(ctx context.Context, timeout time.Duration, bin string, args ...string) (time.Duration, string, error) {
	child, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	start := time.Now()
	out, err := exec.CommandContext(child, bin, args...).CombinedOutput()
	elapsed := time.Since(start)
	if err != nil {
		return elapsed, string(out), fmt.Errorf("%s: %w: %s", filepath.Base(bin), err, out)
	}
	return elapsed, string(out), nil
}

func parseLastFloat(pattern, text string) (float64, bool) {
	re := regexp.MustCompile(pattern)
	matches := re.FindAllStringSubmatch(text, -1)
	for i := len(matches) - 1; i >= 0; i-- {
		if len(matches[i]) < 2 {
			continue
		}
		value, err := strconv.ParseFloat(strings.TrimSpace(matches[i][1]), 64)
		if err == nil {
			return value, true
		}
	}
	return 0, false
}

func defaultString(value, fallback string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return fallback
	}
	return value
}

func defaultPositive(value, fallback int) int {
	if value > 0 {
		return value
	}
	return fallback
}

func firstPositiveFloat(values ...float64) float64 {
	for _, value := range values {
		if value > 0 {
			return value
		}
	}
	return 0
}

// --- External tool workload wrappers ---

// sysbenchWorkload wraps sysbench CPU benchmark.
type sysbenchWorkload struct {
	threads         int
	maxPrime        int
	durationSeconds int
	multi           bool
	events          float64
	command         string
}

func (w *sysbenchWorkload) Name() string {
	if w.multi {
		return "CPU Multi-Core (sysbench)"
	}
	return "CPU Single-Core (sysbench)"
}
func (w *sysbenchWorkload) Category() string { return "CPU" }
func (w *sysbenchWorkload) Description() string {
	return fmt.Sprintf("sysbench CPU --threads=%d --cpu-max-prime=%d", w.threads, w.maxPrime)
}
func (w *sysbenchWorkload) Validate() error  { return nil }
func (w *sysbenchWorkload) SkipWarmup() bool { return true }
func (w *sysbenchWorkload) Detail() string   { return w.command }
func (w *sysbenchWorkload) Throughput(int64, time.Duration) (float64, string) {
	return w.events, "events/sec"
}

func (w *sysbenchWorkload) Run(ctx context.Context) (time.Duration, int64, error) {
	ctx, cancel := context.WithTimeout(ctx, 120*time.Second)
	defer cancel()

	bin, err := resolveTool("sysbench")
	if err != nil {
		return 0, 0, fmt.Errorf("sysbench: %w", err)
	}
	args := []string{
		"cpu",
		fmt.Sprintf("--threads=%d", w.threads),
		fmt.Sprintf("--cpu-max-prime=%d", w.maxPrime),
		fmt.Sprintf("--time=%d", defaultPositive(w.durationSeconds, 3)),
		"run",
	}
	w.command = formatCommand(bin, args)
	start := time.Now()
	out, err := exec.CommandContext(ctx, bin, args...).CombinedOutput()
	elapsed := time.Since(start)
	if err != nil {
		return 0, 0, fmt.Errorf("sysbench: %w: %s", err, out)
	}
	re := regexp.MustCompile(`events per second:\s+([\d.]+)`)
	matches := re.FindStringSubmatch(string(out))
	if len(matches) < 2 {
		return elapsed, 0, fmt.Errorf("sysbench: events/sec metric missing from output")
	}
	events, parseErr := strconv.ParseFloat(matches[1], 64)
	if parseErr != nil || events <= 0 {
		return elapsed, 0, fmt.Errorf("sysbench: invalid events/sec metric %q", matches[1])
	}
	w.events = events
	return elapsed, int64(events), nil
}

// sysbenchMemoryWorkload wraps sysbench memory bandwidth/latency benchmarks.
type sysbenchMemoryWorkload struct {
	threads         int
	operation       string
	accessMode      string
	blockSize       string
	totalSize       string
	durationSeconds int
	mibPerSec       float64
	operations      float64
	totalOperations int64
	averageNS       float64
	command         string
}

func (w *sysbenchMemoryWorkload) Name() string {
	if w.isLatencyProbe() {
		return "Memory Random Read Latency (sysbench)"
	}
	switch w.operation {
	case "write":
		return "Memory Write Bandwidth (sysbench)"
	default:
		return "Memory Read Bandwidth (sysbench)"
	}
}
func (w *sysbenchMemoryWorkload) Category() string { return bench.CategoryMemory }
func (w *sysbenchMemoryWorkload) Description() string {
	return fmt.Sprintf("sysbench memory %s/%s --threads=%d --memory-block-size=%s --memory-total-size=%s --time=%d",
		defaultString(w.operation, "read"),
		defaultString(w.accessMode, "seq"),
		w.threads,
		defaultString(w.blockSize, "1M"),
		defaultString(w.totalSize, "10G"),
		defaultPositive(w.durationSeconds, 3),
	)
}
func (w *sysbenchMemoryWorkload) Validate() error  { return nil }
func (w *sysbenchMemoryWorkload) SkipWarmup() bool { return true }
func (w *sysbenchMemoryWorkload) Detail() string   { return w.command }
func (w *sysbenchMemoryWorkload) Throughput(int64, time.Duration) (float64, string) {
	if w.isLatencyProbe() || (w.mibPerSec <= 0 && w.operations > 0) {
		return w.operations, "ops/s"
	}
	return w.mibPerSec, "MiB/s"
}
func (w *sysbenchMemoryWorkload) AverageLatencyNS(int64, time.Duration) float64 {
	return w.averageNS
}

func (w *sysbenchMemoryWorkload) ProcessedKind() bench.ProcessedKind {
	if w.isLatencyProbe() && w.totalOperations > 0 {
		return bench.ProcessedOperations
	}
	return bench.ProcessedUnknown
}

func (w *sysbenchMemoryWorkload) Run(ctx context.Context) (time.Duration, int64, error) {
	ctx, cancel := context.WithTimeout(ctx, 120*time.Second)
	defer cancel()
	w.mibPerSec = 0
	w.operations = 0
	w.totalOperations = 0
	w.averageNS = 0

	bin, err := resolveTool("sysbench")
	if err != nil {
		return 0, 0, fmt.Errorf("sysbench: %w", err)
	}
	args := []string{
		"memory",
		fmt.Sprintf("--threads=%d", w.threads),
		"--memory-block-size=" + defaultString(w.blockSize, "1M"),
		"--memory-total-size=" + defaultString(w.totalSize, "10G"),
		"--memory-oper=" + defaultString(w.operation, "read"),
		"--memory-access-mode=" + defaultString(w.accessMode, "seq"),
		fmt.Sprintf("--time=%d", defaultPositive(w.durationSeconds, 3)),
		"run",
	}
	w.command = formatCommand(bin, args)
	start := time.Now()
	out, err := exec.CommandContext(ctx, bin, args...).CombinedOutput()
	elapsed := time.Since(start)
	if err != nil {
		return 0, 0, fmt.Errorf("sysbench memory: %w: %s", err, out)
	}
	reTransfer := regexp.MustCompile(`(?m)([\d.]+)\s+MiB transferred\s+\(([\d.]+)\s+MiB/sec\)`)
	if matches := reTransfer.FindStringSubmatch(string(out)); len(matches) >= 3 {
		w.mibPerSec, _ = strconv.ParseFloat(matches[2], 64)
	}
	reOps := regexp.MustCompile(`(?m)Total operations:\s+\d+\s+\(([\d.]+)\s+per second\)`)
	if matches := reOps.FindStringSubmatch(string(out)); len(matches) >= 2 {
		w.operations, _ = strconv.ParseFloat(matches[1], 64)
	}
	reTotalOps := regexp.MustCompile(`(?m)total number of events:\s+(\d+)`)
	if matches := reTotalOps.FindStringSubmatch(string(out)); len(matches) >= 2 {
		w.totalOperations, _ = strconv.ParseInt(matches[1], 10, 64)
	}
	reTotalTime := regexp.MustCompile(`(?m)total time:\s+([\d.]+)s`)
	if matches := reTotalTime.FindStringSubmatch(string(out)); len(matches) >= 2 && w.totalOperations > 0 {
		totalSeconds, _ := strconv.ParseFloat(matches[1], 64)
		if totalSeconds > 0 {
			w.averageNS = totalSeconds / float64(w.totalOperations) * 1e9
		}
	}
	if w.averageNS <= 0 {
		reAvgMS := regexp.MustCompile(`(?m)avg:\s+([\d.]+)`)
		if matches := reAvgMS.FindStringSubmatch(string(out)); len(matches) >= 2 {
			avgMS, _ := strconv.ParseFloat(matches[1], 64)
			w.averageNS = avgMS * 1e6
		}
	}
	switch {
	case w.isLatencyProbe() && w.totalOperations > 0:
		return elapsed, w.totalOperations, nil
	case w.isLatencyProbe() && w.operations > 0:
		return elapsed, int64(w.operations), nil
	case w.mibPerSec > 0:
		return elapsed, int64(w.mibPerSec), nil
	case w.operations > 0:
		return elapsed, int64(w.operations), nil
	default:
		return elapsed, 0, fmt.Errorf("sysbench memory: expected throughput or operation metric missing from output")
	}
}

func (w *sysbenchMemoryWorkload) isLatencyProbe() bool {
	return strings.EqualFold(w.accessMode, "rnd") || strings.EqualFold(w.blockSize, "64")
}

// cpuStealWorkload samples CPU steal time from the aggregate /proc/stat cpu
// line. It is a diagnostic probe, not a load generator: counters are read twice
// across a fixed interval and steal% is the steal jiffy share of the delta.
type cpuStealWorkload struct {
	interval     time.Duration
	readStat     func() ([]uint64, error) // injectable for tests
	stealPercent float64
	totalDelta   uint64
	detailText   string
}

func (w *cpuStealWorkload) Name() string        { return "CPU Steal (/proc/stat)" }
func (w *cpuStealWorkload) Category() string    { return "CPU" }
func (w *cpuStealWorkload) Description() string { return "steal% sampled from /proc/stat over 2s" }
func (w *cpuStealWorkload) SkipWarmup() bool    { return true }
func (w *cpuStealWorkload) MaxIterations() int  { return 1 }
func (w *cpuStealWorkload) Detail() string      { return w.detailText }
func (w *cpuStealWorkload) Throughput(int64, time.Duration) (float64, string) {
	return w.stealPercent, "%"
}

func (w *cpuStealWorkload) Validate() error {
	if w.totalDelta == 0 {
		return fmt.Errorf("cpu steal: no /proc/stat samples collected")
	}
	return nil
}

func (w *cpuStealWorkload) Run(ctx context.Context) (time.Duration, int64, error) {
	interval := w.interval
	if interval <= 0 {
		interval = 2 * time.Second
	}
	w.stealPercent = 0
	w.totalDelta = 0
	w.detailText = ""
	read := w.readStat
	if read == nil {
		read = readProcStatCPU
	}
	first, err := read()
	if err != nil {
		return 0, 0, fmt.Errorf("cpu steal: %w", err)
	}
	start := time.Now()
	timer := time.NewTimer(interval)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return time.Since(start), 0, fmt.Errorf("cpu steal: %w", ctx.Err())
	case <-timer.C:
	}
	second, err := read()
	if err != nil {
		return time.Since(start), 0, fmt.Errorf("cpu steal: %w", err)
	}
	elapsed := time.Since(start)
	if len(second) != len(first) {
		return elapsed, 0, fmt.Errorf("cpu steal: /proc/stat field count changed during sampling (%d -> %d)", len(first), len(second))
	}
	total := uint64(0)
	for i := range second {
		if second[i] < first[i] {
			return elapsed, 0, fmt.Errorf("cpu steal: /proc/stat counters moved backwards")
		}
		total += second[i] - first[i]
	}
	if total == 0 {
		return elapsed, 0, fmt.Errorf("cpu steal: /proc/stat counters did not advance over %s", interval)
	}
	percent := func(delta uint64) float64 { return float64(delta) / float64(total) * 100 }
	w.totalDelta = total
	w.stealPercent = percent(second[7] - first[7])
	w.detailText = fmt.Sprintf("steal=%.2f%% user=%.1f%% sys=%.1f%% idle=%.1f%% over %s",
		w.stealPercent, percent(second[0]-first[0]), percent(second[2]-first[2]), percent(second[3]-first[3]), interval)
	return elapsed, 0, nil
}

// readProcStatCPU parses the aggregate cpu line of /proc/stat into jiffy
// counters: user nice system idle iowait irq softirq steal guest guest_nice.
func readProcStatCPU() ([]uint64, error) {
	data, err := os.ReadFile("/proc/stat")
	if err != nil {
		return nil, err
	}
	for _, line := range strings.Split(string(data), "\n") {
		if !strings.HasPrefix(line, "cpu ") {
			continue
		}
		fields := strings.Fields(line)[1:]
		values := make([]uint64, 0, len(fields))
		for _, field := range fields {
			value, err := strconv.ParseUint(field, 10, 64)
			if err != nil {
				return nil, fmt.Errorf("invalid /proc/stat field %q", field)
			}
			values = append(values, value)
		}
		if len(values) < 8 {
			return nil, fmt.Errorf("/proc/stat cpu line has %d fields, expected at least 8", len(values))
		}
		return values, nil
	}
	return nil, fmt.Errorf("/proc/stat has no aggregate cpu line")
}

const defaultOpenSSLBlockBytes = 16384

// opensslWorkload wraps openssl speed.
type opensslWorkload struct {
	algo       string
	seconds    int
	blockBytes int
	useEVP     bool
	bps        float64
	command    string
}

func (w *opensslWorkload) Name() string        { return "OpenSSL " + strings.ToUpper(w.algo) }
func (w *opensslWorkload) Category() string    { return "CPU" }
func (w *opensslWorkload) Description() string { return "openssl speed " + w.algo }
func (w *opensslWorkload) Validate() error     { return nil }
func (w *opensslWorkload) SkipWarmup() bool    { return true }
func (w *opensslWorkload) Detail() string      { return w.command }
func (w *opensslWorkload) Throughput(int64, time.Duration) (float64, string) {
	return w.bps / (1024 * 1024), "MiB/s"
}

func (w *opensslWorkload) buildArgs(fast bool) []string {
	args := []string{"speed", "-mr"}
	if w.seconds > 0 {
		args = append(args, fmt.Sprintf("-seconds=%d", w.seconds))
	}
	if fast {
		blockBytes := w.blockBytes
		if blockBytes <= 0 {
			blockBytes = defaultOpenSSLBlockBytes
		}
		args = append(args, "-bytes", strconv.Itoa(blockBytes))
		if w.useEVP {
			args = append(args, "-evp", w.algo)
			return args
		}
	}
	args = append(args, w.algo)
	return args
}

func (w *opensslWorkload) Run(ctx context.Context) (time.Duration, int64, error) {
	bin, err := resolveTool("openssl")
	if err != nil {
		return 0, 0, fmt.Errorf("openssl: %w", err)
	}
	args := w.buildArgs(true)
	w.command = formatCommand(bin, args)

	start := time.Now()
	out, err := exec.CommandContext(ctx, bin, args...).CombinedOutput()
	elapsed := time.Since(start)
	if err != nil && ctx.Err() == nil {
		// Graceful fallback for older OpenSSL / LibreSSL builds that do not
		// support -bytes or -evp flags.
		legacyArgs := w.buildArgs(false)
		w.command = formatCommand(bin, legacyArgs)
		start = time.Now()
		out, err = exec.CommandContext(ctx, bin, legacyArgs...).CombinedOutput()
		elapsed = time.Since(start)
	}
	if err != nil {
		return 0, 0, fmt.Errorf("openssl: %w: %s", err, out)
	}
	w.bps = parseOpenSSLMRBestBPS(string(out))
	if w.bps <= 0 {
		return elapsed, 0, fmt.Errorf("openssl: throughput metric missing from machine-readable output")
	}
	return elapsed, int64(w.bps), nil
}

func parseOpenSSLMRBestBPS(output string) float64 {
	var best float64
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "+F:") {
			continue
		}
		parts := strings.Split(line, ":")
		for _, value := range parts[3:] {
			parsed, err := strconv.ParseFloat(strings.TrimSpace(value), 64)
			if err == nil && parsed > 0 {
				best = parsed
			}
		}
	}
	return best
}

type fioSharedScratch struct {
	dir  string
	path string
}

func newFioSharedScratch(dir string) *fioSharedScratch {
	return &fioSharedScratch{dir: dir}
}

func (s *fioSharedScratch) filePath(fallbackDir string) string {
	if s.path != "" {
		return s.path
	}
	baseDir := strings.TrimSpace(s.dir)
	if baseDir == "" {
		baseDir = fallbackDir
	}
	s.path = filepath.Join(baseDir, fmt.Sprintf(".vmbench-fio-shared-%d-%d", os.Getpid(), time.Now().UnixNano()))
	return s.path
}

func (s *fioSharedScratch) cleanup() {
	if s != nil && s.path != "" {
		_ = os.Remove(s.path)
	}
}

// fioWorkload wraps fio disk benchmark.
type fioWorkload struct {
	dir            string
	mountLabel     string
	rw             string // randread, randwrite, read, or write
	bs             string // 1M or 4k
	size           string // 256M
	iodepth        int
	runtimeSeconds int
	sharedScratch  *fioSharedScratch
	bwBytes        int64
	iops           float64
	latencyNS      float64
	latencyP99NS   float64
	command        string
}

func (w *fioWorkload) Cleanup() {
	if w.sharedScratch != nil {
		w.sharedScratch.cleanup()
	}
}

func (w *fioWorkload) Name() string {
	var base string
	switch w.rw {
	case "randread":
		base = fmt.Sprintf("Disk 4K Random Read Q%d (fio)", w.iodepth)
	case "randwrite":
		base = fmt.Sprintf("Disk 4K Random Write Q%d (fio)", w.iodepth)
	case "write":
		base = fmt.Sprintf("Disk 1M Sequential Write Q%d (fio)", w.iodepth)
	default:
		base = fmt.Sprintf("Disk 1M Sequential Read Q%d (fio)", w.iodepth)
	}
	if w.mountLabel != "" {
		return base + " [" + w.mountLabel + "]"
	}
	return base
}
func (w *fioWorkload) Category() string { return "Disk" }
func (w *fioWorkload) Description() string {
	return fmt.Sprintf("fio %s bs=%s iodepth=%d size=%s runtime=%ds",
		defaultString(w.rw, "read"),
		defaultString(w.bs, "1M"),
		defaultPositive(w.iodepth, 1),
		defaultString(w.size, "256M"),
		defaultPositive(w.runtimeSeconds, 3),
	)
}
func (w *fioWorkload) Validate() error  { return nil }
func (w *fioWorkload) SkipWarmup() bool { return true }
func (w *fioWorkload) Detail() string   { return w.command }
func (w *fioWorkload) Throughput(int64, time.Duration) (float64, string) {
	if w.isRandom() {
		return w.iops, "IOPS"
	}
	return float64(w.bwBytes) / (1024 * 1024), "MiB/s"
}
func (w *fioWorkload) AverageLatencyNS(int64, time.Duration) float64 {
	return w.latencyNS
}
func (w *fioWorkload) LatencyP99NS() float64 {
	return w.latencyP99NS
}

func (w *fioWorkload) Run(ctx context.Context) (time.Duration, int64, error) {
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()

	bin, err := resolveTool("fio")
	if err != nil {
		return 0, 0, fmt.Errorf("fio: %w", err)
	}
	runtimeSeconds := defaultPositive(w.runtimeSeconds, 3)
	dir := strings.TrimSpace(w.dir)
	if dir == "" {
		dir = os.TempDir()
	}

	unlinkFlag := "--unlink=1"
	var filename string
	if w.sharedScratch != nil {
		filename = w.sharedScratch.filePath(dir)
		unlinkFlag = "--unlink=0"
	} else {
		filename = filepath.Join(dir, fmt.Sprintf(".vmbench-fio-%d-%d", os.Getpid(), time.Now().UnixNano()))
		defer os.Remove(filename)
	}
	args := []string{
		"--name=vmbench", "--ioengine=" + fioIOEngine(),
		"--rw=" + defaultString(w.rw, "read"),
		"--bs=" + defaultString(w.bs, "1M"),
		"--size=" + defaultString(w.size, "256M"),
		fmt.Sprintf("--iodepth=%d", defaultPositive(w.iodepth, 1)),
		"--direct=1", "--output-format=json", unlinkFlag,
		"--group_reporting", "--eta=never",
		"--time_based", fmt.Sprintf("--runtime=%d", runtimeSeconds),
		"--filename=" + filename,
	}
	if w.isWrite() {
		args = append(args, "--overwrite=1")
	}
	w.command = formatCommand(bin, args)

	start := time.Now()
	out, err := exec.CommandContext(ctx, bin, args...).CombinedOutput()
	elapsed := time.Since(start)
	if err != nil {
		return 0, 0, fmt.Errorf("fio: %w: %s", err, out)
	}

	var result struct {
		Jobs []struct {
			Read struct {
				IOPS    float64 `json:"iops"`
				BWBytes int64   `json:"bw_bytes"`
				LatNS   struct {
					Mean float64 `json:"mean"`
				} `json:"lat_ns"`
				ClatNS struct {
					Mean       float64            `json:"mean"`
					Percentile map[string]float64 `json:"percentile"`
				} `json:"clat_ns"`
			} `json:"read"`
			Write struct {
				IOPS    float64 `json:"iops"`
				BWBytes int64   `json:"bw_bytes"`
				LatNS   struct {
					Mean float64 `json:"mean"`
				} `json:"lat_ns"`
				ClatNS struct {
					Mean       float64            `json:"mean"`
					Percentile map[string]float64 `json:"percentile"`
				} `json:"clat_ns"`
			} `json:"write"`
		} `json:"jobs"`
	}
	if err := json.Unmarshal(out, &result); err != nil {
		return elapsed, 0, fmt.Errorf("fio: invalid JSON output: %w", err)
	}
	if len(result.Jobs) == 0 {
		return elapsed, 0, fmt.Errorf("fio: JSON output contains no jobs")
	}
	if w.isWrite() {
		w.iops = result.Jobs[0].Write.IOPS
		w.bwBytes = result.Jobs[0].Write.BWBytes
		w.latencyNS = firstPositiveFloat(result.Jobs[0].Write.LatNS.Mean, result.Jobs[0].Write.ClatNS.Mean)
		w.latencyP99NS = fioPercentileNS(result.Jobs[0].Write.ClatNS.Percentile, 99)
	} else {
		w.iops = result.Jobs[0].Read.IOPS
		w.bwBytes = result.Jobs[0].Read.BWBytes
		w.latencyNS = firstPositiveFloat(result.Jobs[0].Read.LatNS.Mean, result.Jobs[0].Read.ClatNS.Mean)
		w.latencyP99NS = fioPercentileNS(result.Jobs[0].Read.ClatNS.Percentile, 99)
	}

	metric := w.iops
	if !w.isRandom() {
		metric = float64(w.bwBytes)
	}
	if metric <= 0 {
		metricName := "bandwidth"
		if w.isRandom() {
			metricName = "IOPS"
		}
		return elapsed, 0, fmt.Errorf("fio: expected %s metric missing from JSON output", metricName)
	}
	return elapsed, int64(metric), nil
}

func fioIOEngine() string {
	switch runtime.GOOS {
	case "darwin":
		return "posixaio"
	case "windows":
		return "windowsaio"
	default:
		return "libaio"
	}
}

// fioPercentileNS extracts one percentile (in nanoseconds) from an fio
// clat_ns percentile object keyed by strings such as "99.000000".
func fioPercentileNS(percentile map[string]float64, target float64) float64 {
	for key, value := range percentile {
		if parsed, err := strconv.ParseFloat(strings.TrimSpace(key), 64); err == nil && parsed == target {
			return value
		}
	}
	return 0
}

func (w *fioWorkload) isRandom() bool {
	return strings.HasPrefix(w.rw, "rand")
}

func (w *fioWorkload) isWrite() bool {
	return strings.Contains(w.rw, "write")
}

// ddWorkload wraps dd sequential disk throughput.
type ddWorkload struct {
	dir           string
	mountLabel    string
	operation     string
	sizeMiB       int
	throughputMiB float64
	command       string
}

func (w *ddWorkload) Name() string {
	base := "Disk Write (dd)"
	if w.operation == "read" {
		base = "Disk Read (dd)"
	}
	if w.mountLabel != "" {
		return base + " [" + w.mountLabel + "]"
	}
	return base
}
func (w *ddWorkload) Category() string { return "Disk" }
func (w *ddWorkload) Description() string {
	if w.operation == "read" {
		return fmt.Sprintf("dd direct-I/O sequential read, %d MiB", w.sizeMiB)
	}
	return fmt.Sprintf("dd sequential %s, %d MiB", w.operation, w.sizeMiB)
}
func (w *ddWorkload) Validate() error  { return nil }
func (w *ddWorkload) SkipWarmup() bool { return true }
func (w *ddWorkload) Detail() string   { return w.command }
func (w *ddWorkload) Throughput(int64, time.Duration) (float64, string) {
	return w.throughputMiB, "MiB/s"
}
func (*ddWorkload) ProcessedKind() bench.ProcessedKind { return bench.ProcessedBytes }

func (w *ddWorkload) Run(ctx context.Context) (time.Duration, int64, error) {
	bin, err := resolveTool("dd")
	if err != nil {
		return 0, 0, fmt.Errorf("dd: %w", err)
	}
	dir := strings.TrimSpace(w.dir)
	if dir == "" {
		dir = os.TempDir()
	}
	if w.sizeMiB <= 0 {
		w.sizeMiB = 256
	}
	tmp, err := os.CreateTemp(dir, "vmbench-dd-*")
	if err != nil {
		return 0, 0, err
	}
	path := tmp.Name()
	_ = tmp.Close()
	defer os.Remove(path)

	blockSize := "1048576"
	count := strconv.Itoa(w.sizeMiB)
	var elapsed time.Duration
	var out string
	if w.operation == "read" {
		if runtime.GOOS != "linux" {
			return 0, 0, fmt.Errorf("dd read: uncached direct I/O is unsupported on %s; use fio instead", runtime.GOOS)
		}
		setupArgs := []string{"if=/dev/zero", "of=" + path, "bs=" + blockSize, "count=" + count, "conv=fsync"}
		if _, _, err := runExternalCommand(ctx, 180*time.Second, bin, setupArgs...); err != nil {
			return 0, 0, fmt.Errorf("dd setup: %w", err)
		}
		args := []string{"if=" + path, "of=/dev/null", "bs=" + blockSize, "iflag=direct"}
		w.command = formatCommand(bin, args)
		elapsed, out, err = runExternalCommand(ctx, 180*time.Second, bin, args...)
	} else {
		args := []string{"if=/dev/zero", "of=" + path, "bs=" + blockSize, "count=" + count, "conv=fsync"}
		w.command = formatCommand(bin, args)
		elapsed, out, err = runExternalCommand(ctx, 180*time.Second, bin, args...)
	}
	if err != nil {
		return 0, 0, err
	}
	if elapsed > 0 {
		w.throughputMiB = float64(w.sizeMiB) / elapsed.Seconds()
	}
	if parsed, ok := parseDDSpeedMiB(out); ok {
		w.throughputMiB = parsed
	}
	return elapsed, int64(w.sizeMiB) * 1024 * 1024, nil
}

func parseDDSpeedMiB(output string) (float64, bool) {
	re := regexp.MustCompile(`(?i),\s*([\d.]+)\s*([KMGT]?i?B|[KMGT]?B)/s`)
	matches := re.FindAllStringSubmatch(output, -1)
	if len(matches) == 0 {
		return 0, false
	}
	last := matches[len(matches)-1]
	value, err := strconv.ParseFloat(last[1], 64)
	if err != nil {
		return 0, false
	}
	switch strings.ToUpper(last[2]) {
	case "B":
		return value / (1024 * 1024), true
	case "KB":
		return value * 1000 / (1024 * 1024), true
	case "KIB":
		return value / 1024, true
	case "MB":
		return value * 1000 * 1000 / (1024 * 1024), true
	case "MIB":
		return value, true
	case "GB":
		return value * 1000 * 1000 * 1000 / (1024 * 1024), true
	case "GIB":
		return value * 1024, true
	case "TB":
		return value * 1000 * 1000 * 1000 * 1000 / (1024 * 1024), true
	case "TIB":
		return value * 1024 * 1024, true
	default:
		return value, true
	}
}

// streamWorkload wraps STREAM memory bandwidth.
type streamWorkload struct {
	mbPerSec float64
	command  string
}

func (w *streamWorkload) Name() string        { return "Memory Bandwidth (STREAM)" }
func (w *streamWorkload) Category() string    { return bench.CategoryMemory }
func (w *streamWorkload) Description() string { return "STREAM memory bandwidth best kernel" }
func (w *streamWorkload) Validate() error     { return nil }
func (w *streamWorkload) SkipWarmup() bool    { return true }
func (w *streamWorkload) Detail() string      { return w.command }
func (w *streamWorkload) Throughput(int64, time.Duration) (float64, string) {
	return w.mbPerSec, "MB/s"
}

func (w *streamWorkload) Run(ctx context.Context) (time.Duration, int64, error) {
	bin, _, err := resolveAnyTool("stream", "stream_c")
	if err != nil {
		return 0, 0, fmt.Errorf("stream: %w", err)
	}
	w.command = formatCommand(bin, nil)
	elapsed, out, err := runExternalCommand(ctx, 180*time.Second, bin)
	if err != nil {
		return 0, 0, err
	}
	if value, ok := parseStreamBestRateMB(out); ok {
		w.mbPerSec = value
		return elapsed, int64(value), nil
	}
	return elapsed, 0, fmt.Errorf("stream: unable to parse bandwidth")
}

func parseStreamBestRateMB(output string) (float64, bool) {
	best := 0.0
	re := regexp.MustCompile(`(?im)^\s*(Copy|Scale|Add|Triad):\s*([\d.]+)`)
	for _, m := range re.FindAllStringSubmatch(output, -1) {
		value, err := strconv.ParseFloat(m[2], 64)
		if err == nil && value > best {
			best = value
		}
	}
	return best, best > 0
}

// mbwWorkload wraps mbw memory bandwidth.
type mbwWorkload struct {
	sizeMiB   int
	mibPerSec float64
	command   string
}

func (w *mbwWorkload) Name() string     { return "Memory Bandwidth (mbw)" }
func (w *mbwWorkload) Category() string { return bench.CategoryMemory }
func (w *mbwWorkload) Description() string {
	return fmt.Sprintf("mbw memory copy bandwidth, %d MiB", w.sizeMiB)
}
func (w *mbwWorkload) Validate() error  { return nil }
func (w *mbwWorkload) SkipWarmup() bool { return true }
func (w *mbwWorkload) Detail() string   { return w.command }
func (w *mbwWorkload) Throughput(int64, time.Duration) (float64, string) {
	return w.mibPerSec, "MiB/s"
}

func (w *mbwWorkload) Run(ctx context.Context) (time.Duration, int64, error) {
	bin, err := resolveTool("mbw")
	if err != nil {
		return 0, 0, fmt.Errorf("mbw: %w", err)
	}
	if w.sizeMiB <= 0 {
		w.sizeMiB = 256
	}
	args := []string{"-n", "5", strconv.Itoa(w.sizeMiB)}
	w.command = formatCommand(bin, args)
	elapsed, out, err := runExternalCommand(ctx, 180*time.Second, bin, args...)
	if err != nil {
		return 0, 0, err
	}
	if value, ok := parseMBWMiB(out); ok {
		w.mibPerSec = value
		return elapsed, int64(value), nil
	}
	return elapsed, 0, fmt.Errorf("mbw: unable to parse bandwidth")
}

func parseMBWMiB(output string) (float64, bool) {
	best := 0.0
	re := regexp.MustCompile(`(?i)([\d.]+)\s*MiB/s`)
	for _, m := range re.FindAllStringSubmatch(output, -1) {
		value, err := strconv.ParseFloat(m[1], 64)
		if err == nil && value > best {
			best = value
		}
	}
	return best, best > 0
}

// geekbenchWorkload wraps optional Geekbench CPU benchmark.
type geekbenchWorkload struct {
	version string
	score   float64
	detail  string
	command string
}

func (w *geekbenchWorkload) Name() string        { return "Geekbench CPU" }
func (w *geekbenchWorkload) Category() string    { return "CPU" }
func (w *geekbenchWorkload) Description() string { return "Geekbench CPU benchmark, upstream score" }
func (w *geekbenchWorkload) Validate() error     { return nil }
func (w *geekbenchWorkload) SkipWarmup() bool    { return true }
func (w *geekbenchWorkload) Detail() string {
	if w.detail != "" {
		return w.detail + " | " + w.command
	}
	return w.command
}
func (w *geekbenchWorkload) Throughput(int64, time.Duration) (float64, string) {
	return w.score, "score"
}

func (w *geekbenchWorkload) Run(ctx context.Context) (time.Duration, int64, error) {
	candidates := []string{"geekbench6", "geekbench5", "geekbench4", "geekbench"}
	switch strings.TrimSpace(w.version) {
	case "6":
		candidates = []string{"geekbench6", "geekbench"}
	case "5":
		candidates = []string{"geekbench5"}
	case "4":
		candidates = []string{"geekbench4"}
	}
	bin, name, err := resolveAnyTool(candidates...)
	if err != nil {
		return 0, 0, fmt.Errorf("geekbench: %w", err)
	}
	args := geekbenchArgs(name)
	w.command = formatCommand(bin, args)
	elapsed, out, err := runExternalCommand(ctx, 45*time.Minute, bin, args...)
	if err != nil {
		return 0, 0, err
	}
	single, _ := parseLastFloat(`(?i)Single[- ]Core Score\s+([\d.]+)`, out)
	multi, ok := parseLastFloat(`(?i)Multi[- ]Core Score\s+([\d.]+)`, out)
	if !ok {
		if value, ok := parseLastFloat(`(?i)Geekbench Score\s+([\d.]+)`, out); ok {
			multi = value
			ok = true
		}
	}
	if !ok {
		return elapsed, 0, fmt.Errorf("geekbench: unable to parse CPU score")
	}
	w.score = multi
	if single > 0 {
		w.detail = fmt.Sprintf("single=%.0f multi=%.0f", single, multi)
	} else {
		w.detail = fmt.Sprintf("score=%.0f", multi)
	}
	return elapsed, int64(w.score), nil
}

func geekbenchArgs(name string) []string {
	if strings.Contains(name, "geekbench") {
		return []string{"--cpu", "--no-upload"}
	}
	return nil
}

// winsatWorkload wraps optional Windows WinSAT probes.
type winsatWorkload struct {
	kind    string
	dir     string
	value   float64
	command string
}

func (w *winsatWorkload) Name() string {
	switch w.kind {
	case "mem":
		return "WinSAT Memory"
	case "disk":
		return "WinSAT Disk"
	default:
		return "WinSAT CPU"
	}
}
func (w *winsatWorkload) Category() string {
	if w.kind == "mem" {
		return bench.CategoryMemory
	}
	if w.kind == "disk" {
		return "Disk"
	}
	return "CPU"
}
func (w *winsatWorkload) Description() string { return "winsat " + w.kind + " external benchmark" }
func (w *winsatWorkload) Validate() error     { return nil }
func (w *winsatWorkload) SkipWarmup() bool    { return true }
func (w *winsatWorkload) Detail() string      { return w.command }
func (w *winsatWorkload) Throughput(int64, time.Duration) (float64, string) {
	return w.value, "MB/s"
}

func (w *winsatWorkload) Run(ctx context.Context) (time.Duration, int64, error) {
	bin, err := resolveTool("winsat")
	if err != nil {
		return 0, 0, fmt.Errorf("winsat: %w", err)
	}
	args := w.winsatArgs()
	w.command = formatCommand(bin, args)
	elapsed, out, err := runExternalCommand(ctx, 10*time.Minute, bin, args...)
	if err != nil {
		return 0, 0, err
	}
	if value, ok := parseLastFloat(`(?i)([\d.]+)\s*MB/s`, out); ok {
		w.value = value
		return elapsed, int64(value), nil
	}
	if value, ok := parseLastFloat(`(?i)([\d.]+)\s*MBps`, out); ok {
		w.value = value
		return elapsed, int64(value), nil
	}
	return elapsed, 0, fmt.Errorf("winsat: unable to parse throughput")
}

func (w *winsatWorkload) winsatArgs() []string {
	switch w.kind {
	case "mem":
		return []string{"mem"}
	case "disk":
		drive := "c"
		if len(w.dir) >= 2 && w.dir[1] == ':' {
			drive = strings.ToLower(w.dir[:1])
		}
		return []string{"disk", "-seq", "-read", "-drive", drive}
	default:
		return []string{"cpu", "-compression"}
	}
}
