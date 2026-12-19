package main

import (
	"math/big"
	"testing"

	"github.com/ethereum/go-ethereum/common"
)

func TestParseSeatRange(t *testing.T) {
	got, err := parseIndexSpec("1-47")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 47 || got[0] != 1 || got[46] != 47 {
		t.Fatalf("1-47 parsed as %v", got)
	}
	mixed, err := parseIndexSpec("1, 3-5")
	if err != nil {
		t.Fatal(err)
	}
	if len(mixed) != 4 || mixed[0] != 1 || mixed[3] != 5 {
		t.Fatalf("mixed range %v", mixed)
	}
	seats := []VaultMeta{
		{Index: 0, Address: "0x0000000000000000000000000000000000000001"},
		{Index: 1, Address: "0x0000000000000000000000000000000000000002"},
		{Index: 47, Address: "0x0000000000000000000000000000000000000003"},
	}
	addrs, err := seatsBySpec(seats, "1-47")
	if err == nil {
		t.Fatal("missing seats in 1-47 should fail")
	}
	addrs, err = seatsBySpec(seats, "0,47")
	if err != nil {
		t.Fatal(err)
	}
	if len(addrs) != 2 || addrs[1] != common.HexToAddress(seats[2].Address) {
		t.Fatalf("selected %v", addrs)
	}
}

func TestPlanSweepKeepsFloor(t *testing.T) {
	send, ok := PlanSweep(dai("0.05"), dai("0.02"), dai("0.005"))
	if !ok || send.Cmp(dai("0.025")) != 0 {
		t.Fatalf("sweep send %s ok %v", send, ok)
	}
	if _, ok := PlanSweep(dai("0.02"), dai("0.02"), dai("0.005")); ok {
		t.Fatal("nothing left after keep and gas")
	}
	all, ok := PlanSweep(dai("0.03"), bigZero(), dai("0.005"))
	if !ok || all.Cmp(dai("0.025")) != 0 {
		t.Fatalf("sweep all %s", all)
	}
}

func bigZero() *big.Int { return dai("0") }

func TestResolveListenPort(t *testing.T) {
	addr, explicit, err := resolveListen("127.0.0.1:8931", 0)
	if err != nil || explicit || addr != "127.0.0.1:8931" {
		t.Fatalf("default %s %v %v", addr, explicit, err)
	}
	addr, explicit, err = resolveListen("127.0.0.1:8931", 8931)
	if err != nil || !explicit || addr != "127.0.0.1:8931" {
		t.Fatalf("port override %s %v %v", addr, explicit, err)
	}
}
