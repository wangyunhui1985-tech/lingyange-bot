package main

import (
	"fmt"
	"math/big"
)

const (
	defaultAutoGasTargetDAI = "0.2"
	masterGasReserveDAI     = "1"
)

type AutoGasOpts struct {
	Enabled bool
	Target  *big.Int
}

type AutoGasPlan struct {
	NeedTopUp bool
	Send      *big.Int
	GasNeed   *big.Int
	Target    *big.Int
}

func defaultAutoGasOpts() AutoGasOpts {
	target, err := parseUnits(defaultAutoGasTargetDAI)
	if err != nil {
		target = new(big.Int).Mul(big.NewInt(2), new(big.Int).Div(unitFT, big.NewInt(10)))
	}
	return AutoGasOpts{Enabled: true, Target: target}
}

func masterReserveWei() *big.Int {
	n, err := parseUnits(masterGasReserveDAI)
	if err != nil {
		return new(big.Int).Set(unitFT)
	}
	return n
}

func parseAutoGasOpts(flag *bool, targetDAI string) (AutoGasOpts, error) {
	opts := defaultAutoGasOpts()
	if flag != nil {
		opts.Enabled = *flag
	}
	if trimAmount(targetDAI) == "" {
		return opts, nil
	}
	target, err := parseUnits(targetDAI)
	if err != nil {
		return AutoGasOpts{}, fmt.Errorf("自动补 Gas 目标金额无效")
	}
	opts.Target = target
	return opts, nil
}

const daiTransferGasFallback = 100_000

// DAITransferGasLimit sizes an ERC-20 DAI transfer. A missing estimate falls back
// to 100000 gas, then a 20% margin is added. The result never drops below 100000.
func DAITransferGasLimit(estimated uint64) uint64 {
	if estimated == 0 {
		estimated = daiTransferGasFallback
	}
	gas := estimated + estimated/5
	if gas < daiTransferGasFallback {
		gas = daiTransferGasFallback
	}
	if gas >= maxTxGas {
		gas = safeTxGas
	}
	return gas
}

func DAITransferGasCost(estimated uint64, gasPrice *big.Int) *big.Int {
	return gasCostWei(DAITransferGasLimit(estimated), gasPrice)
}

func gasCostWei(gas uint64, gasPrice *big.Int) *big.Int {
	if gasPrice == nil {
		gasPrice = defaultGasPrice()
	}
	return new(big.Int).Mul(new(big.Int).SetUint64(gas), gasPrice)
}

// PlanAutoGas tops a member up to the target DAI balance when the member
// cannot cover the required gas floor. Master must keep at least 1 DAI
// after paying the top-up amount and the master's own transfer gas.
func PlanAutoGas(memberBal, masterBal, gasNeed, target, reserve, masterTxCost *big.Int) (AutoGasPlan, error) {
	memberBal = nz(memberBal)
	masterBal = nz(masterBal)
	gasNeed = nz(gasNeed)
	target = nz(target)
	reserve = nz(reserve)
	masterTxCost = nz(masterTxCost)

	plan := AutoGasPlan{
		Send:    big.NewInt(0),
		GasNeed: new(big.Int).Set(gasNeed),
		Target:  new(big.Int).Set(target),
	}
	if memberBal.Cmp(gasNeed) >= 0 {
		return plan, nil
	}

	fillTo := new(big.Int).Set(target)
	if fillTo.Cmp(gasNeed) < 0 {
		fillTo = new(big.Int).Set(gasNeed)
	}
	if memberBal.Cmp(fillTo) >= 0 {
		return plan, nil
	}

	send := new(big.Int).Sub(fillTo, memberBal)
	needFromMaster := new(big.Int).Add(send, masterTxCost)
	needFromMaster.Add(needFromMaster, reserve)
	if masterBal.Cmp(needFromMaster) < 0 {
		return plan, fmt.Errorf("主号 DAI 不足：自动补 Gas 后须保留至少 %s DAI", formatUnits(reserve))
	}
	plan.NeedTopUp = true
	plan.Send = send
	plan.Target = fillTo
	return plan, nil
}
