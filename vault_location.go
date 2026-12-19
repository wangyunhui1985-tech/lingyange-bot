package main

import (
	"os"
	"path/filepath"
)

func defaultKeyfile() string {
	if _, err := os.Stat("keys.json"); err == nil {
		return "keys.json"
	}
	if _, err := os.Stat(filepath.Join(".data", "keys.json")); err == nil {
		return filepath.Join(".data", "keys.json")
	}
	return "keys.json"
}

func lockSystem(keyfile string) (func(), error) {
	dir := filepath.Dir(keyfile)
	if dir == "" {
		dir = "."
	}
	path := filepath.Join(dir, ".lingyange.lock")
	f, err := openPrivate(path, os.O_CREATE|os.O_RDWR)
	if err != nil {
		return nil, err
	}
	ok, err := tryFileLock(f)
	if err != nil || !ok {
		f.Close()
		if err != nil {
			return nil, err
		}
		return nil, errBusyInstance
	}
	return func() { unlockFile(f); f.Close() }, nil
}
