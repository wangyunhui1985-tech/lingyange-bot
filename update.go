package main

import (
	"archive/zip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const (
	githubLatestURL = "https://api.github.com/repos/wangyunhui1985-tech/lingyange-bot/releases/latest"
	updateUserAgent = "lingyange-bot-updater"
	maxUpdateZip    = 80 << 20
)

type githubRelease struct {
	TagName    string        `json:"tag_name"`
	HTMLURL    string        `json:"html_url"`
	Body       string        `json:"body"`
	Assets     []githubAsset `json:"assets"`
	Draft      bool          `json:"draft"`
	Prerelease bool          `json:"prerelease"`
}

type githubAsset struct {
	Name               string `json:"name"`
	BrowserDownloadURL string `json:"browser_download_url"`
	Size               int64  `json:"size"`
}

type UpdateCheck struct {
	CurrentVersion string `json:"currentVersion"`
	LatestVersion  string `json:"latestVersion"`
	HasUpdate      bool   `json:"hasUpdate"`
	ReleaseURL     string `json:"releaseUrl"`
	ReleaseNotes   string `json:"releaseNotes"`
	AssetName      string `json:"assetName"`
	AssetURL       string `json:"assetUrl"`
}

type UpdateApplyResult struct {
	OK             bool   `json:"ok"`
	CurrentVersion string `json:"currentVersion"`
	LatestVersion  string `json:"latestVersion"`
	BackupPath     string `json:"backupPath"`
	Executable     string `json:"executable"`
	RestartHint    string `json:"restartHint"`
}

func expectedAssetName(version, goos, goarch string) (string, error) {
	tag := strings.TrimSpace(version)
	if tag == "" {
		return "", fmt.Errorf("缺少版本号")
	}
	if !strings.HasPrefix(tag, "v") {
		tag = "v" + tag
	}
	switch goos {
	case "darwin":
		if goarch != "arm64" && goarch != "amd64" {
			return "", fmt.Errorf("暂不支持 Mac 架构 %s", goarch)
		}
		return fmt.Sprintf("lingyange-bot-%s-darwin-%s.zip", tag, goarch), nil
	case "windows":
		if goarch != "amd64" {
			return "", fmt.Errorf("暂不支持 Windows 架构 %s", goarch)
		}
		return fmt.Sprintf("lingyange-bot-%s-windows-amd64.zip", tag), nil
	case "linux":
		if goarch != "amd64" {
			return "", fmt.Errorf("暂不支持 Linux 架构 %s", goarch)
		}
		return fmt.Sprintf("lingyange-bot-%s-linux-amd64.zip", tag), nil
	default:
		return "", fmt.Errorf("暂不支持系统 %s", goos)
	}
}

func expectedBinaryName(goos string) string {
	if goos == "windows" {
		return "lingyange-bot.exe"
	}
	return "lingyange-bot"
}

func matchReleaseAsset(assets []githubAsset, version, goos, goarch string) (githubAsset, error) {
	want, err := expectedAssetName(version, goos, goarch)
	if err != nil {
		return githubAsset{}, err
	}
	for _, asset := range assets {
		if asset.Name == want {
			if !allowedAssetURL(asset.BrowserDownloadURL) {
				return githubAsset{}, fmt.Errorf("更新包下载地址不安全")
			}
			return asset, nil
		}
	}
	return githubAsset{}, fmt.Errorf("最新版本没有适用于本机的压缩包 %s", want)
}

func allowedAssetURL(raw string) bool {
	u := strings.ToLower(strings.TrimSpace(raw))
	return strings.HasPrefix(u, "https://github.com/wangyunhui1985-tech/lingyange-bot/releases/download/") ||
		strings.HasPrefix(u, "https://objects.githubusercontent.com/") ||
		strings.HasPrefix(u, "https://github.com/")
}

func summarizeNotes(body string) string {
	text := strings.TrimSpace(body)
	if text == "" {
		return "这次更新包含功能改进和问题修复。详细说明请打开 GitHub 发布页。"
	}
	text = strings.ReplaceAll(text, "\r\n", "\n")
	if len([]rune(text)) > 600 {
		runes := []rune(text)
		text = string(runes[:600]) + "…"
	}
	return text
}

func fetchLatestRelease(ctx context.Context) (*githubRelease, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, githubLatestURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", updateUserAgent)
	req.Header.Set("Accept", "application/vnd.github+json")
	client := &http.Client{Timeout: 20 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("检查更新失败：%w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("检查更新失败：GitHub 返回 %s", resp.Status)
	}
	var rel githubRelease
	if err := json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(&rel); err != nil {
		return nil, fmt.Errorf("无法解析最新版本信息：%w", err)
	}
	if rel.TagName == "" {
		return nil, fmt.Errorf("GitHub 没有返回最新版本号")
	}
	return &rel, nil
}

func CheckForUpdate(ctx context.Context) (*UpdateCheck, error) {
	rel, err := fetchLatestRelease(ctx)
	if err != nil {
		return nil, err
	}
	asset, err := matchReleaseAsset(rel.Assets, rel.TagName, runtime.GOOS, runtime.GOARCH)
	if err != nil {
		return nil, err
	}
	newer, err := versionNewer(rel.TagName, currentVersion())
	if err != nil {
		return nil, err
	}
	return &UpdateCheck{
		CurrentVersion: currentVersion(),
		LatestVersion:  rel.TagName,
		HasUpdate:      newer,
		ReleaseURL:     rel.HTMLURL,
		ReleaseNotes:   summarizeNotes(rel.Body),
		AssetName:      asset.Name,
		AssetURL:       asset.BrowserDownloadURL,
	}, nil
}

func currentExecutable() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("找不到当前程序路径：%w", err)
	}
	resolved, err := filepath.EvalSymlinks(exe)
	if err != nil {
		return exe, nil
	}
	return resolved, nil
}

func backupName(exe, oldVersion string, now time.Time) string {
	ver := strings.TrimSpace(oldVersion)
	if ver == "" {
		ver = "dev"
	}
	ver = strings.ReplaceAll(ver, string(os.PathSeparator), "_")
	return fmt.Sprintf("%s.bak-%s-%s", exe, ver, now.Format("20060102-150405"))
}

func copyFile(src, dst string, mode os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(out, in)
	closeErr := out.Close()
	if copyErr != nil {
		return copyErr
	}
	return closeErr
}

func extractReleaseBinary(zipPath, destDir, goos string) (string, error) {
	r, err := zip.OpenReader(zipPath)
	if err != nil {
		return "", fmt.Errorf("打不开更新压缩包：%w", err)
	}
	defer r.Close()
	want := expectedBinaryName(goos)
	var found *zip.File
	for _, f := range r.File {
		name := filepath.Base(f.Name)
		if name != want {
			continue
		}
		if strings.Contains(f.Name, "..") {
			return "", fmt.Errorf("压缩包路径不安全")
		}
		if f.FileInfo().IsDir() {
			continue
		}
		found = f
		break
	}
	if found == nil {
		return "", fmt.Errorf("压缩包里没有 %s", want)
	}
	if found.UncompressedSize64 == 0 {
		return "", fmt.Errorf("新版程序文件是空的")
	}
	rc, err := found.Open()
	if err != nil {
		return "", err
	}
	defer rc.Close()
	outPath := filepath.Join(destDir, want)
	out, err := os.OpenFile(outPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return "", err
	}
	written, copyErr := io.Copy(out, io.LimitReader(rc, maxUpdateZip))
	closeErr := out.Close()
	if copyErr != nil {
		return "", copyErr
	}
	if closeErr != nil {
		return "", closeErr
	}
	if written == 0 {
		return "", fmt.Errorf("新版程序文件是空的")
	}
	return outPath, nil
}

func downloadFile(ctx context.Context, url, dest string) error {
	if !allowedAssetURL(url) {
		return fmt.Errorf("更新包下载地址不安全")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", updateUserAgent)
	client := &http.Client{Timeout: 5 * time.Minute}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("下载更新失败：%w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("下载更新失败：%s", resp.Status)
	}
	out, err := os.OpenFile(dest, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	written, copyErr := io.Copy(out, io.LimitReader(resp.Body, maxUpdateZip+1))
	closeErr := out.Close()
	if copyErr != nil {
		return copyErr
	}
	if closeErr != nil {
		return closeErr
	}
	if written == 0 {
		return fmt.Errorf("下载的更新包是空的")
	}
	if written > maxUpdateZip {
		return fmt.Errorf("更新包太大，已停止下载")
	}
	return nil
}

func replaceExecutable(exe, newBin, backup string, goos string) error {
	if filepath.Base(exe) == "keys.json" || strings.EqualFold(filepath.Base(exe), "keys.json") {
		return fmt.Errorf("拒绝改动密钥文件")
	}
	info, err := os.Stat(newBin)
	if err != nil {
		return err
	}
	if info.Size() == 0 {
		return fmt.Errorf("新版程序文件是空的")
	}
	if goos == "windows" {
		if err := os.Rename(exe, backup); err != nil {
			return fmt.Errorf("无法备份当前程序，请先关闭凌烟阁 Bot 后再试：%w", err)
		}
		if err := copyFile(newBin, exe, 0o755); err != nil {
			_ = os.Rename(backup, exe)
			return fmt.Errorf("写入新版程序失败，已尝试恢复旧版：%w", err)
		}
		return nil
	}
	if err := copyFile(exe, backup, 0o755); err != nil {
		return fmt.Errorf("备份当前程序失败：%w", err)
	}
	tmp := exe + ".new"
	if err := copyFile(newBin, tmp, 0o755); err != nil {
		return err
	}
	if err := os.Chmod(tmp, 0o755); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, exe); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("替换程序失败：%w", err)
	}
	_ = os.Chmod(exe, 0o755)
	return nil
}

func finishDarwinBinary(exe string) {
	if runtime.GOOS != "darwin" {
		return
	}
	_ = exec.Command("xattr", "-d", "com.apple.quarantine", exe).Run()
	if _, err := exec.LookPath("codesign"); err == nil {
		_ = exec.Command("codesign", "--force", "--sign", "-", exe).Run()
	}
}

func ApplyUpdate(ctx context.Context) (*UpdateApplyResult, error) {
	check, err := CheckForUpdate(ctx)
	if err != nil {
		return nil, err
	}
	if !check.HasUpdate {
		return nil, fmt.Errorf("当前已是最新版本 %s", check.CurrentVersion)
	}
	exe, err := currentExecutable()
	if err != nil {
		return nil, err
	}
	tmp, err := os.MkdirTemp("", "lingyange-update-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmp)

	zipPath := filepath.Join(tmp, check.AssetName)
	if err := downloadFile(ctx, check.AssetURL, zipPath); err != nil {
		return nil, err
	}
	newBin, err := extractReleaseBinary(zipPath, tmp, runtime.GOOS)
	if err != nil {
		return nil, err
	}
	backup := backupName(exe, check.CurrentVersion, time.Now())
	if err := replaceExecutable(exe, newBin, backup, runtime.GOOS); err != nil {
		return nil, err
	}
	finishDarwinBinary(exe)
	return &UpdateApplyResult{
		OK:             true,
		CurrentVersion: check.CurrentVersion,
		LatestVersion:  check.LatestVersion,
		BackupPath:     backup,
		Executable:     exe,
		RestartHint:    "更新已完成。请关闭当前程序，再重新双击启动。然后把浏览器页面强制刷新一次。keys.json 没有被改动。",
	}, nil
}
