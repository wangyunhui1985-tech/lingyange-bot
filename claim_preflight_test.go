package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"
)

type fakeCall struct {
	From     string
	To       string
	Selector string
}

type fakeRPC struct {
	mu            sync.Mutex
	stipendRevert bool
	bannerReady   bool
	bannerRevert  bool
	courtRevert   bool
	courtAmount   *big.Int
	bannerAmount  *big.Int
	claimRevert   map[string]bool
	pending       *big.Int
	claimable     map[string]*big.Int
	ftBalance     *big.Int
	daiBalance    *big.Int
	receiptDelay  time.Duration
	calls         []fakeCall
	sends         []string
	nonces        map[string]uint64
	inFlight      map[string]int
	pendingTx     map[string]string
	pendingSel    map[string]string
	pendingFrom   map[string]string
	peak          int
	overlap       bool
}

func (f *fakeRPC) handler(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	var req struct {
		ID     any             `json:"id"`
		Method string          `json:"method"`
		Params json.RawMessage `json:"params"`
	}
	if err := json.Unmarshal(body, &req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	switch req.Method {
	case "eth_chainId":
		writeRPC(w, req.ID, "0x1a3a")
	case "eth_call":
		f.handleCall(w, req.ID, req.Params)
	case "eth_estimateGas":
		writeRPC(w, req.ID, "0x186a0")
	case "eth_getTransactionCount":
		f.handleNonce(w, req.ID, req.Params)
	case "eth_sendRawTransaction":
		f.handleSend(w, req.ID, req.Params)
	case "eth_getTransactionReceipt":
		f.handleReceipt(w, req.ID, req.Params)
	default:
		writeRPC(w, req.ID, "0x0")
	}
}

func (f *fakeRPC) handleCall(w http.ResponseWriter, id any, params json.RawMessage) {
	var args []json.RawMessage
	if err := json.Unmarshal(params, &args); err != nil || len(args) == 0 {
		writeRPC(w, id, "0x"+strings.Repeat("00", 32))
		return
	}
	var call map[string]string
	if err := json.Unmarshal(args[0], &call); err != nil {
		writeRPC(w, id, "0x"+strings.Repeat("00", 32))
		return
	}
	data := call["data"]
	if data == "" {
		data = call["input"]
	}
	data = strings.TrimPrefix(strings.ToLower(data), "0x")
	sel := data
	if len(sel) >= 8 {
		sel = sel[:8]
	}
	f.mu.Lock()
	f.calls = append(f.calls, fakeCall{From: strings.ToLower(call["from"]), To: strings.ToLower(call["to"]), Selector: sel})
	stipendRevert := f.stipendRevert
	bannerReady := f.bannerReady
	bannerRevert := f.bannerRevert
	courtRevert := f.courtRevert
	courtAmount := f.courtAmount
	claimRevert := f.claimRevert[sel]
	pending := f.pending
	claimable := f.claimable[sel]
	ft := f.ftBalance
	dai := f.daiBalance
	to := strings.ToLower(call["to"])
	f.mu.Unlock()

	switch sel {
	case selStipendClaim:
		if stipendRevert {
			writeRPCError(w, id, 3, "execution reverted: Lineage: nothing to claim")
			return
		}
		writeRPC(w, id, "0x")
	case selBannerClaim:
		if bannerRevert || !bannerReady {
			writeRPCError(w, id, 3, "execution reverted: Banner: no mining rights to claim")
			return
		}
		writeRPC(w, id, "0x")
	case selCourtStipendClaim:
		if courtRevert {
			writeRPCError(w, id, 3, "execution reverted: Stipend: not qualified")
			return
		}
		writeRPC(w, id, uintHex(courtAmount))
	case selRewardWithdraw, selCobuildClaim, selReferralClaim:
		if claimRevert {
			writeRPCError(w, id, 3, "execution reverted: Lineage: nothing to claim")
			return
		}
		writeRPC(w, id, "0x")
	case selPendingOf:
		writeRPC(w, id, uintHex(pending))
	case selRewardClaimableOf, selCobuildClaimable, selReferralClaimableOf:
		writeRPC(w, id, uintHex(claimable))
	case selBalanceOf:
		if to == strings.ToLower(ContractDAI.Hex()) {
			writeRPC(w, id, uintHex(dai))
			return
		}
		writeRPC(w, id, uintHex(ft))
	default:
		writeRPC(w, id, uintHex(big.NewInt(0)))
	}
}

func (f *fakeRPC) handleSend(w http.ResponseWriter, id any, params json.RawMessage) {
	var args []string
	if err := json.Unmarshal(params, &args); err != nil || len(args) == 0 {
		writeRPCError(w, id, -32000, "bad tx")
		return
	}
	raw, err := hexutil.Decode(args[0])
	if err != nil {
		writeRPCError(w, id, -32000, err.Error())
		return
	}
	tx := new(types.Transaction)
	if err := tx.UnmarshalBinary(raw); err != nil {
		writeRPCError(w, id, -32000, err.Error())
		return
	}
	sel := ""
	if len(tx.Data()) >= 4 {
		sel = hexutil.Encode(tx.Data()[:4])[2:]
	}
	from, err := types.Sender(types.LatestSignerForChainID(big.NewInt(chainID)), tx)
	if err != nil {
		writeRPCError(w, id, -32000, err.Error())
		return
	}
	key := strings.ToLower(from.Hex())
	f.mu.Lock()
	if f.nonces == nil {
		f.nonces = map[string]uint64{}
	}
	if tx.Nonce() != f.nonces[key] {
		f.mu.Unlock()
		writeRPCError(w, id, -32000, "nonce too low")
		return
	}
	f.nonces[key]++
	if f.inFlight == nil {
		f.inFlight = map[string]int{}
	}
	f.inFlight[key]++
	if f.inFlight[key] > 1 {
		f.overlap = true
	}
	active := 0
	for _, n := range f.inFlight {
		active += n
	}
	if active > f.peak {
		f.peak = active
	}
	if f.pendingTx == nil {
		f.pendingTx = map[string]string{}
	}
	if f.pendingSel == nil {
		f.pendingSel = map[string]string{}
	}
	if f.pendingFrom == nil {
		f.pendingFrom = map[string]string{}
	}
	hash := strings.ToLower(tx.Hash().Hex())
	f.pendingTx[hash] = key
	f.pendingSel[hash] = sel
	f.pendingFrom[hash] = key
	f.sends = append(f.sends, sel)
	f.mu.Unlock()
	writeRPC(w, id, tx.Hash().Hex())
}

func (f *fakeRPC) finishSend(hash string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	key, ok := f.pendingTx[strings.ToLower(hash)]
	if !ok {
		return
	}
	delete(f.pendingTx, strings.ToLower(hash))
	if f.inFlight[key] > 0 {
		f.inFlight[key]--
	}
}

func (f *fakeRPC) handleNonce(w http.ResponseWriter, id any, params json.RawMessage) {
	var args []string
	_ = json.Unmarshal(params, &args)
	key := ""
	if len(args) > 0 {
		key = strings.ToLower(args[0])
	}
	f.mu.Lock()
	var n uint64
	if f.nonces != nil {
		n = f.nonces[key]
	}
	f.mu.Unlock()
	writeRPC(w, id, hexutil.EncodeUint64(n))
}

func (f *fakeRPC) handleReceipt(w http.ResponseWriter, id any, params json.RawMessage) {
	var args []string
	_ = json.Unmarshal(params, &args)
	hash := "0x" + strings.Repeat("11", 32)
	if len(args) > 0 {
		hash = args[0]
	}
	f.mu.Lock()
	delay := f.receiptDelay
	sel := f.pendingSel[strings.ToLower(hash)]
	from := f.pendingFrom[strings.ToLower(hash)]
	bannerAmount := f.bannerAmount
	courtAmount := f.courtAmount
	f.mu.Unlock()
	if delay > 0 {
		time.Sleep(delay)
	}
	f.finishSend(hash)
	logs := []any{}
	switch sel {
	case selBannerClaim:
		logs = append(logs, ftTransferLog(hash, addrBanner, from, bannerAmount))
	case selCourtStipendClaim:
		logs = append(logs, ftTransferLog(hash, addrCourtStipend, from, courtAmount))
	}
	writeRPC(w, id, map[string]any{
		"transactionHash":   hash,
		"transactionIndex":  "0x0",
		"blockHash":         "0x" + strings.Repeat("22", 32),
		"blockNumber":       "0x1",
		"from":              "0x0000000000000000000000000000000000000001",
		"to":                addrState.Hex(),
		"cumulativeGasUsed": "0x5208",
		"gasUsed":           "0x5208",
		"effectiveGasPrice": "0x1",
		"status":            "0x1",
		"logsBloom":         "0x" + strings.Repeat("00", 256),
		"logs":              logs,
		"type":              "0x0",
	})
}

func ftTransferLog(txHash string, from common.Address, to string, amount *big.Int) map[string]any {
	if amount == nil {
		amount = big.NewInt(0)
	}
	if to == "" {
		to = "0x0000000000000000000000000000000000000001"
	}
	return map[string]any{
		"address":          addrFT.Hex(),
		"topics":           []string{erc20TransferTopic.Hex(), common.BytesToHash(from.Bytes()).Hex(), common.HexToHash(to).Hex()},
		"data":             uintHex(amount),
		"blockNumber":      "0x1",
		"transactionHash":  txHash,
		"transactionIndex": "0x0",
		"blockHash":        "0x" + strings.Repeat("22", 32),
		"logIndex":         "0x0",
		"removed":          false,
	}
}

func (f *fakeRPC) sendsCopy() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string{}, f.sends...)
}

func (f *fakeRPC) stipendCalls() []fakeCall {
	return f.callsFor(selStipendClaim)
}

func (f *fakeRPC) callsFor(sel string) []fakeCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []fakeCall
	for _, call := range f.calls {
		if call.Selector == sel {
			out = append(out, call)
		}
	}
	return out
}

func writeRPC(w http.ResponseWriter, id any, result any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": id, "result": result})
}

func writeRPCError(w http.ResponseWriter, id any, code int, message string) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"jsonrpc": "2.0",
		"id":      id,
		"error":   map[string]any{"code": code, "message": message},
	})
}

func uintHex(n *big.Int) string {
	if n == nil {
		n = big.NewInt(0)
	}
	return hexutil.Encode(common.LeftPadBytes(n.Bytes(), 32))
}

func testSeat(t *testing.T, kind string) *Seat {
	t.Helper()
	key, err := crypto.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	return &Seat{Kind: kind, Address: crypto.PubkeyToAddress(key.PublicKey), key: key}
}

func testRunner(t *testing.T, rpc *fakeRPC, master, member *Seat) *Runner {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(rpc.handler))
	t.Cleanup(srv.Close)
	chain := NewChain([]string{srv.URL}, chainID)
	ks := &Keystore{
		locked: false,
		seats:  []*Seat{master, member},
		vault: &Vault{Public: []VaultMeta{
			{Index: 0, Kind: "master", Address: master.Address.Hex()},
			{Index: 1, Kind: "member", Address: member.Address.Hex()},
		}},
	}
	run := NewRunner(chain, ks, NewState())
	run.SetAutoGas(AutoGasOpts{Enabled: false, Target: defaultAutoGasOpts().Target})
	return run
}

func logText(st *State) string {
	var buf bytes.Buffer
	for _, line := range st.Snapshot().Log {
		buf.WriteString(line.Kind)
		buf.WriteByte(' ')
		buf.WriteString(line.Text)
		buf.WriteByte('\n')
	}
	return buf.String()
}

func TestStipendPreflightRevertSkipsAndCollects(t *testing.T) {
	master := testSeat(t, "master")
	member := testSeat(t, "member")
	rpc := &fakeRPC{
		stipendRevert: true,
		pending:       new(big.Int).Mul(big.NewInt(432), new(big.Int).Exp(big.NewInt(10), big.NewInt(16), nil)),
		ftBalance:     unitFT,
	}
	run := testRunner(t, rpc, master, member)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	if err := run.HarvestAndCollect(ctx, []common.Address{member.Address}); err != nil {
		t.Fatalf("harvest returned error: %v\n%s", err, logText(run.st))
	}
	sends := rpc.sendsCopy()
	if len(sends) != 1 || sends[0] != selTransfer {
		t.Fatalf("sends %v, want only FT transfer", sends)
	}
	calls := rpc.stipendCalls()
	if len(calls) != 1 {
		t.Fatalf("stipend eth_call count %d", len(calls))
	}
	if calls[0].From != strings.ToLower(member.Address.Hex()) || calls[0].To != strings.ToLower(addrState.Hex()) || calls[0].Selector != selStipendClaim {
		t.Fatalf("preflight %+v", calls[0])
	}
	logs := logText(run.st)
	if !strings.Contains(logs, "活跃津贴暂无可领（未到结算期），跳过") {
		t.Fatalf("missing skip log:\n%s", logs)
	}
	if strings.Contains(logs, "bad ") || strings.Contains(logs, "失败") {
		t.Fatalf("skip was recorded as a failure:\n%s", logs)
	}
	if !strings.Contains(logs, "已归集") {
		t.Fatalf("collect did not continue:\n%s", logs)
	}
}

func TestStipendPreflightSuccessSendsClaim(t *testing.T) {
	master := testSeat(t, "master")
	member := testSeat(t, "member")
	rpc := &fakeRPC{
		pending:   unitFT,
		ftBalance: big.NewInt(0),
	}
	run := testRunner(t, rpc, master, member)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	if err := run.ClaimStipend(ctx, []common.Address{member.Address}); err != nil {
		t.Fatalf("claim returned error: %v\n%s", err, logText(run.st))
	}
	sends := rpc.sendsCopy()
	if len(sends) != 1 || sends[0] != selStipendClaim {
		t.Fatalf("sends %v, want stipend claim", sends)
	}
	if !strings.Contains(logText(run.st), "已领 StateLedger 奖励") {
		t.Fatalf("missing success log:\n%s", logText(run.st))
	}
}

func TestOtherClaimPreflightRevertSkips(t *testing.T) {
	master := testSeat(t, "master")
	member := testSeat(t, "member")
	one := unitFT
	rpc := &fakeRPC{
		claimRevert: map[string]bool{
			selRewardWithdraw: true,
			selCobuildClaim:   true,
			selReferralClaim:  true,
		},
		claimable: map[string]*big.Int{
			selRewardClaimableOf:   one,
			selCobuildClaimable:    one,
			selReferralClaimableOf: one,
		},
	}
	run := testRunner(t, rpc, master, member)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	if err := run.withdrawSeat(ctx, member); err != nil {
		t.Fatal(err)
	}
	if err := run.cobuildSeat(ctx, member); err != nil {
		t.Fatal(err)
	}
	if err := run.referralSeat(ctx, member); err != nil {
		t.Fatal(err)
	}
	if sends := rpc.sendsCopy(); len(sends) != 0 {
		t.Fatalf("reverted claims sent %v", sends)
	}
	logs := logText(run.st)
	for _, want := range []string{"内部奖励暂不可提取，跳过", "共建释放暂无可领，跳过", "推荐奖励暂无可领，跳过"} {
		if !strings.Contains(logs, want) {
			t.Fatalf("missing %q\n%s", want, logs)
		}
	}
}

func TestContractRevertDoesNotMatchTransportErrors(t *testing.T) {
	if !isContractRevert(errString("execution reverted: Lineage: nothing to claim")) {
		t.Fatal("expected stipend revert to be recognized")
	}
	if isContractRevert(errString("dial tcp: connection refused")) {
		t.Fatal("transport failure must not be treated as a claim revert")
	}
}

type errString string

func (e errString) Error() string { return string(e) }
