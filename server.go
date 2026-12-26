package main

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/ethereum/go-ethereum/common"
)

type Server struct {
	ks    *Keystore
	st    *State
	run   *Runner
	chain *Chain
	token string
}

func NewServer(ks *Keystore, st *State, run *Runner, chain *Chain) (*Server, error) {
	buf := make([]byte, 24)
	if _, err := rand.Read(buf); err != nil {
		return nil, err
	}
	return &Server{ks: ks, st: st, run: run, chain: chain, token: hex.EncodeToString(buf)}, nil
}

func (s *Server) Token() string { return s.token }

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/state", s.guard(s.handleState, false, false))
	mux.HandleFunc("/api/version", s.guard(s.handleVersion, false, false))
	mux.HandleFunc("/api/update/check", s.guard(s.handleUpdateCheck, false, false))
	mux.HandleFunc("/api/update/apply", s.guard(s.handleUpdateApply, true, false))
	mux.HandleFunc("/api/refresh", s.guard(s.handleRefresh, true, false))
	mux.HandleFunc("/api/preview", s.guard(s.handlePreview, true, false))
	mux.HandleFunc("/api/unlock", s.guard(s.handleUnlock, true, false))
	mux.HandleFunc("/api/lock", s.guard(s.handleLock, true, false))
	mux.HandleFunc("/api/reload", s.guard(s.handleReload, true, false))
	mux.HandleFunc("/api/seats/derive", s.guard(s.handleDerive, true, true))
	mux.HandleFunc("/api/seats/import", s.guard(s.handleImport, true, false))
	mux.HandleFunc("/api/seats/rename", s.guard(s.handleRename, true, true))
	mux.HandleFunc("/api/seats/remove", s.guard(s.handleRemove, true, true))
	mux.HandleFunc("/api/play/start", s.guard(s.handlePlayStart, true, true))
	mux.HandleFunc("/api/play/stop", s.guard(s.handlePlayStop, true, true))
	mux.HandleFunc("/api/withdraw", s.guard(s.handleWithdraw, true, true))
	mux.HandleFunc("/api/claim-cobuild", s.guard(s.handleClaimCobuild, true, true))
	mux.HandleFunc("/api/claim-referral", s.guard(s.handleClaimReferral, true, true))
	mux.HandleFunc("/api/claim-stipend", s.guard(s.handleClaimStipend, true, true))
	mux.HandleFunc("/api/collect", s.guard(s.handleCollect, true, true))
	mux.HandleFunc("/api/harvest", s.guard(s.handleHarvest, true, true))
	mux.HandleFunc("/api/sweep-gas", s.guard(s.handleSweepGas, true, true))
	mux.HandleFunc("/api/fund-gas", s.guard(s.handleFundGas, true, true))
	mux.HandleFunc("/api/fund-ft", s.guard(s.handleFundFT, true, true))
	mux.HandleFunc("/api/batch-fund", s.guard(s.handleBatchFund, true, false))
	mux.HandleFunc("/api/batch-fund/approve", s.guard(s.handleBatchFundApprove, true, true))
	mux.HandleFunc("/api/prepare", s.guard(s.handlePrepare, true, true))
	mux.HandleFunc("/api/", http.NotFound)
	mux.Handle("/", uiHandler())
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' data:; connect-src 'self'; object-src 'none'; base-uri 'none'; frame-ancestors 'none'; form-action 'self'")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "no-store")
		mux.ServeHTTP(w, r)
	})
}

func (s *Server) guard(h http.HandlerFunc, write bool, needUnlock bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		method := http.MethodGet
		if write {
			method = http.MethodPost
		}
		if r.Method != method {
			w.Header().Set("Allow", method)
			s.fail(w, 405, fmt.Errorf("只接受 %s", method))
			return
		}
		if !localHost(r.Host) {
			s.fail(w, 403, fmt.Errorf("只接受本机访问"))
			return
		}
		if o := r.Header.Get("Origin"); o != "" && !s.sameOrigin(o, r.Host) {
			s.fail(w, 403, fmt.Errorf("跨站请求被拒绝"))
			return
		}
		tok := r.Header.Get("X-Token")
		if tok == "" {
			tok = r.URL.Query().Get("t")
		}
		if subtle.ConstantTimeCompare([]byte(tok), []byte(s.token)) != 1 {
			s.fail(w, 401, fmt.Errorf("访问令牌不对 —— 用启动时打印的那个地址打开页面"))
			return
		}
		if needUnlock && s.ks.Locked() {
			s.fail(w, 403, fmt.Errorf("请先解锁密钥文件"))
			return
		}
		s.ks.Touch()
		h(w, r)
	}
}

func localHost(host string) bool {
	h := host
	if i := strings.LastIndex(host, ":"); i >= 0 && !strings.Contains(host[i:], "]") {
		h = host[:i]
	}
	h = strings.Trim(h, "[]")
	switch h {
	case "127.0.0.1", "localhost", "::1", "":
		return true
	}
	return false
}

func (s *Server) sameOrigin(origin, host string) bool {
	u, err := url.Parse(origin)
	if err != nil {
		return false
	}
	return u.Scheme == "http" && u.Host == host && u.User == nil && u.Path == "" && u.RawQuery == "" && u.Fragment == ""
}

func (s *Server) writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func (s *Server) fail(w http.ResponseWriter, code int, err error) {
	s.writeJSON(w, code, map[string]string{"error": err.Error()})
}

func (s *Server) snapshot() View {
	v := s.st.Snapshot()
	v.VaultPath = s.ks.Path()
	v.Locked = s.ks.Locked()
	v.HasVault = s.ks.Exists()
	v.Seats = s.ks.Meta()
	v.MnemonicSources = s.ks.MnemonicSources()
	v.Play = s.run.Progress()
	v.GasPrice = s.chain.GasPrice().String()
	v.GasFloor = s.chain.GasFloor()
	v.CanDerive = false
	for _, src := range v.MnemonicSources {
		if src.ID != "" {
			v.CanDerive = true
			break
		}
	}
	v.Totals = Summarize(v.Rows, v.Overview)
	v.Version = currentVersion()
	v.BatchFund = s.batchStore().Status()
	if m := s.ks.MasterMeta(); m != nil {
		v.Master = m.Address
	}
	if lim := s.ks.IdleLimit(); lim > 0 && !s.ks.Locked() {
		if left := lim - s.ks.IdleFor(); left > 0 {
			v.LockIn = int(left.Seconds())
		}
	}
	return v
}

func (s *Server) body(r *http.Request, out any) error {
	defer r.Body.Close()
	decoder := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 256<<10))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(out); err != nil {
		return fmt.Errorf("请求内容不是合法 JSON: %w", err)
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return fmt.Errorf("请求只能包含一个 JSON 对象")
	}
	return nil
}

func (s *Server) handleState(w http.ResponseWriter, r *http.Request) {
	s.writeJSON(w, 200, s.snapshot())
}

func (s *Server) handleVersion(w http.ResponseWriter, r *http.Request) {
	s.writeJSON(w, 200, map[string]string{"version": currentVersion()})
}

func (s *Server) handleUpdateCheck(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
	defer cancel()
	info, err := CheckForUpdate(ctx)
	if err != nil {
		s.fail(w, 400, err)
		return
	}
	s.writeJSON(w, 200, info)
}

func (s *Server) handleUpdateApply(w http.ResponseWriter, r *http.Request) {
	if s.run.Progress().Running || s.st.Busy() != "" {
		s.fail(w, 400, fmt.Errorf("请先停止当前任务，再进行更新"))
		return
	}
	if !s.st.TryBusy("一键更新") {
		s.fail(w, 400, fmt.Errorf("正在%s，等它做完", s.st.Busy()))
		return
	}
	defer s.st.Idle()
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Minute)
	defer cancel()
	result, err := ApplyUpdate(ctx)
	if err != nil {
		s.fail(w, 400, err)
		return
	}
	s.st.Logf("ok", "已更新到 %s，请关闭程序后重新启动", result.LatestVersion)
	s.writeJSON(w, 200, result)
}

func (s *Server) handleRefresh(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()
	if err := s.run.Refresh(ctx); err != nil {
		s.st.Logf("warn", "刷新链上数据失败：%v", err)
	}
	s.writeJSON(w, 200, s.snapshot())
}

func (s *Server) handlePreview(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Who        []string `json:"who"`
		AutoFundFT *bool    `json:"autoFundFT"`
		EntryMode  string   `json:"entryMode"`
	}
	if err := s.body(r, &b); err != nil {
		s.fail(w, 400, err)
		return
	}
	who, err := parseAddrs(b.Who)
	if err != nil {
		s.fail(w, 400, err)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
	defer cancel()
	rows, summary, err := s.run.Preview(ctx, who, parseAutoFundFT(b.AutoFundFT), b.EntryMode)
	if err != nil {
		s.fail(w, 400, err)
		return
	}
	s.writeJSON(w, 200, map[string]any{"preview": rows, "summary": summary})
}

func (s *Server) handleUnlock(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Password string `json:"password"`
	}
	if err := s.body(r, &b); err != nil {
		s.fail(w, 400, err)
		return
	}
	if err := s.ks.Unlock(b.Password); err != nil {
		s.fail(w, 400, err)
		return
	}
	s.ks.Touch()
	s.st.Logf("ok", "已解锁，%d 个号", len(s.ks.Seats()))
	s.writeJSON(w, 200, s.snapshot())
}

func (s *Server) handleReload(w http.ResponseWriter, r *http.Request) {
	if err := s.ks.Reload(); err != nil {
		s.fail(w, 400, err)
		return
	}
	if s.ks.Locked() {
		s.st.Logf("", "已重新读取密钥文件公开信息")
	} else {
		s.st.Logf("ok", "已重新读取密钥文件，账号未变化")
	}
	s.writeJSON(w, 200, s.snapshot())
}

func (s *Server) handleImport(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Password string `json:"password"`
		Kind     string `json:"kind"`
		Label    string `json:"label"`
		Secret   string `json:"secret"`
		Path     string `json:"path"`
	}
	if err := s.body(r, &b); err != nil {
		s.fail(w, 400, err)
		return
	}
	kind := strings.TrimSpace(b.Kind)
	if kind == "" {
		kind = "member"
	}
	label := strings.TrimSpace(b.Label)
	if label == "" {
		label = kind
	}
	if err := s.ks.AddSeat(b.Password, kind, label, b.Secret, strings.TrimSpace(b.Path)); err != nil {
		s.fail(w, 400, err)
		return
	}
	s.st.Logf("ok", "已导入 %s %s", kind, label)
	s.writeJSON(w, 200, s.snapshot())
}

func (s *Server) handleLock(w http.ResponseWriter, r *http.Request) {
	if s.run.Progress().Running || s.st.Busy() != "" {
		s.fail(w, 400, fmt.Errorf("请先停止当前任务"))
		return
	}
	s.ks.Lock()
	s.st.Logf("", "已上锁，内存中的私钥已清除")
	s.writeJSON(w, 200, s.snapshot())
}

func (s *Server) handleDerive(w http.ResponseWriter, r *http.Request) {
	var req DeriveSavedRequest
	if err := s.body(r, &req); err != nil {
		s.fail(w, 400, err)
		return
	}
	n, err := s.ks.DeriveSaved(req)
	if err != nil {
		s.fail(w, 400, err)
		return
	}
	s.st.Logf("ok", "派生完成：新增 %d 个队员", n)
	s.writeJSON(w, 200, s.snapshot())
}

func (s *Server) handleRename(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Address  string `json:"address"`
		Label    string `json:"label"`
		Password string `json:"password"`
	}
	if err := s.body(r, &b); err != nil {
		s.fail(w, 400, err)
		return
	}
	addr, err := parseHexAddr(b.Address)
	if err != nil {
		s.fail(w, 400, err)
		return
	}
	if err := s.ks.RenameSeat(b.Password, addr, b.Label); err != nil {
		s.fail(w, 400, err)
		return
	}
	s.writeJSON(w, 200, s.snapshot())
}

func (s *Server) handleRemove(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Address  string `json:"address"`
		Password string `json:"password"`
	}
	if err := s.body(r, &b); err != nil {
		s.fail(w, 400, err)
		return
	}
	addr, err := parseHexAddr(b.Address)
	if err != nil {
		s.fail(w, 400, err)
		return
	}
	if err := s.ks.RemoveSeat(b.Password, addr); err != nil {
		s.fail(w, 400, err)
		return
	}
	s.st.Logf("", "已移除 %s", shortAddr(addr))
	s.writeJSON(w, 200, s.snapshot())
}

func (s *Server) selected(who []string) ([]common.Address, error) {
	return s.chooseWho(who, "")
}

func (s *Server) chooseWho(who []string, spec string) ([]common.Address, error) {
	if strings.TrimSpace(spec) != "" {
		addrs, err := seatsBySpec(s.ks.Meta(), spec)
		if err != nil {
			return nil, err
		}
		if len(addrs) == 0 {
			return nil, fmt.Errorf("范围内没有本地席位")
		}
		return addrs, s.ks.requireLocalAccounts(addrs)
	}
	addrs, err := parseAddrs(who)
	if err != nil {
		return nil, err
	}
	if len(addrs) == 0 {
		return nil, fmt.Errorf("请明确选择至少一个账号，或填写席位范围如 1-47")
	}
	return addrs, s.ks.requireLocalAccounts(addrs)
}

func (s *Server) handlePlayStart(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Who              []string `json:"who"`
		Range            string   `json:"range"`
		Rounds           int      `json:"rounds"`
		GasFloor         uint64   `json:"gasFloor"`
		AutoFundGas      *bool    `json:"autoFundGas"`
		AutoGasTargetDAI string   `json:"autoGasTargetDAI"`
		AutoFundFT       *bool    `json:"autoFundFT"`
		EntryMode        string   `json:"entryMode"`
	}
	if err := s.body(r, &b); err != nil {
		s.fail(w, 400, err)
		return
	}
	who, err := s.chooseWho(b.Who, b.Range)
	if err != nil {
		s.fail(w, 400, err)
		return
	}
	opts, err := parseAutoGasOpts(b.AutoFundGas, b.AutoGasTargetDAI)
	if err != nil {
		s.fail(w, 400, err)
		return
	}
	s.run.SetAutoGas(opts)
	s.run.SetAutoFundFT(parseAutoFundFT(b.AutoFundFT))
	if !s.st.TryBusy("每日开打") {
		s.fail(w, 400, fmt.Errorf("正在%s，等它做完", s.st.Busy()))
		return
	}
	if err := s.run.StartPlay(who, b.Rounds, b.GasFloor, b.EntryMode); err != nil {
		s.st.Idle()
		s.fail(w, 400, err)
		return
	}
	s.writeJSON(w, 200, s.snapshot())
}

func (s *Server) handlePlayStop(w http.ResponseWriter, r *http.Request) {
	s.run.Stop()
	s.st.Logf("warn", "已请求停止：当前已发出的交易会等确认，之后不再发起下一笔")
	s.writeJSON(w, 200, s.snapshot())
}

func (s *Server) runWrite(w http.ResponseWriter, what string, fn func(context.Context) error) {
	if !s.st.TryBusy(what) {
		s.fail(w, 400, fmt.Errorf("正在%s，等它做完", s.st.Busy()))
		return
	}
	defer s.st.Idle()
	base, err := s.run.beginTask()
	if err != nil {
		s.fail(w, 400, err)
		return
	}
	defer s.run.endTask()
	ctx, cancel := context.WithTimeout(base, 40*time.Minute)
	defer cancel()
	if err := fn(ctx); err != nil {
		if ctx.Err() != nil {
			s.st.Logf("warn", "%s已停止：当前交易确认后不再发起下一笔", what)
		} else {
			s.st.Logf("bad", "%s失败：%v", what, err)
			s.fail(w, 400, err)
			return
		}
	}
	rctx, rcancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer rcancel()
	_ = s.run.Refresh(rctx)
	s.writeJSON(w, 200, s.snapshot())
}

func (s *Server) handleWithdraw(w http.ResponseWriter, r *http.Request) {
	who, err := s.readWho(r)
	if err != nil {
		s.fail(w, 400, err)
		return
	}
	s.runWrite(w, "提取内部奖励", func(ctx context.Context) error {
		return s.run.WithdrawInternal(ctx, who)
	})
}

func (s *Server) handleClaimCobuild(w http.ResponseWriter, r *http.Request) {
	who, err := s.readWho(r)
	if err != nil {
		s.fail(w, 400, err)
		return
	}
	s.runWrite(w, "领取共建", func(ctx context.Context) error {
		return s.run.ClaimCobuild(ctx, who)
	})
}

func (s *Server) handleClaimReferral(w http.ResponseWriter, r *http.Request) {
	who, err := s.readWho(r)
	if err != nil {
		s.fail(w, 400, err)
		return
	}
	s.runWrite(w, "领取推荐奖励", func(ctx context.Context) error {
		return s.run.ClaimReferral(ctx, who)
	})
}

func (s *Server) handleClaimStipend(w http.ResponseWriter, r *http.Request) {
	who, err := s.readWho(r)
	if err != nil {
		s.fail(w, 400, err)
		return
	}
	s.runWrite(w, "领取活跃津贴", func(ctx context.Context) error {
		return s.run.ClaimStipend(ctx, who)
	})
}

func (s *Server) handleHarvest(w http.ResponseWriter, r *http.Request) {
	who, err := s.readWho(r)
	if err != nil {
		s.fail(w, 400, err)
		return
	}
	s.runWrite(w, "领取收益并归集 FT", func(ctx context.Context) error {
		return s.run.HarvestAndCollect(ctx, who)
	})
}

func (s *Server) handleSweepGas(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Who      []string `json:"who"`
		Range    string   `json:"range"`
		KeepDAI  string   `json:"keepDAI"`
		SweepAll bool     `json:"sweepAll"`
	}
	if err := s.body(r, &b); err != nil {
		s.fail(w, 400, err)
		return
	}
	who, err := s.chooseWho(b.Who, b.Range)
	if err != nil {
		s.fail(w, 400, err)
		return
	}
	keep := parseAmountOrZero("0")
	if !b.SweepAll {
		raw := strings.TrimSpace(b.KeepDAI)
		if raw == "" {
			raw = "0.02"
		}
		parsed, err := parseUnitsAllowZero(raw)
		if err != nil {
			s.fail(w, 400, fmt.Errorf("保留 DAI 数量无效"))
			return
		}
		keep = parsed
	}
	s.runWrite(w, "回收多余 Gas", func(ctx context.Context) error {
		return s.run.SweepGas(ctx, who, keep, b.SweepAll)
	})
}

func (s *Server) handleCollect(w http.ResponseWriter, r *http.Request) {
	who, err := s.readWho(r)
	if err != nil {
		s.fail(w, 400, err)
		return
	}
	s.runWrite(w, "归集 FT", func(ctx context.Context) error {
		return s.run.CollectFT(ctx, who)
	})
}

func (s *Server) handleFundGas(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Who    []string `json:"who"`
		Range  string   `json:"range"`
		Amount string   `json:"amount"`
	}
	if err := s.body(r, &b); err != nil {
		s.fail(w, 400, err)
		return
	}
	who, err := s.chooseWho(b.Who, b.Range)
	if err != nil {
		s.fail(w, 400, err)
		return
	}
	amount, err := parseUnits(b.Amount)
	if err != nil {
		s.fail(w, 400, err)
		return
	}
	s.runWrite(w, "补 Gas", func(ctx context.Context) error {
		return s.run.FundGas(ctx, who, amount)
	})
}

func (s *Server) batchStore() *BatchFundStore {
	if store := s.run.BatchFund(); store != nil {
		return store
	}
	store := LoadBatchFund(s.ks.Path())
	s.run.SetBatchFund(store)
	return store
}

func (s *Server) handleBatchFund(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Contract string `json:"contract"`
	}
	if err := s.body(r, &b); err != nil {
		s.fail(w, 400, err)
		return
	}
	status, err := s.batchStore().Save(b.Contract)
	if err != nil {
		s.fail(w, 400, err)
		return
	}
	if status.Enabled {
		s.st.Logf("ok", "已保存批量补币合约 %s", status.Contract)
	} else {
		s.st.Logf("", "已清空批量补币合约，退回逐笔转账")
	}
	s.writeJSON(w, 200, s.snapshot())
}

func (s *Server) handleBatchFundApprove(w http.ResponseWriter, r *http.Request) {
	var b struct{}
	if r.Body != nil && r.ContentLength != 0 {
		if err := s.body(r, &b); err != nil {
			s.fail(w, 400, err)
			return
		}
	}
	s.runWrite(w, "授权批量补币", func(ctx context.Context) error {
		return s.run.ApproveBatchFund(ctx)
	})
}

func (s *Server) handleFundFT(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Who    []string `json:"who"`
		Range  string   `json:"range"`
		Amount string   `json:"amount"`
		Mode   string   `json:"mode"`
	}
	if err := s.body(r, &b); err != nil {
		s.fail(w, 400, err)
		return
	}
	who, err := s.chooseWho(b.Who, b.Range)
	if err != nil {
		s.fail(w, 400, err)
		return
	}
	amount, err := parseUnits(b.Amount)
	if err != nil {
		s.fail(w, 400, err)
		return
	}
	s.runWrite(w, "分发 FT", func(ctx context.Context) error {
		return s.run.FundFT(ctx, who, b.Mode, amount)
	})
}

func (s *Server) handlePrepare(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Who              []string `json:"who"`
		Range            string   `json:"range"`
		Master           string   `json:"master"`
		HeroID           *int     `json:"heroId"`
		Sect             *int     `json:"sect"`
		SectMode         string   `json:"sectMode"`
		AutoFundGas      *bool    `json:"autoFundGas"`
		AutoGasTargetDAI string   `json:"autoGasTargetDAI"`
	}
	if err := s.body(r, &b); err != nil {
		s.fail(w, 400, err)
		return
	}
	who, err := s.chooseWho(b.Who, b.Range)
	if err != nil {
		s.fail(w, 400, err)
		return
	}
	var master common.Address
	if strings.TrimSpace(b.Master) != "" {
		master, err = parseHexAddr(b.Master)
		if err != nil {
			s.fail(w, 400, err)
			return
		}
	}
	plan, err := ParseSectPlan(b.SectMode, b.HeroID, b.Sect)
	if err != nil {
		s.fail(w, 400, err)
		return
	}
	opts, err := parseAutoGasOpts(b.AutoFundGas, b.AutoGasTargetDAI)
	if err != nil {
		s.fail(w, 400, err)
		return
	}
	s.run.SetAutoGas(opts)
	s.runWrite(w, "一键准备", func(ctx context.Context) error {
		s.st.Logf("", "一键准备：各席位用自己的私钥依次补 Gas、拜师、授权 FT，不改 EIP-7702。门派模式 %s", plan.Mode)
		return s.run.Prepare(ctx, who, master, plan)
	})
}

func (s *Server) readWho(r *http.Request) ([]common.Address, error) {
	var b struct {
		Who              []string `json:"who"`
		Range            string   `json:"range"`
		AutoFundGas      *bool    `json:"autoFundGas"`
		AutoGasTargetDAI string   `json:"autoGasTargetDAI"`
	}
	if err := s.body(r, &b); err != nil {
		return nil, err
	}
	opts, err := parseAutoGasOpts(b.AutoFundGas, b.AutoGasTargetDAI)
	if err != nil {
		return nil, err
	}
	s.run.SetAutoGas(opts)
	return s.chooseWho(b.Who, b.Range)
}

func parseAddrs(in []string) ([]common.Address, error) {
	seen := map[common.Address]bool{}
	var out []common.Address
	for _, value := range in {
		a, err := parseHexAddr(value)
		if err != nil {
			return nil, err
		}
		if !seen[a] {
			seen[a] = true
			out = append(out, a)
		}
	}
	return out, nil
}

func Listen(addr string) (net.Listener, error) {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, fmt.Errorf("监听地址 %q 格式不对（要像 127.0.0.1:8931）", addr)
	}
	if host != "127.0.0.1" && host != "localhost" && host != "::1" {
		return nil, fmt.Errorf("为了安全只允许绑 127.0.0.1，你写的是 %q", host)
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, err
	}
	log.Printf("  监听 %s", ln.Addr())
	return ln, nil
}

func ListenAuto(addr string) (net.Listener, error) {
	host, portStr, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, fmt.Errorf("监听地址 %q 格式不对（要像 127.0.0.1:8931）", addr)
	}
	base, err := strconv.Atoi(portStr)
	if err != nil {
		return nil, fmt.Errorf("端口 %q 不是数字", portStr)
	}
	var last error
	for i := 0; i < 20; i++ {
		ln, err := Listen(net.JoinHostPort(host, strconv.Itoa(base+i)))
		if err == nil {
			if i > 0 {
				log.Printf("  （%d 被别的程序占着，换到 %d）", base, base+i)
			}
			return ln, nil
		}
		last = err
		if !isAddrInUse(err) {
			return nil, err
		}
	}
	return nil, fmt.Errorf("%d 往后 20 个端口都被占着：%w", base, last)
}

func isAddrInUse(err error) bool {
	return errors.Is(err, syscall.EADDRINUSE) || strings.Contains(strings.ToLower(err.Error()), "address already in use")
}
