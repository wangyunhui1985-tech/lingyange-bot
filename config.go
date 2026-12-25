package main

import (
	"math/big"

	"github.com/ethereum/go-ethereum/common"
)

const (
	appName               = "lingyange"
	chainID         int64 = 6714
	defaultAddr           = "127.0.0.1:8931"
	maxTxGas              = 16_777_216
	safeTxGas             = 16_000_000
	defaultGasFloor       = 450_000
	ftDecimals            = 18
	entryFeeFT            = 90
	activityCap           = 12 // base daily cap fallback; banner seats may have more on-chain stamina
	defaultHeroID         = 1
	maxHeroID             = 23
)

var (
	defaultRPCs = []string{
		"https://rpc.anubispace.org",
		"https://rpc1.anubispace.org",
		"https://rpc2.anubispace.org",
	}

	addrFT           = common.HexToAddress("0xFfF115A7a3c811108ec4e1a7D2272a5e862e1111")
	addrGame         = common.HexToAddress("0xFf39BF97Df2C382C967adB80356D516247441111")
	addrReward       = common.HexToAddress("0xff17aacc42ba090486e4dd015460f9e3554b1111")
	addrCobuild      = common.HexToAddress("0xFF16531051A0d5f0b708fd23734908D9c4f81111")
	addrLineage      = common.HexToAddress("0xff1aa4615ce1bfde2ccdc3d32d65622db5f51111")
	addrState        = common.HexToAddress("0xfF1Fed9863EcB604Ac5C93237E7d1c131ab71111")
	addrReferral     = common.HexToAddress("0xff1a9886c0d4c6abdb1650a74cf7d926e4e91111")
	addrBanner       = common.HexToAddress("0xff198582fcc450e781440d916ee0c0e9baaf1111")
	addrCourtStipend = common.HexToAddress("0xff2611f29b5638abe2b6e4ceef2e5789b8441111")
	addrViews        = common.HexToAddress("0xff32dBeA9D475a7Daec1C183b659d760Fb0F1111")
	// ContractDAI is the Anubis gas token. Native value transfers are rejected;
	// DAI moves only through ERC-20 transfer on this contract.
	ContractDAI = common.HexToAddress("0x83fd06F0846d9D90B3016bF670Efe2E0B11cDe14")

	unitFT = new(big.Int).Exp(big.NewInt(10), big.NewInt(ftDecimals), nil)
)

func entryFeeWei() *big.Int {
	return new(big.Int).Mul(big.NewInt(entryFeeFT), unitFT)
}

func defaultGasPrice() *big.Int {
	return big.NewInt(12_000_000_000) // 12 gwei, Anubis floor observed on public RPCs
}
