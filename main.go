package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"math/big"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"syscall"
	"time"
)

func main() {
	log.SetFlags(log.Ltime)

	addr := flag.String("addr", defaultAddr, "监听地址（只允许本机，例如 127.0.0.1:8931）")
	port := flag.Int("port", 0, "监听端口；设置后覆盖 -addr 里的端口，常用 8931")
	keyfile := flag.String("keys", defaultKeyfile(), "加密密钥文件，可直接指向已有 fun-game-bot-keystore v3 的 keys.json")
	rpc := flag.String("rpc", "", "指定一个 RPC（留空用内置的三个，会自动切换）")
	idle := flag.Duration("idle-lock", 30*time.Minute, "空闲多久自动上锁，0 表示不自动")
	gwei := flag.Int64("gas-price", 12, "gas 价格（gwei）")
	gasFloor := flag.Uint64("gas-floor", defaultGasFloor, "单笔交易 Gas 下限")
	noOpen := flag.Bool("no-open", false, "不要自动打开浏览器")
	addKind := flag.String("add", "", "在终端里导号：master / member")
	flag.Parse()

	listenAddr, explicitPort, err := resolveListen(*addr, *port)
	if err != nil {
		log.Fatalf("  %v", err)
	}
	*addr = listenAddr

	absKeys, err := filepath.Abs(*keyfile)
	if err != nil {
		log.Fatal(err)
	}
	*keyfile = absKeys

	if *addKind != "" {
		if err := runAdd(*addKind, *keyfile); err != nil {
			log.Fatalf("  %v", err)
		}
		return
	}

	releaseSystem, err := lockSystem(*keyfile)
	if err != nil {
		log.Fatal(err)
	}
	defer releaseSystem()

	rpcs := append([]string{}, defaultRPCs...)
	if *rpc != "" {
		rpcs = append([]string{*rpc}, rpcs...)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	chain := NewChain(rpcs, chainID)
	if *gwei < 1 {
		log.Fatalf("  gas 价格无效：%d", *gwei)
	}
	chain.SetGasPrice(new(big.Int).Mul(big.NewInt(*gwei), big.NewInt(1e9)))
	chain.SetGasFloor(*gasFloor)

	ks := NewKeystore(*keyfile, *idle)
	if err := ks.Load(); err != nil {
		log.Fatalf("  读密钥文件失败：%v", err)
	}
	st := NewState()
	run := NewRunner(chain, ks, st)
	run.SetBatchFund(LoadBatchFund(*keyfile))
	srv, err := NewServer(ks, st, run, chain)
	if err != nil {
		log.Fatalf("  起服务失败：%v", err)
	}

	explicit := explicitPort
	flag.Visit(func(f *flag.Flag) {
		if f.Name == "addr" || f.Name == "port" {
			explicit = true
		}
	})
	listen := ListenAuto
	if explicit {
		listen = Listen
	}
	ln, err := listen(*addr)
	if err != nil {
		log.Fatalf("  %v", err)
	}

	log.Printf("  凌烟阁本地工作台 · FunTang / FT · %s", currentVersion())
	log.Printf("  密钥文件  %s%s", *keyfile, existsNote(ks.Exists()))
	log.Printf("  环境      Anubis 主网 · chainId %d", chainID)
	url := "http://" + ln.Addr().String() + "/?t=" + srv.Token()
	log.Printf("  分享启动日志或截图前，请遮住完整登录链接（含访问令牌）：\n    %s", url)
	if !*noOpen {
		go openBrowser(url)
	}

	go func() {
		_ = run.Refresh(ctx)
		t := time.NewTicker(12 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				if st.Busy() == "" {
					_ = run.Refresh(ctx)
				}
			}
		}
	}()
	go ks.AutoLockLoop(ctx, func(d time.Duration) {
		st.Logf("warn", "空闲 %s，已自动上锁 —— 私钥已从内存清除", d.Round(time.Minute))
	}, func() func() {
		if st.Busy() != "" || run.Progress().Running {
			return nil
		}
		return func() {}
	})

	httpSrv := &http.Server{
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      45 * time.Minute,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    16 << 10,
	}
	go func() {
		if err := httpSrv.Serve(ln); err != nil && err != http.ErrServerClosed {
			log.Printf("  服务退出：%v", err)
		}
	}()

	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	<-sig
	log.Printf("  正在退出，清掉内存里的私钥")
	run.Stop()
	cancel()
	ks.Lock()
	sctx, scancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer scancel()
	_ = httpSrv.Shutdown(sctx)
}

func resolveListen(addr string, port int) (string, bool, error) {
	if port == 0 {
		return addr, false, nil
	}
	if port < 1 || port > 65535 {
		return "", false, fmt.Errorf("端口 %d 不合法", port)
	}
	host, _, err := net.SplitHostPort(addr)
	if err != nil || host == "" {
		host = "127.0.0.1"
	}
	return net.JoinHostPort(host, strconv.Itoa(port)), true, nil
}

func existsNote(ok bool) string {
	if ok {
		return ""
	}
	return "（还不存在，导入第一个号时创建）"
}
