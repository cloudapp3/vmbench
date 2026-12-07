package checkup

import (
	"context"
	"sync/atomic"
	"testing"
	"time"
)

func TestRunThreeStagePipelineIsolatesHardwareAndSpeedWhileParallelizingStage2(t *testing.T) {
	origHW := hardwareSectionRunner
	origNet := networkInfoSectionRunner
	origRoute := routeSectionRunner
	origPing := pingSectionRunner
	origReach := reachabilitySectionRunner
	origMedia := mediaSectionRunner
	origSpeed := speedSectionRunner
	t.Cleanup(func() {
		hardwareSectionRunner = origHW
		networkInfoSectionRunner = origNet
		routeSectionRunner = origRoute
		pingSectionRunner = origPing
		reachabilitySectionRunner = origReach
		mediaSectionRunner = origMedia
		speedSectionRunner = origSpeed
	})

	var hwDone atomic.Bool
	var stage2Active atomic.Int32
	var stage2MaxConcurrency atomic.Int32
	var stage2Completed atomic.Int32

	hardwareSectionRunner = func(_ context.Context, _ Options, rep *CheckupReport) {
		time.Sleep(25 * time.Millisecond)
		hwDone.Store(true)
		rep.Hardware.Status = "ok"
		rep.Hardware.Message = "mock hw ok"
	}

	makeStage2Mock := func(setOK func(*CheckupReport)) func(context.Context, Options, *CheckupReport) {
		return func(_ context.Context, _ Options, rep *CheckupReport) {
			if !hwDone.Load() {
				t.Errorf("Stage 2 section started before Stage 1 Hardware finished")
			}
			cur := stage2Active.Add(1)
			for {
				prev := stage2MaxConcurrency.Load()
				if cur <= prev || stage2MaxConcurrency.CompareAndSwap(prev, cur) {
					break
				}
			}
			time.Sleep(60 * time.Millisecond)
			stage2Active.Add(-1)
			stage2Completed.Add(1)
			setOK(rep)
		}
	}

	networkInfoSectionRunner = makeStage2Mock(func(r *CheckupReport) { r.NetworkInfo.Status = "ok" })
	routeSectionRunner = makeStage2Mock(func(r *CheckupReport) { r.Route.Status = "ok" })
	pingSectionRunner = makeStage2Mock(func(r *CheckupReport) { r.Ping.Status = "ok" })
	reachabilitySectionRunner = makeStage2Mock(func(r *CheckupReport) { r.Reachability.Status = "ok" })
	mediaSectionRunner = makeStage2Mock(func(r *CheckupReport) { r.Media.Status = "ok" })

	speedSectionRunner = func(_ context.Context, _ Options, rep *CheckupReport) {
		if stage2Active.Load() != 0 || stage2Completed.Load() != 5 {
			t.Errorf("Stage 3 Speed started before all 5 Stage 2 sections completed (active=%d, completed=%d)",
				stage2Active.Load(), stage2Completed.Load())
		}
		rep.Speed.Status = "ok"
		rep.Speed.Message = "mock speed ok"
	}

	var events []Event
	start := time.Now()
	rep := Run(context.Background(), Options{
		Sections: SectionSelector{
			Hardware:     true,
			NetworkInfo:  true,
			Route:        true,
			Ping:         true,
			Reachability: true,
			Media:        true,
			Speed:        true,
		},
		SpeedProviders: []string{SpeedProviderCloudflare},
		OnEvent: func(ev Event) {
			// Appending to an unlocked slice verifies Run serializes OnEvent behind a mutex under -race.
			events = append(events, ev)
		},
	})
	elapsed := time.Since(start)

	if rep.Status != "ok" {
		t.Fatalf("rep.Status = %q (%s), want ok", rep.Status, rep.Message)
	}
	if got := stage2MaxConcurrency.Load(); got < 3 {
		t.Fatalf("Stage 2 max concurrency = %d, want >= 3 parallel sections", got)
	}
	// Serial execution would take >= 25ms + 5*60ms = 325ms; parallel Stage 2 finishes near ~85-150ms.
	if elapsed >= 280*time.Millisecond {
		t.Fatalf("3-stage pipeline elapsed = %s, want parallel Stage 2 (< 280ms)", elapsed)
	}
	if len(events) == 0 {
		t.Fatal("expected serialized progress events")
	}
}
