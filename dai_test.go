package main

import (
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ethereum/go-ethereum/common"
)

func TestDAITransferBuildsERC20Tx(t *testing.T) {
	recipient := common.HexToAddress("0x00000000000000000000000000000000000000aa")
	amount := new(big.Int).Mul(big.NewInt(2), unitFT)
	tx := buildDAITransfer(recipient, amount)
	if tx.To != ContractDAI {
		t.Fatalf("to %s", tx.To.Hex())
	}
	if tx.To != common.HexToAddress("0x83fd06F0846d9D90B3016bF670Efe2E0B11cDe14") {
		t.Fatalf("DAI contract %s", tx.To.Hex())
	}
	if tx.Value == nil || tx.Value.Sign() != 0 {
		t.Fatalf("value %v", tx.Value)
	}
	if len(tx.Data) != 4+32+32 {
		t.Fatalf("calldata length %d", len(tx.Data))
	}
	if tx.Data[0] != 0xa9 || tx.Data[1] != 0x05 || tx.Data[2] != 0x9c || tx.Data[3] != 0xbb {
		t.Fatalf("selector %x", tx.Data[:4])
	}
	gotTo := common.BytesToAddress(tx.Data[4+12 : 4+32])
	if gotTo != recipient {
		t.Fatalf("recipient %s", gotTo.Hex())
	}
	gotAmount := new(big.Int).SetBytes(tx.Data[4+32:])
	if gotAmount.Cmp(amount) != 0 {
		t.Fatalf("amount %s", gotAmount)
	}
}

func TestSweepReservesERC20TransferGas(t *testing.T) {
	price := defaultGasPrice()
	erc20 := DAITransferGasCost(0, price)
	native := gasCostWei(21000, price)
	if erc20.Cmp(native) <= 0 {
		t.Fatalf("ERC-20 gas cost %s should exceed native 21000 cost %s", erc20, native)
	}
	if DAITransferGasLimit(0) < 100000 {
		t.Fatalf("fallback gas %d", DAITransferGasLimit(0))
	}
	if DAITransferGasLimit(21000) == 21000 {
		t.Fatal("DAI transfer gas must not stay at native 21000")
	}
	bal := new(big.Int).Mul(big.NewInt(3), unitFT)
	send, ok := PlanSweep(bal, big.NewInt(0), erc20)
	if !ok {
		t.Fatal("expected sweepable balance")
	}
	left := new(big.Int).Sub(bal, send)
	if left.Cmp(erc20) < 0 {
		t.Fatalf("sweep left %s, need ERC-20 gas %s", left, erc20)
	}
	nativeSend, ok := PlanSweep(bal, big.NewInt(0), native)
	if !ok || nativeSend.Cmp(send) <= 0 {
		t.Fatal("reserving only native gas would send more than the ERC-20 reserve allows")
	}
}

func TestNoNativeValueDAITransferRemains(t *testing.T) {
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".go") || strings.HasSuffix(entry.Name(), "_test.go") {
			continue
		}
		body, err := os.ReadFile(filepath.Join(".", entry.Name()))
		if err != nil {
			t.Fatal(err)
		}
		text := string(body)
		if strings.Contains(text, "21000") {
			t.Fatalf("%s still uses native transfer gas 21000", entry.Name())
		}
		for _, line := range strings.Split(text, "\n") {
			if !strings.Contains(line, "SendTx(") {
				continue
			}
			if strings.Contains(line, ", nil, each") || strings.Contains(line, ", nil, send") || strings.Contains(line, ", nil, plan.Send") {
				t.Fatalf("%s still sends DAI as a native value transfer: %s", entry.Name(), strings.TrimSpace(line))
			}
		}
	}
}
