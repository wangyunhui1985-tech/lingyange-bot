package main

import (
	"fmt"
	"sync"
	"time"
)

type Line struct {
	At   string `json:"at"`
	Kind string `json:"kind"`
	Text string `json:"text"`
}

type AccountView struct {
	Index          int    `json:"index"`
	Kind           string `json:"kind"`
	Label          string `json:"label"`
	Address        string `json:"address"`
	Source         string `json:"source"`
	DAI            string `json:"dai"`
	daiExact       string
	Status         string `json:"status"`
	Rounds         string `json:"rounds"`
	Banners        string `json:"banners"`
	NewBanners     string `json:"newBanners"`
	FT             string `json:"ft"`
	Allowance      string `json:"allowance"`
	Internal       string `json:"internal"`
	Stamina        string `json:"stamina"`
	InQueue        bool   `json:"inQueue"`
	Eligible       bool   `json:"eligible"`
	HasJoined      bool   `json:"hasJoined"`
	Master         string `json:"master"`
	HeroID         string `json:"heroId"`
	HeroName       string `json:"heroName,omitempty"`
	CobuildTotal   string `json:"cobuildTotal"`
	CobuildClaimed string `json:"cobuildClaimed"`
	Cobuildable    string `json:"cobuildable"`
	Referral       string `json:"referral"`
	Stipend        string `json:"stipend"`
	BannerReward   string `json:"bannerReward"`
	CourtStipend   string `json:"courtStipend"`
	Games          string `json:"games"`
	Error          string `json:"error,omitempty"`
}

type ChainOverview struct {
	Block       uint64 `json:"block"`
	Paused      bool   `json:"paused"`
	EntryFee    string `json:"entryFee"`
	ActivityCap string `json:"activityCap"`
	Waiting     string `json:"waiting"`
	CurrentGame string `json:"currentGame"`
	TotalGames  string `json:"totalGames"`
	RPCError    string `json:"rpcError,omitempty"`
}

type PlayProgress struct {
	Running bool   `json:"running"`
	Round   int    `json:"round"`
	Rounds  int    `json:"rounds"`
	Current string `json:"current"`
	Done    int    `json:"done"`
	Failed  int    `json:"failed"`
}

type View struct {
	Locked          bool             `json:"locked"`
	LockIn          int              `json:"lockIn"`
	HasVault        bool             `json:"hasVault"`
	VaultPath       string           `json:"vaultPath"`
	Busy            string           `json:"busy"`
	Master          string           `json:"master"`
	Seats           []VaultMeta      `json:"seats"`
	Rows            []AccountView    `json:"rows"`
	Overview        ChainOverview    `json:"overview"`
	Play            PlayProgress     `json:"play"`
	Log             []Line           `json:"log"`
	MnemonicSources []MnemonicSource `json:"mnemonicSources"`
	GasPrice        string           `json:"gasPrice"`
	GasFloor        uint64           `json:"gasFloor"`
	CanDerive       bool             `json:"canDerive"`
	Totals          Totals           `json:"totals"`
	Version         string           `json:"version"`
	BatchFund       BatchFundStatus  `json:"batchFund"`
}

type State struct {
	mu   sync.RWMutex
	v    View
	logs []Line
}

func NewState() *State {
	return &State{v: View{Locked: true}}
}

func (s *State) Snapshot() View {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := s.v
	out.Log = append([]Line{}, s.logs...)
	out.Seats = append([]VaultMeta{}, s.v.Seats...)
	out.Rows = append([]AccountView{}, s.v.Rows...)
	out.MnemonicSources = append([]MnemonicSource{}, s.v.MnemonicSources...)
	return out
}

func (s *State) Set(fn func(v *View)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	fn(&s.v)
}

func (s *State) Logf(kind, format string, args ...any) {
	s.mu.Lock()
	defer s.mu.Unlock()
	line := Line{At: time.Now().Format("15:04:05"), Kind: kind, Text: fmt.Sprintf(format, args...)}
	if len(s.logs) > 0 && s.logs[0].Text == line.Text {
		s.logs[0].At = line.At
		return
	}
	s.logs = append([]Line{line}, s.logs...)
	if len(s.logs) > 300 {
		s.logs = s.logs[:300]
	}
}

func (s *State) TryBusy(what string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.v.Busy != "" {
		return false
	}
	s.v.Busy = what
	return true
}

func (s *State) Idle() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.v.Busy = ""
}

func (s *State) Busy() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.v.Busy
}
