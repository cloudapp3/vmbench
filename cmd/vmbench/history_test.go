package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cloudapp3/vmbench"
	"github.com/cloudapp3/vmbench/history"
)

func TestWriteReportComparisonDetectsKindsAndRejectsMixed(t *testing.T) {
	runA := []byte(`{"timestamp":"2026-07-12T01:00:00Z","system":{},"config":{},"results":{"workloads":[]}}`)
	runB := []byte(`{"timestamp":"2026-07-13T01:00:00Z","system":{},"config":{},"results":{"workloads":[]}}`)
	checkupA := []byte(`{"version":1,"config":{},"hardware":{"enabled":true,"status":"ok"}}`)
	checkupB := []byte(`{"report_kind":"checkup","config":{},"hardware":{"enabled":true,"status":"ok"}}`)

	var output bytes.Buffer
	if err := writeReportComparison(&output, [][]byte{runA, runB}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(output.String(), "VMBench Compare") {
		t.Fatalf("run comparison output = %s", output.String())
	}
	output.Reset()
	if err := writeReportComparison(&output, [][]byte{checkupA, checkupB}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(output.String(), "VMBench Checkup Compare") {
		t.Fatalf("checkup comparison output = %s", output.String())
	}
	if err := writeReportComparison(&output, [][]byte{runA, checkupA}); err == nil || !strings.Contains(err.Error(), "mixed report kinds") {
		t.Fatalf("mixed comparison error = %v", err)
	}
}

func TestHistoryCompareRejectsMixedLatestReports(t *testing.T) {
	if !vmbench.FeatureCompare {
		t.Skip("compare surfaces hidden (FeatureCompare=false)")
	}
	dir := t.TempDir()
	t.Setenv("VMBENCH_HISTORY_DIR", dir)
	store, err := history.Open("")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Add([]byte(`{"timestamp":"2026-07-12T01:00:00Z","results":{"workloads":[]}}`), "run"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Add([]byte(`{"report_kind":"checkup","started_at":"2026-07-13T01:00:00Z","config":{},"hardware":{"enabled":true}}`), "checkup"); err != nil {
		t.Fatal(err)
	}
	if code := run([]string{"history", "compare", "--last", "2"}); code != 2 {
		t.Fatalf("history compare mixed kinds exit = %d, want 2", code)
	}
}

func TestHistoryCLILifecycleDefaultListDirectShowAndRm(t *testing.T) {
	dir := t.TempDir()
	histDir := filepath.Join(dir, "history")
	t.Setenv("VMBENCH_HISTORY_DIR", histDir)
	basePath := filepath.Join(dir, "base.json")
	candidatePath := filepath.Join(dir, "candidate.json")
	writeCheckupHistoryFixture(t, basePath, "checkup-base", "2026-07-15T01:00:00Z", 20)
	writeCheckupHistoryFixture(t, candidatePath, "checkup-candidate", "2026-07-16T01:00:00Z", 10)

	// `history add` is removed
	if code := run([]string{"history", "add", basePath}); code != 2 {
		t.Fatalf("removed history add exit = %d, want 2", code)
	}

	store, err := history.Open(histDir)
	if err != nil {
		t.Fatal(err)
	}
	baseRec, err := store.AddFile(basePath, "baseline")
	if err != nil {
		t.Fatal(err)
	}
	candRec, err := store.AddFile(candidatePath, "candidate")
	if err != nil {
		t.Fatal(err)
	}

	// `vmbench history` with no args lists records directly
	output, code := captureStdout(t, func() int { return run([]string{"history"}) })
	if code != 0 || !strings.Contains(output, baseRec.ID) || !strings.Contains(output, candRec.ID) ||
		!strings.Contains(output, "baseline") || !strings.Contains(output, "candidate") {
		t.Fatalf("history (no-args) exit = %d, output = %s", code, output)
	}

	// `vmbench history <id>` displays the record directly without needing `show`
	output, code = captureStdout(t, func() int {
		return run([]string{"history", candRec.ID})
	})
	if code != 0 || !strings.Contains(output, `"report_id": "checkup-candidate"`) {
		t.Fatalf("history <id> exit = %d, output = %s", code, output)
	}

	// `vmbench history rm <id>` removes the record
	output, code = captureStdout(t, func() int {
		return run([]string{"history", "rm", baseRec.ID})
	})
	if code != 0 || !strings.Contains(output, "deleted "+baseRec.ID) {
		t.Fatalf("history rm exit = %d, output = %s", code, output)
	}
	records, err := store.List()
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 1 || records[0].ID != candRec.ID {
		t.Fatalf("history records after rm = %+v", records)
	}
}

func TestRunHardwareOnlyOmitsCatalogAndNetworkProvenance(t *testing.T) {
	t.Setenv("VMBENCH_HISTORY_DIR", t.TempDir())
	path := filepath.Join(t.TempDir(), "hardware.json")
	_, code := captureStdout(t, func() int {
		return run([]string{
			"--filter", "^definitely-no-workload$",
			"--iterations", "1",
			"--quiet",
			"--json-out", path,
		})
	})
	if code != 3 {
		t.Fatalf("hardware-only empty run exit = %d, want 3 for no matching workloads", code)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var report struct {
		Config map[string]json.RawMessage `json:"config"`
	}
	if err := json.Unmarshal(raw, &report); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"catalog_source", "catalog_revision", "node_ids", "iperf_hosts"} {
		if _, exists := report.Config[key]; exists {
			t.Fatalf("hardware-only config unexpectedly contains %q: %s", key, raw)
		}
	}
	if string(report.Config["scope"]) != `"hardware"` || string(report.Config["extensions"]) != "false" {
		t.Fatalf("hardware-only config = %s", raw)
	}
}

func writeCheckupHistoryFixture(t *testing.T, path, reportID, startedAt string, latency int) {
	t.Helper()
	report := fmt.Sprintf(`{
  "schema_version": 2,
  "report_kind": "checkup",
  "report_id": %q,
  "started_at": %q,
  "catalog_revision": "catalog-1",
  "config": {},
  "ping": {"enabled": true, "status": "ok", "results": [
    {"id": "node-a", "target": "ping.example", "ip_family": "v4", "protocol": "tcp", "source": "node-catalog", "status": "ok", "avg_latency_ms": %d}
  ]}
}`, reportID, startedAt, latency)
	if err := os.WriteFile(path, []byte(report), 0o600); err != nil {
		t.Fatal(err)
	}
}

func captureStdout(t *testing.T, fn func() int) (string, int) {
	t.Helper()
	original := os.Stdout
	file, err := os.CreateTemp(t.TempDir(), "stdout-*.txt")
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		os.Stdout = original
		_ = file.Close()
	}()
	os.Stdout = file
	code := fn()
	os.Stdout = original
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	output, err := os.ReadFile(file.Name())
	if err != nil {
		t.Fatal(err)
	}
	return string(output), code
}
