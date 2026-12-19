package main

import (
	"fmt"
	"math/big"
)

type EntryPlan struct {
	Method       string   `json:"method"`
	UseInternal  *big.Int `json:"-"`
	WalletDelta  *big.Int `json:"-"`
	NeedApprove  bool     `json:"needApprove"`
	CanPlay      bool     `json:"canPlay"`
	Reason       string   `json:"reason"`
	UseInternalS string   `json:"useInternal"`
	WalletDeltaS string   `json:"walletDelta"`
}

func (p EntryPlan) withStrings() EntryPlan {
	p.UseInternalS = formatUnits(p.UseInternal)
	p.WalletDeltaS = formatUnits(p.WalletDelta)
	return p
}

// PlanEntry prefers spending RewardLedger internal balance before wallet FT.
// joinGameWithBalance(useInternalAmount) spends internal + wallet delta = entryFee.
func PlanEntry(entryFee, internal, wallet, allowance *big.Int) EntryPlan {
	if entryFee == nil || entryFee.Sign() <= 0 {
		entryFee = entryFeeWei()
	}
	internal = nz(internal)
	wallet = nz(wallet)
	allowance = nz(allowance)

	plan := EntryPlan{
		UseInternal: big.NewInt(0),
		WalletDelta: new(big.Int).Set(entryFee),
		Method:      "joinGame",
	}

	if internal.Sign() > 0 {
		use := new(big.Int).Set(internal)
		if use.Cmp(entryFee) > 0 {
			use = new(big.Int).Set(entryFee)
		}
		plan.Method = "joinGameWithBalance"
		plan.UseInternal = use
		plan.WalletDelta = new(big.Int).Sub(entryFee, use)
	}

	if wallet.Cmp(plan.WalletDelta) < 0 {
		plan.CanPlay = false
		plan.Reason = fmt.Sprintf("钱包 FT 不足：需要 %s，当前 %s", formatUnits(plan.WalletDelta), formatUnits(wallet))
		return plan.withStrings()
	}
	plan.NeedApprove = plan.WalletDelta.Sign() > 0 && allowance.Cmp(plan.WalletDelta) < 0
	plan.CanPlay = true
	if plan.Method == "joinGameWithBalance" {
		if plan.WalletDelta.Sign() == 0 {
			plan.Reason = "内部奖励足够，整笔使用内部余额入场"
		} else {
			plan.Reason = fmt.Sprintf("先用内部奖励 %s FT，钱包再补 %s FT", formatUnits(plan.UseInternal), formatUnits(plan.WalletDelta))
		}
	} else {
		plan.Reason = "内部奖励为 0，整笔从钱包支付入场费"
	}
	return plan.withStrings()
}

func nz(n *big.Int) *big.Int {
	if n == nil {
		return big.NewInt(0)
	}
	return n
}

func formatUnitsPlaces(n *big.Int, places int) string {
	if places < 0 {
		places = 0
	}
	if n == nil {
		n = big.NewInt(0)
	}
	neg := n.Sign() < 0
	v := new(big.Int).Abs(n)
	scale := new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(ftDecimals-places)), nil)
	if ftDecimals < places {
		scale = big.NewInt(1)
	}
	clipped := new(big.Int).Div(v, scale)
	base := new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(places)), nil)
	intPart := new(big.Int).Div(clipped, base)
	frac := new(big.Int).Mod(clipped, base)
	fracStr := frac.String()
	for len(fracStr) < places {
		fracStr = "0" + fracStr
	}
	out := intPart.String()
	if places > 0 {
		out += "." + fracStr
	}
	if neg && clipped.Sign() != 0 {
		return "-" + out
	}
	return out
}

func formatUnits(n *big.Int) string {
	if n == nil {
		return "0"
	}
	neg := n.Sign() < 0
	v := new(big.Int).Abs(n)
	intPart := new(big.Int).Div(v, unitFT)
	frac := new(big.Int).Mod(v, unitFT)
	if frac.Sign() == 0 {
		if neg {
			return "-" + intPart.String()
		}
		return intPart.String()
	}
	fracStr := fmt.Sprintf("%018s", frac.String())
	for len(fracStr) > 0 && fracStr[len(fracStr)-1] == '0' {
		fracStr = fracStr[:len(fracStr)-1]
	}
	out := intPart.String() + "." + fracStr
	if neg {
		return "-" + out
	}
	return out
}

func parseUnits(input string) (*big.Int, error) {
	s := trimAmount(input)
	bad := fmt.Errorf("数量须为正数，最多 18 位小数")
	if len(s) == 0 || len(s) > 80 {
		return nil, bad
	}
	parts := splitAmount(s)
	if parts[0] == "" {
		return nil, bad
	}
	frac := ""
	if len(parts) == 2 {
		frac = parts[1]
		if len(frac) == 0 || len(frac) > 18 {
			return nil, bad
		}
	} else if len(parts) > 2 {
		return nil, bad
	}
	for _, c := range parts[0] + frac {
		if c < '0' || c > '9' {
			return nil, bad
		}
	}
	n, ok := new(big.Int).SetString(parts[0]+frac+repeatZero(18-len(frac)), 10)
	if !ok || n.Sign() <= 0 || n.BitLen() > 256 {
		return nil, bad
	}
	return n, nil
}

func trimAmount(s string) string {
	for len(s) > 0 && (s[0] == ' ' || s[0] == '\t') {
		s = s[1:]
	}
	for len(s) > 0 && (s[len(s)-1] == ' ' || s[len(s)-1] == '\t') {
		s = s[:len(s)-1]
	}
	return s
}

func splitAmount(s string) []string {
	for i := 0; i < len(s); i++ {
		if s[i] == '.' {
			return []string{s[:i], s[i+1:]}
		}
	}
	return []string{s}
}

func repeatZero(n int) string {
	if n <= 0 {
		return ""
	}
	b := make([]byte, n)
	for i := range b {
		b[i] = '0'
	}
	return string(b)
}

func clampGas(estimated, floor uint64) (uint64, error) {
	if estimated == 0 {
		estimated = floor
	}
	gas := estimated + estimated/5
	if gas < floor {
		gas = floor
	}
	if gas >= maxTxGas {
		gas = safeTxGas
	}
	if gas >= maxTxGas {
		return 0, fmt.Errorf("交易 Gas %d 超过链上单笔上限 %d", gas, maxTxGas)
	}
	return gas, nil
}
