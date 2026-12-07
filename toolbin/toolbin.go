// Package toolbin provisions pinned static benchmark tool binaries (fio,
// sysbench) from the vmbench "tools" GitHub release, walking an ordered mirror
// chain when no explicit --url / VMBENCH_TOOLS_URL override is provided.
// Every download is verified against a SHA-256 pin compiled into this package,
// so the trust root is TLS plus source review — untrusted or corrupted mirrors
// fail closed without installing anything.
package toolbin

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/cloudapp3/vmbench/internal/netx"
)

// DefaultBase is the download base of the stable "tools" release tag.
const DefaultBase = "https://github.com/cloudapp3/vmbench/releases/download/tools"

// DefaultMirrorBases is the whitespace-separated ordered mirror chain walked
// when Options.Base is empty. Plain string literal so -ldflags -X can replace
// it wholesale.
var DefaultMirrorBases = "https://github.com/cloudapp3/vmbench/releases/download/tools https://gh-proxy.com/https://github.com/cloudapp3/vmbench/releases/download/tools https://cdn.spiritlhl.net/https://github.com/cloudapp3/vmbench/releases/download/tools"

// DefaultMirrorAttemptTimeout bounds each non-final mirror attempt so an
// unreachable primary host yields quickly to CN/IPv6 mirrors.
var DefaultMirrorAttemptTimeout = 12 * time.Second

// maxAssetBytes caps a single tool download.
const maxAssetBytes = 64 << 20

// Tool describes one provisionable external benchmark tool.
type Tool struct {
	Name    string
	Version string
	License string
	Source  string
	Sums    map[string]string
}

// Registry lists the tools vmbench can provision.
var Registry = []Tool{
	{
		Name:    "fio",
		Version: "3.39",
		License: "GPL-2.0",
		Source:  "https://github.com/axboe/fio/tree/fio-3.39",
		Sums: map[string]string{
			"linux/amd64": "ec2d6ac78fdcb639d2e9945e4380339bf138083d23776bc9d5809c3bd8f2674c",
			"linux/arm64": "16dcf34a57744f7e4c759892421a99249907fa486e6ed2731a9f9f70828f75d4",
		},
	},
	{
		Name:    "sysbench",
		Version: "1.0.20",
		License: "GPL-2.0",
		Source:  "https://github.com/akopytov/sysbench/tree/1.0.20",
		Sums: map[string]string{
			"linux/amd64": "adc1d8fd8fd4ad8f54c18b1252b13db82ef958d629ca70cf68518100bb5d375e",
			"linux/arm64": "3bc0634f902708a7e9aa4566fb14a7b9203c3e4f07f3e10730e552c66a54d910",
		},
	},
}

// Find returns the registered tool with the given executable name.
func Find(name string) (Tool, bool) {
	for _, tool := range Registry {
		if tool.Name == name {
			return tool, true
		}
	}
	return Tool{}, false
}

// AssetName returns the release asset file name for the tool build.
func AssetName(tool Tool, goos, goarch string) string {
	return fmt.Sprintf("vmbench-tools-%s-%s-%s", tool.Name, goos, goarch)
}

// ArchSuffix maps a Go architecture to the adjacent-binary file suffix.
func ArchSuffix(goarch string) string {
	switch goarch {
	case "amd64":
		return "x64"
	case "arm64":
		return "arm64"
	default:
		return ""
	}
}

// CacheDir returns the default fetch destination:
// os.UserCacheDir()/vmbench/binaries.
func CacheDir() (string, error) {
	base, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "vmbench", "binaries"), nil
}

// Options configures Fetch. Zero fields take platform defaults.
type Options struct {
	Base         string
	Dest         string
	GOOS, GOARCH string
	Client       *http.Client
	Version      string
}

// Result reports a completed fetch.
type Result struct {
	Tool    Tool
	Path    string
	Bytes   int64
	Version string
}

func resolveCandidateBases(explicitBase string) []string {
	trimmed := strings.TrimSuffix(strings.TrimSpace(explicitBase), "/")
	if trimmed != "" {
		// Support comma- or whitespace-separated mirror lists in VMBENCH_TOOLS_URL too.
		parts := strings.FieldsFunc(trimmed, func(r rune) bool {
			return r == ',' || r == ' ' || r == '\t'
		})
		out := make([]string, 0, len(parts))
		for _, p := range parts {
			p = strings.TrimSuffix(strings.TrimSpace(p), "/")
			if p != "" {
				out = append(out, p)
			}
		}
		if len(out) > 0 {
			return out
		}
	}
	bases := strings.Fields(DefaultMirrorBases)
	if len(bases) == 0 {
		return []string{DefaultBase}
	}
	for i := range bases {
		bases[i] = strings.TrimSuffix(bases[i], "/")
	}
	return bases
}

func mirrorAttemptContext(parent context.Context, idx, total int) (context.Context, context.CancelFunc) {
	if idx == total-1 || total <= 1 || DefaultMirrorAttemptTimeout <= 0 {
		return context.WithCancel(parent)
	}
	if deadline, ok := parent.Deadline(); ok && time.Until(deadline) <= DefaultMirrorAttemptTimeout {
		return context.WithCancel(parent)
	}
	return context.WithTimeout(parent, DefaultMirrorAttemptTimeout)
}

// Fetch downloads the pinned build of tool (walking candidate mirrors when
// Base is unset), verifies it against the pinned SHA-256, and atomically
// installs it as <dest>/<name>_<archSuffix> with mode 0755.
func Fetch(ctx context.Context, tool Tool, options Options) (Result, error) {
	goos, goarch := options.GOOS, options.GOARCH
	if goos == "" {
		goos = runtime.GOOS
	}
	if goarch == "" {
		goarch = runtime.GOARCH
	}
	suffix := ArchSuffix(goarch)
	if suffix == "" {
		return Result{}, fmt.Errorf("%s: unsupported architecture %s", tool.Name, goarch)
	}
	wantSum := ""
	if tool.Sums != nil {
		wantSum = strings.ToLower(tool.Sums[goos+"/"+goarch])
	}
	if wantSum == "" || strings.Trim(wantSum, "0") == "" {
		return Result{}, fmt.Errorf("%s: no pinned build for %s/%s", tool.Name, goos, goarch)
	}

	dest := strings.TrimSpace(options.Dest)
	if dest == "" {
		cache, err := CacheDir()
		if err != nil {
			return Result{}, fmt.Errorf("%s: locate cache directory: %w", tool.Name, err)
		}
		dest = cache
	}

	bases := resolveCandidateBases(options.Base)
	client := options.Client
	if client == nil {
		client = netx.NewHTTPClient(0)
	}
	version := strings.TrimSpace(options.Version)
	if version == "" {
		version = "dev"
	}

	var lastErr error
	for idx, base := range bases {
		attemptCtx, cancel := mirrorAttemptContext(ctx, idx, len(bases))
		res, err := fetchFromBase(attemptCtx, client, tool, goos, goarch, suffix, wantSum, base, dest, version)
		cancel()
		if err == nil {
			return res, nil
		}
		lastErr = err
		if ctx.Err() != nil {
			break
		}
	}
	return Result{}, lastErr
}

func fetchFromBase(
	ctx context.Context,
	client *http.Client,
	tool Tool,
	goos, goarch, suffix, wantSum, base, dest, version string,
) (Result, error) {
	asset := AssetName(tool, goos, goarch)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/"+asset, nil)
	if err != nil {
		return Result{}, err
	}
	req.Header.Set("User-Agent", "vmbench/"+version)
	resp, err := client.Do(req)
	if err != nil {
		return Result{}, fmt.Errorf("download %s: %w", asset, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4<<10))
		return Result{}, fmt.Errorf("download %s: HTTP %d", asset, resp.StatusCode)
	}

	if err := os.MkdirAll(dest, 0o755); err != nil {
		return Result{}, fmt.Errorf("%s: create destination: %w", tool.Name, err)
	}
	tmp, err := os.CreateTemp(dest, ".vmbench-tools-*.tmp")
	if err != nil {
		return Result{}, fmt.Errorf("%s: stage download: %w", tool.Name, err)
	}
	tmpName := tmp.Name()
	hash := sha256.New()
	written, err := io.Copy(io.MultiWriter(tmp, hash), io.LimitReader(resp.Body, maxAssetBytes+1))
	closeErr := tmp.Close()
	if err == nil {
		err = closeErr
	}
	if err != nil {
		_ = os.Remove(tmpName)
		return Result{}, fmt.Errorf("download %s: %w", asset, err)
	}
	if written > maxAssetBytes {
		_ = os.Remove(tmpName)
		return Result{}, fmt.Errorf("download %s: exceeds %d bytes", asset, maxAssetBytes)
	}
	gotSum := hex.EncodeToString(hash.Sum(nil))
	if gotSum != wantSum {
		_ = os.Remove(tmpName)
		return Result{}, fmt.Errorf("checksum mismatch for %s: got %s, want %s", asset, gotSum, wantSum)
	}
	if err := os.Chmod(tmpName, 0o755); err != nil {
		_ = os.Remove(tmpName)
		return Result{}, fmt.Errorf("%s: set executable mode: %w", tool.Name, err)
	}
	target := filepath.Join(dest, tool.Name+"_"+suffix)
	if err := os.Rename(tmpName, target); err != nil {
		_ = os.Remove(tmpName)
		return Result{}, fmt.Errorf("%s: install %s: %w", tool.Name, target, err)
	}
	if dirHandle, err := os.Open(dest); err == nil {
		_ = dirHandle.Sync()
		_ = dirHandle.Close()
	}
	return Result{Tool: tool, Path: target, Bytes: written, Version: tool.Version}, nil
}

const EnsureDefaultTimeout = 45 * time.Second

const (
	EnvDisable = "VMBENCH_NO_TOOLS_FETCH"
	EnvBase    = "VMBENCH_TOOLS_URL"
)

func AutoFetchDisabled() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(EnvDisable))) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}

func FetchableNames(names []string) []string {
	seen := make(map[string]struct{}, len(names))
	for _, name := range names {
		seen[name] = struct{}{}
	}
	var registered []string
	for _, tool := range Registry {
		if _, ok := seen[tool.Name]; ok {
			registered = append(registered, tool.Name)
		}
	}
	return registered
}

type EnsureOptions struct {
	Disable bool
	Base    string
	Dest    string
	Timeout time.Duration
	Version string
	Client  *http.Client
	OnStart func(Tool)
	fetch   func(ctx context.Context, tool Tool, options Options) (Result, error)
}

type ToolFetchError struct {
	Tool string
	Err  error
}

type EnsureReport struct {
	Fetched  []Result
	Failures []ToolFetchError
}

func Ensure(ctx context.Context, names []string, opts EnsureOptions) EnsureReport {
	if opts.Disable || AutoFetchDisabled() || runtime.GOOS != "linux" {
		return EnsureReport{}
	}
	fetchable := FetchableNames(names)
	if len(fetchable) == 0 {
		return EnsureReport{}
	}
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = EnsureDefaultTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	base := strings.TrimSpace(opts.Base)
	if base == "" {
		base = strings.TrimSpace(os.Getenv(EnvBase))
	}
	var report EnsureReport
	fetchFn := opts.fetch
	if fetchFn == nil {
		fetchFn = Fetch
	}
	for _, name := range fetchable {
		tool, _ := Find(name)
		if opts.OnStart != nil {
			opts.OnStart(tool)
		}
		result, err := fetchFn(ctx, tool, Options{
			Base:    base,
			Dest:    opts.Dest,
			Client:  opts.Client,
			Version: opts.Version,
		})
		if err != nil {
			report.Failures = append(report.Failures, ToolFetchError{Tool: name, Err: err})
			continue
		}
		report.Fetched = append(report.Fetched, result)
	}
	return report
}
