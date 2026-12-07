package tui

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/cloudapp3/vmbench/i18n"
	"github.com/cloudapp3/vmbench/toolbin"
)

// isolateToolEnv points PATH and the toolbin cache at empty temp dirs so the
// tests see fio/sysbench as missing regardless of the host machine.
func isolateToolEnv(t *testing.T) {
	t.Helper()
	t.Setenv("PATH", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("VMBENCH_NO_TOOLS_FETCH", "")
}

// untickAllButHardware unticks sections 2..9 on the config page.
func untickAllButHardware(t *testing.T, m Model) Model {
	t.Helper()
	for digit := '2'; digit <= '9'; digit++ {
		updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{digit}})
		m = updated.(Model)
	}
	return m
}

// fetchEnsuredMsg executes the batch returned by an enter keypress and plucks
// the toolsEnsuredMsg out of it. Batch order is [toast tick, ensure]; only the
// ensure half runs — the tick would sleep for the toast duration.
func fetchEnsuredMsg(t *testing.T, cmd tea.Cmd) toolsEnsuredMsg {
	t.Helper()
	if cmd == nil {
		t.Fatal("enter should return a cmd")
	}
	batch, ok := cmd().(tea.BatchMsg)
	if !ok || len(batch) < 2 {
		t.Fatalf("enter cmd() = %T, want a batch of toast+ensure", cmd())
	}
	msg, ok := batch[1]().(toolsEnsuredMsg)
	if !ok {
		t.Fatalf("ensure half returned %T, want toolsEnsuredMsg", batch[1]())
	}
	return msg
}

func TestConfigStartFetchesToolsBeforeStart(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("auto-fetch is Linux-only")
	}
	isolateToolEnv(t)
	// Any payload mismatches the real registry pins, so the local server
	// stands in for an unreachable/tampered upstream: the chain must still
	// complete and hand over to the start message.
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("not the pinned build"))
	}))
	defer server.Close()
	t.Setenv("VMBENCH_TOOLS_URL", server.URL)

	// Default full checklist → the checkup start waits on the download.
	m := scrollTestModel(t, pageConfig, nil)
	updated, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	um := updated.(Model)
	if um.page != pageConfig {
		t.Fatalf("model jumped to page %d during fetch, want to stay on config", um.page)
	}
	if !um.toolsFetchPending {
		t.Fatal("download should remain pending until toolsEnsuredMsg")
	}
	if !um.toast.Active() || !strings.Contains(um.toast.Message, "fio") {
		t.Fatalf("fetching toast missing, got %+v", um.toast)
	}
	ensured := fetchEnsuredMsg(t, cmd)
	if len(ensured.report.Fetched) != 0 || len(ensured.report.Failures) != 2 {
		t.Fatalf("ensure report = %+v, want 2 checksum failures", ensured.report)
	}

	// The failure toast fires while the model enters the running state.
	updated, cmd = um.Update(ensured)
	um = updated.(Model)
	if um.toolsFetchPending {
		t.Fatal("download should no longer be pending after toolsEnsuredMsg")
	}
	if !um.toast.Active() || !strings.Contains(um.toast.Message, i18n.Tf("tui.tools.fetchFailed", map[string]any{"Tool": "fio", "Err": ensured.report.Failures[0].Err.Error()})) {
		t.Fatalf("failure toast missing, got %+v", um.toast)
	}
	if um.page != pageRunning || um.runKind != "checkup" || um.cancel == nil || cmd == nil {
		t.Fatalf("completion should start checkup immediately, got page=%d kind=%q", um.page, um.runKind)
	}
	um.cancel()

	// Hardware-only selection takes the same detour and starts a run.
	hm := untickAllButHardware(t, scrollTestModel(t, pageConfig, nil))
	updated, cmd = hm.Update(tea.KeyMsg{Type: tea.KeyEnter})
	ensured = fetchEnsuredMsg(t, cmd)
	updated, cmd = updated.(Model).Update(ensured)
	hm = updated.(Model)
	if hm.page != pageRunning || hm.runKind != "run" || hm.cancel == nil || cmd == nil {
		t.Fatalf("completion should start hardware run immediately, got page=%d kind=%q", hm.page, hm.runKind)
	}
	hm.cancel()
}

func TestConfigFetchIgnoresRepeatStartAndStaleCompletion(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("auto-fetch is Linux-only")
	}
	isolateToolEnv(t)
	m := scrollTestModel(t, pageConfig, nil)
	updated, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if cmd == nil {
		t.Fatal("first start should schedule a download")
	}
	pending := updated.(Model)
	oldSeq := pending.toolsFetchSeq

	updated, cmd = pending.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if cmd != nil || updated.(Model).toolsFetchSeq != oldSeq {
		t.Fatal("repeated enter should not start another download")
	}
	updated, cmd = pending.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'?'}})
	if cmd != nil || updated.(Model).page != pageConfig {
		t.Fatal("help navigation should not leave the config page during download")
	}
	updated, _ = pending.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'q'}})
	left := updated.(Model)
	if left.page != pageDashboard || left.toolsFetchPending {
		t.Fatalf("q should cancel the pending start, got page=%d pending=%v", left.page, left.toolsFetchPending)
	}
	stale := toolsEnsuredMsg{seq: oldSeq, start: checkupStartMsg{}}
	updated, cmd = left.Update(stale)
	if cmd != nil || updated.(Model).page != pageDashboard {
		t.Fatal("cancelled download completion should not launch a run")
	}

	left.page = pageConfig
	updated, cmd = left.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if cmd == nil {
		t.Fatal("returning to config should permit another download")
	}
	pending = updated.(Model)
	if !pending.toolsFetchPending || pending.toolsFetchSeq == oldSeq {
		t.Fatal("new download should have a distinct pending sequence")
	}
	updated, cmd = pending.Update(stale)
	if cmd != nil || !updated.(Model).toolsFetchPending {
		t.Fatal("old completion should not release the new pending start")
	}
	updated, cmd = updated.(Model).Update(toolsEnsuredMsg{seq: pending.toolsFetchSeq, start: checkupStartMsg{}})
	started := updated.(Model)
	if started.toolsFetchPending || started.page != pageRunning || started.runKind != "checkup" || cmd == nil {
		t.Fatal("current completion should start the checkup immediately")
	}
	started.cancel()
}

func TestConfigFetchSuccessStartsRunWithToast(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("auto-fetch is Linux-only")
	}
	isolateToolEnv(t)
	m := scrollTestModel(t, pageConfig, nil)
	updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	pending := updated.(Model)
	tool, _ := toolbin.Find("fio")
	updated, cmd := pending.Update(toolsEnsuredMsg{
		seq:    pending.toolsFetchSeq,
		start:  checkupStartMsg{},
		report: toolbin.EnsureReport{Fetched: []toolbin.Result{{Tool: tool}}},
	})
	started := updated.(Model)
	if started.page != pageRunning || started.runKind != "checkup" || !started.toast.Active() || cmd == nil {
		t.Fatalf("successful fetch should start checkup with toast, got page=%d kind=%q toast=%+v", started.page, started.runKind, started.toast)
	}
	if !strings.Contains(started.toast.Message, "fio") {
		t.Fatalf("success toast = %q, want fio", started.toast.Message)
	}
	started.cancel()
}

func TestConfigStartSkipsFetchWhenToolsPresent(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("tool cache candidates are Linux-only")
	}
	isolateToolEnv(t)
	// Pre-populate the toolbin cache the way `vmbench tools fetch` does.
	arch := "x64"
	if runtime.GOARCH == "arm64" {
		arch = "arm64"
	}
	cache := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", cache)
	binaries := filepath.Join(cache, "vmbench", "binaries")
	if err := os.MkdirAll(binaries, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, tool := range toolbin.Registry {
		path := filepath.Join(binaries, tool.Name+"_"+arch)
		if err := os.WriteFile(path, []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}

	m := scrollTestModel(t, pageConfig, nil)
	updated, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if cmd == nil {
		t.Fatal("enter should return a cmd")
	}
	if _, ok := cmd().(checkupStartMsg); !ok {
		t.Fatalf("cmd() = %T, want direct checkupStartMsg when tools resolve", cmd())
	}
	if updated.(Model).toast.Active() {
		t.Fatalf("no fetching toast expected, got %+v", updated.(Model).toast)
	}
}

func TestConfigStartSkipsFetchWhenDisabledOrNoHardware(t *testing.T) {
	isolateToolEnv(t)

	// The env off-switch bypasses the download stage entirely.
	t.Setenv("VMBENCH_NO_TOOLS_FETCH", "1")
	m := scrollTestModel(t, pageConfig, nil)
	updated, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if cmd == nil {
		t.Fatal("enter should return a cmd")
	}
	if _, ok := cmd().(checkupStartMsg); !ok {
		t.Fatalf("disabled cmd() = %T, want direct checkupStartMsg", cmd())
	}
	if updated.(Model).toast.Active() {
		t.Fatalf("no toast expected when disabled, got %+v", updated.(Model).toast)
	}

	// A checkup without the hardware section never needs the tools; the
	// switch stays on to prove the section gate alone is enough.
	t.Setenv("VMBENCH_NO_TOOLS_FETCH", "")
	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'1'}}) // untick hardware
	m = updated.(Model)
	updated, cmd = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if cmd == nil {
		t.Fatal("enter should return a cmd")
	}
	start, ok := cmd().(checkupStartMsg)
	if !ok {
		t.Fatalf("no-hardware cmd() = %T, want direct checkupStartMsg", cmd())
	}
	if start.opts.Sections.Hardware {
		t.Fatal("hardware should be unticked in the started checkup")
	}
}
