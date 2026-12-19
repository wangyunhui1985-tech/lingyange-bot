package main

import (
	"fmt"
	"math/big"
	"strconv"
	"strings"

	"github.com/ethereum/go-ethereum/common"
)

func parseIndexSpec(spec string) ([]int, error) {
	spec = strings.ReplaceAll(strings.TrimSpace(spec), " ", "")
	if spec == "" {
		return nil, fmt.Errorf("席位范围是空的")
	}
	var out []int
	seen := map[int]bool{}
	for _, part := range strings.Split(spec, ",") {
		if part == "" {
			return nil, fmt.Errorf("席位范围 %q 不合法", spec)
		}
		from, to := part, part
		if strings.Contains(part, "-") {
			bits := strings.Split(part, "-")
			if len(bits) != 2 || bits[0] == "" || bits[1] == "" {
				return nil, fmt.Errorf("席位范围 %q 不合法", spec)
			}
			from, to = bits[0], bits[1]
		}
		a, err := strconv.Atoi(from)
		if err != nil || a < 0 {
			return nil, fmt.Errorf("席位范围 %q 不合法", spec)
		}
		b, err := strconv.Atoi(to)
		if err != nil || b < 0 {
			return nil, fmt.Errorf("席位范围 %q 不合法", spec)
		}
		if a > b {
			a, b = b, a
		}
		if b-a > 500 {
			return nil, fmt.Errorf("一次最多选择 501 个席位")
		}
		for i := a; i <= b; i++ {
			if !seen[i] {
				seen[i] = true
				out = append(out, i)
			}
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("席位范围是空的")
	}
	return out, nil
}

func seatsBySpec(seats []VaultMeta, spec string) ([]common.Address, error) {
	indexes, err := parseIndexSpec(spec)
	if err != nil {
		return nil, err
	}
	byIndex := map[int]common.Address{}
	for _, seat := range seats {
		byIndex[seat.Index] = common.HexToAddress(seat.Address)
	}
	var out []common.Address
	var missing []string
	for _, i := range indexes {
		addr, ok := byIndex[i]
		if !ok || addr == (common.Address{}) {
			missing = append(missing, strconv.Itoa(i))
			continue
		}
		out = append(out, addr)
	}
	if len(missing) > 0 {
		return nil, fmt.Errorf("这些席位不在本地账号里：%s", strings.Join(missing, ","))
	}
	return out, nil
}

func PlanSweep(balance, keep, gasCost *big.Int) (*big.Int, bool) {
	balance = nz(balance)
	keep = nz(keep)
	gasCost = nz(gasCost)
	send := new(big.Int).Sub(balance, keep)
	send.Sub(send, gasCost)
	if send.Sign() <= 0 {
		return big.NewInt(0), false
	}
	return send, true
}
