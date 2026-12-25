package main

import (
	"strconv"
	"strings"
)

const (
	selBannerCountOf     = "90a52645"
	selObtainedBannerDay = "846a358e"
	selGamesPlayedDay    = "12a73002"
	selGenesisTime       = "42c6498a"
	selGenesisUtcDay     = "2231f19d"
	selBannerLedger      = "dc7a36b7"
	secondsPerDay        = 86400
	fallbackGenesisDay   = 20806
)

// RelativeBannerDay is floor(blockTimestamp/86400) - genesisUtcDay.
// BannerLedger day arguments are this relative day, not the absolute UTC day.
func RelativeBannerDay(blockTimestamp, genesisUtcDay uint64) uint64 {
	day := blockTimestamp / secondsPerDay
	if day < genesisUtcDay {
		return 0
	}
	return day - genesisUtcDay
}

func accountStatus(played, cap int, staminaZero, inQueue bool) string {
	if cap < 1 {
		cap = activityCap
	}
	if played >= cap || staminaZero {
		return "打满"
	}
	if inQueue {
		return "排队中"
	}
	return "空闲"
}

// dailyRounds reports today's played count and the account's actual daily cap.
// Remaining stamina can exceed the base ACTIVITY_CAP when the seat holds 帅旗,
// so the cap is games already played plus leftover on-chain stamina.
func dailyRounds(stamina, gamesPlayed int, gamesOK bool, baseCap int) (played, cap int) {
	if baseCap < 1 {
		baseCap = activityCap
	}
	if stamina < 0 {
		stamina = 0
	}
	if gamesOK && gamesPlayed >= 0 {
		played = gamesPlayed
		cap = played + stamina
		if cap < 1 {
			cap = baseCap
		}
		return played, cap
	}
	if stamina > baseCap {
		return 0, stamina
	}
	return baseCap - stamina, baseCap
}

func playedRounds(stamina, cap int) int {
	played, _ := dailyRounds(stamina, 0, false, cap)
	return played
}

func parseRoundsPair(s string) (played, cap int, ok bool) {
	s = strings.TrimSpace(s)
	if s == "" || s == "—" {
		return 0, 0, false
	}
	left, right, found := strings.Cut(s, "/")
	if !found {
		return 0, 0, false
	}
	played, err1 := strconv.Atoi(strings.TrimSpace(left))
	cap, err2 := strconv.Atoi(strings.TrimSpace(right))
	if err1 != nil || err2 != nil || played < 0 || cap < 0 {
		return 0, 0, false
	}
	return played, cap, true
}
