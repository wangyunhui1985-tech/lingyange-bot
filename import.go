package main

import (
	"bufio"
	"fmt"
	"os"
	"strings"
	"unicode/utf8"

	"golang.org/x/term"
)

func stdinFD() int { return int(os.Stdin.Fd()) }

var stdinReader = bufio.NewReader(os.Stdin)

func askPassword(isNew bool) (string, error) {
	if isNew {
		fmt.Print("  给密钥文件设一个密码（至少 8 位）: ")
	} else {
		fmt.Print("  密钥文件密码: ")
	}
	pw, err := readHidden()
	if err != nil {
		return "", err
	}
	if isNew {
		if len(pw) < 8 {
			return "", fmt.Errorf("密码至少 8 位")
		}
		fmt.Print("  再输一次: ")
		again, err := readHidden()
		if err != nil {
			return "", err
		}
		if pw != again {
			return "", fmt.Errorf("两次输入不一致")
		}
	}
	return pw, nil
}

func runAdd(kind, keyfile string) error {
	if kind != "master" && kind != "member" {
		return fmt.Errorf("-add 只能是 master 或 member")
	}
	ks := NewKeystore(keyfile, 0)
	if err := ks.Load(); err != nil {
		return err
	}
	pw, err := askPassword(!ks.Exists())
	if err != nil {
		return err
	}

	added := 0
	for {
		secret, generated, err := askSecret(kind == "master" && added == 0 && !ks.Exists())
		if err != nil {
			return err
		}
		if strings.TrimSpace(secret) == "" {
			break
		}

		fmt.Println("  " + secretInputSummary(secret, generated))

		entry, err := parseSecret(secret, "")
		if err != nil {
			fmt.Printf("  ✗ %v\n", err)
			continue
		}
		key, addr, err := entry.resolve()
		wipeKey(key)
		if err != nil {
			fmt.Printf("  ✗ %v\n", err)
			continue
		}
		fmt.Printf("  → 地址 %s\n", addr.Hex())
		fmt.Print("  对吗？(y/n): ")
		yn, _ := stdinReader.ReadString('\n')
		if !strings.HasPrefix(strings.ToLower(strings.TrimSpace(yn)), "y") {
			fmt.Println("  跳过")
			continue
		}

		fmt.Print("  备注: ")
		label, _ := stdinReader.ReadString('\n')
		label = strings.TrimSpace(label)
		if label == "" {
			if kind == "master" {
				label = "主号"
			} else {
				label = addr.Hex()[:10]
			}
		}

		if err := ks.AddSeat(pw, kind, label, secret, ""); err != nil {
			fmt.Printf("  ✗ %v\n", err)
			continue
		}
		fmt.Printf("  ✓ 已加入：%s %s\n", kind, label)
		added++
		if kind == "master" {
			break
		}
		fmt.Print("\n  继续导入下一个子号？直接回车结束，或继续输入助记词/私钥。")
	}
	fmt.Printf("\n  共加入 %d 个 → %s\n", added, keyfile)
	if added > 0 {
		fmt.Println("  下一步：运行程序，打开页面后解锁。子号若来自同一组助记词，可在「设置」里派生。")
	}
	return nil
}

func askSecret(allowGenerate bool) (string, bool, error) {
	if allowGenerate {
		fmt.Println()
		fmt.Println("  还没有钱包时，可以现在生成一组新助记词。")
		fmt.Println("  1) 输入已有助记词或私钥")
		fmt.Println("  2) 生成一组新的 12 词助记词")
		fmt.Print("  请选择 [1]: ")
		choice, _ := stdinReader.ReadString('\n')
		choice = strings.TrimSpace(choice)
		if choice == "2" {
			mnemonic, err := newMnemonic()
			if err != nil {
				return "", false, err
			}
			fmt.Println()
			fmt.Println("  ========== 请立刻抄写并离线保存，关闭后无法再显示 ==========")
			fmt.Println("  " + mnemonic)
			fmt.Println("  ============================================================")
			fmt.Print("  已经抄好了吗？(y/n): ")
			yn, _ := stdinReader.ReadString('\n')
			if !strings.HasPrefix(strings.ToLower(strings.TrimSpace(yn)), "y") {
				return "", false, fmt.Errorf("未确认保存助记词，已取消")
			}
			return mnemonic, true, nil
		}
	}
	fmt.Printf("\n  助记词或私钥（直接回车结束）: ")
	secret, err := readHidden()
	if err != nil {
		return "", false, err
	}
	return secret, false, nil
}

func readHidden() (string, error) {
	if !term.IsTerminal(stdinFD()) {
		return "", fmt.Errorf("需要交互式终端，无法保证隐藏输入，已停止；请在终端直接运行命令")
	}
	b, err := term.ReadPassword(stdinFD())
	fmt.Println()
	if err != nil {
		wipe(b)
		return "", err
	}
	defer wipe(b)
	return strings.TrimSpace(string(b)), nil
}

func secretInputSummary(secret string, generated bool) string {
	if generated {
		return "已生成新助记词：12 个单词（内容刚才只显示一次）"
	}
	in := strings.TrimSpace(secret)
	if in == "" {
		return "未输入内容"
	}
	fields := strings.Fields(in)
	hex := strings.TrimPrefix(strings.TrimPrefix(in, "0x"), "0X")
	if len(fields) == 1 && (hex != in || isHex(hex) || utf8.RuneCountInString(in) >= 32) {
		return fmt.Sprintf("已输入私钥：%d 位（不含 0x，内容不显示）", utf8.RuneCountInString(hex))
	}
	return fmt.Sprintf("已输入助记词：%d 个单词（内容不显示）", len(fields))
}
