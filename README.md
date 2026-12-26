# 凌烟阁 Bot（lingyange-bot）

Anubis Chain（chainId 6714）上的凌烟阁 / FunTang 自动代打与多账号管理工具。程序只在你自己的电脑上运行，私钥只保存在本机加密文件里，不会改写 EIP-7702 委托，源码开源，可以自行审计。

- **纯本地运行**：打开的是 `http://127.0.0.1:8931`，不是网上的托管服务。
- **密钥不出本机**：助记词和私钥加密保存在本地 `keys.json`。
- **可与 FunBot 共存**：每个席位用自己的私钥签名，不会覆盖已有的 EIP-7702 委托。
- **兼容已有账号文件**：可直接读取 FUNBOT 的 `fun-game-bot-keystore` v3 `keys.json`。解锁和刷新只读取，不会改写；只有导入、派生、改名、删除才会保存。

本仓库不包含任何个人钱包地址、私钥、助记词或密码。

## 方式一：直接下载预编译安装包（推荐，免装 Go）

打开最新版本页面：

**[https://github.com/wangyunhui1985-tech/lingyange-bot/releases/latest](https://github.com/wangyunhui1985-tech/lingyange-bot/releases/latest)**

按自己的电脑下载对应压缩包：

| 压缩包 | 适用电脑 |
| --- | --- |
| `lingyange-bot-v1.2.0-darwin-arm64.zip` | Mac，M 系列芯片 |
| `lingyange-bot-v1.2.0-darwin-amd64.zip` | Mac，Intel 芯片 |
| `lingyange-bot-v1.2.0-windows-amd64.zip` | Windows 64 位 |
| `lingyange-bot-v1.2.0-linux-amd64.zip` | Linux 64 位 |

三步开始：

1. 解压下载的 ZIP。
2. Mac 双击 `启动凌烟阁Bot.command`。Windows 双击 `启动凌烟阁Bot.bat`。Linux 在解压目录执行 `./lingyange-bot`。
3. 浏览器会自动打开 `http://127.0.0.1:8931`。进入 **设置**，导入已有主号和队员，或生成新钱包。

macOS 如果提示无法打开未签名程序，在解压后的文件夹里打开终端，执行：

```bash
xattr -cr .
```

然后再双击启动脚本。

请保留启动后的终端窗口。关掉窗口，程序就会停止。

## 如何更新（一键更新使用方法）

### 旧版先手动升级到 v1.2.0

`v1.0.0` 和 `v1.1.x` 还没有网页一键更新。请先关闭正在运行的程序，打开 [最新版本页面](https://github.com/wangyunhui1985-tech/lingyange-bot/releases/latest) 下载对应压缩包，只覆盖程序文件：

- Mac 覆盖 `lingyange-bot`
- Windows 覆盖 `lingyange-bot.exe`
- Linux 覆盖 `lingyange-bot`

**不要删除或覆盖 `keys.json`。** 升级到 `v1.2.0` 之后，就可以用下面两种一键更新。

### 方式一：网页一键更新

1. 打开程序后，点页面顶部的 **一键更新**。
2. 点 **检查更新**。
3. 有新版本时，点 **立即一键更新**。
4. 程序会自动下载适合你电脑的最新版，先备份旧程序，再替换成新版。
5. 全程不会改动 `keys.json`。
6. 完成后关闭程序，重新双击启动，并强制刷新浏览器页面。

### 方式二：双击脚本更新

适合程序没打开，或 Windows 替换失败的时候。先关闭正在运行的程序：

- Mac 双击 `一键更新.command`
- Windows 双击 `一键更新.bat`
- Linux 执行 `./update.sh`

等待提示完成后，重新打开程序即可。

### 回退

更新前会自动备份旧版程序。万一需要回退，把备份文件改回原来的程序名即可。`keys.json` 绝对不会被覆盖或删除。

每个压缩包里还有一份 `更新与使用说明.txt`，内容和这里相同，方便离线查看。

## 方式二：源码自行编译（和 FunBot 一样，最透明放心）

命令逐条复制，等上一条执行结束再继续。需要 Go **1.23 或更高版本**。

### Windows 7 步教程

1. 打开 [wangyunhui1985-tech/lingyange-bot](https://github.com/wangyunhui1985-tech/lingyange-bot)，点击 **Code → Download ZIP**，右键 ZIP，选择“全部解压”。打开能直接看到 `go.mod`、`main.go` 和 `public` 的文件夹。
2. 在这个文件夹顶部的地址栏输入 `powershell`，按回车。不要输入到右侧搜索框。
3. 安装 Go：

```powershell
winget install --id GoLang.Go --exact --source winget
```

安装完成后关闭 PowerShell，再按第 2 步重新打开，执行 `go version`。找不到 `winget` 时，到 [Go 官网](https://go.dev/dl/) 下载安装包。

4. 设置依赖下载代理并编译：

```powershell
go env -w GOPROXY=https://goproxy.cn,direct
go build -o lingyange-bot.exe .
```

5. 在桌面新建工作文件夹，例如 **凌烟阁账号**，把 `lingyange-bot.exe` 放进去。网页已经包含在程序里，不用再复制源码。
6. 在工作文件夹的地址栏输入 `powershell`，然后运行：

```powershell
.\lingyange-bot.exe
```

7. 浏览器打开后，进入 **设置**，导入主号和队员。已有 FUNBOT 的 `keys.json` 时，把它放进这个工作文件夹再启动即可。

### Mac 7 步教程

1. 打开仓库页面，点击 **Code → Download ZIP**，双击解压。打开能直接看到 `go.mod`、`main.go` 和 `public` 的文件夹。
2. 按 `Command + 空格`，打开“终端”。输入 `cd `（后面有一个空格），把源码文件夹拖进终端，按回车。
3. 到 [Go 官网](https://go.dev/dl/) 安装 Go，然后执行 `go version`，确认是 1.23 或更高版本。
4. 编译：

```bash
go env -w GOPROXY=https://goproxy.cn,direct
CGO_ENABLED=0 go build -o lingyange-bot .
```

5. 在桌面新建工作文件夹，把 `lingyange-bot` 放进去。终端里输入 `cd `，把这个文件夹拖进去，按回车。
6. 运行：

```bash
./lingyange-bot
```

7. 浏览器打开 `http://127.0.0.1:8931` 后，进入 **设置** 导入或生成钱包。

Linux 源码编译同样使用：

```bash
CGO_ENABLED=0 go build -o lingyange-bot .
./lingyange-bot
```

没有桌面时，加上 `-no-open`，再把终端打印的完整本地链接复制到浏览器。每次启动都会更换链接里的访问令牌。

## 核心功能

### 设置页

可以导入、派生、改名、删除账号。密钥文件兼容 `fun-game-bot-keystore` v3。凌烟阁 Bot 和 FunBot 可以分开管理，互不改写对方的委托。

席位 `[00]` 可以是私钥，`[01]` 以后可以是助记词路径 `m/44'/60'/0'/0/N`。

### 一键准备

对选中的账号依次执行：

- 队员默认向本地主号 `[00]` 拜师。主号自己需要填写一位已经具备资格的师父。
- 门派可选 24 位功臣，也可以随机分配，或按序号轮流分配。
- 授权擂台使用 FT。
- 队员 DAI 不够时，默认由主号通过 Anubis DAI ERC-20 转账补 Gas。

已经拜师或已经授权的项目会跳过。

### 开打与控制

入场方式有三种：

- 默认：**能打就打 · 可执行账号先入场**
- **按 24 人满桌凑批 · 每波最多 24 号同进**
- **逐个串行 · 稳健单发**

默认按链上剩余体力打满。持有帅旗的账号每日体力可能超过基础 12 局，一次开打会把剩余体力打完；也可以指定 1、6、12 或自定义局数，自定义可以大于 12。

默认开启“小号 FT 不够入场费时由主号自动补足差额”。内部奖励已经够本局入场费时，不会补 FT。点「开始开打」会立刻弹出确认框，写明已选账号数、局数、Gas 下限，以及自动补 FT / 自动补 Gas 是否开启。如需提前估算补币，请点旁边的「预演 Dry-Run」。开打过程中可以随时点停止。停止后，已经发出的交易会等确认，之后不再发起新的交易。

### 一笔补币

准备区可以保存你自己部署的批量分发合约地址，配置写在与 `keys.json` 同目录的 `batchfund.json`。默认是空的，程序不内置任何合约地址。合约需支持普通 ERC-20 `approve` + `transferFrom`，并兼容 `batchTransferToken(address token, address[] recipients, uint256[] amounts)` 或 `batchTransferSameToken`。参考实现见 `contracts/LingyangeBatchFund.sol`。

保存地址后，用主号点「一次性授权 FT 和 DAI」。Anubis 上的 DAI 是 ERC-20，补 Gas 也走 DAI 合约转账，不会发送原生代币。授权完成后，「批量分发 FT」「批量补 Gas」以及开打前自动补 FT / 自动补 Gas 会在目标多于 1 个时合并成一笔交易。未配置合约、主号未授权，或只有 1 个目标时，自动退回原来的逐笔转账。

### 账号看板

账号按每 24 席自动分组，可以整表折叠，也可以单独展开或收起某一组。DAI 显示 3 位小数。状态、场次、帅旗、今日新增、帅旗日赏和御赐封赏都是只读查询。场次按该账号今日已打局数和链上剩余体力计算，帅旗账号可以显示超过 12 的上限。宽屏右侧是固定的实时执行日志。

### 资金与领奖

可以提取内部奖励、领取共建、推荐奖励、活跃津贴、帅旗日赏和御赐封赏，把 FT 归集到主号，并回收队员多余的 DAI Gas。「领取并归集」会先领完这些收益，再把队员钱包里的 FT 转到主号。

## 安全说明

- 页面只监听 `127.0.0.1`。不要把启动链接发到网上，链接里含有本次启动的访问令牌。
- 私钥和助记词只保存在本机加密文件中，不会上传。
- 所有 DAI 转账都使用 Anubis DAI ERC-20 合约 `0x83fd06F0846d9D90B3016bF670Efe2E0B11cDe14`，不会发送原生代币转账。
- 批量补币合约地址只保存在本机 `batchfund.json`，仓库和程序都不内置私人已部署合约地址。
- 首选 RPC 超时或失败后会冷却约 90 秒，期间优先使用最近成功且响应更快的备用节点。
- 本工具不提供、也不会改写 EIP-7702 委托。
- 拜师关系绑定后不能更改。提交前请核对地址和门派。
- 请自行备份 `keys.json` 和密码。密码丢失后无法解开文件。

## 常见问答

**浏览器没有自动打开？**  
复制终端里打印的完整链接，保留 `?t=` 后面的令牌。

**提示端口被占用？**  
先关掉已经在运行的凌烟阁 Bot，或换一个端口：`./lingyange-bot --port 8932`。

**已有 FunBot 的 keys.json，会不会被改掉？**  
解锁和刷新只读取。只有你在设置里导入、派生、改名或删除时才会保存。更稳妥的做法是复制一份到凌烟阁的工作文件夹再使用。

**队员 DAI 不够怎么办？**  
保持“队员 Gas 不足时，主号自动补 DAI”勾选。主号补完后至少保留 `1 DAI`。

**可以和武林大会的 FunBot 同时用吗？**  
可以。凌烟阁 Bot 用每个席位自己的私钥签名，不会改 EIP-7702。

## 许可证

本项目使用 [MIT 许可证](LICENSE)。
