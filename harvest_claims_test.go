package main

import (
	"context"
	"math/big"
	"strings"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
)

func transferLog(token, from, to common.Address, amount *big.Int) *types.Log {
	return &types.Log{
		Address: token,
		Topics: []common.Hash{
			erc20TransferTopic,
			common.BytesToHash(from.Bytes()),
			common.BytesToHash(to.Bytes()),
		},
		Data: common.LeftPadBytes(amount.Bytes(), 32),
	}
}

func TestFTReceivedBySumsTransfersToSeat(t *testing.T) {
	seat := common.HexToAddress("0x00000000000000000000000000000000000000aa")
	other := common.HexToAddress("0x00000000000000000000000000000000000000bb")
	rec := &types.Receipt{Logs: []*types.Log{
		transferLog(addrFT, addrBanner, seat, big.NewInt(3)),
		transferLog(addrFT, seat, other, big.NewInt(9)),
		transferLog(ContractDAI, addrCourtStipend, seat, big.NewInt(5)),
		transferLog(addrFT, addrCourtStipend, seat, big.NewInt(2)),
		{Address: addrFT, Topics: []common.Hash{erc20TransferTopic}, Data: common.LeftPadBytes(big.NewInt(7).Bytes(), 32)},
	}}
	got := ftReceivedBy(rec, seat)
	if got.Cmp(big.NewInt(5)) != 0 {
		t.Fatalf("received %s, want 5", got)
	}
	if ftReceivedBy(nil, seat).Sign() != 0 {
		t.Fatal("nil receipt should count as 0")
	}
}

func TestBannerPreflightRevertSkips(t *testing.T) {
	master := testSeat(t, "master")
	member := testSeat(t, "member")
	rpc := &fakeRPC{bannerRevert: true}
	run := testRunner(t, rpc, master, member)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	if err := run.claimBannerSeat(ctx, member); err != nil {
		t.Fatal(err)
	}
	if sends := rpc.sendsCopy(); len(sends) != 0 {
		t.Fatalf("reverted banner claim sent %v", sends)
	}
	calls := rpc.callsFor(selBannerClaim)
	if len(calls) != 1 {
		t.Fatalf("banner eth_call count %d", len(calls))
	}
	if calls[0].From != strings.ToLower(member.Address.Hex()) || calls[0].To != strings.ToLower(addrBanner.Hex()) {
		t.Fatalf("preflight %+v", calls[0])
	}
	logs := logText(run.st)
	if !strings.Contains(logs, "帅旗日赏暂无可领，跳过") {
		t.Fatalf("missing skip log:\n%s", logs)
	}
	if strings.Contains(logs, "失败") {
		t.Fatalf("skip was recorded as a failure:\n%s", logs)
	}
}

func TestBannerPreflightSuccessSendsClaimAndLogsReceipt(t *testing.T) {
	master := testSeat(t, "master")
	member := testSeat(t, "member")
	amount := new(big.Int).Mul(big.NewInt(45), new(big.Int).Exp(big.NewInt(10), big.NewInt(17), nil))
	rpc := &fakeRPC{bannerReady: true, bannerAmount: amount}
	run := testRunner(t, rpc, master, member)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	if err := run.claimBannerSeat(ctx, member); err != nil {
		t.Fatalf("claim returned error: %v\n%s", err, logText(run.st))
	}
	sends := rpc.sendsCopy()
	if len(sends) != 1 || sends[0] != selBannerClaim {
		t.Fatalf("sends %v, want banner claim", sends)
	}
	if !strings.Contains(logText(run.st), "已领帅旗日赏 4.5 FT") {
		t.Fatalf("missing receipt amount log:\n%s", logText(run.st))
	}
}

func TestCourtStipendPreflightRevertSkips(t *testing.T) {
	master := testSeat(t, "master")
	member := testSeat(t, "member")
	rpc := &fakeRPC{courtRevert: true, courtAmount: unitFT}
	run := testRunner(t, rpc, master, member)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	if err := run.claimCourtStipendSeat(ctx, member); err != nil {
		t.Fatal(err)
	}
	if sends := rpc.sendsCopy(); len(sends) != 0 {
		t.Fatalf("reverted court stipend sent %v", sends)
	}
	calls := rpc.callsFor(selCourtStipendClaim)
	if len(calls) != 1 {
		t.Fatalf("court stipend eth_call count %d", len(calls))
	}
	if calls[0].From != strings.ToLower(member.Address.Hex()) || calls[0].To != strings.ToLower(addrCourtStipend.Hex()) {
		t.Fatalf("preflight %+v", calls[0])
	}
	if !strings.Contains(logText(run.st), "御赐封赏暂不可领，跳过") {
		t.Fatalf("missing skip log:\n%s", logText(run.st))
	}
}

func TestCourtStipendPreflightZeroSkips(t *testing.T) {
	master := testSeat(t, "master")
	member := testSeat(t, "member")
	rpc := &fakeRPC{courtAmount: big.NewInt(0)}
	run := testRunner(t, rpc, master, member)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	if err := run.claimCourtStipendSeat(ctx, member); err != nil {
		t.Fatal(err)
	}
	if sends := rpc.sendsCopy(); len(sends) != 0 {
		t.Fatalf("zero court stipend sent %v", sends)
	}
	if !strings.Contains(logText(run.st), "没有可领的御赐封赏，跳过") {
		t.Fatalf("missing skip log:\n%s", logText(run.st))
	}
}

func TestCourtStipendPreflightSuccessSendsClaimAndLogsReceipt(t *testing.T) {
	master := testSeat(t, "master")
	member := testSeat(t, "member")
	amount := new(big.Int).Mul(big.NewInt(12), unitFT)
	rpc := &fakeRPC{courtAmount: amount}
	run := testRunner(t, rpc, master, member)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	if err := run.claimCourtStipendSeat(ctx, member); err != nil {
		t.Fatalf("claim returned error: %v\n%s", err, logText(run.st))
	}
	sends := rpc.sendsCopy()
	if len(sends) != 1 || sends[0] != selCourtStipendClaim {
		t.Fatalf("sends %v, want court stipend claim", sends)
	}
	if !strings.Contains(logText(run.st), "已领御赐封赏 12 FT") {
		t.Fatalf("missing receipt amount log:\n%s", logText(run.st))
	}
}

func TestHarvestClaimsBannerAndCourtBeforeCollect(t *testing.T) {
	master := testSeat(t, "master")
	member := testSeat(t, "member")
	rpc := &fakeRPC{
		bannerReady:  true,
		bannerAmount: unitFT,
		courtAmount:  new(big.Int).Mul(big.NewInt(2), unitFT),
		pending:      big.NewInt(0),
		ftBalance:    unitFT,
	}
	run := testRunner(t, rpc, master, member)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	if err := run.HarvestAndCollect(ctx, []common.Address{member.Address}); err != nil {
		t.Fatalf("harvest returned error: %v\n%s", err, logText(run.st))
	}
	sends := rpc.sendsCopy()
	want := []string{selBannerClaim, selCourtStipendClaim, selTransfer}
	if len(sends) != len(want) {
		t.Fatalf("sends %v, want %v", sends, want)
	}
	for i := range want {
		if sends[i] != want[i] {
			t.Fatalf("sends %v, want %v", sends, want)
		}
	}
	logs := logText(run.st)
	for _, needle := range []string{"已领帅旗日赏 1 FT", "已领御赐封赏 2 FT", "已归集"} {
		if !strings.Contains(logs, needle) {
			t.Fatalf("missing %q\n%s", needle, logs)
		}
	}
}

func TestBannerAndCourtRevertMessagesAreContractReverts(t *testing.T) {
	if !isContractRevert(errString("execution reverted: Banner: no mining rights to claim")) {
		t.Fatal("expected banner revert to be recognized")
	}
	if !isContractRevert(errString("execution reverted: Stipend: not qualified")) {
		t.Fatal("expected stipend not qualified revert to be recognized")
	}
	if !isContractRevert(errString("execution reverted: Stipend: need 12 games")) {
		t.Fatal("expected stipend need 12 games revert to be recognized")
	}
}
