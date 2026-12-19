package main

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
)

const testPassword = "password1"

func testMnemonic(t *testing.T) string {
	t.Helper()
	mnemonic, err := newMnemonic()
	if err != nil {
		t.Fatal(err)
	}
	return mnemonic
}

func secureTempDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestKeystoreEncryptDecryptDeriveLock(t *testing.T) {
	dir := secureTempDir(t)
	path := filepath.Join(dir, "keys.json")
	ks := NewKeystore(path, 30*time.Minute)
	if err := ks.AddSeat(testPassword, "master", "主号", testMnemonic(t), ""); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm()&0077 != 0 {
		t.Fatalf("keys.json permission = %o, want 0600", info.Mode().Perm())
	}

	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var vault Vault
	if err := json.Unmarshal(raw, &vault); err != nil {
		t.Fatal(err)
	}
	if vault.Format != vaultFormat || vault.Version != 3 || vault.Crypto == nil {
		t.Fatalf("vault format mismatch: %+v", vault)
	}
	if vault.Crypto.Cipher != "aes-128-ctr" || vault.Crypto.KDF != "scrypt" {
		t.Fatalf("unexpected crypto params: %+v", vault.Crypto)
	}

	if err := ks.Load(); err != nil {
		t.Fatal(err)
	}
	if !ks.Locked() {
		t.Fatal("fresh load should stay locked")
	}
	if err := ks.Unlock("wrong-password"); err == nil {
		t.Fatal("expected wrong password to fail")
	}
	if err := ks.Unlock(testPassword); err != nil {
		t.Fatal(err)
	}
	if ks.Locked() || ks.Master() == nil {
		t.Fatal("unlock should load master")
	}
	master := ks.Master().Address

	n, err := ks.DeriveSaved(DeriveSavedRequest{
		Source: master.Hex(), Start: 1, Count: 3, Label: "队员", Password: testPassword,
	})
	if err != nil {
		t.Fatal(err)
	}
	if n != 3 {
		t.Fatalf("derived %d, want 3", n)
	}
	if len(ks.Meta()) != 4 {
		t.Fatalf("seats = %d, want 4", len(ks.Meta()))
	}

	ks.Lock()
	if !ks.Locked() || len(ks.Seats()) != 0 {
		t.Fatal("lock should wipe decrypted seats")
	}
	if err := ks.Unlock(testPassword); err != nil {
		t.Fatal(err)
	}
	if ks.Master().Address != master {
		t.Fatal("master address changed after relock")
	}
}

func TestVaultInWorkingDirectoryDoesNotRequire0700(t *testing.T) {
	dir := t.TempDir()
	if err := os.Chmod(dir, 0755); err != nil {
		t.Fatal(err)
	}
	old, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(old) })

	ks := NewKeystore("keys.json", 30*time.Minute)
	if err := ks.AddSeat(testPassword, "master", "主号", testMnemonic(t), ""); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat("keys.json")
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm()&0077 != 0 {
		t.Fatalf("keys.json permission = %o, want 0600", info.Mode().Perm())
	}
}

func TestFUNBOTV3MixedSeatsReadOnly(t *testing.T) {
	dir := secureTempDir(t)
	path := filepath.Join(dir, "keys.json")

	mnemonic := testMnemonic(t)
	masterKey, masterAddr, err := derive(mnemonic, "m/44'/60'/0'/0/0")
	if err != nil {
		t.Fatal(err)
	}
	priv := hex.EncodeToString(crypto.FromECDSA(masterKey))
	wipeKey(masterKey)

	sec := vaultSecret{Seats: []secretSeat{
		{Index: 0, Kind: "master", Label: "[00]", PrivKey: priv},
	}}
	public := []VaultMeta{{
		Index: 0, Kind: "master", Source: "privkey", Label: "[00]", Address: masterAddr.Hex(),
	}}
	want := []common.Address{masterAddr}
	for i := 1; i <= 3; i++ {
		derivPath := fmt.Sprintf("m/44'/60'/0'/0/%d", i)
		key, addr, err := derive(mnemonic, derivPath)
		wipeKey(key)
		if err != nil {
			t.Fatal(err)
		}
		sec.Seats = append(sec.Seats, secretSeat{
			Index: i, Kind: "member", Label: fmt.Sprintf("[%02d]", i), Mnemonic: mnemonic, Path: derivPath,
		})
		public = append(public, VaultMeta{
			Index: i, Kind: "member", Source: "mnemonic", Label: fmt.Sprintf("[%02d]", i), Address: addr.Hex(),
		})
		want = append(want, addr)
	}
	plain, err := json.Marshal(sec)
	if err != nil {
		t.Fatal(err)
	}
	vault, err := encryptKeystoreV3(plain, testPassword, public)
	wipe(plain)
	if err != nil {
		t.Fatal(err)
	}
	body, err := json.MarshalIndent(vault, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, body, 0600); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	ks := NewKeystore(path, 30*time.Minute)
	if err := ks.Load(); err != nil {
		t.Fatal(err)
	}
	afterLoad, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, afterLoad) {
		t.Fatal("Load rewrote existing FUNBOT keys.json")
	}
	if err := ks.Unlock(testPassword); err != nil {
		t.Fatal(err)
	}
	afterUnlock, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, afterUnlock) {
		t.Fatal("Unlock rewrote existing FUNBOT keys.json")
	}
	seats := ks.Seats()
	if len(seats) != 4 {
		t.Fatalf("unlocked seats = %d, want 4", len(seats))
	}
	if seats[0].Source != "privkey" || seats[0].Kind != "master" {
		t.Fatalf("seat 00 source/kind = %s/%s", seats[0].Source, seats[0].Kind)
	}
	for i, seat := range seats {
		if seat.Address != want[i] {
			t.Fatalf("seat %d address %s, want %s", i, seat.Address.Hex(), want[i].Hex())
		}
		if i > 0 && seat.Source != "mnemonic" {
			t.Fatalf("seat %d source %s, want mnemonic", i, seat.Source)
		}
	}
	ks.Lock()
	if err := ks.Unlock(testPassword); err != nil {
		t.Fatal(err)
	}
	again, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, again) {
		t.Fatal("relock and unlock rewrote existing FUNBOT keys.json")
	}
}

func TestParseSecretAndGenerate(t *testing.T) {
	entry, err := parseSecret(testMnemonic(t), "")
	if err != nil {
		t.Fatal(err)
	}
	key, addr, err := entry.resolve()
	wipeKey(key)
	if err != nil {
		t.Fatal(err)
	}
	if addr.Hex() == "0x0000000000000000000000000000000000000000" {
		t.Fatal("derived zero address")
	}
	mnemonic, err := newMnemonic()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := parseSecret(mnemonic, ""); err != nil {
		t.Fatal(err)
	}
}
