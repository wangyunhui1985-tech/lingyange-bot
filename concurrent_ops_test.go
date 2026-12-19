package main

import (
	"context"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum/common"
)

func concurrentRunner(t *testing.T, rpc *fakeRPC, seats []*Seat) *Runner {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(rpc.handler))
	t.Cleanup(srv.Close)
	public := make([]VaultMeta, len(seats))
	who := make([]common.Address, 0, len(seats))
	for i, seat := range seats {
		public[i] = VaultMeta{Index: i, Kind: seat.Kind, Address: seat.Address.Hex()}
		who = append(who, seat.Address)
	}
	_ = who
	ks := &Keystore{locked: false, seats: seats, vault: &Vault{Public: public}}
	run := NewRunner(NewChain([]string{srv.URL}, chainID), ks, NewState())
	run.SetAutoGas(AutoGasOpts{Enabled: false, Target: defaultAutoGasOpts().Target})
	return run
}

func memberAddrs(seats []*Seat) []common.Address {
	out := make([]common.Address, 0, len(seats))
	for _, seat := range seats {
		out = append(out, seat.Address)
	}
	return out
}

func TestConcurrentSweepAndCollect(t *testing.T) {
	master := testSeat(t, "master")
	members := []*Seat{testSeat(t, "member"), testSeat(t, "member"), testSeat(t, "member"), testSeat(t, "member")}
	seats := append([]*Seat{master}, members...)
	rpc := &fakeRPC{
		receiptDelay: 80 * time.Millisecond,
		daiBalance:   new(big.Int).Mul(big.NewInt(5), unitFT),
		ftBalance:    unitFT,
		pending:      big.NewInt(0),
	}
	run := concurrentRunner(t, rpc, seats)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	who := append([]common.Address{master.Address}, memberAddrs(members)...)
	if err := run.SweepGas(ctx, who, big.NewInt(0), true); err != nil {
		t.Fatalf("sweep: %v\n%s", err, logText(run.st))
	}
	if rpc.peak < 2 {
		t.Fatalf("sweep peak concurrency %d, want overlapping seat sends", rpc.peak)
	}
	if rpc.overlap {
		t.Fatal("sweep sent overlapping transactions from the same seat")
	}
	sends := rpc.sendsCopy()
	if len(sends) != len(members) {
		t.Fatalf("sweep sends %d, want %d member DAI transfers", len(sends), len(members))
	}
	for _, sel := range sends {
		if sel != "a9059cbb" {
			t.Fatalf("sweep selector %s", sel)
		}
	}

	rpc.mu.Lock()
	rpc.peak = 0
	rpc.sends = nil
	rpc.mu.Unlock()
	if err := run.CollectFT(ctx, who); err != nil {
		t.Fatalf("collect: %v\n%s", err, logText(run.st))
	}
	if rpc.peak < 2 {
		t.Fatalf("collect peak concurrency %d, want overlapping seat sends", rpc.peak)
	}
	if rpc.overlap {
		t.Fatal("collect sent overlapping transactions from the same seat")
	}
	if got := len(rpc.sendsCopy()); got != len(members) {
		t.Fatalf("collect sends %d, want %d", got, len(members))
	}
}

func TestConcurrentHarvestKeepsSeatSerial(t *testing.T) {
	master := testSeat(t, "master")
	members := []*Seat{testSeat(t, "member"), testSeat(t, "member"), testSeat(t, "member")}
	seats := append([]*Seat{master}, members...)
	rpc := &fakeRPC{
		receiptDelay: 60 * time.Millisecond,
		pending:      unitFT,
		ftBalance:    unitFT,
	}
	run := concurrentRunner(t, rpc, seats)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	if err := run.HarvestAndCollect(ctx, memberAddrs(members)); err != nil {
		t.Fatalf("harvest: %v\n%s", err, logText(run.st))
	}
	if rpc.peak < 2 {
		t.Fatalf("harvest peak concurrency %d, want seats to claim together", rpc.peak)
	}
	if rpc.overlap {
		t.Fatal("one seat sent overlapping claim and collect transactions")
	}
	sends := rpc.sendsCopy()
	if len(sends) != len(members)*2 {
		t.Fatalf("harvest sends %d, want claim plus collect for each member", len(sends))
	}
	claims, collects := 0, 0
	for _, sel := range sends {
		switch sel {
		case selStipendClaim:
			claims++
		case selTransfer:
			collects++
		default:
			t.Fatalf("unexpected selector %s", sel)
		}
	}
	if claims != len(members) || collects != len(members) {
		t.Fatalf("claims %d collects %d", claims, collects)
	}
	if strings.Contains(logText(run.st), "失败") {
		t.Fatalf("harvest logged a failure:\n%s", logText(run.st))
	}
}

func TestConcurrentClaimStopDoesNotStartNewSeats(t *testing.T) {
	master := testSeat(t, "master")
	members := make([]*Seat, seatOpConcurrency+4)
	for i := range members {
		members[i] = testSeat(t, "member")
	}
	seats := append([]*Seat{master}, members...)
	rpc := &fakeRPC{
		receiptDelay: 250 * time.Millisecond,
		claimable:    map[string]*big.Int{selRewardClaimableOf: unitFT},
	}
	run := concurrentRunner(t, rpc, seats)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- run.WithdrawInternal(ctx, memberAddrs(members))
	}()
	deadline := time.Now().Add(2 * time.Second)
	for len(rpc.sendsCopy()) == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if len(rpc.sendsCopy()) == 0 {
		cancel()
		t.Fatal("withdraw did not start")
	}
	cancel()
	err := <-done
	if err == nil {
		t.Fatal("stopped withdraw should return the canceled context")
	}
	if rpc.overlap {
		t.Fatal("stopped withdraw overlapped one seat")
	}
	got := len(rpc.sendsCopy())
	if got == 0 || got > seatOpConcurrency {
		t.Fatalf("stopped withdraw sends %d, want only the seats already in flight", got)
	}
}
