package main

import (
	"math/big"
	"testing"

	"github.com/ethereum/go-ethereum/rpc"
)

type dataErr struct {
	msg  string
	data string
}

func (e dataErr) Error() string          { return e.msg }
func (e dataErr) ErrorData() interface{} { return e.data }

func TestParseBannerClaimableFromCustomError(t *testing.T) {
	amount := new(big.Int).Mul(big.NewInt(15), new(big.Int).Exp(big.NewInt(10), big.NewInt(17), nil))
	payload := append([]byte{0x23, 0x8a, 0xa3, 0x26}, append(pad32(amount.Bytes()), pad32([]byte{1})...)...)
	err := dataErr{
		msg:  "execution reverted: 0x" + hexEncode(payload),
		data: "0x" + hexEncode(payload),
	}
	got, ok := parseBannerClaimable(nil, err)
	if !ok || got.Cmp(amount) != 0 {
		t.Fatalf("claimable %v ok=%v, want %s", got, ok, amount)
	}

	zero := append([]byte{0x23, 0x8a, 0xa3, 0x26}, append(pad32(nil), pad32(nil)...)...)
	got, ok = parseBannerClaimable(nil, dataErr{msg: "execution reverted", data: "0x" + hexEncode(zero)})
	if !ok || got.Sign() != 0 {
		t.Fatalf("zero claimable %v ok=%v", got, ok)
	}
}

func TestParseBannerClaimableFromErrorMessage(t *testing.T) {
	amount := big.NewInt(4500000000000000000)
	payload := append([]byte{0x23, 0x8a, 0xa3, 0x26}, pad32(amount.Bytes())...)
	got, ok := parseBannerClaimable(nil, errString("execution reverted: 0x"+hexEncode(payload)))
	if !ok || got.Cmp(amount) != 0 {
		t.Fatalf("message parse %v ok=%v", got, ok)
	}
}

func TestParseBannerClaimableUnknown(t *testing.T) {
	if _, ok := parseBannerClaimable(nil, errString("dial tcp: connection refused")); ok {
		t.Fatal("transport error should not look like a claimable amount")
	}
	if _, ok := parseBannerClaimable(nil, dataErr{msg: "execution reverted: Banner: no mining rights to claim", data: "0x"}); ok {
		t.Fatal("plain claim revert should not invent an amount")
	}
}

func TestRevertBytesReadsRPCDataError(t *testing.T) {
	var err error = dataErr{msg: "execution reverted", data: "0x238aa326"}
	if got := revertBytes(err); hexEncode(got) != "238aa326" {
		t.Fatalf("revert bytes %x", got)
	}
	var _ rpc.DataError = dataErr{}
}

func hexEncode(b []byte) string {
	const digits = "0123456789abcdef"
	out := make([]byte, len(b)*2)
	for i, v := range b {
		out[i*2] = digits[v>>4]
		out[i*2+1] = digits[v&0x0f]
	}
	return string(out)
}
