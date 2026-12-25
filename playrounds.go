package main

import (
	"context"
	"fmt"
	"math/big"

	"github.com/ethereum/go-ethereum/common"
)

// fullStaminaRounds is the API/UI value that means "play remaining on-chain stamina".
const fullStaminaRounds = 0

func wantsFullStamina(rounds int) bool {
	return rounds <= fullStaminaRounds
}

// playRoundLimit is the per-account loop bound for one run.
// Full-stamina mode uses the highest remaining on-chain stamina in the selection.
// A custom count is used as-is, including values above the base 12-round cap.
func playRoundLimit(requested, maxRemainingStamina int) int {
	if wantsFullStamina(requested) {
		if maxRemainingStamina < 0 {
			return 0
		}
		return maxRemainingStamina
	}
	return requested
}

func playStartLog(seats, rounds int, full bool, modeLabel string) string {
	if full {
		return fmt.Sprintf("开始每日开打：%d 个账号，按链上剩余体力打满，入场方式 %s", seats, modeLabel)
	}
	return fmt.Sprintf("开始每日开打：%d 个账号，每号最多 %d 局，入场方式 %s", seats, rounds, modeLabel)
}

func staminaInt(n *big.Int) int {
	if n == nil || n.Sign() <= 0 {
		return 0
	}
	if n.IsInt64() {
		v := n.Int64()
		maxInt := int64(^uint(0) >> 1)
		if v > maxInt {
			return int(maxInt)
		}
		return int(v)
	}
	return int(^uint(0) >> 1)
}

func (r *Runner) maxRemainingStamina(ctx context.Context, who []common.Address) int {
	max := 0
	for _, addr := range who {
		if ctx.Err() != nil {
			return max
		}
		stamina, err := r.chain.CallUint(ctx, addrGame, gameCall(selGetStamina, encodeAddress(addr)))
		if err != nil {
			continue
		}
		if n := staminaInt(stamina); n > max {
			max = n
		}
	}
	return max
}

func (r *Runner) anyAccountStamina(ctx context.Context, who []common.Address) bool {
	for _, addr := range who {
		if ctx.Err() != nil {
			return false
		}
		stamina, err := r.chain.CallUint(ctx, addrGame, gameCall(selGetStamina, encodeAddress(addr)))
		if err != nil {
			return true
		}
		if stamina != nil && stamina.Sign() > 0 {
			return true
		}
	}
	return false
}
