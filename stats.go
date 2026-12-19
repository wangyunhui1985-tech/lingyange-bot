package main

import (
	"math/big"
	"strconv"
)

type Totals struct {
	MasterDAI       string `json:"masterDAI"`
	MasterFT        string `json:"masterFT"`
	MasterInternal  string `json:"masterInternal"`
	MembersDAI      string `json:"membersDAI"`
	MembersFT       string `json:"membersFT"`
	MembersInternal string `json:"membersInternal"`
	AllDAI          string `json:"allDAI"`
	AllFT           string `json:"allFT"`
	AllInternal     string `json:"allInternal"`
	Played          int    `json:"played"`
	Target          int    `json:"target"`
	Bound           int    `json:"bound"`
	Approved        int    `json:"approved"`
	Seats           int    `json:"seats"`
}

func Summarize(rows []AccountView, ov ChainOverview) Totals {
	cap := activityCap
	if n, err := strconv.Atoi(ov.ActivityCap); err == nil && n > 0 {
		cap = n
	}
	fee := entryFeeWei()
	if ov.EntryFee != "" {
		if n := parseAmountOrZero(ov.EntryFee); n.Sign() > 0 {
			fee = n
		}
	}

	masterDAI, masterFT, masterInternal := big.NewInt(0), big.NewInt(0), big.NewInt(0)
	membersDAI, membersFT, membersInternal := big.NewInt(0), big.NewInt(0), big.NewInt(0)
	out := Totals{Seats: len(rows), Target: len(rows) * cap}

	for _, row := range rows {
		daiText := row.DAI
		if row.daiExact != "" {
			daiText = row.daiExact
		}
		dai := parseAmountOrZero(daiText)
		ft := parseAmountOrZero(row.FT)
		internal := parseAmountOrZero(row.Internal)
		if row.Kind == "master" {
			masterDAI.Add(masterDAI, dai)
			masterFT.Add(masterFT, ft)
			masterInternal.Add(masterInternal, internal)
		} else {
			membersDAI.Add(membersDAI, dai)
			membersFT.Add(membersFT, ft)
			membersInternal.Add(membersInternal, internal)
		}
		if row.Master != "" {
			out.Bound++
		}
		if allowanceAtLeast(row.Allowance, fee) {
			out.Approved++
		}
		if stamina, err := strconv.Atoi(row.Stamina); err == nil && stamina >= 0 && stamina <= cap {
			out.Played += cap - stamina
		}
	}

	out.MasterDAI = formatUnits(masterDAI)
	out.MasterFT = formatUnits(masterFT)
	out.MasterInternal = formatUnits(masterInternal)
	out.MembersDAI = formatUnits(membersDAI)
	out.MembersFT = formatUnits(membersFT)
	out.MembersInternal = formatUnits(membersInternal)
	out.AllDAI = formatUnits(new(big.Int).Add(masterDAI, membersDAI))
	out.AllFT = formatUnits(new(big.Int).Add(masterFT, membersFT))
	out.AllInternal = formatUnits(new(big.Int).Add(masterInternal, membersInternal))
	return out
}

func allowanceAtLeast(display string, min *big.Int) bool {
	if display == "" || display == "—" {
		return false
	}
	n, err := parseUnitsAllowZero(display)
	if err != nil {
		return display != "0"
	}
	return n.Cmp(nz(min)) >= 0
}
