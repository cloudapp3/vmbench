package toolbin

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func testTool(sum string) Tool {
	return Tool{
		Name:    "fio",
		Version: "3.39",
		Sums:    map[string]string{"linux/amd64": sum, "linux/arm64": sum},
	}
}

func TestFetchInstallsPinnedBinary(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("fetch installs a linux binary")
	}
	payload := []byte("#!/bin/sh\nexit 0\n")
	sum := sha256.Sum256(payload)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/vmbench-tools-fio-linux-amd64" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(payload)
	}))
	defer server.Close()

	dest := t.TempDir()
	result, err := Fetch(context.Background(), testTool(hex.EncodeToString(sum[:])), Options{
		Base: server.URL, Dest: dest, GOOS: "linux", GOARCH: "amd64",
	})
	if err != nil {
		t.Fatalf("Fetch() error = %v", err)
	}
	want := filepath.Join(dest, "fio_x64")
	if result.Path != want {
		t.Fatalf("Fetch() path = %q, want %q", result.Path, want)
	}
	info, err := os.Stat(want)
	if err != nil {
		t.Fatalf("installed binary missing: %v", err)
	}
	if info.Mode()&0111 == 0 {
		t.Fatalf("installed binary is not executable: %v", info.Mode())
	}
	data, err := os.ReadFile(want)
	if err != nil {
		t.Fatalf("read installed binary: %v", err)
	}
	if string(data) != string(payload) {
		t.Fatal("installed binary content mismatch")
	}
	entries, _ := os.ReadDir(dest)
	if len(entries) != 1 {
		t.Fatalf("destination has %d entries, want exactly the installed binary (temp cleaned)", len(entries))
	}
}

func TestFetchFailsClosedOnChecksumMismatch(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("fetch installs a linux binary")
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("tampered payload"))
	}))
	defer server.Close()

	dest := t.TempDir()
	_, err := Fetch(context.Background(), testTool(strings.Repeat("ab", 32)), Options{
		Base: server.URL, Dest: dest, GOOS: "linux", GOARCH: "amd64",
	})
	if err == nil || !strings.Contains(err.Error(), "checksum mismatch") {
		t.Fatalf("Fetch() error = %v, want checksum mismatch", err)
	}
	entries, _ := os.ReadDir(dest)
	if len(entries) != 0 {
		t.Fatalf("destination has %d entries after failed fetch, want 0 (fail-closed)", len(entries))
	}
}

func TestFetchRejectsPlaceholderPin(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("anything"))
	}))
	defer server.Close()

	_, err := Fetch(context.Background(), testTool(strings.Repeat("0", 64)), Options{
		Base: server.URL, Dest: t.TempDir(), GOOS: "linux", GOARCH: "amd64",
	})
	if err == nil || !strings.Contains(err.Error(), "no pinned build") {
		t.Fatalf("Fetch() error = %v, want no pinned build rejection", err)
	}
}

func TestFetchRejectsUnsupportedPlatform(t *testing.T) {
	_, err := Fetch(context.Background(), testTool(strings.Repeat("c", 64)), Options{
		Dest: t.TempDir(), GOOS: "darwin", GOARCH: "amd64",
	})
	if err == nil || !strings.Contains(err.Error(), "no pinned build") {
		t.Fatalf("Fetch() error = %v, want missing pin error", err)
	}
	_, err = Fetch(context.Background(), testTool(strings.Repeat("c", 64)), Options{
		Dest: t.TempDir(), GOOS: "linux", GOARCH: "386",
	})
	if err == nil || !strings.Contains(err.Error(), "unsupported architecture") {
		t.Fatalf("Fetch() error = %v, want unsupported architecture error", err)
	}
}

func TestFetchEnforcesSizeCap(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("fetch installs a linux binary")
	}
	big := make([]byte, maxAssetBytes+1)
	sum := sha256.Sum256(big)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(big)
	}))
	defer server.Close()

	dest := t.TempDir()
	_, err := Fetch(context.Background(), testTool(hex.EncodeToString(sum[:])), Options{
		Base: server.URL, Dest: dest, GOOS: "linux", GOARCH: "amd64",
	})
	if err == nil || !strings.Contains(err.Error(), "exceeds") {
		t.Fatalf("Fetch() error = %v, want size cap error", err)
	}
	entries, _ := os.ReadDir(dest)
	if len(entries) != 0 {
		t.Fatalf("destination has %d entries after oversized fetch, want 0", len(entries))
	}
}

func TestFetchSurfacesHTTPStatus(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "missing", http.StatusNotFound)
	}))
	defer server.Close()

	_, err := Fetch(context.Background(), testTool(strings.Repeat("d", 64)), Options{
		Base: server.URL, Dest: t.TempDir(), GOOS: "linux", GOARCH: "amd64",
	})
	if err == nil || !strings.Contains(err.Error(), "HTTP 404") {
		t.Fatalf("Fetch() error = %v, want HTTP 404 error", err)
	}
}

func TestRegistryCoversLinuxAmd64AndArm64(t *testing.T) {
	for _, tool := range Registry {
		for _, plat := range []string{"linux/amd64", "linux/arm64"} {
			if tool.Sums[plat] == "" {
				t.Errorf("%s has no pin for %s", tool.Name, plat)
			}
		}
	}
	if _, ok := Find("fio"); !ok {
		t.Error("Find(fio) missing from registry")
	}
	if _, ok := Find("openssl"); ok {
		t.Error("openssl must stay PATH-only, not provisionable")
	}
}

// fakeEnsureFetch records the per-tool calls Ensure makes so orchestration
// can be tested offline — the real registry pins cannot be reproduced by a
// local server.
type fakeEnsureFetch struct {
	calls []struct {
		tool Tool
		base string
	}
	fetch func(ctx context.Context, tool Tool) (Result, error)
}

func (f *fakeEnsureFetch) hook() func(context.Context, Tool, Options) (Result, error) {
	return func(ctx context.Context, tool Tool, options Options) (Result, error) {
		f.calls = append(f.calls, struct {
			tool Tool
			base string
		}{tool, options.Base})
		if f.fetch != nil {
			return f.fetch(ctx, tool)
		}
		return Result{Tool: tool, Path: "/dest/" + tool.Name, Bytes: 8, Version: tool.Version}, nil
	}
}

func TestFetchableNamesFiltersToRegistryOrder(t *testing.T) {
	got := FetchableNames([]string{"sysbench", "openssl", "fio", "mbw", "fio"})
	want := []string{"fio", "sysbench"}
	if len(got) != len(want) {
		t.Fatalf("FetchableNames() = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("FetchableNames()[%d] = %q, want %q", i, got[i], want[i])
		}
	}
	if names := FetchableNames([]string{"openssl", "dd"}); len(names) != 0 {
		t.Fatalf("FetchableNames(unregistered) = %v, want empty", names)
	}
}

func TestAutoFetchDisabledParsing(t *testing.T) {
	cases := map[string]bool{
		"":      false,
		"0":     false,
		"false": false,
		"off":   false,
		"no":    false,
		"1":     true,
		"true":  true,
		"YES":   true,
		" On ":  true,
	}
	for value, want := range cases {
		t.Setenv(EnvDisable, value)
		if got := AutoFetchDisabled(); got != want {
			t.Errorf("AutoFetchDisabled() with %q = %v, want %v", value, got, want)
		}
	}
}

func TestEnsureFetchesRegisteredToolsOnly(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("Ensure is a no-op off Linux")
	}
	fake := &fakeEnsureFetch{}
	var started []string
	report := Ensure(context.Background(),
		[]string{"sysbench", "openssl", "fio", "mbw", "fio"},
		EnsureOptions{
			Base:    "https://example.test/tools",
			Version: "test",
			OnStart: func(tool Tool) { started = append(started, tool.Name) },
			fetch:   fake.hook(),
		})
	if len(report.Fetched) != 2 || len(report.Failures) != 0 {
		t.Fatalf("Ensure() = %+v failures, want 2 fetched 0 failures", report)
	}
	if report.Fetched[0].Tool.Name != "fio" || report.Fetched[1].Tool.Name != "sysbench" {
		t.Fatalf("Ensure() fetched %q,%q want registry order fio,sysbench",
			report.Fetched[0].Tool.Name, report.Fetched[1].Tool.Name)
	}
	if len(fake.calls) != 2 || fake.calls[0].tool.Name != "fio" || fake.calls[1].tool.Name != "sysbench" {
		t.Fatalf("fetch calls = %+v, want fio then sysbench", fake.calls)
	}
	if len(started) != 2 || started[0] != "fio" || started[1] != "sysbench" {
		t.Fatalf("OnStart calls = %v, want fio then sysbench", started)
	}
	for _, call := range fake.calls {
		if call.base != "https://example.test/tools" {
			t.Fatalf("fetch base = %q, want explicit Options.Base", call.base)
		}
	}
}

func TestEnsureDisabledViaOptionAndEnv(t *testing.T) {
	fake := &fakeEnsureFetch{}
	report := Ensure(context.Background(), []string{"fio", "sysbench"}, EnsureOptions{
		Disable: true,
		fetch:   fake.hook(),
	})
	if len(report.Fetched) != 0 || len(report.Failures) != 0 || len(fake.calls) != 0 {
		t.Fatalf("Ensure(Disable) = %+v, calls %d; want zero report, no calls", report, len(fake.calls))
	}
	t.Setenv(EnvDisable, "1")
	report = Ensure(context.Background(), []string{"fio"}, EnsureOptions{fetch: fake.hook()})
	if len(report.Fetched) != 0 || len(fake.calls) != 0 {
		t.Fatalf("Ensure(EnvDisable) = %+v, calls %d; want zero report, no calls", report, len(fake.calls))
	}
}

func TestEnsureContinuesAfterPerToolFailure(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("Ensure is a no-op off Linux")
	}
	fake := &fakeEnsureFetch{fetch: func(_ context.Context, tool Tool) (Result, error) {
		if tool.Name == "sysbench" {
			return Result{}, fmt.Errorf("download vmbench-tools-sysbench-linux-amd64: HTTP 404")
		}
		return Result{Tool: tool, Path: "/tmp/fio_x64", Bytes: 5, Version: tool.Version}, nil
	}}
	report := Ensure(context.Background(), []string{"fio", "sysbench"}, EnsureOptions{fetch: fake.hook()})
	if len(report.Fetched) != 1 || report.Fetched[0].Tool.Name != "fio" {
		t.Fatalf("Ensure() fetched = %+v, want fio only", report.Fetched)
	}
	if len(report.Failures) != 1 || report.Failures[0].Tool != "sysbench" {
		t.Fatalf("Ensure() failures = %+v, want sysbench", report.Failures)
	}
}

func TestEnsureBaseEnvOverride(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("Ensure is a no-op off Linux")
	}
	fake := &fakeEnsureFetch{}
	t.Setenv(EnvBase, "https://mirror.example/base")
	Ensure(context.Background(), []string{"fio"}, EnsureOptions{fetch: fake.hook()})
	if len(fake.calls) != 1 || fake.calls[0].base != "https://mirror.example/base" {
		t.Fatalf("fetch base = %+v, want EnvBase mirror", fake.calls)
	}
	// An explicit Options.Base still wins over the environment.
	fake2 := &fakeEnsureFetch{}
	Ensure(context.Background(), []string{"fio"}, EnsureOptions{
		Base:  "https://explicit.example/tools",
		fetch: fake2.hook(),
	})
	if len(fake2.calls) != 1 || fake2.calls[0].base != "https://explicit.example/tools" {
		t.Fatalf("fetch base = %+v, want explicit base over env", fake2.calls)
	}
}

func TestEnsureAppliesTimeout(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("Ensure is a no-op off Linux")
	}
	fake := &fakeEnsureFetch{fetch: func(ctx context.Context, _ Tool) (Result, error) {
		<-ctx.Done()
		return Result{}, ctx.Err()
	}}
	report := Ensure(context.Background(), []string{"fio"}, EnsureOptions{
		Timeout: 5 * time.Millisecond,
		fetch:   fake.hook(),
	})
	if len(report.Fetched) != 0 || len(report.Failures) != 1 {
		t.Fatalf("Ensure() = %+v, want 1 timeout failure", report)
	}
}
