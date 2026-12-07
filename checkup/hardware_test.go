package checkup

import (
	"testing"

	vmbench "github.com/cloudapp3/vmbench"
)

func TestForwardHardwareEventMapsWorkloadEvents(t *testing.T) {
	var got []Event
	on := func(ev Event) { got = append(got, ev) }

	forwardHardwareEvent(on, vmbench.Event{
		Kind: vmbench.EventCheckupStart, Workload: "Disk 4K Random Read Q1 (fio)",
	})
	forwardHardwareEvent(on, vmbench.Event{
		Kind: vmbench.EventCheckupDone, Workload: "Disk 4K Random Read Q1 (fio)",
		Message: "4769 IOPS", Status: "done",
	})
	forwardHardwareEvent(on, vmbench.Event{
		Kind: vmbench.EventCheckupFail, Workload: "sysbench memory rnd-read",
		Message: "sysbench: not found", Status: "fail",
	})

	if len(got) != 3 {
		t.Fatalf("forwardHardwareEvent emitted %d events, want 3 (one per mapped kind)", len(got))
	}
	wantKinds := []EventKind{EventItemStart, EventItemDone, EventItemFail}
	wantStatus := []string{"running", "done", "error"}
	for i, ev := range got {
		if ev.Kind != wantKinds[i] {
			t.Fatalf("event[%d].Kind = %q, want %q", i, ev.Kind, wantKinds[i])
		}
		if ev.Section != SectionHardware {
			t.Fatalf("event[%d].Section = %q, want hardware", i, ev.Section)
		}
		if ev.Status != wantStatus[i] {
			t.Fatalf("event[%d].Status = %q, want %q", i, ev.Status, wantStatus[i])
		}
	}
	if got[0].Item != "Disk 4K Random Read Q1 (fio)" {
		t.Fatalf("event[0].Item = %q, want the workload name", got[0].Item)
	}
	if got[1].Message != "4769 IOPS" {
		t.Fatalf("event[1].Message = %q, want the metric text", got[1].Message)
	}
	if got[2].Message != "sysbench: not found" {
		t.Fatalf("event[2].Message = %q, want the error text", got[2].Message)
	}
}

func TestForwardHardwareEventIgnoresOtherKinds(t *testing.T) {
	called := false
	on := func(ev Event) { called = true }
	forwardHardwareEvent(on, vmbench.Event{Kind: vmbench.EventCheckupProgress, Workload: "w", Iteration: 2})
	forwardHardwareEvent(on, vmbench.Event{Kind: vmbench.EventBenchDone})
	if called {
		t.Fatal("iteration progress and run-level events must not become item events")
	}
	// Nil handler must be safe.
	forwardHardwareEvent(nil, vmbench.Event{Kind: vmbench.EventCheckupStart, Workload: "w"})
}

func TestFullPresetMatchesDefaultSections(t *testing.T) {
	spec, ok := LookupPreset("full")
	if !ok {
		t.Fatal("LookupPreset(full) missing")
	}
	if spec.Sections != DefaultSections() {
		t.Fatalf("full preset sections = %+v, want DefaultSections() %+v", spec.Sections, DefaultSections())
	}
	if presets := Presets(); len(presets) == 0 || presets[0].ID != "full" {
		t.Fatalf("Presets()[0] = %+v, want full first (TUI-default equivalent headline)", presets)
	}
	// Normalization: --preset full with no other selection selects everything.
	norm, err := NormalizeOptions(Options{Preset: "full"})
	if err != nil {
		t.Fatal(err)
	}
	if norm.Sections != DefaultSections() {
		t.Fatalf("--preset full normalized sections = %+v, want all nine", norm.Sections)
	}
}
