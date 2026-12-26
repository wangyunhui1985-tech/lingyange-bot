package main

import (
	"encoding/json"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/ethereum/go-ethereum/common"
)

const batchFundFileName = "batchfund.json"

// Standard LingyangeBatchFund-style selectors. These are keccak256 of the
// public ABI names; the bot never hardcodes a deployed contract address.
var (
	selBatchTransferToken          = selector("batchTransferToken(address,address[],uint256[])")
	selBatchTransferSameToken      = selector("batchTransferSameToken(address,address[],uint256)")
	selBatchTransferSameTokenShort = selector("batchTransferSameToken(address[],uint256)")
)

type batchFundFile struct {
	Contract string `json:"contract"`
}

type BatchFundStore struct {
	mu       sync.Mutex
	path     string
	contract common.Address
}

type BatchFundStatus struct {
	Contract string `json:"contract"`
	Enabled  bool   `json:"enabled"`
	Mode     string `json:"mode"`
	Hint     string `json:"hint"`
}

func batchFundPath(keysPath string) string {
	dir := filepath.Dir(keysPath)
	if dir == "" {
		dir = "."
	}
	return filepath.Join(dir, batchFundFileName)
}

func LoadBatchFund(keysPath string) *BatchFundStore {
	s := &BatchFundStore{path: batchFundPath(keysPath)}
	_ = s.reload()
	return s
}

func (s *BatchFundStore) Path() string {
	if s == nil {
		return ""
	}
	return s.path
}

func (s *BatchFundStore) reload() error {
	if s == nil {
		return nil
	}
	body, err := os.ReadFile(s.path)
	if os.IsNotExist(err) {
		s.contract = common.Address{}
		return nil
	}
	if err != nil {
		return err
	}
	var file batchFundFile
	if err := json.Unmarshal(body, &file); err != nil {
		s.contract = common.Address{}
		return fmt.Errorf("batchfund.json 不是合法 JSON")
	}
	addr, err := parseOptionalContract(file.Contract)
	if err != nil {
		s.contract = common.Address{}
		return err
	}
	s.contract = addr
	return nil
}

func parseOptionalContract(raw string) (common.Address, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return common.Address{}, nil
	}
	return parseHexAddr(raw)
}

func (s *BatchFundStore) Contract() common.Address {
	if s == nil {
		return common.Address{}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.contract
}

func (s *BatchFundStore) Status() BatchFundStatus {
	addr := s.Contract()
	if addr == (common.Address{}) {
		return BatchFundStatus{
			Mode: "serial",
			Hint: "未配置批量补币合约，补 FT / 补 Gas 仍按逐笔转账。",
		}
	}
	return BatchFundStatus{
		Contract: addr.Hex(),
		Enabled:  true,
		Mode:     "batch",
		Hint:     "已保存批量补币合约。主号授权 FT 和 DAI 后，多个目标会合并成一笔交易；未授权或只有 1 个目标时自动退回逐笔。",
	}
}

func (s *BatchFundStore) Save(raw string) (BatchFundStatus, error) {
	if s == nil {
		return BatchFundStatus{}, fmt.Errorf("批量补币配置未初始化")
	}
	addr, err := parseOptionalContract(raw)
	if err != nil {
		return BatchFundStatus{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if addr == (common.Address{}) {
		if err := os.Remove(s.path); err != nil && !os.IsNotExist(err) {
			return BatchFundStatus{}, err
		}
		s.contract = common.Address{}
		return BatchFundStatus{
			Mode: "serial",
			Hint: "已清空批量补币合约，退回逐笔转账。",
		}, nil
	}
	body, err := json.MarshalIndent(batchFundFile{Contract: addr.Hex()}, "", "  ")
	if err != nil {
		return BatchFundStatus{}, err
	}
	body = append(body, '\n')
	if err := atomicPrivateWrite(s.path, body); err != nil {
		return BatchFundStatus{}, err
	}
	s.contract = addr
	return s.statusLocked(), nil
}

func (s *BatchFundStore) statusLocked() BatchFundStatus {
	if s.contract == (common.Address{}) {
		return BatchFundStatus{
			Mode: "serial",
			Hint: "未配置批量补币合约，补 FT / 补 Gas 仍按逐笔转账。",
		}
	}
	return BatchFundStatus{
		Contract: s.contract.Hex(),
		Enabled:  true,
		Mode:     "batch",
		Hint:     "已保存批量补币合约。主号授权 FT 和 DAI 后，多个目标会合并成一笔交易；未授权或只有 1 个目标时自动退回逐笔。",
	}
}

func shouldBatchFund(contract common.Address, approved bool, targets int) bool {
	return contract != (common.Address{}) && approved && targets > 1
}

func sumAmounts(amounts []*big.Int) *big.Int {
	total := big.NewInt(0)
	for _, n := range amounts {
		total.Add(total, nz(n))
	}
	return total
}

func allSameAmount(amounts []*big.Int) bool {
	if len(amounts) == 0 {
		return false
	}
	first := nz(amounts[0])
	for _, n := range amounts[1:] {
		if nz(n).Cmp(first) != 0 {
			return false
		}
	}
	return first.Sign() > 0
}

func encodeAddressArray(addrs []common.Address) []byte {
	out := encodeUint(big.NewInt(int64(len(addrs))))
	for _, a := range addrs {
		out = append(out, encodeAddress(a)...)
	}
	return out
}

func encodeUintArray(vals []*big.Int) []byte {
	out := encodeUint(big.NewInt(int64(len(vals))))
	for _, n := range vals {
		out = append(out, encodeUint(n)...)
	}
	return out
}

func encodeBatchTransferToken(token common.Address, recipients []common.Address, amounts []*big.Int) ([]byte, error) {
	if len(recipients) == 0 || len(recipients) != len(amounts) {
		return nil, fmt.Errorf("批量转账的地址和数量不一致")
	}
	recip := encodeAddressArray(recipients)
	amts := encodeUintArray(amounts)
	// head: token, offset(recipients)=96, offset(amounts)=96+len(recip)
	offRecip := big.NewInt(96)
	offAmts := big.NewInt(int64(96 + len(recip)))
	out := append([]byte{}, selBatchTransferToken...)
	out = append(out, encodeAddress(token)...)
	out = append(out, encodeUint(offRecip)...)
	out = append(out, encodeUint(offAmts)...)
	out = append(out, recip...)
	out = append(out, amts...)
	return out, nil
}

func encodeBatchTransferSameToken(token common.Address, recipients []common.Address, amount *big.Int) ([]byte, error) {
	if len(recipients) == 0 {
		return nil, fmt.Errorf("批量转账没有目标地址")
	}
	if amount == nil || amount.Sign() <= 0 {
		return nil, fmt.Errorf("批量转账数量须大于 0")
	}
	recip := encodeAddressArray(recipients)
	// head: token, offset(recipients)=96, amount
	out := append([]byte{}, selBatchTransferSameToken...)
	out = append(out, encodeAddress(token)...)
	out = append(out, encodeUint(big.NewInt(96))...)
	out = append(out, encodeUint(amount)...)
	out = append(out, recip...)
	return out, nil
}

func encodeBatchTransferSameTokenShort(recipients []common.Address, amount *big.Int) ([]byte, error) {
	if len(recipients) == 0 {
		return nil, fmt.Errorf("批量转账没有目标地址")
	}
	if amount == nil || amount.Sign() <= 0 {
		return nil, fmt.Errorf("批量转账数量须大于 0")
	}
	recip := encodeAddressArray(recipients)
	out := append([]byte{}, selBatchTransferSameTokenShort...)
	out = append(out, encodeUint(big.NewInt(64))...)
	out = append(out, encodeUint(amount)...)
	out = append(out, recip...)
	return out, nil
}

type batchCall struct {
	To    common.Address
	Value *big.Int
	Data  []byte
	Kind  string
}

func buildBatchFundCalls(contract, token common.Address, recipients []common.Address, amounts []*big.Int) ([]batchCall, error) {
	if contract == (common.Address{}) {
		return nil, fmt.Errorf("还没有配置批量补币合约")
	}
	tokenData, err := encodeBatchTransferToken(token, recipients, amounts)
	if err != nil {
		return nil, err
	}
	out := []batchCall{{
		To:    contract,
		Value: big.NewInt(0),
		Data:  tokenData,
		Kind:  "batchTransferToken",
	}}
	if allSameAmount(amounts) {
		same, err := encodeBatchTransferSameToken(token, recipients, amounts[0])
		if err != nil {
			return nil, err
		}
		out = append(out, batchCall{To: contract, Value: big.NewInt(0), Data: same, Kind: "batchTransferSameToken"})
		short, err := encodeBatchTransferSameTokenShort(recipients, amounts[0])
		if err != nil {
			return nil, err
		}
		out = append(out, batchCall{To: contract, Value: big.NewInt(0), Data: short, Kind: "batchTransferSameTokenShort"})
	}
	return out, nil
}

type fundJob struct {
	To     common.Address
	Amount *big.Int
}
