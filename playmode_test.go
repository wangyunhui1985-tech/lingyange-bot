package main

import (
	"context"
	"math/big"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestParseEntryModeDefault(t *testing.T) {
	got, err := ParseEntryMode("")
	if err != nil || got != entryReadyFirst {
		t.Fatalf("empty mode = %q %v", got, err)
	}
	got, err = ParseEntryMode("  ")
	if err != nil || got != entryReadyFirst {
		t.Fatalf("blank mode = %q %v", got, err)
	}
	if _, err := ParseEntryMode("all_at_once"); err == nil {
		t.Fatal("unknown mode should fail")
	}
	if EntryModeLabel(entryReadyFirst) != "能打就打 · 可执行账号先入场" {
		t.Fatal(EntryModeLabel(entryReadyFirst))
	}
}

func TestSplitEntryWaves(t *testing.T) {
	cases := []struct {
		ready int
		mode  string
		want  []int
	}{
		{7, entryReadyFirst, []int{7}},
		{24, entryReadyFirst, []int{24}},
		{30, entryReadyFirst, []int{30}},
		{48, entryReadyFirst, []int{48}},
		{7, entryBatch24, []int{7}},
		{24, entryBatch24, []int{24}},
		{30, entryBatch24, []int{24, 6}},
		{48, entryBatch24, []int{24, 24}},
	}
	for _, tc := range cases {
		got := SplitEntryWaves(tc.ready, tc.mode)
		if len(got) != len(tc.want) {
			t.Fatalf("%s %d waves %v", tc.mode, tc.ready, got)
		}
		for i := range got {
			if got[i] != tc.want[i] {
				t.Fatalf("%s %d waves %v want %v", tc.mode, tc.ready, got, tc.want)
			}
		}
	}
}

func TestPlanSerialFTFundPartialBalance(t *testing.T) {
	needs := []ftFundNeed{
		{Index: 1, Short: ft(90)},
		{Index: 2, Short: ft(90)},
		{Index: 3, Short: ft(40)},
		{Index: 4, Short: big.NewInt(0)},
	}
	plan := PlanSerialFTFund(needs, ft(130))
	if len(plan.Fund) != 3 || plan.Fund[0] != 1 || plan.Fund[1] != 3 || plan.Fund[2] != 4 {
		t.Fatalf("funded %v", plan.Fund)
	}
	if len(plan.Skip) != 1 || plan.Skip[0] != 2 {
		t.Fatalf("skipped %v", plan.Skip)
	}
	if plan.Left.Cmp(big.NewInt(0)) != 0 || plan.Sent.Cmp(ft(130)) != 0 {
		t.Fatalf("left %s sent %s", plan.Left, plan.Sent)
	}
}

func TestRunEntryWavesConcurrentAndStop(t *testing.T) {
	indexes := []int{1, 2, 3, 4, 5, 6, 7}
	var started sync.Map
	var current int32
	var peak int32
	release := make(chan struct{})
	var entered int32

	hooks := waveHooks{
		Enter: func(ctx context.Context, index int) error {
			started.Store(index, true)
			n := atomic.AddInt32(&current, 1)
			for {
				old := atomic.LoadInt32(&peak)
				if n <= old || atomic.CompareAndSwapInt32(&peak, old, n) {
					break
				}
			}
			atomic.AddInt32(&entered, 1)
			<-release
			atomic.AddInt32(&current, -1)
			return nil
		},
		Wait: func(ctx context.Context, wave []int) error { return nil },
	}

	done := make(chan error, 1)
	go func() {
		done <- RunEntryWaves(context.Background(), entryReadyFirst, indexes, 24, hooks)
	}()
	deadline := time.Now().Add(2 * time.Second)
	for atomic.LoadInt32(&entered) < 7 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if atomic.LoadInt32(&entered) != 7 {
		t.Fatalf("ready_first started %d seats, want 7 together", entered)
	}
	if atomic.LoadInt32(&peak) < 2 {
		t.Fatal("ready_first did not enter concurrently")
	}
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	var waves []int
	var mu sync.Mutex
	stopHooks := waveHooks{
		Enter: func(ctx context.Context, index int) error {
			mu.Lock()
			waves = append(waves, index)
			mu.Unlock()
			return nil
		},
		Wait: func(ctx context.Context, wave []int) error {
			cancel()
			return nil
		},
	}
	thirty := make([]int, 30)
	for i := range thirty {
		thirty[i] = i
	}
	err := RunEntryWaves(ctx, entryBatch24, thirty, 24, stopHooks)
	if err == nil {
		t.Fatal("stop should cancel the next wave")
	}
	mu.Lock()
	got := len(waves)
	mu.Unlock()
	if got != 24 {
		t.Fatalf("entered %d seats after stop, want only the first wave of 24", got)
	}
}
