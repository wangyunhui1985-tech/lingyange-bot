package main

import (
	"math/big"
	"testing"
)

func dai(amount string) *big.Int {
	n, err := parseUnitsAllowZero(amount)
	if err != nil {
		panic(err)
	}
	return n
}

func TestPlanAutoGasTopUpMath(t *testing.T) {
	gasNeed := dai("0.0054")
	target := dai("0.2")
	reserve := dai("1")
	masterTx := dai("0.0054")

	enough, err := PlanAutoGas(dai("0.01"), dai("3"), gasNeed, target, reserve, masterTx)
	if err != nil {
		t.Fatal(err)
	}
	if enough.NeedTopUp {
		t.Fatal("member already above gas floor should not top up")
	}

	plan, err := PlanAutoGas(dai("0.01"), dai("3"), dai("0.02"), target, reserve, masterTx)
	if err != nil {
		t.Fatal(err)
	}
	if !plan.NeedTopUp {
		t.Fatal("member below gas floor should top up")
	}
	want := new(big.Int).Sub(target, dai("0.01"))
	if plan.Send.Cmp(want) != 0 {
		t.Fatalf("send %s, want %s", plan.Send, want)
	}

	fromZero, err := PlanAutoGas(big.NewInt(0), dai("3"), gasNeed, target, reserve, masterTx)
	if err != nil {
		t.Fatal(err)
	}
	if fromZero.Send.Cmp(target) != 0 {
		t.Fatalf("empty member send %s, want %s", fromZero.Send, target)
	}

	highNeed, err := PlanAutoGas(big.NewInt(0), dai("3"), dai("0.25"), target, reserve, masterTx)
	if err != nil {
		t.Fatal(err)
	}
	if highNeed.Send.Cmp(dai("0.25")) != 0 {
		t.Fatalf("gas need above target should fill to gas need, got %s", highNeed.Send)
	}
}

func TestPlanAutoGasMasterReserve(t *testing.T) {
	gasNeed := dai("0.02")
	target := dai("0.2")
	reserve := dai("1")
	masterTx := dai("0.0054")

	_, err := PlanAutoGas(big.NewInt(0), dai("1.1"), gasNeed, target, reserve, masterTx)
	if err == nil {
		t.Fatal("expected master reserve protection to reject the top-up")
	}

	okBal := new(big.Int).Add(target, masterTx)
	okBal.Add(okBal, reserve)
	plan, err := PlanAutoGas(big.NewInt(0), okBal, gasNeed, target, reserve, masterTx)
	if err != nil {
		t.Fatal(err)
	}
	if !plan.NeedTopUp || plan.Send.Cmp(target) != 0 {
		t.Fatalf("exact reserve boundary should allow top-up: %+v", plan)
	}

	opts, err := parseAutoGasOpts(nil, "")
	if err != nil {
		t.Fatal(err)
	}
	if !opts.Enabled || opts.Target.Cmp(dai("0.2")) != 0 {
		t.Fatalf("default auto gas opts: %+v", opts)
	}
	off := false
	disabled, err := parseAutoGasOpts(&off, "0.3")
	if err != nil {
		t.Fatal(err)
	}
	if disabled.Enabled || disabled.Target.Cmp(dai("0.3")) != 0 {
		t.Fatalf("explicit auto gas opts: %+v", disabled)
	}
}
