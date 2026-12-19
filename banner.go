package main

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

func playedRounds(stamina, cap int) int {
	if cap < 1 {
		cap = activityCap
	}
	if stamina < 0 {
		stamina = 0
	}
	if stamina > cap {
		return 0
	}
	return cap - stamina
}
