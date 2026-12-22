package main

import (
	"encoding/hex"
	"math/big"
	"testing"

	"github.com/ethereum/go-ethereum/common"
)

func TestSelectorsAndABI(t *testing.T) {
	if got := hex.EncodeToString(selector("joinGame()")); got != selJoinGame {
		t.Fatalf("joinGame selector %s", got)
	}
	if got := hex.EncodeToString(joinGameWithBalanceCall(big.NewInt(90))[:4]); got != selJoinGameWithBalance {
		t.Fatalf("joinGameWithBalance selector %s", got)
	}
	if hex.EncodeToString(selector("joinGameWithBalance(uint256)")) == selJoinGameWithBalance {
		t.Fatal("joinGameWithBalance must keep the verified nonstandard selector")
	}
	if got := hex.EncodeToString(rewardClaimableCall(common.Address{})[:4]); got != selRewardClaimableOf {
		t.Fatalf("reward claimable selector %s", got)
	}
	if got := hex.EncodeToString(rewardWithdrawCall()); got != selRewardWithdraw {
		t.Fatalf("reward withdraw selector %s", got)
	}
	master := common.HexToAddress("0xFfF115A7a3c811108ec4e1a7D2272a5e862e1111")
	bind := lineageBindCall(1, master)
	if got := hex.EncodeToString(bind[:4]); got != selBind {
		t.Fatalf("bind selector %s", got)
	}
	if len(bind) != 68 {
		t.Fatalf("bind calldata length %d, want 68", len(bind))
	}
	if hex.EncodeToString(bind[4:36]) != "0000000000000000000000000000000000000000000000000000000000000001" {
		t.Fatalf("default heroId encoding %x", bind[4:36])
	}
	if common.BytesToAddress(bind[48:68]) != master {
		t.Fatalf("bind master encoding %x", bind[36:])
	}
	if hex.EncodeToString(selector("bind(address)")) == selBind {
		t.Fatal("bind must use bind(uint8,address), not bind(address)")
	}
	if got := hex.EncodeToString(selector("bind(uint8,address)")); got != selBind {
		t.Fatalf("bind(uint8,address) selector %s", got)
	}
	zeroHero := lineageBindCall(0, master)
	if hex.EncodeToString(zeroHero[4:36]) != "0000000000000000000000000000000000000000000000000000000000000000" {
		t.Fatalf("heroId 0 encoding %x", zeroHero[4:36])
	}
	lastHero := lineageBindCall(23, master)
	if hex.EncodeToString(lastHero[4:36]) != "0000000000000000000000000000000000000000000000000000000000000017" {
		t.Fatalf("heroId 23 encoding %x", lastHero[4:36])
	}
	if _, err := validateHeroID(1); err != nil {
		t.Fatal(err)
	}
	if _, err := validateHeroID(24); err == nil {
		t.Fatal("heroId 24 should be rejected")
	}
	user := common.HexToAddress("0x00000000000000000000000000000000000000aa")
	can := lineageCanBindCall(user, 1, master)
	if hex.EncodeToString(can[:4]) != selCanBind || len(can) != 100 {
		t.Fatalf("canBind encoding %x len %d", can[:4], len(can))
	}
	if got := hex.EncodeToString(lineageSectCall(user)[:4]); got != selSectOf {
		t.Fatalf("sectOf selector %s", got)
	}
	if got := hex.EncodeToString(statePendingCall(common.Address{})[:4]); got != selPendingOf {
		t.Fatalf("pending selector %s", got)
	}
	if got := hex.EncodeToString(stipendClaimCall()); got != selStipendClaim {
		t.Fatalf("stipend claim selector %s", got)
	}
	if got := hex.EncodeToString(bannerClaimCall()); got != selBannerClaim {
		t.Fatalf("banner claim selector %s", got)
	}
	if got := hex.EncodeToString(bannerClaimableCall(common.Address{})[:4]); got != selBannerClaimable {
		t.Fatalf("banner claimable selector %s", got)
	}
	if got := hex.EncodeToString(courtStipendClaimCall()); got != selCourtStipendClaim {
		t.Fatalf("court stipend claim selector %s", got)
	}
	if got := hex.EncodeToString(referralClaimableCall(common.Address{})[:4]); got != selReferralClaimableOf {
		t.Fatalf("referral claimable selector %s", got)
	}
	if got := hex.EncodeToString(referralClaimCall()); got != selReferralClaim {
		t.Fatalf("referral claim selector %s", got)
	}
	addr := common.HexToAddress("0xFfF115A7a3c811108ec4e1a7D2272a5e862e1111")
	data := encodeVerified(selBalanceOf, encodeAddress(addr))
	if hex.EncodeToString(data[:4]) != selBalanceOf {
		t.Fatalf("balanceOf encoding %x", data[:4])
	}
	if len(data) != 36 {
		t.Fatalf("balanceOf length %d", len(data))
	}
	n, err := decodeUint(encodeUint(big.NewInt(90)))
	if err != nil || n.Cmp(big.NewInt(90)) != 0 {
		t.Fatalf("uint roundtrip %v %v", n, err)
	}

	okRaw, _ := hex.DecodeString("0000000000000000000000000000000000000000000000000000000000000001" +
		"0000000000000000000000000000000000000000000000000000000000000040" +
		"0000000000000000000000000000000000000000000000000000000000000000")
	ok, reason, err := decodeBoolString(okRaw)
	if err != nil || !ok || reason != "" {
		t.Fatalf("canBind ok decode: %v %v %q", ok, err, reason)
	}
	badRaw, _ := hex.DecodeString("0000000000000000000000000000000000000000000000000000000000000000" +
		"0000000000000000000000000000000000000000000000000000000000000040" +
		"0000000000000000000000000000000000000000000000000000000000000016" +
		"4c696e656167653a20616c726561647920626f756e6400000000000000000000")
	ok, reason, err = decodeBoolString(badRaw)
	if err != nil || ok || reason != "Lineage: already bound" {
		t.Fatalf("canBind fail decode: %v %v %q", ok, err, reason)
	}
}

func TestPlanEntryWalletVsInternal(t *testing.T) {
	fee := entryFeeWei()
	wallet := new(big.Int).Mul(big.NewInt(200), unitFT)
	allowance := new(big.Int).Set(wallet)

	pure := PlanEntry(fee, big.NewInt(0), wallet, allowance)
	if pure.Method != "joinGame" || !pure.CanPlay || pure.UseInternal.Sign() != 0 || pure.WalletDelta.Cmp(fee) != 0 {
		t.Fatalf("pure wallet plan: %+v", pure)
	}

	internal := new(big.Int).Mul(big.NewInt(90), unitFT)
	full := PlanEntry(fee, internal, big.NewInt(0), big.NewInt(0))
	if full.Method != "joinGameWithBalance" || !full.CanPlay || full.WalletDelta.Sign() != 0 || full.NeedApprove {
		t.Fatalf("full internal plan: %+v", full)
	}

	partialInternal := new(big.Int).Mul(big.NewInt(30), unitFT)
	partialWallet := new(big.Int).Mul(big.NewInt(60), unitFT)
	partial := PlanEntry(fee, partialInternal, partialWallet, big.NewInt(0))
	if partial.Method != "joinGameWithBalance" || !partial.CanPlay || !partial.NeedApprove {
		t.Fatalf("partial plan: %+v", partial)
	}
	if partial.UseInternal.Cmp(partialInternal) != 0 {
		t.Fatalf("useInternal %s", partial.UseInternal)
	}
	wantDelta := new(big.Int).Mul(big.NewInt(60), unitFT)
	if partial.WalletDelta.Cmp(wantDelta) != 0 {
		t.Fatalf("walletDelta %s", partial.WalletDelta)
	}

	poor := PlanEntry(fee, big.NewInt(0), big.NewInt(1), allowance)
	if poor.CanPlay {
		t.Fatal("insufficient wallet should not play")
	}
}

func TestClampGasBelowCap(t *testing.T) {
	gas, err := clampGas(300_000, 450_000)
	if err != nil {
		t.Fatal(err)
	}
	if gas < 450_000 || gas >= maxTxGas {
		t.Fatalf("clamped gas %d", gas)
	}
	high, err := clampGas(20_000_000, 450_000)
	if err != nil {
		t.Fatal(err)
	}
	if high >= maxTxGas {
		t.Fatalf("gas %d exceeds cap", high)
	}
}
