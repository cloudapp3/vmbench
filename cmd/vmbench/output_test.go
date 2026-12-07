package main

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"

	"github.com/cloudapp3/vmbench/catalog"
	"github.com/cloudapp3/vmbench/checkup"
)

func TestWriteFileAtomicallyReplacesWithOwnerOnlyMode(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "report.json")
	if err := os.WriteFile(path, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := writeFile(path, func(w io.Writer) error {
		_, err := w.Write([]byte("new"))
		return err
	}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "new" {
		t.Fatalf("report content = %q, want new", data)
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if got := info.Mode().Perm(); got != 0o600 {
			t.Fatalf("report mode = %o, want 600", got)
		}
	}
}

func TestWriteFilePreservesExistingReportOnEncodeFailure(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "report.json")
	if err := os.WriteFile(path, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	wantErr := errors.New("encode failed")
	if err := writeFile(path, func(io.Writer) error { return wantErr }); !errors.Is(err, wantErr) {
		t.Fatalf("writeFile() error = %v, want %v", err, wantErr)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "old" {
		t.Fatalf("report content = %q, want old", data)
	}
}

func TestCheckupProgressPrinterWritesSectionLifecycle(t *testing.T) {
	var output bytes.Buffer
	printer := checkupProgressPrinterTo(&output, true)
	printer(checkup.Event{Kind: checkup.EventSectionStart, Section: checkup.SectionHardware, Status: "running"})
	printer(checkup.Event{Kind: checkup.EventSectionDone, Section: checkup.SectionHardware, Status: "ok", Message: "2 ok"})
	printer(checkup.Event{Kind: checkup.EventCheckupDone, Status: "ok", Message: "1/1 sections ok"})
	for _, want := range []string{"hardware", "running", "2 ok", "complete", "1/1 sections ok"} {
		if !strings.Contains(output.String(), want) {
			t.Fatalf("progress output = %q, want %q", output.String(), want)
		}
	}
}

func TestLinuxHardwarePackagesOnlyReturnsPackageManagedTools(t *testing.T) {
	got := linuxHardwarePackages([]string{
		catalog.HardwareToolSysbench,
		catalog.HardwareToolFio,
		catalog.HardwareToolGeekbench,
		catalog.HardwareToolFio,
	})
	if strings.Join(got, ",") != "sysbench,fio" {
		t.Fatalf("linuxHardwarePackages() = %v, want [sysbench fio]", got)
	}
}

func TestHardwareToolPreflightRespectsWorkloadFilter(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	tools := []string{catalog.HardwareToolFio, catalog.HardwareToolMBW}

	var output bytes.Buffer
	printHardwareToolPreflight(&output, tools, regexp.MustCompile(`^Memory$`))
	if got := output.String(); !strings.Contains(got, "mbw") || strings.Contains(got, "fio") {
		t.Fatalf("filtered preflight output = %q, want mbw only", got)
	}

	output.Reset()
	printHardwareToolPreflight(&output, tools, regexp.MustCompile(`^CPU$`))
	if output.Len() != 0 {
		t.Fatalf("non-matching preflight output = %q, want empty", output.String())
	}
}

func TestMarkdownFlagWritesRunReport(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	// This test asserts the missing-tools fallback (workloads fail, exit 3);
	// auto-fetch must stay off or it would hit the network (and on a
	// networked machine actually download and run fio).
	t.Setenv("VMBENCH_NO_TOOLS_FETCH", "1")
	dir := t.TempDir()
	path := filepath.Join(dir, "report.md")
	_, code := captureStdout(t, func() int {
		return run([]string{"--only", "hardware", "--markdown", path, "--iterations", "1", "--quiet"})
	})
	if code != 3 {
		t.Fatalf("run with missing tools = %d, want 3 (report written, workloads failed)", code)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	markdown := string(data)
	for _, want := range []string{"# VMBench", "## System", "```", "ERR"} {
		if !strings.Contains(markdown, want) {
			t.Fatalf("markdown report missing %q:\n%s", want, markdown)
		}
	}
	if mode := fileMode(t, path); mode != 0o600 {
		t.Fatalf("markdown report mode = %o, want 600", mode)
	}
}

func TestMarkdownFlagWritesCheckupReport(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "checkup.md")
	_, code := captureStdout(t, func() int {
		return run([]string{"--only", "speed", "--speed-provider", "iperf3", "--markdown", path, "--quiet"})
	})
	if code != 3 {
		t.Fatalf("run(iperf3 without host) = %d, want 3", code)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	markdown := string(data)
	for _, want := range []string{"# VMBench", "## Speed", "```"} {
		if !strings.Contains(markdown, want) {
			t.Fatalf("checkup markdown missing %q:\n%s", want, markdown)
		}
	}
}

func fileMode(t *testing.T, path string) os.FileMode {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("permission bits are not portable on windows")
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	return info.Mode().Perm()
}
