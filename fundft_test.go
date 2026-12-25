package main

import (
	"math/big"
	"testing"
)

func ft(n int64) *big.Int {
	return new(big.Int).Mul(big.NewInt(n), unitFT)
}

func TestEntryShortfallMath(t *testing.T) {
	fee := entryFeeWei()

	if got := EntryShortfall(fee, ft(90), big.NewInt(0)); got.Sign() != 0 {
		t.Fatalf("internal covers fee, shortfall %s", got)
	}
	if got := EntryShortfall(fee, ft(120), ft(0)); got.Sign() != 0 {
		t.Fatalf("internal above fee, shortfall %s", got)
	}
	if got := EntryShortfall(fee, big.NewInt(0), ft(90)); got.Sign() != 0 {
		t.Fatalf("wallet covers fee, shortfall %s", got)
	}
	if got := EntryShortfall(fee, ft(30), ft(60)); got.Sign() != 0 {
		t.Fatalf("partial internal covered by wallet, shortfall %s", got)
	}
	if got := EntryShortfall(fee, ft(30), ft(20)); got.Cmp(ft(40)) != 0 {
		t.Fatalf("shortfall %s, want 40 FT", got)
	}
	if got := EntryShortfall(fee, big.NewInt(0), ft(15)); got.Cmp(ft(75)) != 0 {
		t.Fatalf("wallet shortfall %s, want 75 FT", got)
	}
	delta := EntryWalletDelta(fee, ft(30))
	if delta.Cmp(ft(60)) != 0 {
		t.Fatalf("walletDelta %s, want 60 FT", delta)
	}
	plan := PlanEntry(fee, ft(30), ft(20), big.NewInt(0))
	if plan.CanPlay || plan.WalletDelta.Cmp(delta) != 0 {
		t.Fatalf("plan should match walletDelta: %+v", plan)
	}
}

func TestAutoFundFTDefaultOn(t *testing.T) {
	if !parseAutoFundFT(nil) {
		t.Fatal("nil autoFundFT should default on")
	}
	off := false
	if parseAutoFundFT(&off) {
		t.Fatal("explicit false should disable autoFundFT")
	}
	on := true
	if !parseAutoFundFT(&on) {
		t.Fatal("explicit true should enable autoFundFT")
	}
	err := masterFTShortfallError(ft(40), ft(10))
	if err == nil || err.Error() != "主号 FT 不足：需要补 40 FT，主号只有 10 FT，还差 30 FT" {
		t.Fatalf("master shortfall error: %v", err)
	}
}

func TestRelativeBannerDay(t *testing.T) {
	genesisTime := uint64(1797639994)
	genesisDay := genesisTime / secondsPerDay
	if genesisDay != fallbackGenesisDay {
		t.Fatalf("genesis day %d", genesisDay)
	}
	if got := RelativeBannerDay(genesisTime, genesisDay); got != 0 {
		t.Fatalf("genesis day relative %d", got)
	}
	next := (genesisDay + 1) * secondsPerDay
	if got := RelativeBannerDay(next, genesisDay); got != 1 {
		t.Fatalf("next utc day relative %d", got)
	}
	if got := RelativeBannerDay(next-1, genesisDay); got != 0 {
		t.Fatalf("before utc boundary relative %d", got)
	}
	if got := RelativeBannerDay(1797688074, genesisDay); got != 0 {
		t.Fatalf("same utc day relative %d", got)
	}
	if RelativeBannerDay(genesisDay*secondsPerDay, genesisDay) == genesisDay {
		t.Fatal("relative day must not be the absolute utc day")
	}
}

func TestFormatDashboardDAI(t *testing.T) {
	cases := []struct {
		wei  *big.Int
		want string
	}{
		{mustUnits("292.1519"), "292.151"},
		{mustUnits("0.934"), "0.934"},
		{big.NewInt(0), "0.000"},
		{mustUnits("1"), "1.000"},
		{mustUnits("0.0009"), "0.000"},
		{mustUnits("0.9345"), "0.934"},
	}
	for _, tc := range cases {
		if got := formatUnitsPlaces(tc.wei, 3); got != tc.want {
			t.Fatalf("format %s = %s, want %s", tc.wei, got, tc.want)
		}
	}
	if formatUnits(mustUnits("0.9345")) == "0.934" {
		t.Fatal("general formatter should keep more than dashboard precision")
	}
}

func TestAccountStatusAndRounds(t *testing.T) {
	if accountStatus(12, 12, true, false) != "打满" {
		t.Fatal("full day should be 打满")
	}
	if accountStatus(2, 12, false, true) != "排队中" {
		t.Fatal("queued seat should be 排队中")
	}
	if accountStatus(2, 12, false, false) != "空闲" {
		t.Fatal("idle seat should be 空闲")
	}
	if accountStatus(12, 12, true, true) != "打满" {
		t.Fatal("full day wins over queue")
	}
	if playedRounds(10, 12) != 2 || playedRounds(0, 12) != 12 {
		t.Fatal("played rounds should be cap - getStamina")
	}
	if playedRounds(14, 12) != 0 {
		t.Fatal("remaining stamina above the base cap should still count as unplayed")
	}
	played, cap := dailyRounds(14, 0, true, 12)
	if played != 0 || cap != 14 {
		t.Fatalf("fresh banner stamina daily rounds %d/%d", played, cap)
	}
	played, cap = dailyRounds(2, 12, true, 12)
	if played != 12 || cap != 14 {
		t.Fatalf("banner account mid-day rounds %d/%d", played, cap)
	}
	played, cap = dailyRounds(0, 15, true, 12)
	if played != 15 || cap != 15 {
		t.Fatalf("banner account finished day %d/%d", played, cap)
	}
	if accountStatus(15, 15, true, false) != "打满" {
		t.Fatal("banner account with zero stamina should be 打满")
	}
	if accountStatus(12, 14, false, false) != "空闲" {
		t.Fatal("banner account with leftover stamina should stay 空闲")
	}
}

func mustUnits(s string) *big.Int {
	n, err := parseUnitsAllowZero(s)
	if err != nil {
		panic(err)
	}
	return n
}
