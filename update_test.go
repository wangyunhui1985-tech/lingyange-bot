package main

import (
	"archive/zip"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestCompareSemver(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"v1.2.0", "v1.1.1", 1},
		{"v1.1.1", "v1.2.0", -1},
		{"1.2.0", "v1.2.0", 0},
		{"v1.2.0", "v1.2", 0},
		{"dev", "v1.2.0", -1},
		{"v1.0.0", "dev", 1},
		{"v1.10.0", "v1.9.9", 1},
	}
	for _, tc := range cases {
		got, err := compareSemver(tc.a, tc.b)
		if err != nil {
			t.Fatalf("%s vs %s: %v", tc.a, tc.b, err)
		}
		if got != tc.want {
			t.Fatalf("%s vs %s = %d, want %d", tc.a, tc.b, got, tc.want)
		}
	}
	newer, err := versionNewer("v1.2.0", "v1.1.1")
	if err != nil || !newer {
		t.Fatalf("v1.2.0 should be newer than v1.1.1: %v %v", newer, err)
	}
	newer, err = versionNewer("v1.1.1", "v1.1.1")
	if err != nil || newer {
		t.Fatalf("same version should not count as update: %v %v", newer, err)
	}
}

func TestExpectedAssetName(t *testing.T) {
	got, err := expectedAssetName("v1.2.0", "darwin", "arm64")
	if err != nil || got != "lingyange-bot-v1.2.0-darwin-arm64.zip" {
		t.Fatalf("darwin arm64 asset %s %v", got, err)
	}
	got, err = expectedAssetName("1.2.0", "darwin", "amd64")
	if err != nil || got != "lingyange-bot-v1.2.0-darwin-amd64.zip" {
		t.Fatalf("darwin amd64 asset %s %v", got, err)
	}
	got, err = expectedAssetName("v1.2.0", "windows", "amd64")
	if err != nil || got != "lingyange-bot-v1.2.0-windows-amd64.zip" {
		t.Fatalf("windows asset %s %v", got, err)
	}
	got, err = expectedAssetName("v1.2.0", "linux", "amd64")
	if err != nil || got != "lingyange-bot-v1.2.0-linux-amd64.zip" {
		t.Fatalf("linux asset %s %v", got, err)
	}
	if _, err := expectedAssetName("v1.2.0", "windows", "arm64"); err == nil {
		t.Fatal("windows arm64 should be rejected")
	}
}

func TestMatchReleaseAsset(t *testing.T) {
	assets := []githubAsset{
		{Name: "lingyange-bot-v1.2.0-linux-amd64.zip", BrowserDownloadURL: "https://github.com/wangyunhui1985-tech/lingyange-bot/releases/download/v1.2.0/lingyange-bot-v1.2.0-linux-amd64.zip"},
		{Name: "lingyange-bot-v1.2.0-darwin-arm64.zip", BrowserDownloadURL: "https://github.com/wangyunhui1985-tech/lingyange-bot/releases/download/v1.2.0/lingyange-bot-v1.2.0-darwin-arm64.zip"},
		{Name: "SHA256SUMS.txt", BrowserDownloadURL: "https://github.com/wangyunhui1985-tech/lingyange-bot/releases/download/v1.2.0/SHA256SUMS.txt"},
	}
	got, err := matchReleaseAsset(assets, "v1.2.0", "linux", "amd64")
	if err != nil || got.Name != "lingyange-bot-v1.2.0-linux-amd64.zip" {
		t.Fatalf("linux match %+v %v", got, err)
	}
	got, err = matchReleaseAsset(assets, "v1.2.0", "darwin", "arm64")
	if err != nil || got.Name != "lingyange-bot-v1.2.0-darwin-arm64.zip" {
		t.Fatalf("mac match %+v %v", got, err)
	}
	if _, err := matchReleaseAsset(assets, "v1.2.0", "windows", "amd64"); err == nil {
		t.Fatal("missing windows asset should fail")
	}
	bad := []githubAsset{{
		Name:               "lingyange-bot-v1.2.0-linux-amd64.zip",
		BrowserDownloadURL: "https://evil.example/update.zip",
	}}
	if _, err := matchReleaseAsset(bad, "v1.2.0", "linux", "amd64"); err == nil {
		t.Fatal("foreign download host should be rejected")
	}
}

func TestBackupAndReplaceExecutable(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "lingyange-bot")
	if runtime.GOOS == "windows" {
		exe += ".exe"
	}
	if err := os.WriteFile(exe, []byte("old-binary"), 0o755); err != nil {
		t.Fatal(err)
	}
	keys := filepath.Join(dir, "keys.json")
	if err := os.WriteFile(keys, []byte("keep-me"), 0o600); err != nil {
		t.Fatal(err)
	}
	newBin := filepath.Join(dir, "new-bin")
	if err := os.WriteFile(newBin, []byte("new-binary"), 0o755); err != nil {
		t.Fatal(err)
	}
	backup := backupName(exe, "v1.1.1", time.Date(2026, 12, 22, 16, 0, 0, 0, time.UTC))
	if !strings.Contains(backup, ".bak-v1.1.1-20261222-160000") {
		t.Fatalf("backup name %s", backup)
	}
	if err := replaceExecutable(exe, newBin, backup, runtime.GOOS); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(exe)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "new-binary" {
		t.Fatalf("replaced content %q", got)
	}
	old, err := os.ReadFile(backup)
	if err != nil {
		t.Fatal(err)
	}
	if string(old) != "old-binary" {
		t.Fatalf("backup content %q", old)
	}
	kept, err := os.ReadFile(keys)
	if err != nil {
		t.Fatal(err)
	}
	if string(kept) != "keep-me" {
		t.Fatal("keys.json was changed")
	}
}

func TestExtractReleaseBinary(t *testing.T) {
	dir := t.TempDir()
	zipPath := filepath.Join(dir, "pack.zip")
	f, err := os.Create(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	name := expectedBinaryName(runtime.GOOS)
	w, err := zw.Create(name)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write([]byte("fresh-binary")); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	out, err := extractReleaseBinary(zipPath, dir, runtime.GOOS)
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "fresh-binary" {
		t.Fatalf("extracted %q", got)
	}
}

func TestReplaceRejectsEmptyBinary(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "lingyange-bot")
	if err := os.WriteFile(exe, []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	empty := filepath.Join(dir, "empty")
	if err := os.WriteFile(empty, nil, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := replaceExecutable(exe, empty, exe+".bak", "linux"); err == nil {
		t.Fatal("empty binary should be rejected")
	}
	got, _ := os.ReadFile(exe)
	if string(got) != "old" {
		t.Fatal("failed replace should leave the old program in place")
	}
}
