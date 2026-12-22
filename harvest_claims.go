package main

import (
	"context"
	"math/big"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
)

// ftReceivedBy sums FT ERC-20 Transfer amounts credited to recipient.
func ftReceivedBy(rec *types.Receipt, recipient common.Address) *big.Int {
	total := big.NewInt(0)
	if rec == nil {
		return total
	}
	for _, lg := range rec.Logs {
		if lg == nil || lg.Address != addrFT {
			continue
		}
		if len(lg.Topics) < 3 || lg.Topics[0] != erc20TransferTopic {
			continue
		}
		if common.BytesToAddress(lg.Topics[2].Bytes()) != recipient {
			continue
		}
		if len(lg.Data) < 32 {
			continue
		}
		total.Add(total, new(big.Int).SetBytes(lg.Data[:32]))
	}
	return total
}

func claimedOrFallback(rec *types.Receipt, seat common.Address, fallback *big.Int) *big.Int {
	got := ftReceivedBy(rec, seat)
	if got.Sign() > 0 {
		return got
	}
	if fallback == nil {
		return big.NewInt(0)
	}
	return new(big.Int).Set(fallback)
}

func (r *Runner) claimBannerSeat(ctx context.Context, seat *Seat) error {
	ready, err := r.claimCallReady(ctx, seat, addrBanner, bannerClaimCall())
	if err != nil {
		return err
	}
	if !ready {
		r.st.Logf("", "%s 帅旗日赏暂无可领，跳过", shortAddr(seat.Address))
		return nil
	}
	if err := r.ensureMemberGas(ctx, seat); err != nil {
		return err
	}
	rec, err := r.chain.SendTx(ctx, seat, addrBanner, bannerClaimCall(), nil, 0)
	if err != nil {
		return err
	}
	got := ftReceivedBy(rec, seat.Address)
	r.st.Logf("ok", "%s 已领帅旗日赏 %s FT，交易 %s", shortAddr(seat.Address), formatUnits(got), rec.TxHash.Hex())
	return nil
}

func (r *Runner) claimCourtStipendSeat(ctx context.Context, seat *Seat) error {
	out, err := r.chain.CallFrom(ctx, seat.Address, addrCourtStipend, courtStipendClaimCall())
	if err != nil {
		if isContractRevert(err) {
			r.st.Logf("", "%s 御赐封赏暂不可领，跳过", shortAddr(seat.Address))
			return nil
		}
		return err
	}
	amount := big.NewInt(0)
	if len(out) >= 32 {
		n, decErr := decodeUint(out)
		if decErr != nil {
			return decErr
		}
		amount = n
	}
	if amount.Sign() == 0 {
		r.st.Logf("", "%s 没有可领的御赐封赏，跳过", shortAddr(seat.Address))
		return nil
	}
	if err := r.ensureMemberGas(ctx, seat); err != nil {
		return err
	}
	rec, err := r.chain.SendTx(ctx, seat, addrCourtStipend, courtStipendClaimCall(), nil, 0)
	if err != nil {
		return err
	}
	got := claimedOrFallback(rec, seat.Address, amount)
	r.st.Logf("ok", "%s 已领御赐封赏 %s FT，交易 %s", shortAddr(seat.Address), formatUnits(got), rec.TxHash.Hex())
	return nil
}
