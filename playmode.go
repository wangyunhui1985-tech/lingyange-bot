package main

import (
	"context"
	"fmt"
	"math/big"
	"strings"
	"sync"
)

const (
	entryReadyFirst   = "ready_first"
	entryBatch24      = "batch_24"
	entrySerial       = "serial"
	playConcurrency   = 24
	snapshotWorkers   = 16
	seatOpConcurrency = 16
	waveSettleWait    = 4 * 60 // seconds, used as time.Duration by callers
)

func ParseEntryMode(mode string) (string, error) {
	mode = strings.ToLower(strings.TrimSpace(mode))
	if mode == "" {
		return entryReadyFirst, nil
	}
	switch mode {
	case entryReadyFirst, entryBatch24, entrySerial:
		return mode, nil
	default:
		return "", fmt.Errorf("入场方式只能是 ready_first、batch_24 或 serial")
	}
}

func EntryModeLabel(mode string) string {
	switch mode {
	case entryBatch24:
		return "按 24 人满桌凑批 · 每波最多 24 号同进"
	case entrySerial:
		return "逐个串行 · 稳健单发"
	default:
		return "能打就打 · 可执行账号先入场"
	}
}

// SplitEntryWaves returns the seat counts of each entry wave.
// ready_first keeps every ready seat in one wave. batch_24 splits into waves of at most 24.
func SplitEntryWaves(ready int, mode string) []int {
	if ready <= 0 {
		return nil
	}
	if mode != entryBatch24 {
		return []int{ready}
	}
	var waves []int
	for ready > 0 {
		n := 24
		if ready < n {
			n = ready
		}
		waves = append(waves, n)
		ready -= n
	}
	return waves
}

type ftFundNeed struct {
	Index int
	Short *big.Int
}

type ftFundPlan struct {
	Fund []int
	Skip []int
	Left *big.Int
	Sent *big.Int
}

// PlanSerialFTFund walks ready seats in order and funds each shortfall the master can still cover.
// Seats the master cannot fund are skipped. Later seats that still fit are funded.
func PlanSerialFTFund(needs []ftFundNeed, masterBal *big.Int) ftFundPlan {
	left := new(big.Int).Set(nz(masterBal))
	sent := big.NewInt(0)
	plan := ftFundPlan{Left: left, Sent: sent}
	for _, need := range needs {
		short := nz(need.Short)
		if short.Sign() <= 0 {
			plan.Fund = append(plan.Fund, need.Index)
			continue
		}
		if left.Cmp(short) < 0 {
			plan.Skip = append(plan.Skip, need.Index)
			continue
		}
		left.Sub(left, short)
		sent.Add(sent, short)
		plan.Fund = append(plan.Fund, need.Index)
	}
	plan.Left = left
	plan.Sent = sent
	return plan
}

type waveHooks struct {
	Start func(waveNo int, indexes []int)
	Enter func(ctx context.Context, index int) error
	Wait  func(ctx context.Context, indexes []int) error
}

// RunEntryWaves enters each wave concurrently, then waits for that wave before the next.
// A cancelled context stops new waves. Seats already started are allowed to finish.
func RunEntryWaves(ctx context.Context, mode string, indexes []int, limit int, hooks waveHooks) error {
	if limit < 1 {
		limit = playConcurrency
	}
	waves := SplitEntryWaves(len(indexes), mode)
	offset := 0
	for waveNo, size := range waves {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		wave := indexes[offset : offset+size]
		offset += size
		if hooks.Start != nil {
			hooks.Start(waveNo+1, wave)
		}
		if err := runConcurrent(ctx, wave, limit, hooks.Enter); err != nil {
			return err
		}
		if hooks.Wait != nil {
			if err := hooks.Wait(ctx, wave); err != nil {
				return err
			}
		}
	}
	return nil
}

func runConcurrent(ctx context.Context, indexes []int, limit int, fn func(context.Context, int) error) error {
	if fn == nil || len(indexes) == 0 {
		return nil
	}
	if limit < 1 {
		limit = 1
	}
	sem := make(chan struct{}, limit)
	var wg sync.WaitGroup
	var mu sync.Mutex
	var first error
	for _, index := range indexes {
		if ctx.Err() != nil {
			break
		}
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
			case <-ctx.Done():
				return
			}
			defer func() { <-sem }()
			if ctx.Err() != nil {
				return
			}
			if err := fn(ctx, index); err != nil {
				mu.Lock()
				if first == nil {
					first = err
				}
				mu.Unlock()
			}
		}(index)
	}
	wg.Wait()
	return first
}
