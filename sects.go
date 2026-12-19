package main

import (
	"crypto/rand"
	"fmt"
	"math/big"
	"strings"
)

const sectCount = 24

// Official FunTang sect order: 0-11 are civil officials, 12-23 are generals.
var sectNames = [sectCount]string{
	"长孙无忌",
	"杜如晦",
	"魏征",
	"房玄龄",
	"高士廉",
	"萧瑀",
	"虞世南",
	"刘政会",
	"唐俭",
	"张公谨",
	"李靖",
	"李勣",
	"李孝恭",
	"尉迟敬德",
	"段志玄",
	"刘弘基",
	"屈突通",
	"殷开山",
	"柴绍",
	"长孙顺德",
	"张亮",
	"侯君集",
	"程知节",
	"秦琼",
}

var sectTitles = [sectCount]string{
	"赵国公",
	"莱国公",
	"郑国公",
	"梁国公",
	"申国公",
	"宋国公",
	"永兴公",
	"渝国公",
	"莒国公",
	"郯国公",
	"卫国公",
	"英国公",
	"河间王",
	"鄂国公",
	"褒国公",
	"夔国公",
	"蒋国公",
	"郧国公",
	"谯国公",
	"邳国公",
	"郧国公",
	"陈国公",
	"卢国公",
	"胡国公",
}

func SectName(id int) (string, error) {
	if id < 0 || id >= sectCount {
		return "", fmt.Errorf("门派编号须为 0 到 %d", maxHeroID)
	}
	return sectNames[id], nil
}

func SectLabel(id int) string {
	name, err := SectName(id)
	if err != nil {
		return fmt.Sprintf("%d", id)
	}
	return fmt.Sprintf("%d · %s", id, name)
}

func SectOptionLabel(id int) string {
	name, err := SectName(id)
	if err != nil {
		return fmt.Sprintf("%d", id)
	}
	return fmt.Sprintf("%d · %s（%s）", id, name, sectTitles[id])
}

type SectPlan struct {
	Mode  string
	Fixed uint8
	next  int
	randN func(int) (int, error)
}

func ParseSectPlan(mode string, heroID, sect *int) (*SectPlan, error) {
	mode = strings.ToLower(strings.TrimSpace(mode))
	if mode == "" {
		mode = "fixed"
	}
	switch mode {
	case "fixed", "random", "round_robin":
	default:
		return nil, fmt.Errorf("门派分配模式只能是 fixed、random 或 round_robin")
	}
	plan := &SectPlan{Mode: mode, randN: randomSectIndex}
	if mode != "fixed" {
		return plan, nil
	}
	chosen := defaultHeroID
	if heroID != nil && sect != nil && *heroID != *sect {
		return nil, fmt.Errorf("heroId 与 sect 不一致")
	}
	if heroID != nil {
		chosen = *heroID
	} else if sect != nil {
		chosen = *sect
	}
	id, err := validateHeroID(chosen)
	if err != nil {
		return nil, err
	}
	plan.Fixed = id
	return plan, nil
}

func (p *SectPlan) Next() (uint8, error) {
	if p == nil {
		return 0, fmt.Errorf("门派分配未设置")
	}
	switch p.Mode {
	case "fixed":
		return p.Fixed, nil
	case "round_robin":
		id := uint8(p.next % sectCount)
		p.next++
		return id, nil
	case "random":
		pick := p.randN
		if pick == nil {
			pick = randomSectIndex
		}
		n, err := pick(sectCount)
		if err != nil {
			return 0, err
		}
		if n < 0 || n >= sectCount {
			return 0, fmt.Errorf("随机门派编号超出范围")
		}
		return uint8(n), nil
	default:
		return 0, fmt.Errorf("门派分配模式只能是 fixed、random 或 round_robin")
	}
}

func randomSectIndex(n int) (int, error) {
	if n <= 0 {
		return 0, fmt.Errorf("随机范围无效")
	}
	v, err := rand.Int(rand.Reader, big.NewInt(int64(n)))
	if err != nil {
		return 0, err
	}
	return int(v.Int64()), nil
}
