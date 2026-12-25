package main

import (
	"math/big"
	"testing"
)

func TestWantsFullStaminaDefault(t *testing.T) {
	if !wantsFullStamina(0) || !wantsFullStamina(-1) {
		t.Fatal("rounds <= 0 should mean play remaining on-chain stamina")
	}
	if wantsFullStamina(1) || wantsFullStamina(12) || wantsFullStamina(15) {
		t.Fatal("positive custom rounds should not switch to full-stamina mode")
	}
}

func TestPlayRoundLimitAllowsBannerStamina(t *testing.T) {
	if got := playRoundLimit(0, 14); got != 14 {
		t.Fatalf("full stamina limit %d, want 14", got)
	}
	if got := playRoundLimit(-3, 15); got != 15 {
		t.Fatalf("negative rounds should use remaining stamina, got %d", got)
	}
	if got := playRoundLimit(15, 12); got != 15 {
		t.Fatalf("custom rounds above 12 should be kept, got %d", got)
	}
	if got := playRoundLimit(6, 14); got != 6 {
		t.Fatalf("custom rounds should stay at the requested count, got %d", got)
	}
	if got := playRoundLimit(0, 0); got != 0 {
		t.Fatalf("no remaining stamina should yield 0, got %d", got)
	}
}

func TestPlayStartLogMentionsFullStamina(t *testing.T) {
	full := playStartLog(3, 14, true, "能打就打 · 可执行账号先入场")
	if full != "开始每日开打：3 个账号，按链上剩余体力打满，入场方式 能打就打 · 可执行账号先入场" {
		t.Fatalf("full stamina log %q", full)
	}
	custom := playStartLog(2, 15, false, "逐个串行 · 稳健单发")
	if custom != "开始每日开打：2 个账号，每号最多 15 局，入场方式 逐个串行 · 稳健单发" {
		t.Fatalf("custom rounds log %q", custom)
	}
}

func TestStaminaInt(t *testing.T) {
	if staminaInt(nil) != 0 || staminaInt(big.NewInt(0)) != 0 || staminaInt(big.NewInt(-2)) != 0 {
		t.Fatal("empty stamina should be 0")
	}
	if staminaInt(big.NewInt(14)) != 14 {
		t.Fatal("banner stamina 14 should stay 14")
	}
}

func TestParseRoundsPair(t *testing.T) {
	played, cap, ok := parseRoundsPair("12/14")
	if !ok || played != 12 || cap != 14 {
		t.Fatalf("parse 12/14 = %d/%d ok=%v", played, cap, ok)
	}
	if _, _, ok := parseRoundsPair("—"); ok {
		t.Fatal("placeholder rounds should not parse")
	}
}
