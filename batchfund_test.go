package main

import (
	"bytes"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ethereum/go-ethereum/common"
)

func TestBatchFundConfigSaveAndClear(t *testing.T) {
	dir := secureTempDir(t)
	keys := filepath.Join(dir, "keys.json")
	store := LoadBatchFund(keys)
	if store.Contract() != (common.Address{}) {
		t.Fatal("default batch fund config should be empty")
	}
	if store.Status().Mode != "serial" {
		t.Fatalf("empty config mode %s", store.Status().Mode)
	}

	contract := "0x00000000000000000000000000000000000000bb"
	status, err := store.Save(contract)
	if err != nil {
		t.Fatal(err)
	}
	if !status.Enabled || status.Contract != common.HexToAddress(contract).Hex() {
		t.Fatalf("saved status %+v", status)
	}
	if _, err := os.Stat(filepath.Join(dir, "batchfund.json")); err != nil {
		t.Fatal(err)
	}

	reloaded := LoadBatchFund(keys)
	if reloaded.Contract() != common.HexToAddress(contract) {
		t.Fatalf("reloaded %s", reloaded.Contract().Hex())
	}

	if _, err := store.Save("not-an-address"); err == nil {
		t.Fatal("invalid address should be rejected")
	}
	if store.Contract() != common.HexToAddress(contract) {
		t.Fatal("invalid save must not overwrite the previous contract")
	}

	cleared, err := store.Save("")
	if err != nil {
		t.Fatal(err)
	}
	if cleared.Enabled || cleared.Mode != "serial" {
		t.Fatalf("cleared status %+v", cleared)
	}
	if LoadBatchFund(keys).Contract() != (common.Address{}) {
		t.Fatal("cleared config should fall back to serial mode")
	}
}

func TestShouldBatchFundFallback(t *testing.T) {
	contract := common.HexToAddress("0x00000000000000000000000000000000000000bb")
	if shouldBatchFund(common.Address{}, true, 3) {
		t.Fatal("missing contract should stay serial")
	}
	if shouldBatchFund(contract, false, 3) {
		t.Fatal("unapproved master should stay serial")
	}
	if shouldBatchFund(contract, true, 1) {
		t.Fatal("single target should stay serial")
	}
	if !shouldBatchFund(contract, true, 2) {
		t.Fatal("configured, approved, and multiple targets should batch")
	}
}

func TestBatchTransferCalldata(t *testing.T) {
	contract := common.HexToAddress("0x00000000000000000000000000000000000000cc")
	token := addrFT
	recipients := []common.Address{
		common.HexToAddress("0x00000000000000000000000000000000000000a1"),
		common.HexToAddress("0x00000000000000000000000000000000000000a2"),
	}
	amounts := []*big.Int{ft(10), ft(25)}
	calls, err := buildBatchFundCalls(contract, token, recipients, amounts)
	if err != nil {
		t.Fatal(err)
	}
	if len(calls) != 1 {
		t.Fatalf("different amounts should only build batchTransferToken, got %d", len(calls))
	}
	call := calls[0]
	if call.To != contract {
		t.Fatalf("to %s", call.To.Hex())
	}
	if call.Value == nil || call.Value.Sign() != 0 {
		t.Fatalf("batch fund must not send native value: %v", call.Value)
	}
	if call.Kind != "batchTransferToken" {
		t.Fatalf("kind %s", call.Kind)
	}
	if got := call.Data[:4]; got[0] != 0x20 || got[1] != 0x65 || got[2] != 0x1d || got[3] != 0x5d {
		t.Fatalf("batchTransferToken selector %x", got)
	}
	if common.BytesToAddress(call.Data[4+12:4+32]) != token {
		t.Fatal("token address missing from calldata")
	}

	same := []*big.Int{ft(8), ft(8)}
	sameCalls, err := buildBatchFundCalls(contract, ContractDAI, recipients, same)
	if err != nil {
		t.Fatal(err)
	}
	if len(sameCalls) != 3 {
		t.Fatalf("same-amount DAI batch should include same-token fallbacks, got %d", len(sameCalls))
	}
	for _, item := range sameCalls {
		if item.To != contract || item.Value.Sign() != 0 {
			t.Fatalf("DAI batch must call the user contract with value 0: %+v", item)
		}
		if item.To == ContractDAI {
			t.Fatal("batch DAI must go through the batch contract, not a direct DAI transfer")
		}
	}
	if sameCalls[0].Kind != "batchTransferToken" || sameCalls[1].Kind != "batchTransferSameToken" {
		t.Fatalf("same-amount order %+v", sameCalls)
	}
}

func TestBatchFundAPISaveAndReject(t *testing.T) {
	srv, ks, token := testServer(t)
	h := srv.Handler()

	req := httptest.NewRequest(http.MethodPost, "/api/batch-fund", strings.NewReader(`{"contract":"0x00000000000000000000000000000000000000dd"}`))
	req.Host = "127.0.0.1:8931"
	req.Header.Set("X-Token", token)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("save status %d body %s", rec.Code, rec.Body.String())
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(ks.Path()), "batchfund.json")); err != nil {
		t.Fatal(err)
	}

	req = httptest.NewRequest(http.MethodGet, "/api/state", nil)
	req.Host = "127.0.0.1:8931"
	req.Header.Set("X-Token", token)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("state status %d", rec.Code)
	}
	var view View
	if err := json.Unmarshal(rec.Body.Bytes(), &view); err != nil {
		t.Fatal(err)
	}
	if !view.BatchFund.Enabled || view.BatchFund.Contract == "" {
		t.Fatalf("state missing batch fund: %+v", view.BatchFund)
	}

	req = httptest.NewRequest(http.MethodPost, "/api/batch-fund", strings.NewReader(`{"contract":"bad"}`))
	req.Host = "127.0.0.1:8931"
	req.Header.Set("X-Token", token)
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 400 {
		t.Fatalf("invalid contract status %d body %s", rec.Code, rec.Body.String())
	}

	req = httptest.NewRequest(http.MethodPost, "/api/batch-fund", strings.NewReader(`{"contract":""}`))
	req.Host = "127.0.0.1:8931"
	req.Header.Set("X-Token", token)
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("clear status %d body %s", rec.Code, rec.Body.String())
	}
	if !bytes.Contains(rec.Body.Bytes(), []byte(`"mode":"serial"`)) {
		t.Fatalf("clear should return serial mode: %s", rec.Body.String())
	}
}
