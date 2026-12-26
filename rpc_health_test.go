package main

import (
	"testing"
	"time"
)

func TestRPCCooldownPrefersHealthyBackup(t *testing.T) {
	now := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
	health := []rpcHealth{
		{coolUntil: now.Add(rpcCooldown)},
		{lastOK: now.Add(-2 * time.Second), latency: 80 * time.Millisecond},
		{lastOK: now.Add(-5 * time.Second), latency: 40 * time.Millisecond},
	}
	if got := pickRPC(health, now); got != 1 {
		t.Fatalf("cooling primary should yield to the most recently successful backup, got %d", got)
	}

	health[1].coolUntil = now.Add(rpcCooldown)
	if got := pickRPC(health, now); got != 2 {
		t.Fatalf("second backup should be used when rpc1 is also cooling, got %d", got)
	}

	later := now.Add(rpcCooldown + time.Second)
	if got := pickRPC(health, later); got != 1 && got != 2 {
		// After cooldown, recently successful backups still beat a never-ok primary.
		t.Fatalf("after cooldown pick %d", got)
	}
	if rpcCooling(health[0], later) {
		t.Fatal("primary cooldown should expire after 90s")
	}
}

func TestRPCPickFallsBackWhenAllCooling(t *testing.T) {
	now := time.Now()
	health := []rpcHealth{
		{coolUntil: now.Add(80 * time.Second)},
		{coolUntil: now.Add(20 * time.Second)},
		{coolUntil: now.Add(50 * time.Second)},
	}
	if got := pickRPC(health, now); got != 1 {
		t.Fatalf("when every RPC is cooling, pick the one that recovers first, got %d", got)
	}
}

func TestChainMarksFailedRPCCooling(t *testing.T) {
	chain := NewChain([]string{
		"https://rpc.example.invalid",
		"https://rpc1.example.invalid",
		"https://rpc2.example.invalid",
	}, chainID)
	chain.markRPCFail(0)
	chain.markRPCOK(1, 30*time.Millisecond)
	if got := pickRPC(chain.health, time.Now()); got != 1 {
		t.Fatalf("failed primary should cool down, got %d", got)
	}
	if !rpcCooling(chain.health[0], time.Now()) {
		t.Fatal("primary should be cooling after failure")
	}
}
