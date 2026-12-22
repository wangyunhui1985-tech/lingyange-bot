package main

import (
	"context"
	"encoding/hex"
	"errors"
	"math/big"
	"strings"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/rpc"
)

func revertBytes(err error) []byte {
	if err == nil {
		return nil
	}
	var de rpc.DataError
	if errors.As(err, &de) {
		switch v := de.ErrorData().(type) {
		case string:
			if b, decErr := hexutil.Decode(v); decErr == nil {
				return b
			}
		case []byte:
			return v
		}
	}
	msg := err.Error()
	idx := strings.Index(msg, "0x")
	if idx < 0 {
		return nil
	}
	hexPart := msg[idx+2:]
	end := 0
	for end < len(hexPart) {
		c := hexPart[end]
		if (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F') {
			end++
			continue
		}
		break
	}
	if end%2 == 1 {
		end--
	}
	if end < 8 {
		return nil
	}
	b, decErr := hex.DecodeString(hexPart[:end])
	if decErr != nil {
		return nil
	}
	return b
}

// parseBannerClaimable reads the FT amount from BannerLedger 0x638ff252.
// The method reports the amount in custom-error data rather than a normal return.
func parseBannerClaimable(result []byte, err error) (*big.Int, bool) {
	if err == nil {
		if n, ok := bannerAmountFromPayload(result); ok {
			return n, true
		}
		if len(result) >= 32 {
			return new(big.Int).SetBytes(result[:32]), true
		}
	}
	if n, ok := bannerAmountFromPayload(revertBytes(err)); ok {
		return n, true
	}
	return nil, false
}

func bannerAmountFromPayload(data []byte) (*big.Int, bool) {
	if len(data) >= 36 && data[0] == bannerClaimableError[0] && data[1] == bannerClaimableError[1] && data[2] == bannerClaimableError[2] && data[3] == bannerClaimableError[3] {
		return new(big.Int).SetBytes(data[4:36]), true
	}
	return nil, false
}

func (c *Chain) bannerDailyClaimable(ctx context.Context, addr common.Address) (*big.Int, bool) {
	out, err := c.Call(ctx, addrBanner, bannerClaimableCall(addr))
	if n, ok := parseBannerClaimable(out, err); ok {
		return n, true
	}
	_, claimErr := c.CallFrom(ctx, addr, addrBanner, bannerClaimCall())
	if claimErr == nil {
		return big.NewInt(0), false
	}
	if isContractRevert(claimErr) {
		return big.NewInt(0), true
	}
	return big.NewInt(0), false
}

func (c *Chain) courtStipendClaimable(ctx context.Context, addr common.Address) (*big.Int, bool) {
	out, err := c.CallFrom(ctx, addr, addrCourtStipend, courtStipendClaimCall())
	if err != nil {
		if isContractRevert(err) {
			return big.NewInt(0), true
		}
		return big.NewInt(0), false
	}
	if len(out) < 32 {
		return big.NewInt(0), true
	}
	n, decErr := decodeUint(out)
	if decErr != nil {
		return big.NewInt(0), false
	}
	return n, true
}
