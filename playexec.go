package main

import (
	"context"
	"fmt"
	"math/big"
	"sync"
	"time"

	"github.com/ethereum/go-ethereum/common"
)

type playSeat struct {
	seat      *Seat
	stamina   *big.Int
	hasMaster bool
	inQueue   bool
	internal  *big.Int
	wallet    *big.Int
	allowance *big.Int
	dai       *big.Int
	plan      EntryPlan
	short     *big.Int
	skip      string
}

func (r *Runner) playRounds(ctx context.Context, who []common.Address, rounds int, mode string) {
	played := map[common.Address]int{}
	for round := 1; round <= rounds; round++ {
		if ctx.Err() != nil {
			r.st.Logf("warn", "已停止后续开打")
			return
		}
		r.mu.Lock()
		r.play.Round = round
		r.mu.Unlock()

		snaps := r.snapshotPlaySeats(ctx, who)
		ready := make([]*playSeat, 0, len(snaps))
		for _, snap := range snaps {
			if snap.seat == nil {
				continue
			}
			if played[snap.seat.Address] >= rounds {
				r.st.Logf("", "%s 已达到本轮局数上限，跳过", shortAddr(snap.seat.Address))
				continue
			}
			if snap.skip != "" {
				r.st.Logf("", "%s %s，跳过第 %d 轮", shortAddr(snap.seat.Address), snap.skip, round)
				continue
			}
			ready = append(ready, snap)
		}
		if len(ready) == 0 {
			r.st.Logf("", "第 %d 轮没有可执行账号", round)
			if !r.anyStaminaLeft(snaps, played, rounds) {
				return
			}
			continue
		}

		funded := r.prefundReady(ctx, ready)
		if ctx.Err() != nil {
			r.st.Logf("warn", "已停止：不再发起新的补齐或入场")
			return
		}
		approved := r.approveReady(ctx, funded)
		if ctx.Err() != nil {
			r.st.Logf("warn", "已停止：不再发起新的入场")
			return
		}
		if len(approved) == 0 {
			r.st.Logf("", "第 %d 轮补齐后没有可入场账号", round)
			continue
		}

		indexes := make([]int, len(approved))
		byIndex := map[int]*playSeat{}
		for i, snap := range approved {
			indexes[i] = i
			byIndex[i] = snap
		}
		err := RunEntryWaves(ctx, mode, indexes, playConcurrency, waveHooks{
			Start: func(waveNo int, wave []int) {
				if mode == entryBatch24 {
					r.st.Logf("ok", "第 %d 轮第 %d 波：统一补齐完成，%d 个可执行账号同时发起入场", round, waveNo, len(wave))
					return
				}
				r.st.Logf("ok", "第 %d 轮：统一补齐完成，%d 个可执行账号同时发起入场", round, len(wave))
			},
			Enter: func(ctx context.Context, index int) error {
				snap := byIndex[index]
				if ctx.Err() != nil {
					return ctx.Err()
				}
				if err := r.enterSeat(ctx, snap, round); err != nil {
					r.mu.Lock()
					r.play.Failed++
					r.mu.Unlock()
					r.st.Logf("bad", "%s 第 %d 轮入场失败：%v", shortAddr(snap.seat.Address), round, err)
					return nil
				}
				played[snap.seat.Address]++
				r.mu.Lock()
				r.play.Done++
				r.mu.Unlock()
				return nil
			},
			Wait: func(ctx context.Context, wave []int) error {
				seats := make([]*playSeat, 0, len(wave))
				for _, index := range wave {
					seats = append(seats, byIndex[index])
				}
				r.st.Logf("", "第 %d 轮：等待 %d 个账号结算", round, len(seats))
				return r.waitWave(ctx, seats)
			},
		})
		if err != nil && ctx.Err() != nil {
			r.st.Logf("warn", "已停止后续开打")
			return
		}
		if mode == entryBatch24 {
			r.st.Logf("ok", "第 %d 轮分波入场结束", round)
		}
	}
}

func (r *Runner) anyStaminaLeft(snaps []*playSeat, played map[common.Address]int, rounds int) bool {
	for _, snap := range snaps {
		if snap == nil || snap.seat == nil || snap.stamina == nil {
			continue
		}
		if snap.stamina.Sign() > 0 && played[snap.seat.Address] < rounds {
			return true
		}
	}
	return false
}

func (r *Runner) snapshotPlaySeats(ctx context.Context, who []common.Address) []*playSeat {
	out := make([]*playSeat, len(who))
	indexes := make([]int, len(who))
	for i := range who {
		indexes[i] = i
	}
	_ = runConcurrent(ctx, indexes, snapshotWorkers, func(ctx context.Context, i int) error {
		out[i] = r.readPlaySeat(ctx, who[i])
		return nil
	})
	return out
}

func (r *Runner) readPlaySeat(ctx context.Context, addr common.Address) *playSeat {
	snap := &playSeat{seat: r.ks.Find(addr)}
	if snap.seat == nil {
		snap.skip = "账号未解锁或不存在"
		return snap
	}
	stamina, err := r.chain.CallUint(ctx, addrGame, gameCall(selGetStamina, encodeAddress(addr)))
	if err != nil {
		snap.skip = "读取体力失败"
		return snap
	}
	snap.stamina = stamina
	if stamina.Sign() == 0 {
		snap.skip = "已打满"
		return snap
	}
	inQueue, err := r.chain.CallBool(ctx, addrGame, gameCall(selInQueue, encodeAddress(addr)))
	if err != nil {
		snap.skip = "读取排队状态失败"
		return snap
	}
	snap.inQueue = inQueue
	if inQueue {
		snap.skip = "排队中"
		return snap
	}
	master, err := r.chain.CallAddress(ctx, addrLineage, encodeVerified(selMasterOf, encodeAddress(addr)))
	if err != nil {
		snap.skip = "读取师父失败"
		return snap
	}
	snap.hasMaster = master != (common.Address{})
	if !snap.hasMaster {
		snap.skip = "未拜师"
		return snap
	}
	fee, err := r.chain.CallUint(ctx, addrGame, gameCall(selEntryFee))
	if err != nil || fee == nil || fee.Sign() == 0 {
		fee = entryFeeWei()
	}
	internal, _ := r.chain.CallUint(ctx, addrReward, rewardClaimableCall(addr))
	wallet, _ := r.chain.CallUint(ctx, addrFT, encodeVerified(selBalanceOf, encodeAddress(addr)))
	allowance, _ := r.chain.CallUint(ctx, addrFT, encodeVerified(selAllowance, encodeAddress(addr), encodeAddress(addrGame)))
	dai, _ := r.chain.NativeBalance(ctx, addr)
	snap.internal = nz(internal)
	snap.wallet = nz(wallet)
	snap.allowance = nz(allowance)
	snap.dai = nz(dai)
	snap.plan = PlanEntry(fee, snap.internal, snap.wallet, snap.allowance)
	snap.short = EntryShortfall(fee, snap.internal, snap.wallet)
	return snap
}

func (r *Runner) prefundReady(ctx context.Context, ready []*playSeat) []*playSeat {
	master := r.ks.Master()
	if master == nil {
		r.st.Logf("bad", "还没有主号，无法补齐")
		return nil
	}
	gasNeed := gasCostWei(r.chain.GasFloor(), r.chain.GasPrice())
	out := make([]*playSeat, 0, len(ready))
	gasJobs := make([]fundJob, 0)
	gasSnaps := map[common.Address]*playSeat{}
	opts := r.AutoGas()
	masterDAI := big.NewInt(0)
	if opts.Enabled {
		if bal, err := r.chain.NativeBalance(ctx, master.Address); err == nil {
			masterDAI = bal
		}
	}
	remainDAI := new(big.Int).Set(masterDAI)
	for _, snap := range ready {
		if ctx.Err() != nil {
			r.st.Logf("warn", "已停止：不再发起新的补 Gas")
			return out
		}
		if snap.seat.Address == master.Address || snap.seat.Index == 0 {
			out = append(out, snap)
			continue
		}
		if opts.Enabled && snap.dai.Cmp(gasNeed) < 0 {
			masterTxCost := gasCostWei(r.chain.EstimateDAITransferGas(ctx, master.Address, snap.seat.Address, opts.Target), r.chain.GasPrice())
			plan, err := PlanAutoGas(snap.dai, remainDAI, gasNeed, opts.Target, masterReserveWei(), masterTxCost)
			if err != nil {
				r.st.Logf("bad", "%s 补 Gas 失败，跳过：%v", shortAddr(snap.seat.Address), err)
				continue
			}
			if plan.NeedTopUp {
				gasJobs = append(gasJobs, fundJob{To: snap.seat.Address, Amount: plan.Send})
				gasSnaps[snap.seat.Address] = snap
				remainDAI = new(big.Int).Sub(remainDAI, plan.Send)
				r.st.Logf("auto_fund_gas", "auto_fund_gas %s DAI 不足，主号先补到 %s DAI", shortAddr(snap.seat.Address), formatUnits(plan.Target))
			}
		} else if !opts.Enabled && snap.dai.Cmp(gasNeed) < 0 {
			r.st.Logf("", "%s DAI 不足，跳过", shortAddr(snap.seat.Address))
			continue
		}
		out = append(out, snap)
	}
	if len(gasJobs) > 0 {
		if err := r.dispatchTokenJobs(ctx, master, ContractDAI, gasJobs, func(job fundJob) error {
			rec, err := r.chain.SendDAI(ctx, master, job.To, job.Amount)
			if err != nil {
				return err
			}
			r.st.Logf("auto_fund_gas", "auto_fund_gas %s 已到账 %s DAI，交易 %s", shortAddr(job.To), formatUnits(job.Amount), rec.TxHash.Hex())
			return nil
		}); err != nil {
			r.st.Logf("bad", "开打前自动补 Gas 失败：%v", err)
		}
		kept := out[:0]
		for _, snap := range out {
			if _, need := gasSnaps[snap.seat.Address]; need {
				if dai, err := r.chain.NativeBalance(ctx, snap.seat.Address); err == nil {
					snap.dai = dai
				}
				if snap.dai.Cmp(gasNeed) < 0 {
					r.st.Logf("bad", "%s 补 Gas 后 DAI 仍不足，跳过", shortAddr(snap.seat.Address))
					continue
				}
			}
			kept = append(kept, snap)
		}
		out = kept
	}

	if !r.AutoFundFT() {
		kept := out[:0]
		for _, snap := range out {
			if snap.short.Sign() > 0 && snap.seat.Address != master.Address {
				r.st.Logf("", "%s 钱包 FT 不足，跳过", shortAddr(snap.seat.Address))
				continue
			}
			kept = append(kept, snap)
		}
		return kept
	}

	needs := make([]ftFundNeed, 0, len(out))
	for i, snap := range out {
		short := snap.short
		if snap.seat.Address == master.Address {
			short = big.NewInt(0)
		}
		needs = append(needs, ftFundNeed{Index: i, Short: short})
	}
	masterFT, err := r.chain.CallUint(ctx, addrFT, encodeVerified(selBalanceOf, encodeAddress(master.Address)))
	if err != nil {
		r.st.Logf("bad", "读取主号 FT 失败：%v", err)
		return nil
	}
	plan := PlanSerialFTFund(needs, masterFT)
	funded := map[int]bool{}
	for _, idx := range plan.Fund {
		funded[idx] = true
	}
	ftJobs := make([]fundJob, 0)
	ftSnaps := make([]*playSeat, 0)
	pending := make([]*playSeat, 0, len(plan.Fund))
	for i, snap := range out {
		if ctx.Err() != nil {
			r.st.Logf("warn", "已停止：不再发起新的补 FT")
			return pending
		}
		if !funded[i] {
			r.st.Logf("bad", "%s 主号 FT 不足，未能补 %s FT，跳过", shortAddr(snap.seat.Address), formatUnits(snap.short))
			continue
		}
		if snap.short.Sign() > 0 && snap.seat.Address != master.Address {
			ftJobs = append(ftJobs, fundJob{To: snap.seat.Address, Amount: new(big.Int).Set(snap.short)})
			ftSnaps = append(ftSnaps, snap)
			r.st.Logf("auto_fund_ft", "auto_fund_ft %s 入场 FT 不足，主号补 %s FT", shortAddr(snap.seat.Address), formatUnits(snap.short))
		}
		pending = append(pending, snap)
	}
	if len(ftJobs) > 0 {
		if err := r.dispatchTokenJobs(ctx, master, addrFT, ftJobs, func(job fundJob) error {
			data := encodeVerified(selTransfer, encodeAddress(job.To), encodeUint(job.Amount))
			rec, err := r.chain.SendTx(ctx, master, addrFT, data, nil, 0)
			if err != nil {
				return err
			}
			r.st.Logf("auto_fund_ft", "auto_fund_ft %s 已到账 %s FT，交易 %s", shortAddr(job.To), formatUnits(job.Amount), rec.TxHash.Hex())
			return nil
		}); err != nil {
			r.st.Logf("bad", "开打前自动补 FT 失败：%v", err)
		}
		for _, snap := range ftSnaps {
			if err := r.refreshEntryFT(ctx, snap); err != nil {
				r.st.Logf("bad", "%s 自动补 FT 后读取余额失败：%v", shortAddr(snap.seat.Address), err)
			}
		}
	}
	kept := make([]*playSeat, 0, len(pending))
	for _, snap := range pending {
		if snap.short.Sign() > 0 && snap.seat.Address != master.Address {
			r.st.Logf("bad", "%s 自动补 FT 失败，跳过", shortAddr(snap.seat.Address))
			continue
		}
		kept = append(kept, snap)
	}
	return kept
}

func (r *Runner) transferEntryFT(ctx context.Context, master *Seat, snap *playSeat) error {
	r.st.Logf("auto_fund_ft", "auto_fund_ft %s 入场 FT 不足，主号补 %s FT", shortAddr(snap.seat.Address), formatUnits(snap.short))
	data := encodeVerified(selTransfer, encodeAddress(snap.seat.Address), encodeUint(snap.short))
	rec, err := r.chain.SendTx(ctx, master, addrFT, data, nil, 0)
	if err != nil {
		return err
	}
	r.st.Logf("auto_fund_ft", "auto_fund_ft %s 已到账 %s FT，交易 %s", shortAddr(snap.seat.Address), formatUnits(snap.short), rec.TxHash.Hex())
	return r.refreshEntryFT(ctx, snap)
}

func (r *Runner) refreshEntryFT(ctx context.Context, snap *playSeat) error {
	wallet, err := r.chain.CallUint(ctx, addrFT, encodeVerified(selBalanceOf, encodeAddress(snap.seat.Address)))
	if err != nil {
		return err
	}
	allowance, err := r.chain.CallUint(ctx, addrFT, encodeVerified(selAllowance, encodeAddress(snap.seat.Address), encodeAddress(addrGame)))
	if err != nil {
		return err
	}
	snap.wallet = wallet
	snap.allowance = allowance
	fee := entryFeeWei()
	snap.plan = PlanEntry(fee, snap.internal, snap.wallet, snap.allowance)
	snap.short = EntryShortfall(fee, snap.internal, snap.wallet)
	return nil
}

func (r *Runner) approveReady(ctx context.Context, ready []*playSeat) []*playSeat {
	need := make([]int, 0)
	for i, snap := range ready {
		fee := entryFeeWei()
		snap.plan = PlanEntry(fee, snap.internal, snap.wallet, snap.allowance)
		if !snap.plan.CanPlay {
			r.st.Logf("", "%s %s，跳过", shortAddr(snap.seat.Address), snap.plan.Reason)
			continue
		}
		if snap.plan.NeedApprove {
			need = append(need, i)
		}
	}
	var mu sync.Mutex
	failed := map[int]bool{}
	_ = runConcurrent(ctx, need, playConcurrency, func(ctx context.Context, i int) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		snap := ready[i]
		r.st.Logf("", "%s 授权擂台使用 FT", shortAddr(snap.seat.Address))
		data := encodeVerified(selApprove, encodeAddress(addrGame), encodeUint(maxApproval))
		if _, err := r.chain.SendTx(ctx, snap.seat, addrFT, data, nil, 0); err != nil {
			mu.Lock()
			failed[i] = true
			mu.Unlock()
			r.st.Logf("bad", "%s 授权失败：%v", shortAddr(snap.seat.Address), err)
		}
		return nil
	})
	out := make([]*playSeat, 0, len(ready))
	for i, snap := range ready {
		if failed[i] || !snap.plan.CanPlay {
			continue
		}
		out = append(out, snap)
	}
	return out
}

func (r *Runner) enterSeat(ctx context.Context, snap *playSeat, round int) error {
	fee, err := r.chain.CallUint(ctx, addrGame, gameCall(selEntryFee))
	if err != nil || fee == nil || fee.Sign() == 0 {
		fee = entryFeeWei()
	}
	wallet, err := r.chain.CallUint(ctx, addrFT, encodeVerified(selBalanceOf, encodeAddress(snap.seat.Address)))
	if err != nil {
		return err
	}
	allowance, err := r.chain.CallUint(ctx, addrFT, encodeVerified(selAllowance, encodeAddress(snap.seat.Address), encodeAddress(addrGame)))
	if err != nil {
		return err
	}
	internal, err := r.chain.CallUint(ctx, addrReward, rewardClaimableCall(snap.seat.Address))
	if err != nil {
		return err
	}
	plan := PlanEntry(fee, internal, wallet, allowance)
	if !plan.CanPlay {
		return fmt.Errorf("%s", plan.Reason)
	}
	var data []byte
	if plan.Method == "joinGameWithBalance" {
		data = joinGameWithBalanceCall(plan.UseInternal)
	} else {
		data = gameCall(selJoinGame)
	}
	r.st.Logf("", "第 %d 轮：%s 发起入场", round, shortAddr(snap.seat.Address))
	rec, err := r.chain.SendTx(ctx, snap.seat, addrGame, data, nil, 0)
	if err != nil {
		return err
	}
	r.st.Logf("ok", "%s 已入场，交易 %s", shortAddr(snap.seat.Address), rec.TxHash.Hex())
	return nil
}

func (r *Runner) waitWave(ctx context.Context, seats []*playSeat) error {
	deadline := time.Now().Add(time.Duration(waveSettleWait) * time.Second)
	for {
		if ctx.Err() != nil {
			r.st.Logf("warn", "已停止：已发出的交易会等确认，不再等待后续结算")
			return ctx.Err()
		}
		pending := 0
		for _, snap := range seats {
			inQueue, err := r.chain.CallBool(ctx, addrGame, gameCall(selInQueue, encodeAddress(snap.seat.Address)))
			if err != nil {
				return err
			}
			if inQueue {
				pending++
			}
		}
		if pending == 0 {
			r.st.Logf("ok", "本波 %d 个账号已结算", len(seats))
			return nil
		}
		r.trySettleFullTable(ctx, seats)
		if time.Now().After(deadline) {
			return fmt.Errorf("等待结算超时，仍有 %d 个账号在排队", pending)
		}
		select {
		case <-ctx.Done():
			r.st.Logf("warn", "已停止：已发出的交易会等确认，不再等待后续结算")
			return ctx.Err()
		case <-time.After(2 * time.Second):
		}
	}
}

func (r *Runner) trySettleFullTable(ctx context.Context, seats []*playSeat) {
	waiting, _ := r.chain.CallUint(ctx, addrGame, gameCall(selGetWaitingCount))
	gameID, _ := r.chain.CallUint(ctx, addrGame, gameCall(selCurrentGameID))
	if waiting == nil || waiting.Cmp(big.NewInt(24)) < 0 || gameID == nil || len(seats) == 0 {
		return
	}
	seat := seats[0].seat
	r.st.Logf("", "排队已满 24 人，尝试结算第 %s 局", gameID.String())
	_, _ = r.chain.SendTx(ctx, seat, addrGame, gameCall(selSettleGame, encodeUint(gameID)), nil, 0)
}
