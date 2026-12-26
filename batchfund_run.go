package main

import (
	"context"
	"fmt"
	"math/big"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
)

func (r *Runner) SetBatchFund(store *BatchFundStore) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.batchFund = store
}

func (r *Runner) BatchFund() *BatchFundStore {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.batchFund
}

func (r *Runner) batchContract() common.Address {
	store := r.BatchFund()
	if store == nil {
		return common.Address{}
	}
	return store.Contract()
}

func (r *Runner) tokenAllowance(ctx context.Context, token, owner, spender common.Address) (*big.Int, error) {
	return r.chain.CallUint(ctx, token, encodeVerified(selAllowance, encodeAddress(owner), encodeAddress(spender)))
}

func (r *Runner) batchApproved(ctx context.Context, master common.Address, token common.Address, need *big.Int) bool {
	contract := r.batchContract()
	if contract == (common.Address{}) {
		return false
	}
	allowance, err := r.tokenAllowance(ctx, token, master, contract)
	if err != nil {
		return false
	}
	return nz(allowance).Cmp(nz(need)) >= 0
}

func (r *Runner) sendBatchFund(ctx context.Context, master *Seat, token common.Address, jobs []fundJob) (*types.Receipt, string, error) {
	contract := r.batchContract()
	recipients := make([]common.Address, len(jobs))
	amounts := make([]*big.Int, len(jobs))
	for i, job := range jobs {
		recipients[i] = job.To
		amounts[i] = job.Amount
	}
	calls, err := buildBatchFundCalls(contract, token, recipients, amounts)
	if err != nil {
		return nil, "", err
	}
	var last error
	for _, call := range calls {
		if call.Value != nil && call.Value.Sign() > 0 {
			return nil, "", fmt.Errorf("Native token not supported; use DAI for gas and send via ERC20 transfer")
		}
		rec, err := r.chain.SendTx(ctx, master, call.To, call.Data, call.Value, 0)
		if err == nil {
			return rec, call.Kind, nil
		}
		last = err
		if ctx.Err() != nil {
			return nil, "", ctx.Err()
		}
		if !isCallRevert(err) && !isContractRevert(err) {
			return nil, "", err
		}
	}
	if last == nil {
		last = fmt.Errorf("批量补币合约没有可用的分发方法")
	}
	return nil, "", last
}

func (r *Runner) dispatchTokenJobs(ctx context.Context, master *Seat, token common.Address, jobs []fundJob, serial func(fundJob) error) error {
	if len(jobs) == 0 {
		return nil
	}
	need := big.NewInt(0)
	for _, job := range jobs {
		need.Add(need, nz(job.Amount))
	}
	if shouldBatchFund(r.batchContract(), r.batchApproved(ctx, master.Address, token, need), len(jobs)) {
		rec, kind, err := r.sendBatchFund(ctx, master, token, jobs)
		if err == nil {
			label := "FT"
			if token == ContractDAI {
				label = "DAI"
			}
			r.st.Logf("ok", "一笔补币：已用 %s 向 %d 个地址分发 %s %s，交易 %s", kind, len(jobs), formatUnits(need), label, rec.TxHash.Hex())
			return nil
		}
		r.st.Logf("warn", "一笔补币失败，退回逐笔转账：%v", err)
	}
	for _, job := range jobs {
		if ctx.Err() != nil {
			r.st.Logf("warn", "已停止：当前交易确认后不再发起下一笔")
			return ctx.Err()
		}
		if err := serial(job); err != nil {
			return err
		}
	}
	return nil
}

func (r *Runner) ApproveBatchFund(ctx context.Context) error {
	master := r.ks.Master()
	if master == nil {
		return fmt.Errorf("还没有主号")
	}
	if r.ks.Locked() {
		return fmt.Errorf("请先解锁")
	}
	contract := r.batchContract()
	if contract == (common.Address{}) {
		return fmt.Errorf("请先保存批量补币合约地址")
	}
	tokens := []struct {
		addr  common.Address
		label string
	}{
		{addrFT, "FT"},
		{ContractDAI, "DAI"},
	}
	for _, token := range tokens {
		allowance, err := r.tokenAllowance(ctx, token.addr, master.Address, contract)
		if err != nil {
			return err
		}
		if nz(allowance).Cmp(maxApproval) == 0 || nz(allowance).BitLen() > 200 {
			r.st.Logf("", "主号已授权批量补币合约使用 %s，跳过", token.label)
			continue
		}
		r.st.Logf("", "主号授权批量补币合约使用 %s（Anubis DAI 是 ERC-20，不是原生转账）", token.label)
		data := encodeVerified(selApprove, encodeAddress(contract), encodeUint(maxApproval))
		rec, err := r.chain.SendTx(ctx, master, token.addr, data, nil, 0)
		if err != nil {
			return fmt.Errorf("授权 %s 失败: %w", token.label, err)
		}
		r.st.Logf("ok", "主号已授权 %s，交易 %s", token.label, rec.TxHash.Hex())
	}
	return nil
}
