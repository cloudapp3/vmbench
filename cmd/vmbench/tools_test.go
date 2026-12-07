package main

import (
	"bytes"
	"errors"
	"net/http"
	"net/http/httptest"
	"regexp"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/cloudapp3/vmbench/catalog"
	"github.com/cloudapp3/vmbench/i18n"
	"github.com/cloudapp3/vmbench/toolbin"
)

func TestHardwareToolPreflightSuggestsFetchForProvisionableTools(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	// Redirect the toolbin user cache too, so a developer machine that has
	// already run `vmbench tools fetch` does not satisfy the lookup.
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	tools := []string{catalog.HardwareToolFio, catalog.HardwareToolMBW}

	var output bytes.Buffer
	printHardwareToolPreflight(&output, tools, regexp.MustCompile(`^Disk$`))
	got := output.String()
	if !strings.Contains(got, "vmbench tools fetch fio") {
		t.Fatalf("preflight output = %q, want fetch hint for fio", got)
	}
	if strings.Contains(got, "mbw") {
		t.Fatalf("preflight output = %q, mbw is not provisionable and must not appear in the fetch hint", got)
	}
}

func TestFetchableToolNames(t *testing.T) {
	got := fetchableToolNames([]string{"fio", "mbw", "sysbench", "geekbench"})
	if strings.Join(got, ",") != "fio,sysbench" {
		t.Fatalf("fetchableToolNames() = %v, want [fio sysbench]", got)
	}
}

func TestPrintEnsureReportDisclosesOutcome(t *testing.T) {
	var output bytes.Buffer
	printEnsureReport(&output, toolbin.EnsureReport{
		Fetched: []toolbin.Result{{
			Tool: toolbin.Tool{Name: "fio", Version: "3.39"},
			Path: "/cache/vmbench/binaries/fio_x64", Bytes: 1234567, Version: "3.39",
		}},
	})
	got := output.String()
	if !strings.Contains(got, "fio") || !strings.Contains(got, "/cache/vmbench/binaries/fio_x64") {
		t.Fatalf("printEnsureReport() = %q, want installed disclosure with path", got)
	}

	output.Reset()
	printEnsureReport(&output, toolbin.EnsureReport{
		Failures: []toolbin.ToolFetchError{{Tool: "sysbench", Err: errors.New("boom")}},
	})
	got = output.String()
	if !strings.Contains(got, i18n.T("cli.autofetch.fallback")) {
		t.Fatalf("printEnsureReport() = %q, want fallback notice", got)
	}
}

func TestEnsureFetchToolsFailsBackOffline(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("auto-fetch is Linux-only")
	}
	t.Setenv("VMBENCH_NO_TOOLS_FETCH", "")
	t.Setenv("PATH", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	// Any payload whose hash differs from the real registry pin makes the
	// local server a stand-in for a tampered/unreachable upstream: the pass
	// fails closed and the CLI falls back to the hint-only behavior.
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("not the pinned build"))
	}))
	defer server.Close()

	var output bytes.Buffer
	report := ensureFetchTools(&output, []string{"fio", "sysbench"}, toolbin.EnsureOptions{
		Base:    server.URL,
		Dest:    t.TempDir(),
		Timeout: 10 * time.Second,
		Version: "test",
	})
	if len(report.Fetched) != 0 || len(report.Failures) != 2 {
		t.Fatalf("ensureFetchTools() = %+v, want 2 checksum failures", report)
	}
	got := output.String()
	if !strings.Contains(got, "checksum mismatch") {
		t.Fatalf("ensureFetchTools() output = %q, want checksum mismatch lines", got)
	}
	if !strings.Contains(got, i18n.T("cli.autofetch.fallback")) {
		t.Fatalf("ensureFetchTools() output = %q, want fallback notice", got)
	}
	// The preflight notice keeps advising the manual path for the same input.
	output.Reset()
	printHardwareToolPreflight(&output, []string{"fio", "sysbench"}, nil)
	if !strings.Contains(output.String(), "vmbench tools fetch") {
		t.Fatalf("preflight after failed auto-fetch = %q, want fetch hint", output.String())
	}
}

func TestEnsureFetchToolsSkipsWhenDisabled(t *testing.T) {
	hits := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits++
		_, _ = w.Write([]byte("x"))
	}))
	defer server.Close()

	var output bytes.Buffer
	report := ensureFetchTools(&output, []string{"fio"}, toolbin.EnsureOptions{
		Disable: true,
		Base:    server.URL,
	})
	if len(report.Fetched) != 0 || len(report.Failures) != 0 || output.Len() != 0 || hits != 0 {
		t.Fatalf("ensureFetchTools(Disable) = %+v, output %q, hits %d; want silent no-op", report, output.String(), hits)
	}
}

func TestNoToolsFetchFlagWiring(t *testing.T) {
	bf := newBenchmarkFlags()
	fs := newBenchmarkFlagSet(bf)
	if fs.Lookup("no-tools-fetch") == nil {
		t.Fatal("flag set does not define --no-tools-fetch")
	}
	if err := fs.Parse([]string{"--no-tools-fetch"}); err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	if !bf.noToolsFetch {
		t.Fatal("bf.noToolsFetch = false after --no-tools-fetch")
	}
}
