package main

import (
	"context"
	"fmt"
	"math/big"
	"sync"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/rpc"
)

func (c *Chain) Overview(ctx context.Context) ChainOverview {
	ov := ChainOverview{}
	block, err := c.BlockNumber(ctx)
	if err != nil {
		ov.RPCError = err.Error()
		return ov
	}
	ov.Block = block
	if v, err := c.CallBool(ctx, addrGame, gameCall(selPaused)); err == nil {
		ov.Paused = v
	}
	if v, err := c.CallUint(ctx, addrGame, gameCall(selEntryFee)); err == nil {
		ov.EntryFee = formatUnits(v)
	}
	if v, err := c.CallUint(ctx, addrGame, gameCall(selActivityCap)); err == nil {
		ov.ActivityCap = v.String()
	}
	if v, err := c.CallUint(ctx, addrGame, gameCall(selGetWaitingCount)); err == nil {
		ov.Waiting = v.String()
	}
	if v, err := c.CallUint(ctx, addrGame, gameCall(selCurrentGameID)); err == nil {
		ov.CurrentGame = v.String()
	}
	if v, err := c.CallUint(ctx, addrGame, gameCall(selTotalGamesPlayed)); err == nil {
		ov.TotalGames = v.String()
	}
	return ov
}

func (c *Chain) LoadAccounts(ctx context.Context, seats []VaultMeta) []AccountView {
	day, dayOK := c.bannerDay(ctx)
	baseCap := c.baseActivityCap(ctx)
	rows := make([]AccountView, len(seats))
	var wg sync.WaitGroup
	sem := make(chan struct{}, 8)
	for i, seat := range seats {
		wg.Add(1)
		go func(i int, seat VaultMeta) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			rows[i] = c.loadAccount(ctx, seat, day, dayOK, baseCap)
		}(i, seat)
	}
	wg.Wait()
	return rows
}

func (c *Chain) baseActivityCap(ctx context.Context) int {
	if v, err := c.CallUint(ctx, addrGame, gameCall(selActivityCap)); err == nil && v != nil && v.IsInt64() && v.Int64() > 0 {
		return int(v.Int64())
	}
	return activityCap
}

func (c *Chain) bannerDay(ctx context.Context) (uint64, bool) {
	ts, err := c.BlockTimestamp(ctx)
	if err != nil {
		return 0, false
	}
	genesisDay := uint64(fallbackGenesisDay)
	if v, err := c.CallUint(ctx, addrGame, gameCall(selArenaGenesisDay)); err == nil && v.IsUint64() {
		genesisDay = v.Uint64()
	} else if v, err := c.CallUint(ctx, addrGame, gameCall(selArenaGenesisTime)); err == nil && v.IsUint64() {
		genesisDay = v.Uint64() / secondsPerDay
	}
	return RelativeBannerDay(ts, genesisDay), true
}

func (c *Chain) loadAccount(ctx context.Context, seat VaultMeta, day uint64, dayOK bool, baseCap int) AccountView {
	row := AccountView{
		Index:   seat.Index,
		Kind:    seat.Kind,
		Label:   seat.Label,
		Address: seat.Address,
		Source:  seat.Source,
	}
	addr := common.HexToAddress(seat.Address)
	dai, err := c.NativeBalance(ctx, addr)
	if err != nil {
		row.Error = err.Error()
		return row
	}
	row.daiExact = formatUnits(dai)
	row.DAI = formatUnitsPlaces(dai, 3)

	type item struct {
		to   common.Address
		data []byte
	}
	calls := []item{
		{addrFT, encodeVerified(selBalanceOf, encodeAddress(addr))},
		{addrFT, encodeVerified(selAllowance, encodeAddress(addr), encodeAddress(addrGame))},
		{addrReward, rewardClaimableCall(addr)},
		{addrGame, gameCall(selGetStamina, encodeAddress(addr))},
		{addrGame, gameCall(selInQueue, encodeAddress(addr))},
		{addrGame, gameCall(selIsEligible, encodeAddress(addr))},
		{addrGame, gameCall(selHasJoined, encodeAddress(addr))},
		{addrGame, gameCall(selPlayers, encodeAddress(addr))},
		{addrLineage, encodeVerified(selMasterOf, encodeAddress(addr))},
		{addrCobuild, encodeVerified(selCobuildTotal, encodeAddress(addr))},
		{addrCobuild, encodeVerified(selCobuildClaimed, encodeAddress(addr))},
		{addrCobuild, encodeVerified(selCobuildClaimable, encodeAddress(addr))},
		{addrReferral, referralClaimableCall(addr)},
		{addrState, statePendingCall(addr)},
		{addrLineage, lineageSectCall(addr)},
		{addrBanner, encodeVerified(selBannerCount, encodeAddress(addr))},
		{addrBanner, encodeVerified(selBannerToday, encodeAddress(addr), encodeUint(new(big.Int).SetUint64(day)))},
		{addrBanner, encodeVerified(selBannerGamesDay, encodeAddress(addr), encodeUint(new(big.Int).SetUint64(day)))},
	}
	results := make([]hexutil.Bytes, len(calls))
	reqs := make([]rpc.BatchElem, len(calls))
	for i, call := range calls {
		reqs[i] = rpc.BatchElem{
			Method: "eth_call",
			Args: []any{map[string]any{
				"to":   call.to,
				"data": hexutil.Bytes(call.data),
			}, "latest"},
			Result: &results[i],
		}
	}
	if err := c.CallBatch(ctx, reqs); err != nil {
		row.Error = err.Error()
		return row
	}
	uintAt := func(i int) *big.Int {
		if reqs[i].Error != nil || len(results[i]) < 32 {
			return big.NewInt(0)
		}
		n, err := decodeUint(results[i])
		if err != nil {
			return big.NewInt(0)
		}
		return n
	}
	boolAt := func(i int) bool {
		return uintAt(i).Sign() != 0
	}
	row.FT = formatUnits(uintAt(0))
	row.Allowance = formatUnits(uintAt(1))
	row.Internal = formatUnits(uintAt(2))
	row.Stamina = uintAt(3).String()
	row.InQueue = boolAt(4)
	stamina := int(uintAt(3).Uint64())
	gamesPlayed := 0
	gamesOK := false
	if dayOK && reqs[17].Error == nil {
		gamesPlayed = int(uintAt(17).Uint64())
		gamesOK = true
	}
	played, cap := dailyRounds(stamina, gamesPlayed, gamesOK, baseCap)
	row.Rounds = fmt.Sprintf("%d/%d", played, cap)
	row.Status = accountStatus(played, cap, uintAt(3).Sign() == 0, row.InQueue)
	if reqs[15].Error == nil {
		row.Banners = uintAt(15).String()
	} else {
		row.Banners = "—"
	}
	if dayOK && reqs[16].Error == nil {
		row.NewBanners = uintAt(16).String()
	} else {
		row.NewBanners = "—"
	}
	row.Eligible = boolAt(5)
	row.HasJoined = boolAt(6)
	if reqs[7].Error == nil {
		if a, b, err := decodeTwoUint(results[7]); err == nil {
			row.Games = a.String() + "/" + b.String()
		}
	}
	if reqs[8].Error == nil {
		if master, err := decodeAddress(results[8]); err == nil && master != (common.Address{}) {
			row.Master = master.Hex()
		}
	}
	row.CobuildTotal = formatUnits(uintAt(9))
	row.CobuildClaimed = formatUnits(uintAt(10))
	row.Cobuildable = formatUnits(uintAt(11))
	row.Referral = formatUnits(uintAt(12))
	row.Stipend = formatUnits(uintAt(13))
	if n, ok := c.bannerDailyClaimable(ctx, addr); ok {
		row.BannerReward = formatUnits(n)
	} else {
		row.BannerReward = "—"
	}
	if n, ok := c.courtStipendClaimable(ctx, addr); ok {
		row.CourtStipend = formatUnits(n)
	} else {
		row.CourtStipend = "—"
	}
	if row.Master != "" {
		hero := uintAt(14)
		row.HeroID = hero.String()
		if hero.IsUint64() && hero.Uint64() <= uint64(maxHeroID) {
			row.HeroName = sectNames[hero.Uint64()]
		}
	}
	return row
}

func parseAmountOrZero(s string) *big.Int {
	n, err := parseUnitsAllowZero(s)
	if err != nil {
		return big.NewInt(0)
	}
	return n
}

func parseUnitsAllowZero(input string) (*big.Int, error) {
	s := trimAmount(input)
	if s == "" || s == "0" || s == "0.0" {
		return big.NewInt(0), nil
	}
	return parseUnits(s)
}
