package main

import (
	"encoding/hex"
	"fmt"
	"math/big"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
)

// Verified Anubis selectors. Several Lingyange contracts do not use the
// standard keccak256(signature) values, so every on-chain call uses these
// bytes instead of hashing a guessed ABI name.
const (
	selEntryFee            = "072ea61c"
	selActivityCap         = "71131dc9"
	selGetStamina          = "3900e4ec"
	selPlayers             = "e2eb41ff"
	selInQueue             = "07c57902"
	selGetWaitingCount     = "3174d507"
	selCurrentGameID       = "536a3ddc"
	selTotalGamesPlayed    = "5c492129"
	selIsEligible          = "66e305fd"
	selHasJoined           = "877f4e12"
	selPaused              = "5c975abb"
	selJoinGame            = "d4f77b1c"
	selJoinGameWithBalance = "adeb7b36"
	selSettleGame          = "312d7bbc"
	selRewardClaimableOf   = "5b5079e3"
	selRewardWithdraw      = "825d2b00"
	selCobuildTotal        = "0e13b9bd"
	selCobuildClaimed      = "eb46260e"
	selCobuildClaimable    = "a583024b"
	selCobuildClaim        = "4e71d92d"
	selMasterOf            = "3fd98363"
	selBind                = "ba688609"
	selCanBind             = "ee38d6f3"
	selSectOf              = "ae04d923"
	selSectCount           = "2bb72ef6"
	selPendingOf           = "d12e7a7e"
	selStipendClaim        = "96f10d01"
	selReferralClaimableOf = "150c4e31"
	selReferralClaim       = "24b3ca83"
	selApprove             = "095ea7b3"
	selAllowance           = "dd62ed3e"
	selBalanceOf           = "70a08231"
	selTransfer            = "a9059cbb"
	selBannerCount         = "90a52645"
	selBannerToday         = "846a358e"
	selBannerGamesDay      = "12a73002"
	selBannerClaim         = "4ad6fee9"
	selBannerClaimable     = "638ff252"
	selCourtStipendClaim   = "f4799515"
	selArenaGenesisTime    = "42c6498a"
	selArenaGenesisDay     = "2231f19d"
)

// erc20TransferTopic is keccak256("Transfer(address,address,uint256)").
var erc20TransferTopic = common.HexToHash("0xddf252ad1be2c89b69c2b068fc378daa952ba7f163c4a11628f55a4df523b3ef")

// bannerClaimableError is the custom-error selector returned by BannerLedger
// 0x638ff252(address). The first word is the claimable FT amount.
var bannerClaimableError = []byte{0x23, 0x8a, 0xa3, 0x26}

func selector(sig string) []byte {
	return crypto.Keccak256([]byte(sig))[:4]
}

func mustSel(hexsel string) []byte {
	b, err := hex.DecodeString(hexsel)
	if err != nil || len(b) != 4 {
		panic("invalid selector " + hexsel)
	}
	return b
}

func pad32(b []byte) []byte {
	if len(b) > 32 {
		b = b[len(b)-32:]
	}
	out := make([]byte, 32)
	copy(out[32-len(b):], b)
	return out
}

func encodeAddress(a common.Address) []byte {
	return pad32(a.Bytes())
}

func encodeUint(n *big.Int) []byte {
	if n == nil {
		n = big.NewInt(0)
	}
	return pad32(n.Bytes())
}

func encodeUint8(n uint8) []byte {
	return encodeUint(big.NewInt(int64(n)))
}

func validateHeroID(n int) (uint8, error) {
	if n < 0 || n > maxHeroID {
		return 0, fmt.Errorf("门派编号须为 0 到 %d", maxHeroID)
	}
	return uint8(n), nil
}

func encodeCall(sig string, args ...[]byte) []byte {
	return packSel(selector(sig), args...)
}

func encodeVerified(hexsel string, args ...[]byte) []byte {
	return packSel(mustSel(hexsel), args...)
}

func packSel(sel []byte, args ...[]byte) []byte {
	out := append([]byte{}, sel...)
	for _, a := range args {
		out = append(out, a...)
	}
	return out
}

func decodeUint(data []byte) (*big.Int, error) {
	if len(data) < 32 {
		return nil, fmt.Errorf("返回值太短")
	}
	return new(big.Int).SetBytes(data[:32]), nil
}

func decodeBool(data []byte) (bool, error) {
	n, err := decodeUint(data)
	if err != nil {
		return false, err
	}
	return n.Sign() != 0, nil
}

func decodeAddress(data []byte) (common.Address, error) {
	if len(data) < 32 {
		return common.Address{}, fmt.Errorf("返回值太短")
	}
	return common.BytesToAddress(data[12:32]), nil
}

func decodeTwoUint(data []byte) (*big.Int, *big.Int, error) {
	if len(data) < 64 {
		return nil, nil, fmt.Errorf("返回值太短")
	}
	return new(big.Int).SetBytes(data[:32]), new(big.Int).SetBytes(data[32:64]), nil
}

func decodeBoolString(data []byte) (bool, string, error) {
	if len(data) < 64 {
		return false, "", fmt.Errorf("返回值太短")
	}
	ok := new(big.Int).SetBytes(data[:32]).Sign() != 0
	off := new(big.Int).SetBytes(data[32:64])
	if !off.IsUint64() {
		return false, "", fmt.Errorf("字符串偏移无效")
	}
	start := off.Uint64()
	if start+32 > uint64(len(data)) {
		return ok, "", nil
	}
	n := new(big.Int).SetBytes(data[start : start+32])
	if !n.IsUint64() {
		return false, "", fmt.Errorf("字符串长度无效")
	}
	size := n.Uint64()
	from := start + 32
	if from+size > uint64(len(data)) {
		return false, "", fmt.Errorf("字符串长度不对")
	}
	return ok, string(data[from : from+size]), nil
}

func gameCall(hexsel string, args ...[]byte) []byte { return encodeVerified(hexsel, args...) }

func rewardClaimableCall(a common.Address) []byte {
	return encodeVerified(selRewardClaimableOf, encodeAddress(a))
}

func rewardWithdrawCall() []byte { return encodeVerified(selRewardWithdraw) }

func referralClaimableCall(a common.Address) []byte {
	return encodeVerified(selReferralClaimableOf, encodeAddress(a))
}

func referralClaimCall() []byte { return encodeVerified(selReferralClaim) }

func statePendingCall(a common.Address) []byte {
	return encodeVerified(selPendingOf, encodeAddress(a))
}

func stipendClaimCall() []byte { return encodeVerified(selStipendClaim) }

func bannerClaimCall() []byte { return encodeVerified(selBannerClaim) }

func bannerClaimableCall(a common.Address) []byte {
	return encodeVerified(selBannerClaimable, encodeAddress(a))
}

func courtStipendClaimCall() []byte { return encodeVerified(selCourtStipendClaim) }

func lineageBindCall(heroID uint8, master common.Address) []byte {
	return encodeVerified(selBind, encodeUint8(heroID), encodeAddress(master))
}

func lineageCanBindCall(user common.Address, heroID uint8, master common.Address) []byte {
	return encodeVerified(selCanBind, encodeAddress(user), encodeUint8(heroID), encodeAddress(master))
}

func lineageSectCall(user common.Address) []byte {
	return encodeVerified(selSectOf, encodeAddress(user))
}

func daiTransferCall(to common.Address, amount *big.Int) []byte {
	return encodeVerified(selTransfer, encodeAddress(to), encodeUint(amount))
}

type daiTransferTx struct {
	To    common.Address
	Value *big.Int
	Data  []byte
}

func buildDAITransfer(recipient common.Address, amount *big.Int) daiTransferTx {
	return daiTransferTx{
		To:    ContractDAI,
		Value: big.NewInt(0),
		Data:  daiTransferCall(recipient, amount),
	}
}

func joinGameWithBalanceCall(useInternal *big.Int) []byte {
	return encodeVerified(selJoinGameWithBalance, encodeUint(useInternal))
}

func init() {
	standard := map[string]string{
		"entryFee()":                                  selEntryFee,
		"ACTIVITY_CAP()":                              selActivityCap,
		"getStamina(address)":                         selGetStamina,
		"players(address)":                            selPlayers,
		"inQueue(address)":                            selInQueue,
		"getWaitingCount()":                           selGetWaitingCount,
		"currentGameId()":                             selCurrentGameID,
		"totalGamesPlayed()":                          selTotalGamesPlayed,
		"isEligible(address)":                         selIsEligible,
		"hasJoined(address)":                          selHasJoined,
		"paused()":                                    selPaused,
		"joinGame()":                                  selJoinGame,
		"settleGame(uint256)":                         selSettleGame,
		"getTotalAmount(address)":                     selCobuildTotal,
		"getClaimed(address)":                         selCobuildClaimed,
		"getClaimable(address)":                       selCobuildClaimable,
		"claim()":                                     selCobuildClaim,
		"masterOf(address)":                           selMasterOf,
		"bind(uint8,address)":                         selBind,
		"canBind(address,uint8,address)":              selCanBind,
		"sectOf(address)":                             selSectOf,
		"SECT_COUNT()":                                selSectCount,
		"approve(address,uint256)":                    selApprove,
		"allowance(address,address)":                  selAllowance,
		"balanceOf(address)":                          selBalanceOf,
		"transfer(address,uint256)":                   selTransfer,
		"bannerCountOf(address)":                      selBannerCount,
		"obtainedBannerCountByDayOf(address,uint256)": selBannerToday,
		"gamesPlayedOnDayOf(address,uint256)":         selBannerGamesDay,
		"genesisTime()":                               selArenaGenesisTime,
		"genesisUtcDay()":                             selArenaGenesisDay,
		"claimStipend()":                              selCourtStipendClaim,
	}
	for sig, want := range standard {
		got := hex.EncodeToString(selector(sig))
		if got != want {
			panic(fmt.Sprintf("selector %s = %s, want %s", sig, got, want))
		}
	}
	// These verified selectors intentionally differ from keccak256(name).
	nonstandard := []string{
		selJoinGameWithBalance, selRewardClaimableOf, selRewardWithdraw,
		selPendingOf, selReferralClaimableOf, selReferralClaim, selStipendClaim,
		selBannerClaim, selBannerClaimable,
	}
	for _, hexsel := range nonstandard {
		_ = mustSel(hexsel)
	}
}
