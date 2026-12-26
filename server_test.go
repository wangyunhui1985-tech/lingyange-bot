package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func testServer(t *testing.T) (*Server, *Keystore, string) {
	t.Helper()
	dir := secureTempDir(t)
	path := filepath.Join(dir, "keys.json")
	ks := NewKeystore(path, 30*time.Minute)
	if err := ks.AddSeat(testPassword, "master", "主号", testMnemonic(t), ""); err != nil {
		t.Fatal(err)
	}
	if err := ks.Load(); err != nil {
		t.Fatal(err)
	}
	st := NewState()
	chain := NewChain([]string{"http://127.0.0.1:1"}, chainID)
	run := NewRunner(chain, ks, st)
	srv, err := NewServer(ks, st, run, chain)
	if err != nil {
		t.Fatal(err)
	}
	return srv, ks, srv.Token()
}

func TestAPIAuthGuardUnlock(t *testing.T) {
	srv, ks, token := testServer(t)
	h := srv.Handler()

	req := httptest.NewRequest(http.MethodGet, "/api/state", nil)
	req.Host = "127.0.0.1:8931"
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 401 {
		t.Fatalf("missing token status %d", rec.Code)
	}

	req = httptest.NewRequest(http.MethodGet, "/api/state", nil)
	req.Host = "example.com"
	req.Header.Set("X-Token", token)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 403 {
		t.Fatalf("non-local host status %d", rec.Code)
	}

	req = httptest.NewRequest(http.MethodPost, "/api/play/start", strings.NewReader(`{"who":[],"rounds":1}`))
	req.Host = "127.0.0.1:8931"
	req.Header.Set("X-Token", token)
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 403 {
		t.Fatalf("locked write status %d body %s", rec.Code, rec.Body.String())
	}

	body, _ := json.Marshal(map[string]string{"password": testPassword})
	req = httptest.NewRequest(http.MethodPost, "/api/unlock", bytes.NewReader(body))
	req.Host = "127.0.0.1:8931"
	req.Header.Set("X-Token", token)
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("unlock status %d body %s", rec.Code, rec.Body.String())
	}
	if ks.Locked() {
		t.Fatal("unlock did not open vault")
	}

	req = httptest.NewRequest(http.MethodGet, "/api/version", nil)
	req.Host = "127.0.0.1:8931"
	req.Header.Set("X-Token", token)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("version status %d body %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"version"`) {
		t.Fatalf("version body %s", rec.Body.String())
	}

	req = httptest.NewRequest(http.MethodGet, "/api/state?t="+token, nil)
	req.Host = "localhost:8931"
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("query token status %d", rec.Code)
	}
}

func TestAutoGasRequestFields(t *testing.T) {
	srv, ks, token := testServer(t)
	h := srv.Handler()

	body, _ := json.Marshal(map[string]string{"password": testPassword})
	req := httptest.NewRequest(http.MethodPost, "/api/unlock", bytes.NewReader(body))
	req.Host = "127.0.0.1:8931"
	req.Header.Set("X-Token", token)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("unlock status %d body %s", rec.Code, rec.Body.String())
	}

	master := ks.MasterMeta().Address
	bad := fmt.Sprintf(`{"who":["%s"],"autoFundGas":true,"autoGasTargetDAI":"abc"}`, master)
	req = httptest.NewRequest(http.MethodPost, "/api/withdraw", strings.NewReader(bad))
	req.Host = "127.0.0.1:8931"
	req.Header.Set("X-Token", token)
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 400 {
		t.Fatalf("invalid autoGasTargetDAI status %d body %s", rec.Code, rec.Body.String())
	}

	off := false
	opts, err := parseAutoGasOpts(&off, "0.2")
	if err != nil || opts.Enabled {
		t.Fatalf("autoFundGas false should disable: %+v %v", opts, err)
	}
}

func TestUpdateApplyRejectsBusyTask(t *testing.T) {
	srv, _, token := testServer(t)
	if !srv.st.TryBusy("每日开打") {
		t.Fatal("could not mark busy")
	}
	h := srv.Handler()
	req := httptest.NewRequest(http.MethodPost, "/api/update/apply", strings.NewReader(`{}`))
	req.Host = "127.0.0.1:8931"
	req.Header.Set("X-Token", token)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 400 {
		t.Fatalf("busy update status %d body %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "请先停止当前任务") {
		t.Fatalf("busy update body %s", rec.Body.String())
	}
}

func TestPrepareRejectsHeroIDOutOfRange(t *testing.T) {
	srv, ks, token := testServer(t)
	h := srv.Handler()

	body, _ := json.Marshal(map[string]string{"password": testPassword})
	req := httptest.NewRequest(http.MethodPost, "/api/unlock", bytes.NewReader(body))
	req.Host = "127.0.0.1:8931"
	req.Header.Set("X-Token", token)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("unlock status %d body %s", rec.Code, rec.Body.String())
	}

	master := ks.MasterMeta().Address
	payload := fmt.Sprintf(`{"who":["%s"],"master":"0x0000000000000000000000000000000000000001","heroId":24}`, master)
	req = httptest.NewRequest(http.MethodPost, "/api/prepare", strings.NewReader(payload))
	req.Host = "127.0.0.1:8931"
	req.Header.Set("X-Token", token)
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 400 {
		t.Fatalf("heroId 24 status %d body %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "门派编号") {
		t.Fatalf("expected heroId error, got %s", rec.Body.String())
	}
}

func TestPrepareRejectsUnknownSectMode(t *testing.T) {
	srv, ks, token := testServer(t)
	h := srv.Handler()

	body, _ := json.Marshal(map[string]string{"password": testPassword})
	req := httptest.NewRequest(http.MethodPost, "/api/unlock", bytes.NewReader(body))
	req.Host = "127.0.0.1:8931"
	req.Header.Set("X-Token", token)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("unlock status %d body %s", rec.Code, rec.Body.String())
	}

	master := ks.MasterMeta().Address
	payload := fmt.Sprintf(`{"who":["%s"],"sectMode":"shuffle"}`, master)
	req = httptest.NewRequest(http.MethodPost, "/api/prepare", strings.NewReader(payload))
	req.Host = "127.0.0.1:8931"
	req.Header.Set("X-Token", token)
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 400 {
		t.Fatalf("unknown sectMode status %d body %s", rec.Code, rec.Body.String())
	}
}

func TestPrepareAcceptsSeatRange(t *testing.T) {
	srv, _, token := testServer(t)
	h := srv.Handler()

	body, _ := json.Marshal(map[string]string{"password": testPassword})
	req := httptest.NewRequest(http.MethodPost, "/api/unlock", bytes.NewReader(body))
	req.Host = "127.0.0.1:8931"
	req.Header.Set("X-Token", token)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("unlock status %d body %s", rec.Code, rec.Body.String())
	}

	req = httptest.NewRequest(http.MethodPost, "/api/prepare", strings.NewReader(`{"range":"1-47","heroId":1}`))
	req.Host = "127.0.0.1:8931"
	req.Header.Set("X-Token", token)
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 400 {
		t.Fatalf("missing range seats status %d body %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "席位") {
		t.Fatalf("expected missing seat error, got %s", rec.Body.String())
	}
}

func TestUnlockDoesNotRewriteVault(t *testing.T) {
	srv, ks, token := testServer(t)
	before, err := os.ReadFile(ks.Path())
	if err != nil {
		t.Fatal(err)
	}
	body, _ := json.Marshal(map[string]string{"password": testPassword})
	req := httptest.NewRequest(http.MethodPost, "/api/unlock", bytes.NewReader(body))
	req.Host = "127.0.0.1:8931"
	req.Header.Set("X-Token", token)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("unlock status %d body %s", rec.Code, rec.Body.String())
	}
	after, err := os.ReadFile(ks.Path())
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) {
		t.Fatal("API unlock rewrote keys.json")
	}
}

func TestEmbeddedUIAndJSSyntax(t *testing.T) {
	srv, _, token := testServer(t)
	h := srv.Handler()

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Host = "127.0.0.1:8931"
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("index status %d", rec.Code)
	}
	page, _ := io.ReadAll(rec.Body)
	if !bytes.Contains(page, []byte("凌烟阁")) {
		t.Fatal("embedded index missing title")
	}
	if !bytes.Contains(page, []byte("一键准备")) || !bytes.Contains(page, []byte("EIP-7702")) {
		t.Fatal("embedded index missing prepare or EIP-7702 coexistence note")
	}
	if !bytes.Contains(page, []byte("自动随机分配")) || !bytes.Contains(page, []byte("10 · 李靖（卫国公）")) || !bytes.Contains(page, []byte("23 · 秦琼（胡国公）")) {
		t.Fatal("embedded index missing sect dropdown")
	}
	if !bytes.Contains(page, []byte("LIVE CONSOLE")) || !bytes.Contains(page, []byte("收起账号列表")) || !bytes.Contains(page, []byte("groupPills")) {
		t.Fatal("embedded index missing grouped board or live console")
	}
	if !bytes.Contains(page, []byte("一键更新")) || !bytes.Contains(page, []byte("立即一键更新")) {
		t.Fatal("embedded index missing one-click update controls")
	}
	if !bytes.Contains(page, []byte("小号 FT 不够入场费时由主号自动补足差额")) {
		t.Fatal("embedded index missing auto FT checkbox")
	}
	if !bytes.Contains(page, []byte("能打就打 · 可执行账号先入场")) || !bytes.Contains(page, []byte("按 24 人满桌凑批")) || !bytes.Contains(page, []byte("逐个串行 · 稳健单发")) {
		t.Fatal("embedded index missing entry mode selector")
	}
	if !bytes.Contains(page, []byte("打满全部体力（按链上实际体力）")) {
		t.Fatal("embedded index missing full-stamina default")
	}
	if bytes.Contains(page, []byte(`max="12"`)) || bytes.Contains(page, []byte("每天最多 12 局")) {
		t.Fatal("embedded index still hard-caps play at 12 rounds")
	}
	if !bytes.Contains(page, []byte("自定义局数也可以大于 12")) {
		t.Fatal("embedded index missing note that custom rounds may exceed 12")
	}
	if !bytes.Contains(page, []byte("一笔补币")) || !bytes.Contains(page, []byte("保存合约地址")) || !bytes.Contains(page, []byte("一次性授权 FT 和 DAI")) {
		t.Fatal("embedded index missing batch fund card")
	}
	js, err := os.ReadFile("public/app.js")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(js, []byte("选本组")) || !bytes.Contains(js, []byte("取消本组")) || !bytes.Contains(js, []byte("▾ 展开")) || !bytes.Contains(js, []byte("▴ 收起")) {
		t.Fatal("app.js missing per-group select or collapse controls")
	}
	if !bytes.Contains(js, []byte("每号打满链上剩余体力")) || !bytes.Contains(js, []byte("function roundsNote()")) {
		t.Fatal("app.js missing full-stamina play note")
	}
	if !bytes.Contains(js, []byte("function playConfirmText()")) || !bytes.Contains(js, []byte("预演 Dry-Run")) {
		t.Fatal("app.js missing instant play confirm text")
	}
	playIdx := bytes.Index(js, []byte(`$("btnPlay").addEventListener`))
	previewIdx := bytes.Index(js, []byte(`$("btnPreview").addEventListener`))
	if playIdx < 0 || previewIdx < 0 {
		t.Fatal("app.js missing play or preview handlers")
	}
	playHandler := js[playIdx:]
	if next := bytes.Index(playHandler[1:], []byte("$(\"btn")); next >= 0 {
		playHandler = playHandler[:next+1]
	}
	if bytes.Contains(playHandler, []byte("/api/preview")) {
		t.Fatal("start play must not call /api/preview before the confirm dialog")
	}
	if rec.Header().Get("Content-Security-Policy") == "" || rec.Header().Get("Referrer-Policy") != "no-referrer" {
		t.Fatal("missing security headers")
	}

	req = httptest.NewRequest(http.MethodGet, "/app.js", nil)
	req.Host = "127.0.0.1:8931"
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("app.js status %d", rec.Code)
	}

	req = httptest.NewRequest(http.MethodGet, "/style.css", nil)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("style.css status %d", rec.Code)
	}

	if _, err := os.Stat("public/app.js"); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("node", "--check", "public/app.js")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("node --check failed: %v\n%s", err, out)
	}
	_ = token
}
