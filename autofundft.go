package main

import (
	"fmt"
	"math/big"
)

func parseAutoFundFT(flag *bool) bool {
	if flag == nil {
		return true
	}
	return *flag
}

// EntryWalletDelta is the wallet FT still required after internal rewards.
// walletDelta = entryFee - min(internal, entryFee).
func EntryWalletDelta(entryFee, internal *big.Int) *big.Int {
	if entryFee == nil || entryFee.Sign() <= 0 {
		entryFee = entryFeeWei()
	}
	internal = nz(internal)
	use := new(big.Int).Set(internal)
	if use.Cmp(entryFee) > 0 {
		use = new(big.Int).Set(entryFee)
	}
	return new(big.Int).Sub(entryFee, use)
}

// EntryShortfall is walletDelta - walletFT when the wallet cannot cover the delta.
func EntryShortfall(entryFee, internal, wallet *big.Int) *big.Int {
	delta := EntryWalletDelta(entryFee, internal)
	wallet = nz(wallet)
	if wallet.Cmp(delta) >= 0 {
		return big.NewInt(0)
	}
	return new(big.Int).Sub(delta, wallet)
}

func masterFTShortfallError(need, have *big.Int) error {
	need = nz(need)
	have = nz(have)
	missing := new(big.Int).Sub(need, have)
	if missing.Sign() < 0 {
		missing = big.NewInt(0)
	}
	return fmt.Errorf("主号 FT 不足：需要补 %s FT，主号只有 %s FT，还差 %s FT", formatUnits(need), formatUnits(have), formatUnits(missing))
}
