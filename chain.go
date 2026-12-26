package main

import (
	"context"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"sync"
	"time"

	"github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/ethclient"
	"github.com/ethereum/go-ethereum/rpc"
)

const rpcCooldown = 90 * time.Second

type rpcHealth struct {
	coolUntil time.Time
	lastOK    time.Time
	latency   time.Duration
}

type Chain struct {
	mu          sync.Mutex
	dialMu      sync.Mutex
	sendMu      sync.Mutex
	senderLocks map[common.Address]*sync.Mutex
	rpcs        []string
	health      []rpcHealth
	cur         int
	c           *ethclient.Client
	chainID     int64
	gasPrice    *big.Int
	gasFloor    uint64
}

func NewChain(rpcs []string, id int64) *Chain {
	return &Chain{rpcs: rpcs, health: make([]rpcHealth, len(rpcs)), chainID: id, gasPrice: defaultGasPrice(), gasFloor: defaultGasFloor}
}

func rpcCooling(h rpcHealth, now time.Time) bool {
	return !h.coolUntil.IsZero() && now.Before(h.coolUntil)
}

// pickRPC prefers a recently successful, fast endpoint and skips nodes that
// just timed out. If every node is cooling, it still returns the one whose
// cooldown ends first so the bot never gets stuck with no candidate.
func pickRPC(health []rpcHealth, now time.Time) int {
	if len(health) == 0 {
		return 0
	}
	best := -1
	for i, h := range health {
		if rpcCooling(h, now) {
			continue
		}
		if best < 0 || rpcBetter(h, health[best]) {
			best = i
		}
	}
	if best >= 0 {
		return best
	}
	best = 0
	for i := 1; i < len(health); i++ {
		if health[i].coolUntil.Before(health[best].coolUntil) {
			best = i
		}
	}
	return best
}

func rpcBetter(a, b rpcHealth) bool {
	if a.lastOK.IsZero() != b.lastOK.IsZero() {
		return !a.lastOK.IsZero()
	}
	if !a.lastOK.Equal(b.lastOK) {
		return a.lastOK.After(b.lastOK)
	}
	if a.latency == 0 && b.latency == 0 {
		return false
	}
	if a.latency == 0 {
		return false
	}
	if b.latency == 0 {
		return true
	}
	return a.latency < b.latency
}

func (c *Chain) markRPCOK(i int, latency time.Duration) {
	if i < 0 || i >= len(c.health) {
		return
	}
	c.health[i].coolUntil = time.Time{}
	c.health[i].lastOK = time.Now()
	if latency > 0 {
		c.health[i].latency = latency
	}
}

func (c *Chain) markRPCFail(i int) {
	if i < 0 || i >= len(c.health) {
		return
	}
	c.health[i].coolUntil = time.Now().Add(rpcCooldown)
}

func (c *Chain) SetGasPrice(wei *big.Int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.gasPrice = new(big.Int).Set(wei)
}

func (c *Chain) GasPrice() *big.Int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return new(big.Int).Set(c.gasPrice)
}

func (c *Chain) SetGasFloor(n uint64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if n == 0 {
		n = defaultGasFloor
	}
	c.gasFloor = n
}

func (c *Chain) GasFloor() uint64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.gasFloor
}

func (c *Chain) client(ctx context.Context) (*ethclient.Client, error) {
	c.dialMu.Lock()
	defer c.dialMu.Unlock()
	c.mu.Lock()
	if cl := c.c; cl != nil {
		c.mu.Unlock()
		return cl, nil
	}
	now := time.Now()
	start := pickRPC(c.health, now)
	c.mu.Unlock()
	var last error
	tried := map[int]bool{}
	for attempt := 0; attempt < len(c.rpcs); attempt++ {
		c.mu.Lock()
		i := start
		if attempt > 0 {
			i = pickRPC(c.health, time.Now())
			if tried[i] {
				for offset := 0; offset < len(c.rpcs); offset++ {
					cand := (start + attempt + offset) % len(c.rpcs)
					if !tried[cand] {
						i = cand
						break
					}
				}
			}
		}
		c.mu.Unlock()
		if tried[i] {
			break
		}
		tried[i] = true
		started := time.Now()
		attemptCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
		cl, err := ethclient.DialContext(attemptCtx, c.rpcs[i])
		if err == nil {
			var id *big.Int
			id, err = cl.ChainID(attemptCtx)
			if err == nil && id.Cmp(big.NewInt(c.chainID)) != 0 {
				err = fmt.Errorf("RPC 的 chainId 是 %s，应该是 %d", id, c.chainID)
			}
		}
		cancel()
		if err != nil {
			if cl != nil {
				cl.Close()
			}
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			c.mu.Lock()
			c.markRPCFail(i)
			c.mu.Unlock()
			last = err
			continue
		}
		c.mu.Lock()
		c.c, c.cur = cl, i
		c.markRPCOK(i, time.Since(started))
		c.mu.Unlock()
		return cl, nil
	}
	return nil, fmt.Errorf("当前没有可用节点：%w", last)
}

func (c *Chain) retry(ctx context.Context, fn func(context.Context, *ethclient.Client) error) error {
	var last error
	for attempt := 0; attempt < len(c.rpcs)*2; attempt++ {
		cl, err := c.client(ctx)
		if err != nil {
			return err
		}
		started := time.Now()
		attemptCtx, cancel := context.WithTimeout(ctx, 12*time.Second)
		err = fn(attemptCtx, cl)
		cancel()
		if err == nil {
			c.mu.Lock()
			c.markRPCOK(c.cur, time.Since(started))
			c.mu.Unlock()
			return nil
		}
		last = err
		if isCallRevert(err) {
			return err
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		c.mu.Lock()
		if c.c == cl {
			c.markRPCFail(c.cur)
			c.c.Close()
			c.c = nil
			c.cur = pickRPC(c.health, time.Now())
		}
		c.mu.Unlock()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(120 * time.Millisecond):
		}
	}
	return last
}

func (c *Chain) BlockNumber(ctx context.Context) (uint64, error) {
	var n uint64
	err := c.retry(ctx, func(ctx context.Context, cl *ethclient.Client) error {
		v, err := cl.BlockNumber(ctx)
		n = v
		return err
	})
	return n, err
}

func (c *Chain) BlockTimestamp(ctx context.Context) (uint64, error) {
	var ts uint64
	err := c.retry(ctx, func(ctx context.Context, cl *ethclient.Client) error {
		header, err := cl.HeaderByNumber(ctx, nil)
		if err != nil {
			return err
		}
		ts = header.Time
		return nil
	})
	return ts, err
}

func (c *Chain) NativeBalance(ctx context.Context, a common.Address) (*big.Int, error) {
	// Anubis gas is the DAI ERC-20. The node balance mirrors this token, and
	// balanceOf is the balance transfers actually spend.
	return c.CallUint(ctx, ContractDAI, encodeVerified(selBalanceOf, encodeAddress(a)))
}

func (c *Chain) EstimateDAITransferGas(ctx context.Context, from, recipient common.Address, amount *big.Int) uint64 {
	tx := buildDAITransfer(recipient, amount)
	estimated, err := c.estimateGasRaw(ctx, from, tx.To, tx.Data, tx.Value)
	if err != nil {
		return DAITransferGasLimit(0)
	}
	return DAITransferGasLimit(estimated)
}

func (c *Chain) SendDAI(ctx context.Context, from *Seat, recipient common.Address, amount *big.Int) (*types.Receipt, error) {
	if amount == nil || amount.Sign() <= 0 {
		return nil, fmt.Errorf("DAI 数量须大于 0")
	}
	tx := buildDAITransfer(recipient, amount)
	gas := c.EstimateDAITransferGas(ctx, from.Address, recipient, amount)
	return c.SendTx(ctx, from, tx.To, tx.Data, tx.Value, gas)
}

func (c *Chain) PendingNonce(ctx context.Context, a common.Address) (uint64, error) {
	var n uint64
	err := c.retry(ctx, func(ctx context.Context, cl *ethclient.Client) error {
		v, err := cl.PendingNonceAt(ctx, a)
		n = v
		return err
	})
	return n, err
}

func (c *Chain) Call(ctx context.Context, to common.Address, data []byte) ([]byte, error) {
	return c.call(ctx, common.Address{}, to, data)
}

// CallFrom runs a free eth_call as from. Claim preflight uses the seat address
// so the node evaluates the same sender that would sign the later transaction.
func (c *Chain) CallFrom(ctx context.Context, from, to common.Address, data []byte) ([]byte, error) {
	return c.call(ctx, from, to, data)
}

func (c *Chain) call(ctx context.Context, from, to common.Address, data []byte) ([]byte, error) {
	var out []byte
	err := c.retry(ctx, func(ctx context.Context, cl *ethclient.Client) error {
		msg := ethereum.CallMsg{To: &to, Data: data}
		if from != (common.Address{}) {
			msg.From = from
		}
		v, err := cl.CallContract(ctx, msg, nil)
		out = v
		return err
	})
	return out, err
}

func (c *Chain) CallBatch(ctx context.Context, reqs []rpc.BatchElem) error {
	return c.retry(ctx, func(ctx context.Context, cl *ethclient.Client) error {
		return cl.Client().BatchCallContext(ctx, reqs)
	})
}

func (c *Chain) EstimateGas(ctx context.Context, from, to common.Address, data []byte, value *big.Int) (uint64, error) {
	estimated, err := c.estimateGasRaw(ctx, from, to, data, value)
	if err != nil {
		return 0, err
	}
	return clampGas(estimated, c.GasFloor())
}

func (c *Chain) estimateGasRaw(ctx context.Context, from, to common.Address, data []byte, value *big.Int) (uint64, error) {
	var estimated uint64
	err := c.retry(ctx, func(ctx context.Context, cl *ethclient.Client) error {
		msg := ethereum.CallMsg{From: from, To: &to, Data: data, GasPrice: c.GasPrice(), Value: value}
		v, err := cl.EstimateGas(ctx, msg)
		estimated = v
		return err
	})
	return estimated, err
}

func (c *Chain) SendTx(ctx context.Context, from *Seat, to common.Address, data []byte, value *big.Int, gas uint64) (*types.Receipt, error) {
	if value == nil {
		value = big.NewInt(0)
	}
	if value.Sign() > 0 {
		return nil, fmt.Errorf("Native token not supported; use DAI for gas and send via ERC20 transfer")
	}
	if gas == 0 {
		var err error
		gas, err = c.EstimateGas(ctx, from.Address, to, data, value)
		if err != nil {
			gas, err = clampGas(0, c.GasFloor())
			if err != nil {
				return nil, err
			}
		}
	} else if to == ContractDAI {
		gas = DAITransferGasLimit(gas)
	} else {
		var err error
		gas, err = clampGas(gas, c.GasFloor())
		if err != nil {
			return nil, err
		}
	}
	if gas >= maxTxGas {
		return nil, fmt.Errorf("交易 Gas %d 超过节点单笔上限 %d，未广播", gas, maxTxGas)
	}
	unlock := c.lockSender(from.Address)
	defer unlock()
	nonce, err := c.PendingNonce(ctx, from.Address)
	if err != nil {
		return nil, err
	}
	tx := types.NewTx(&types.LegacyTx{
		Nonce:    nonce,
		To:       &to,
		Value:    value,
		Gas:      gas,
		GasPrice: c.GasPrice(),
		Data:     data,
	})
	signed, err := from.signTx(tx, types.NewEIP155Signer(big.NewInt(c.chainID)))
	if err != nil {
		return nil, err
	}
	err = c.retry(ctx, func(ctx context.Context, cl *ethclient.Client) error {
		sendErr := cl.SendTransaction(ctx, signed)
		if sendErr != nil && alreadyInFlight(sendErr) {
			return nil
		}
		return sendErr
	})
	if err != nil {
		return nil, err
	}
	wctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Minute)
	defer cancel()
	return c.WaitReceipt(wctx, signed.Hash())
}

func (c *Chain) lockSender(addr common.Address) func() {
	c.sendMu.Lock()
	if c.senderLocks == nil {
		c.senderLocks = map[common.Address]*sync.Mutex{}
	}
	lock := c.senderLocks[addr]
	if lock == nil {
		lock = &sync.Mutex{}
		c.senderLocks[addr] = lock
	}
	c.sendMu.Unlock()
	lock.Lock()
	return lock.Unlock
}

func (c *Chain) WaitReceipt(ctx context.Context, h common.Hash) (*types.Receipt, error) {
	deadline := time.Now().Add(3 * time.Minute)
	for {
		var rec *types.Receipt
		err := c.retry(ctx, func(ctx context.Context, cl *ethclient.Client) error {
			r, err := cl.TransactionReceipt(ctx, h)
			if err == ethereum.NotFound {
				return nil
			}
			if err != nil {
				return err
			}
			rec = r
			return nil
		})
		if err == nil && rec != nil {
			if rec.Status == 0 {
				return rec, fmt.Errorf("交易失败（已回滚）：%s", h.Hex())
			}
			return rec, nil
		}
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("等回执超时，交易可能还在队列里：%s", h.Hex())
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(500 * time.Millisecond):
		}
	}
}

func (c *Chain) CallUint(ctx context.Context, to common.Address, data []byte) (*big.Int, error) {
	out, err := c.Call(ctx, to, data)
	if err != nil {
		return nil, err
	}
	return decodeUint(out)
}

func (c *Chain) CallBool(ctx context.Context, to common.Address, data []byte) (bool, error) {
	out, err := c.Call(ctx, to, data)
	if err != nil {
		return false, err
	}
	return decodeBool(out)
}

func (c *Chain) CallAddress(ctx context.Context, to common.Address, data []byte) (common.Address, error) {
	out, err := c.Call(ctx, to, data)
	if err != nil {
		return common.Address{}, err
	}
	return decodeAddress(out)
}

func isCallRevert(err error) bool {
	if err == nil {
		return false
	}
	m := strings.ToLower(err.Error())
	for _, k := range []string{"execution reverted", "revert", "insufficient funds", "nonce too low", "already known"} {
		if strings.Contains(m, k) {
			return true
		}
	}
	var rpcErr rpc.Error
	return errors.As(err, &rpcErr)
}

// isContractRevert reports a contract rejection from eth_call. Transport and
// node failures are not treated as "nothing to claim".
func isContractRevert(err error) bool {
	if err == nil {
		return false
	}
	m := strings.ToLower(err.Error())
	for _, k := range []string{"execution reverted", "nothing to claim", "revert"} {
		if strings.Contains(m, k) {
			return true
		}
	}
	return false
}

func alreadyInFlight(err error) bool {
	m := strings.ToLower(strings.TrimSpace(err.Error()))
	return m == "known transaction" || strings.Contains(m, "already known") || strings.Contains(m, "already imported")
}

func hexData(b []byte) hexutil.Bytes { return b }

func shortAddr(a common.Address) string {
	h := a.Hex()
	if len(h) < 10 {
		return h
	}
	return h[:6] + "…" + h[len(h)-4:]
}

var errBusyInstance = errors.New("此目录已有程序运行，请使用原页面或换一个文件夹")
