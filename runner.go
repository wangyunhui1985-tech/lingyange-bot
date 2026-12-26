package main

import (
	"context"
	"fmt"
	"math/big"
	"strings"
	"sync"
	"time"

	"github.com/ethereum/go-ethereum/common"
)

var maxApproval = new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), 256), big.NewInt(1))

type Runner struct {
	chain *Chain
	ks    *Keystore
	st    *State

	mu           sync.Mutex
	masterFundMu sync.Mutex
	cancel       context.CancelFunc
	play         PlayProgress
	autoGas      AutoGasOpts
	autoFundFT   bool
	batchFund    *BatchFundStore
}

func NewRunner(chain *Chain, ks *Keystore, st *State) *Runner {
	return &Runner{chain: chain, ks: ks, st: st, autoGas: defaultAutoGasOpts(), autoFundFT: true}
}

func (r *Runner) SetAutoFundFT(enabled bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.autoFundFT = enabled
}

func (r *Runner) AutoFundFT() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.autoFundFT
}

func (r *Runner) SetAutoGas(opts AutoGasOpts) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if opts.Target == nil {
		opts.Target = defaultAutoGasOpts().Target
	}
	r.autoGas = opts
}

func (r *Runner) AutoGas() AutoGasOpts {
	r.mu.Lock()
	defer r.mu.Unlock()
	opts := r.autoGas
	if opts.Target != nil {
		opts.Target = new(big.Int).Set(opts.Target)
	}
	return opts
}

func (r *Runner) Progress() PlayProgress {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.play
}

func (r *Runner) beginTask() (context.Context, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.cancel != nil {
		return nil, fmt.Errorf("已经在跑了")
	}
	ctx, cancel := context.WithCancel(context.Background())
	r.cancel = cancel
	r.play.Running = true
	return ctx, nil
}

func (r *Runner) endTask() {
	r.mu.Lock()
	if r.cancel != nil {
		r.cancel()
		r.cancel = nil
	}
	r.play.Running = false
	r.play.Current = ""
	r.mu.Unlock()
}

func (r *Runner) Stop() {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.cancel != nil {
		r.cancel()
	}
}

func (r *Runner) Refresh(ctx context.Context) error {
	ov := r.chain.Overview(ctx)
	rows := r.chain.LoadAccounts(ctx, r.ks.Meta())
	r.st.Set(func(v *View) {
		v.Overview = ov
		v.Rows = rows
		v.Play = r.Progress()
		v.GasPrice = r.chain.GasPrice().String()
		v.GasFloor = r.chain.GasFloor()
		v.Totals = Summarize(rows, ov)
	})
	if ov.RPCError != "" {
		return fmt.Errorf("%s", ov.RPCError)
	}
	return nil
}

func (r *Runner) Preview(ctx context.Context, who []common.Address, autoFundFT bool, entryMode string) ([]map[string]any, map[string]any, error) {
	mode, err := ParseEntryMode(entryMode)
	if err != nil {
		return nil, nil, err
	}
	if err := r.ks.requireLocalAccounts(who); err != nil {
		return nil, nil, err
	}
	fee, err := r.chain.CallUint(ctx, addrGame, gameCall(selEntryFee))
	if err != nil || fee.Sign() == 0 {
		fee = entryFeeWei()
	}
	out := make([]map[string]any, 0, len(who))
	shorts := make([]*big.Int, 0, len(who))
	for _, addr := range who {
		internal, _ := r.chain.CallUint(ctx, addrReward, rewardClaimableCall(addr))
		wallet, _ := r.chain.CallUint(ctx, addrFT, encodeVerified(selBalanceOf, encodeAddress(addr)))
		allowance, _ := r.chain.CallUint(ctx, addrFT, encodeVerified(selAllowance, encodeAddress(addr), encodeAddress(addrGame)))
		stamina, _ := r.chain.CallUint(ctx, addrGame, gameCall(selGetStamina, encodeAddress(addr)))
		inQueue, _ := r.chain.CallBool(ctx, addrGame, gameCall(selInQueue, encodeAddress(addr)))
		eligible, _ := r.chain.CallBool(ctx, addrGame, gameCall(selIsEligible, encodeAddress(addr)))
		master, _ := r.chain.CallAddress(ctx, addrLineage, encodeVerified(selMasterOf, encodeAddress(addr)))
		plan := PlanEntry(fee, internal, wallet, allowance)
		reason := plan.Reason
		can := plan.CanPlay
		short := EntryShortfall(fee, internal, wallet)
		topUp := "0"
		masterSeat := r.ks.MasterMeta()
		isMaster := masterSeat != nil && addr == common.HexToAddress(masterSeat.Address)
		if short.Sign() > 0 && autoFundFT && !isMaster && masterSeat != nil {
			topUp = formatUnits(short)
			masterFT, err := r.chain.CallUint(ctx, addrFT, encodeVerified(selBalanceOf, encodeAddress(common.HexToAddress(masterSeat.Address))))
			if err != nil {
				can = false
				reason = "读取主号 FT 失败"
			} else if masterFT.Cmp(short) < 0 {
				can = false
				reason = masterFTShortfallError(short, masterFT).Error()
			} else {
				can = true
				reason = fmt.Sprintf("钱包 FT 不足，主号将补 %s FT", topUp)
				plan.NeedApprove = plan.WalletDelta.Sign() > 0 && nz(allowance).Cmp(plan.WalletDelta) < 0
			}
		}
		if inQueue {
			can = false
			reason = "已经在排队，等本局结算后再打"
		} else if stamina != nil && stamina.Sign() == 0 {
			can = false
			reason = "今日体力已用完"
		} else if master == (common.Address{}) {
			can = false
			reason = "还没拜师，请先在设置里完成拜师 + 授权"
		} else if !eligible && can {
			reason = reason + "；链上 isEligible 暂为否，开打前会再核对"
		}
		dai, _ := r.chain.NativeBalance(ctx, addr)
		out = append(out, map[string]any{
			"address":     addr.Hex(),
			"canPlay":     can,
			"reason":      reason,
			"method":      plan.Method,
			"useInternal": plan.UseInternalS,
			"walletDelta": plan.WalletDeltaS,
			"topUpFT":     topUp,
			"topUpGas":    "0",
			"needApprove": plan.NeedApprove,
			"stamina":     staminaString(stamina),
			"inQueue":     inQueue,
			"eligible":    eligible,
			"master":      master.Hex(),
			"dai":         formatUnits(dai),
		})
		if can && short.Sign() > 0 && autoFundFT && !isMaster {
			shorts = append(shorts, short)
		} else {
			shorts = append(shorts, big.NewInt(0))
		}
	}
	summary := r.previewSummary(ctx, out, shorts, mode, autoFundFT)
	return out, summary, nil
}

func (r *Runner) previewSummary(ctx context.Context, rows []map[string]any, shorts []*big.Int, mode string, autoFundFT bool) map[string]any {
	master := r.ks.MasterMeta()
	masterFT := big.NewInt(0)
	masterDAI := big.NewInt(0)
	if master != nil {
		addr := common.HexToAddress(master.Address)
		if bal, err := r.chain.CallUint(ctx, addrFT, encodeVerified(selBalanceOf, encodeAddress(addr))); err == nil {
			masterFT = bal
		}
		if bal, err := r.chain.NativeBalance(ctx, addr); err == nil {
			masterDAI = bal
		}
	}
	needs := make([]ftFundNeed, 0)
	for i, row := range rows {
		if row["canPlay"] == true {
			needs = append(needs, ftFundNeed{Index: i, Short: shorts[i]})
		}
	}
	fund := PlanSerialFTFund(needs, masterFT)
	funded := map[int]bool{}
	for _, idx := range fund.Fund {
		funded[idx] = true
	}
	gasNeed := gasCostWei(r.chain.GasFloor(), r.chain.GasPrice())
	gasTotal := big.NewInt(0)
	ftTotal := big.NewInt(0)
	ready := 0
	skipped := 0
	opts := r.AutoGas()
	for i, row := range rows {
		can, _ := row["canPlay"].(bool)
		if can && autoFundFT && shorts[i].Sign() > 0 && !funded[i] {
			row["canPlay"] = false
			row["topUpFT"] = "0"
			row["reason"] = masterFTShortfallError(shorts[i], masterFT).Error()
			can = false
		}
		if can && funded[i] && shorts[i].Sign() > 0 {
			ftTotal.Add(ftTotal, shorts[i])
			row["topUpFT"] = formatUnits(shorts[i])
		}
		if can {
			ready++
			addr := common.HexToAddress(fmt.Sprint(row["address"]))
			isMaster := master != nil && addr == common.HexToAddress(master.Address)
			if !isMaster && opts.Enabled {
				dai, _ := r.chain.NativeBalance(ctx, addr)
				plan, err := PlanAutoGas(dai, masterDAI, gasNeed, opts.Target, masterReserveWei(), DAITransferGasCost(0, r.chain.GasPrice()))
				if err == nil && plan.NeedTopUp {
					row["topUpGas"] = formatUnits(plan.Send)
					gasTotal.Add(gasTotal, plan.Send)
					masterDAI = new(big.Int).Sub(masterDAI, plan.Send)
				}
			}
		} else {
			skipped++
		}
	}
	return map[string]any{
		"entryMode":      mode,
		"entryModeLabel": EntryModeLabel(mode),
		"ready":          ready,
		"skipped":        skipped,
		"topUpFT":        formatUnits(ftTotal),
		"topUpGas":       formatUnits(gasTotal),
		"waves":          SplitEntryWaves(ready, mode),
	}
}

func staminaString(n *big.Int) string {
	if n == nil {
		return "0"
	}
	return n.String()
}

func (r *Runner) StartPlay(who []common.Address, rounds int, gasFloor uint64, entryMode string) error {
	mode, err := ParseEntryMode(entryMode)
	if err != nil {
		return err
	}
	full := wantsFullStamina(rounds)
	if gasFloor > 0 {
		r.chain.SetGasFloor(gasFloor)
	}
	if err := r.ks.requireLocalAccounts(who); err != nil {
		return err
	}
	if r.ks.Locked() {
		return fmt.Errorf("请先解锁")
	}
	ctx, err := r.beginTask()
	if err != nil {
		return err
	}
	r.mu.Lock()
	r.play = PlayProgress{Running: true, Rounds: playRoundLimit(rounds, 0)}
	r.mu.Unlock()

	go func() {
		defer func() {
			r.endTask()
			r.st.Idle()
			_ = r.Refresh(context.Background())
		}()
		limit := playRoundLimit(rounds, 0)
		if full {
			limit = playRoundLimit(rounds, r.maxRemainingStamina(ctx, who))
			r.mu.Lock()
			r.play.Rounds = limit
			r.mu.Unlock()
			if limit < 1 {
				r.st.Logf("ok", "选中账号今日体力已用完")
				return
			}
		}
		r.st.Logf("ok", "%s", playStartLog(len(who), limit, full, EntryModeLabel(mode)))
		if mode != entrySerial {
			r.playRounds(ctx, who, limit, mode)
			r.st.Logf("ok", "本轮开打结束")
			return
		}
		for round := 1; round <= limit; round++ {
			if ctx.Err() != nil {
				r.st.Logf("warn", "已停止后续开打")
				return
			}
			if !r.anyAccountStamina(ctx, who) {
				r.st.Logf("ok", "选中账号今日体力已用完")
				return
			}
			r.mu.Lock()
			r.play.Round = round
			r.mu.Unlock()
			for _, addr := range who {
				if ctx.Err() != nil {
					r.st.Logf("warn", "已停止后续开打")
					return
				}
				r.mu.Lock()
				r.play.Current = addr.Hex()
				r.mu.Unlock()
				if err := r.playOne(ctx, addr, round); err != nil {
					r.mu.Lock()
					r.play.Failed++
					r.mu.Unlock()
					r.st.Logf("bad", "%s 第 %d 局失败：%v", shortAddr(addr), round, err)
					continue
				}
				r.mu.Lock()
				r.play.Done++
				r.mu.Unlock()
			}
		}
		r.st.Logf("ok", "本轮开打结束")
	}()
	return nil
}

func (r *Runner) playOne(ctx context.Context, addr common.Address, round int) error {
	seat := r.ks.Find(addr)
	if seat == nil {
		return fmt.Errorf("账号未解锁或不存在")
	}
	if err := r.waitUntilIdle(ctx, addr); err != nil {
		return err
	}
	stamina, err := r.chain.CallUint(ctx, addrGame, gameCall(selGetStamina, encodeAddress(addr)))
	if err != nil {
		return err
	}
	if stamina.Sign() == 0 {
		r.st.Logf("", "%s 今日体力已用完，跳过第 %d 局", shortAddr(addr), round)
		return nil
	}
	master, err := r.chain.CallAddress(ctx, addrLineage, encodeVerified(selMasterOf, encodeAddress(addr)))
	if err != nil {
		return err
	}
	if master == (common.Address{}) {
		return fmt.Errorf("还没拜师")
	}
	fee, err := r.chain.CallUint(ctx, addrGame, gameCall(selEntryFee))
	if err != nil || fee.Sign() == 0 {
		fee = entryFeeWei()
	}
	internal, err := r.chain.CallUint(ctx, addrReward, rewardClaimableCall(addr))
	if err != nil {
		return err
	}
	wallet, err := r.chain.CallUint(ctx, addrFT, encodeVerified(selBalanceOf, encodeAddress(addr)))
	if err != nil {
		return err
	}
	allowance, err := r.chain.CallUint(ctx, addrFT, encodeVerified(selAllowance, encodeAddress(addr), encodeAddress(addrGame)))
	if err != nil {
		return err
	}
	plan := PlanEntry(fee, internal, wallet, allowance)
	if !plan.CanPlay {
		if err := r.ensureEntryFT(ctx, seat, fee, internal, wallet); err != nil {
			return err
		}
		wallet, err = r.chain.CallUint(ctx, addrFT, encodeVerified(selBalanceOf, encodeAddress(addr)))
		if err != nil {
			return err
		}
		allowance, err = r.chain.CallUint(ctx, addrFT, encodeVerified(selAllowance, encodeAddress(addr), encodeAddress(addrGame)))
		if err != nil {
			return err
		}
		plan = PlanEntry(fee, internal, wallet, allowance)
		if !plan.CanPlay {
			return fmt.Errorf("%s", plan.Reason)
		}
	}
	if plan.NeedApprove {
		r.st.Logf("", "%s 授权擂台使用 FT", shortAddr(addr))
		data := encodeVerified(selApprove, encodeAddress(addrGame), encodeUint(maxApproval))
		if err := r.ensureMemberGas(ctx, seat); err != nil {
			return err
		}
		if _, err := r.chain.SendTx(ctx, seat, addrFT, data, nil, 0); err != nil {
			return fmt.Errorf("授权失败: %w", err)
		}
	}
	var data []byte
	if plan.Method == "joinGameWithBalance" {
		data = joinGameWithBalanceCall(plan.UseInternal)
		r.st.Logf("", "%s 第 %d 局：%s", shortAddr(addr), round, plan.Reason)
	} else {
		data = gameCall(selJoinGame)
		r.st.Logf("", "%s 第 %d 局：钱包支付 %s FT", shortAddr(addr), round, formatUnits(fee))
	}
	if err := r.ensureMemberGas(ctx, seat); err != nil {
		return err
	}
	rec, err := r.chain.SendTx(ctx, seat, addrGame, data, nil, 0)
	if err != nil {
		return err
	}
	r.st.Logf("ok", "%s 已入场，交易 %s", shortAddr(addr), rec.TxHash.Hex())
	if err := r.waitUntilIdle(ctx, addr); err != nil {
		return err
	}
	r.st.Logf("ok", "%s 第 %d 局已结算", shortAddr(addr), round)
	return nil
}

func (r *Runner) waitUntilIdle(ctx context.Context, addr common.Address) error {
	deadline := time.Now().Add(8 * time.Minute)
	for {
		inQueue, err := r.chain.CallBool(ctx, addrGame, gameCall(selInQueue, encodeAddress(addr)))
		if err != nil {
			return err
		}
		if !inQueue {
			return nil
		}
		waiting, _ := r.chain.CallUint(ctx, addrGame, gameCall(selGetWaitingCount))
		gameID, _ := r.chain.CallUint(ctx, addrGame, gameCall(selCurrentGameID))
		if waiting != nil && waiting.Cmp(big.NewInt(24)) >= 0 && gameID != nil {
			if seat := r.ks.Find(addr); seat != nil {
				r.st.Logf("", "排队已满 24 人，尝试结算第 %s 局", gameID.String())
				if err := r.ensureMemberGas(ctx, seat); err == nil {
					_, _ = r.chain.SendTx(ctx, seat, addrGame, gameCall(selSettleGame, encodeUint(gameID)), nil, 0)
				}
			}
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("等待结算超时，账号仍在排队")
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("已停止")
		case <-time.After(2 * time.Second):
		}
	}
}

func (r *Runner) forEach(ctx context.Context, who []common.Address, title string, fn func(context.Context, *Seat) error) error {
	return r.forEachLimit(ctx, who, title, 1, fn)
}

// forEachConcurrent runs independent seats together. Each seat still signs with
// its own key, and one seat's own transactions stay serial inside fn.
func (r *Runner) forEachConcurrent(ctx context.Context, who []common.Address, title string, fn func(context.Context, *Seat) error) error {
	return r.forEachLimit(ctx, who, title, seatOpConcurrency, fn)
}

func (r *Runner) forEachLimit(ctx context.Context, who []common.Address, title string, limit int, fn func(context.Context, *Seat) error) error {
	if r.ks.Locked() {
		return fmt.Errorf("请先解锁")
	}
	if err := r.ks.requireLocalAccounts(who); err != nil {
		return err
	}
	seats := make([]*Seat, len(who))
	for i, addr := range who {
		seat := r.ks.Find(addr)
		if seat == nil {
			return fmt.Errorf("%s 未解锁", shortAddr(addr))
		}
		seats[i] = seat
	}
	indexes := make([]int, len(seats))
	for i := range seats {
		indexes[i] = i
	}
	err := runConcurrent(ctx, indexes, limit, func(ctx context.Context, i int) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		seat := seats[i]
		if err := fn(ctx, seat); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			r.st.Logf("bad", "%s %s 失败：%v", title, shortAddr(seat.Address), err)
		}
		return nil
	})
	if ctx.Err() != nil {
		r.st.Logf("warn", "已停止：当前交易确认后不再发起下一笔")
		return ctx.Err()
	}
	return err
}

func (r *Runner) WithdrawInternal(ctx context.Context, who []common.Address) error {
	return r.forEachConcurrent(ctx, who, "提取内部奖励", r.withdrawSeat)
}

func (r *Runner) ClaimCobuild(ctx context.Context, who []common.Address) error {
	return r.forEachConcurrent(ctx, who, "领共建", r.cobuildSeat)
}

func (r *Runner) ClaimReferral(ctx context.Context, who []common.Address) error {
	return r.forEachConcurrent(ctx, who, "领推荐奖励", r.referralSeat)
}

func (r *Runner) CollectFT(ctx context.Context, who []common.Address) error {
	if r.ks.Master() == nil {
		return fmt.Errorf("还没有主号")
	}
	return r.forEachConcurrent(ctx, who, "归集 FT", r.collectSeat)
}

func (r *Runner) FundGas(ctx context.Context, who []common.Address, each *big.Int) error {
	master := r.ks.Master()
	if master == nil {
		return fmt.Errorf("还没有主号")
	}
	if r.ks.Locked() {
		return fmt.Errorf("请先解锁")
	}
	if each == nil || each.Sign() <= 0 {
		return fmt.Errorf("请填写每人补充的 DAI 数量")
	}
	var members []common.Address
	for _, a := range who {
		if a != master.Address {
			members = append(members, a)
		}
	}
	if len(members) == 0 {
		return fmt.Errorf("请选择要补 Gas 的队员，主号不用给自己转")
	}
	total := new(big.Int).Mul(each, big.NewInt(int64(len(members))))
	bal, err := r.chain.NativeBalance(ctx, master.Address)
	if err != nil {
		return err
	}
	need := new(big.Int).Set(total)
	transferCost := gasCostWei(r.chain.EstimateDAITransferGas(ctx, master.Address, members[0], each), r.chain.GasPrice())
	need.Add(need, new(big.Int).Mul(transferCost, big.NewInt(int64(len(members)))))
	need.Add(need, masterReserveWei())
	if bal.Cmp(need) < 0 {
		return fmt.Errorf("主号 DAI 不足：补完后须保留至少 %s DAI", formatUnits(masterReserveWei()))
	}
	r.st.Logf("", "向 %d 个队员各补 %s DAI", len(members), formatUnits(each))
	jobs := make([]fundJob, 0, len(members))
	for _, addr := range members {
		jobs = append(jobs, fundJob{To: addr, Amount: new(big.Int).Set(each)})
	}
	return r.dispatchTokenJobs(ctx, master, ContractDAI, jobs, func(job fundJob) error {
		rec, err := r.chain.SendDAI(ctx, master, job.To, job.Amount)
		if err != nil {
			return err
		}
		r.st.Logf("ok", "已向 %s 转入 %s DAI，交易 %s", shortAddr(job.To), formatUnits(job.Amount), rec.TxHash.Hex())
		return nil
	})
}

func (r *Runner) FundFT(ctx context.Context, who []common.Address, mode string, amount *big.Int) error {
	master := r.ks.Master()
	if master == nil {
		return fmt.Errorf("还没有主号")
	}
	if r.ks.Locked() {
		return fmt.Errorf("请先解锁")
	}
	if amount == nil || amount.Sign() <= 0 {
		return fmt.Errorf("请填写 FT 数量")
	}
	mode = strings.ToLower(strings.TrimSpace(mode))
	if mode == "" {
		mode = "fixed"
	}
	jobs := make([]fundJob, 0, len(who))
	for _, addr := range who {
		if ctx.Err() != nil {
			r.st.Logf("warn", "已停止：当前交易确认后不再发起下一笔")
			return ctx.Err()
		}
		if addr == master.Address {
			continue
		}
		send := new(big.Int).Set(amount)
		if mode == "topup" {
			bal, err := r.chain.CallUint(ctx, addrFT, encodeVerified(selBalanceOf, encodeAddress(addr)))
			if err != nil {
				return err
			}
			if bal.Cmp(amount) >= 0 {
				r.st.Logf("", "%s 已有 %s FT，无需补足", shortAddr(addr), formatUnits(bal))
				continue
			}
			send = new(big.Int).Sub(amount, bal)
		}
		jobs = append(jobs, fundJob{To: addr, Amount: send})
	}
	return r.dispatchTokenJobs(ctx, master, addrFT, jobs, func(job fundJob) error {
		data := encodeVerified(selTransfer, encodeAddress(job.To), encodeUint(job.Amount))
		rec, err := r.chain.SendTx(ctx, master, addrFT, data, nil, 0)
		if err != nil {
			return err
		}
		r.st.Logf("ok", "已向 %s 转入 %s FT，交易 %s", shortAddr(job.To), formatUnits(job.Amount), rec.TxHash.Hex())
		return nil
	})
}

func (r *Runner) Prepare(ctx context.Context, who []common.Address, customMaster common.Address, plan *SectPlan) error {
	masterSeat := r.ks.Master()
	if masterSeat == nil {
		return fmt.Errorf("还没有主号")
	}
	if plan == nil {
		var err error
		plan, err = ParseSectPlan("fixed", nil, nil)
		if err != nil {
			return err
		}
	}
	return r.forEach(ctx, who, "拜师授权", func(ctx context.Context, seat *Seat) error {
		bound, err := r.chain.CallAddress(ctx, addrLineage, encodeVerified(selMasterOf, encodeAddress(seat.Address)))
		if err != nil {
			return err
		}
		target := customMaster
		if target == (common.Address{}) {
			if seat.Address == masterSeat.Address {
				return fmt.Errorf("主号请填写要拜的师父地址")
			}
			target = masterSeat.Address
		}
		if bound == (common.Address{}) {
			if target == seat.Address {
				return fmt.Errorf("不能拜自己为师")
			}
			heroID, err := plan.Next()
			if err != nil {
				return err
			}
			if raw, err := r.chain.Call(ctx, addrLineage, lineageCanBindCall(seat.Address, heroID, target)); err == nil {
				ok, reason, decErr := decodeBoolString(raw)
				if decErr == nil && !ok {
					if reason == "" {
						reason = "当前不能拜师"
					}
					return fmt.Errorf("%s", reason)
				}
			}
			r.st.Logf("", "%s 用本席位私钥拜师 %s，门派 %s（不改 EIP-7702）", shortAddr(seat.Address), target.Hex(), SectLabel(int(heroID)))
			if err := r.ensureMemberGas(ctx, seat); err != nil {
				return err
			}
			rec, err := r.chain.SendTx(ctx, seat, addrLineage, lineageBindCall(heroID, target), nil, 0)
			if err != nil {
				return fmt.Errorf("拜师失败: %w", err)
			}
			r.st.Logf("ok", "%s 拜师完成，门派 %s，交易 %s", shortAddr(seat.Address), SectLabel(int(heroID)), rec.TxHash.Hex())
		} else {
			sectText := "已绑定门派"
			if raw, err := r.chain.CallUint(ctx, addrLineage, lineageSectCall(seat.Address)); err == nil && raw != nil {
				sectText = SectLabel(int(raw.Uint64()))
			}
			r.st.Logf("", "%s 已拜师 %s，门派 %s，跳过绑定", shortAddr(seat.Address), bound.Hex(), sectText)
		}
		allowance, err := r.chain.CallUint(ctx, addrFT, encodeVerified(selAllowance, encodeAddress(seat.Address), encodeAddress(addrGame)))
		if err != nil {
			return err
		}
		need, _ := r.chain.CallUint(ctx, addrGame, gameCall(selEntryFee))
		if need == nil || need.Sign() == 0 {
			need = entryFeeWei()
		}
		if allowance.Cmp(need) < 0 {
			r.st.Logf("", "%s 授权擂台使用 FT", shortAddr(seat.Address))
			data := encodeVerified(selApprove, encodeAddress(addrGame), encodeUint(maxApproval))
			if err := r.ensureMemberGas(ctx, seat); err != nil {
				return err
			}
			rec, err := r.chain.SendTx(ctx, seat, addrFT, data, nil, 0)
			if err != nil {
				return fmt.Errorf("授权失败: %w", err)
			}
			r.st.Logf("ok", "%s 已授权 FT，交易 %s", shortAddr(seat.Address), rec.TxHash.Hex())
		} else {
			r.st.Logf("", "%s 已授权，跳过", shortAddr(seat.Address))
		}
		r.st.Logf("ok", "%s 拜师授权完成", shortAddr(seat.Address))
		return nil
	})
}

func (r *Runner) ensureEntryFT(ctx context.Context, seat *Seat, fee, internal, wallet *big.Int) error {
	short := EntryShortfall(fee, internal, wallet)
	if short.Sign() <= 0 {
		return nil
	}
	if !r.AutoFundFT() {
		return fmt.Errorf("%s", PlanEntry(fee, internal, wallet, big.NewInt(0)).Reason)
	}
	master := r.ks.Master()
	if master == nil {
		return fmt.Errorf("还没有主号")
	}
	if seat.Address == master.Address {
		return fmt.Errorf("%s", PlanEntry(fee, internal, wallet, big.NewInt(0)).Reason)
	}
	masterFT, err := r.chain.CallUint(ctx, addrFT, encodeVerified(selBalanceOf, encodeAddress(master.Address)))
	if err != nil {
		return err
	}
	if masterFT.Cmp(short) < 0 {
		return masterFTShortfallError(short, masterFT)
	}
	r.st.Logf("auto_fund_ft", "auto_fund_ft %s 入场 FT 不足，主号补 %s FT", shortAddr(seat.Address), formatUnits(short))
	data := encodeVerified(selTransfer, encodeAddress(seat.Address), encodeUint(short))
	rec, err := r.chain.SendTx(ctx, master, addrFT, data, nil, 0)
	if err != nil {
		return fmt.Errorf("自动补 FT 失败: %w", err)
	}
	r.st.Logf("auto_fund_ft", "auto_fund_ft %s 已到账 %s FT，交易 %s", shortAddr(seat.Address), formatUnits(short), rec.TxHash.Hex())
	return nil
}

func (r *Runner) ensureMemberGas(ctx context.Context, seat *Seat) error {
	opts := r.AutoGas()
	if !opts.Enabled || seat == nil {
		return nil
	}
	master := r.ks.Master()
	if master == nil {
		return fmt.Errorf("还没有主号")
	}
	if seat.Address == master.Address {
		return nil
	}
	// Master-funded top-ups share one nonce, so concurrent seats take turns here.
	r.masterFundMu.Lock()
	defer r.masterFundMu.Unlock()
	memberBal, err := r.chain.NativeBalance(ctx, seat.Address)
	if err != nil {
		return err
	}
	masterBal, err := r.chain.NativeBalance(ctx, master.Address)
	if err != nil {
		return err
	}
	gasNeed := gasCostWei(r.chain.GasFloor(), r.chain.GasPrice())
	masterTxCost := gasCostWei(r.chain.EstimateDAITransferGas(ctx, master.Address, seat.Address, opts.Target), r.chain.GasPrice())
	plan, err := PlanAutoGas(memberBal, masterBal, gasNeed, opts.Target, masterReserveWei(), masterTxCost)
	if err != nil {
		return err
	}
	if !plan.NeedTopUp {
		return nil
	}
	r.st.Logf("auto_fund_gas", "auto_fund_gas %s DAI 不足，主号先补到 %s DAI", shortAddr(seat.Address), formatUnits(plan.Target))
	rec, err := r.chain.SendDAI(ctx, master, seat.Address, plan.Send)
	if err != nil {
		return fmt.Errorf("自动补 Gas 失败: %w", err)
	}
	r.st.Logf("auto_fund_gas", "auto_fund_gas %s 已到账 %s DAI，交易 %s", shortAddr(seat.Address), formatUnits(plan.Send), rec.TxHash.Hex())
	return nil
}

func (r *Runner) ClaimStipend(ctx context.Context, who []common.Address) error {
	return r.forEachConcurrent(ctx, who, "领取活跃津贴", func(ctx context.Context, seat *Seat) error {
		return r.claimStipendSeat(ctx, seat)
	})
}

func (r *Runner) claimStipendSeat(ctx context.Context, seat *Seat) error {
	bal, err := r.chain.CallUint(ctx, addrState, statePendingCall(seat.Address))
	if err != nil {
		return err
	}
	if bal.Sign() == 0 {
		r.st.Logf("", "%s 没有可领的 StateLedger 奖励，跳过", shortAddr(seat.Address))
		return nil
	}
	ready, err := r.claimCallReady(ctx, seat, addrState, stipendClaimCall())
	if err != nil {
		return err
	}
	if !ready {
		r.st.Logf("", "%s 活跃津贴暂无可领（未到结算期），跳过", shortAddr(seat.Address))
		return nil
	}
	if err := r.ensureMemberGas(ctx, seat); err != nil {
		return err
	}
	rec, err := r.chain.SendTx(ctx, seat, addrState, stipendClaimCall(), nil, 0)
	if err != nil {
		return err
	}
	r.st.Logf("ok", "%s 已领 StateLedger 奖励 %s，交易 %s", shortAddr(seat.Address), formatUnits(bal), rec.TxHash.Hex())
	return nil
}

// claimCallReady dry-runs the claim with eth_call. A contract revert means the
// view amount is not claimable yet, so the caller should skip without sending.
func (r *Runner) claimCallReady(ctx context.Context, seat *Seat, to common.Address, data []byte) (bool, error) {
	_, err := r.chain.CallFrom(ctx, seat.Address, to, data)
	if err == nil {
		return true, nil
	}
	if isContractRevert(err) {
		return false, nil
	}
	return false, err
}

func (r *Runner) HarvestAndCollect(ctx context.Context, who []common.Address) error {
	return r.forEachConcurrent(ctx, who, "领取并归集", func(ctx context.Context, seat *Seat) error {
		steps := []func() error{
			func() error { return r.withdrawSeat(ctx, seat) },
			func() error { return r.cobuildSeat(ctx, seat) },
			func() error { return r.referralSeat(ctx, seat) },
			func() error { return r.claimStipendSeat(ctx, seat) },
			func() error { return r.claimBannerSeat(ctx, seat) },
			func() error { return r.claimCourtStipendSeat(ctx, seat) },
			func() error { return r.collectSeat(ctx, seat) },
		}
		var first error
		for _, step := range steps {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if err := step(); err != nil {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				r.st.Logf("bad", "%s 领取步骤失败：%v", shortAddr(seat.Address), err)
				if first == nil {
					first = err
				}
			}
		}
		return first
	})
}

func (r *Runner) withdrawSeat(ctx context.Context, seat *Seat) error {
	bal, err := r.chain.CallUint(ctx, addrReward, rewardClaimableCall(seat.Address))
	if err != nil {
		return err
	}
	if bal.Sign() == 0 {
		r.st.Logf("", "%s 没有可提取的内部奖励，跳过", shortAddr(seat.Address))
		return nil
	}
	ready, err := r.claimCallReady(ctx, seat, addrReward, rewardWithdrawCall())
	if err != nil {
		return err
	}
	if !ready {
		r.st.Logf("", "%s 内部奖励暂不可提取，跳过", shortAddr(seat.Address))
		return nil
	}
	if err := r.ensureMemberGas(ctx, seat); err != nil {
		return err
	}
	rec, err := r.chain.SendTx(ctx, seat, addrReward, rewardWithdrawCall(), nil, 0)
	if err != nil {
		return err
	}
	r.st.Logf("ok", "%s 已提取内部奖励 %s FT，交易 %s", shortAddr(seat.Address), formatUnits(bal), rec.TxHash.Hex())
	return nil
}

func (r *Runner) cobuildSeat(ctx context.Context, seat *Seat) error {
	bal, err := r.chain.CallUint(ctx, addrCobuild, encodeVerified(selCobuildClaimable, encodeAddress(seat.Address)))
	if err != nil {
		return err
	}
	if bal.Sign() == 0 {
		r.st.Logf("", "%s 没有可领的共建释放，跳过", shortAddr(seat.Address))
		return nil
	}
	ready, err := r.claimCallReady(ctx, seat, addrCobuild, encodeVerified(selCobuildClaim))
	if err != nil {
		return err
	}
	if !ready {
		r.st.Logf("", "%s 共建释放暂无可领，跳过", shortAddr(seat.Address))
		return nil
	}
	if err := r.ensureMemberGas(ctx, seat); err != nil {
		return err
	}
	rec, err := r.chain.SendTx(ctx, seat, addrCobuild, encodeVerified(selCobuildClaim), nil, 0)
	if err != nil {
		return err
	}
	r.st.Logf("ok", "%s 已领共建 %s，交易 %s", shortAddr(seat.Address), formatUnits(bal), rec.TxHash.Hex())
	return nil
}

func (r *Runner) referralSeat(ctx context.Context, seat *Seat) error {
	bal, err := r.chain.CallUint(ctx, addrReferral, referralClaimableCall(seat.Address))
	if err != nil {
		return err
	}
	if bal.Sign() == 0 {
		r.st.Logf("", "%s 没有可领的推荐奖励，跳过", shortAddr(seat.Address))
		return nil
	}
	ready, err := r.claimCallReady(ctx, seat, addrReferral, referralClaimCall())
	if err != nil {
		return err
	}
	if !ready {
		r.st.Logf("", "%s 推荐奖励暂无可领，跳过", shortAddr(seat.Address))
		return nil
	}
	if err := r.ensureMemberGas(ctx, seat); err != nil {
		return err
	}
	rec, err := r.chain.SendTx(ctx, seat, addrReferral, referralClaimCall(), nil, 0)
	if err != nil {
		return err
	}
	r.st.Logf("ok", "%s 已领推荐奖励 %s，交易 %s", shortAddr(seat.Address), formatUnits(bal), rec.TxHash.Hex())
	return nil
}

func (r *Runner) collectSeat(ctx context.Context, seat *Seat) error {
	master := r.ks.Master()
	if master == nil {
		return fmt.Errorf("还没有主号")
	}
	if seat.Address == master.Address {
		r.st.Logf("", "主号无需归集给自己，跳过")
		return nil
	}
	bal, err := r.chain.CallUint(ctx, addrFT, encodeVerified(selBalanceOf, encodeAddress(seat.Address)))
	if err != nil {
		return err
	}
	if bal.Sign() == 0 {
		r.st.Logf("", "%s 钱包 FT 为 0，跳过", shortAddr(seat.Address))
		return nil
	}
	data := encodeVerified(selTransfer, encodeAddress(master.Address), encodeUint(bal))
	if err := r.ensureMemberGas(ctx, seat); err != nil {
		return err
	}
	rec, err := r.chain.SendTx(ctx, seat, addrFT, data, nil, 0)
	if err != nil {
		return err
	}
	r.st.Logf("ok", "%s 已归集 %s FT 到主号，交易 %s", shortAddr(seat.Address), formatUnits(bal), rec.TxHash.Hex())
	return nil
}

func (r *Runner) SweepGas(ctx context.Context, who []common.Address, keep *big.Int, sweepAll bool) error {
	master := r.ks.Master()
	if master == nil {
		return fmt.Errorf("还没有主号")
	}
	if sweepAll {
		keep = big.NewInt(0)
	}
	if keep == nil {
		keep = big.NewInt(0)
	}
	return r.forEachConcurrent(ctx, who, "回收多余 Gas", func(ctx context.Context, seat *Seat) error {
		if seat.Address == master.Address {
			r.st.Logf("", "主号 DAI 留在主号，跳过回收")
			return nil
		}
		bal, err := r.chain.NativeBalance(ctx, seat.Address)
		if err != nil {
			return err
		}
		gasLimit := r.chain.EstimateDAITransferGas(ctx, seat.Address, master.Address, big.NewInt(1))
		gasCost := gasCostWei(gasLimit, r.chain.GasPrice())
		send, ok := PlanSweep(bal, keep, gasCost)
		if !ok {
			r.st.Logf("", "%s DAI %s 扣掉保留额和本笔 ERC-20 转账 Gas 后没有可回收余额，跳过", shortAddr(seat.Address), formatUnits(bal))
			return nil
		}
		rec, err := r.chain.SendDAI(ctx, seat, master.Address, send)
		if err != nil {
			return err
		}
		r.st.Logf("ok", "%s 已回收 %s DAI 到主号，交易 %s", shortAddr(seat.Address), formatUnits(send), rec.TxHash.Hex())
		return nil
	})
}

func parseHexAddr(s string) (common.Address, error) {
	s = strings.TrimSpace(s)
	if !common.IsHexAddress(s) {
		return common.Address{}, fmt.Errorf("%q 不是合法地址", s)
	}
	a := common.HexToAddress(s)
	if a == (common.Address{}) {
		return common.Address{}, fmt.Errorf("地址不能是零地址")
	}
	return a, nil
}
