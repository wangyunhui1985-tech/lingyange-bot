package main

import "testing"

func TestSummarizeDashboardTotals(t *testing.T) {
	rows := []AccountView{
		{Kind: "master", DAI: "2", FT: "100", Internal: "10", Stamina: "12", Master: "0x1", Allowance: "1000"},
		{Kind: "member", DAI: "0.2", FT: "90", Internal: "0", Stamina: "10", Master: "0x1", Allowance: "90"},
		{Kind: "member", DAI: "0.05", FT: "0", Internal: "5", Stamina: "12", Master: "", Allowance: "0"},
	}
	got := Summarize(rows, ChainOverview{ActivityCap: "12", EntryFee: "90"})
	if got.MasterDAI != "2" || got.MembersDAI != "0.25" || got.AllDAI != "2.25" {
		t.Fatalf("dai totals %+v", got)
	}
	if got.AllFT != "190" || got.AllInternal != "15" {
		t.Fatalf("ft totals %+v", got)
	}
	if got.Played != 2 || got.Target != 36 {
		t.Fatalf("rounds %d/%d", got.Played, got.Target)
	}
	if got.Bound != 2 || got.Approved != 2 || got.Seats != 3 {
		t.Fatalf("bound/approved %+v", got)
	}
}

func TestSummarizeBannerStaminaAboveBaseCap(t *testing.T) {
	rows := []AccountView{
		{Kind: "master", DAI: "1", FT: "90", Internal: "0", Stamina: "14", Rounds: "0/14", Master: "0x1", Allowance: "1000"},
		{Kind: "member", DAI: "1", FT: "90", Internal: "0", Stamina: "2", Rounds: "12/14", Master: "0x1", Allowance: "90"},
		{Kind: "member", DAI: "1", FT: "90", Internal: "0", Stamina: "15", Master: "0x1", Allowance: "90"},
	}
	got := Summarize(rows, ChainOverview{ActivityCap: "12", EntryFee: "90"})
	if got.Played != 12 || got.Target != 43 {
		t.Fatalf("banner rounds %d/%d", got.Played, got.Target)
	}
}
