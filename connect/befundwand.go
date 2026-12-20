package main

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
)

// One opaque owner per OS user and server, independent of patient and OAuth.
// It only selects the previous session to retire. It never grants access.
func befundwandOwner(origin string) (string, error) {
	root, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(root, "KienzleDoku")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}
	path := filepath.Join(dir, "befundwand-client")
	key, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		key = make([]byte, 32)
		if _, err := rand.Read(key); err != nil {
			return "", err
		}
		f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if err != nil {
			return "", err
		}
		_, err = f.Write(key)
		closeErr := f.Close()
		if err != nil || closeErr != nil {
			return "", errors.New("Sitzungskennung konnte nicht gespeichert werden")
		}
	} else if err != nil || len(key) != 32 {
		return "", errors.New("Sitzungskennung konnte nicht gelesen werden")
	}
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(origin))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil)), nil
}
