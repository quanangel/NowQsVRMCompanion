//go:build linux || darwin

package secrets

import (
	"crypto/rand"
	"os"
	"path/filepath"
	"sync"

	"nowqsvrmcompanion/i18n"
	"nowqsvrmcompanion/settings"
)

// 非 Windows 平台没有 DPAPI：用 AES-256-GCM + 本地随机密钥文件（0600）保护 API Key。
// 密钥文件与 config.json 同目录（settings.ConfigDir），目录 0700、文件 0600，
// 安全性等价于「当前用户可读」——与 DPAPI 用户级 scope 对齐；不依赖 keyring/gnome-keyring，
// 避免无头/最小化发行版上的额外依赖。

var (
	keyMu    sync.Mutex
	keyCache []byte
)

func keyPath() string {
	return filepath.Join(settings.ConfigDir(), "secret.key")
}

// loadOrCreateKey 读取密钥文件；不存在则生成 32 字节随机密钥并以 0600 落盘。
func loadOrCreateKey() ([]byte, error) {
	keyMu.Lock()
	defer keyMu.Unlock()
	if keyCache != nil {
		return keyCache, nil
	}
	path := keyPath()
	data, err := os.ReadFile(path)
	if err == nil && len(data) == 32 {
		keyCache = data
		return data, nil
	}
	if err != nil && !os.IsNotExist(err) {
		return nil, i18n.E("err.secretsKeyfile", err)
	}
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return nil, i18n.E("err.secretsKeyfile", err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, i18n.E("err.secretsKeyfile", err)
	}
	if err := os.WriteFile(path, key, 0o600); err != nil {
		return nil, i18n.E("err.secretsKeyfile", err)
	}
	keyCache = key
	return key, nil
}

// Encrypt 用本地密钥做 AES-GCM 加密，返回 v1:base64 密文。
func Encrypt(plain string) (string, error) {
	if plain == "" {
		return "", nil
	}
	key, err := loadOrCreateKey()
	if err != nil {
		return "", err
	}
	enc, err := encryptWithKey(key, plain)
	if err != nil {
		return "", i18n.E("err.secretsEncrypt", err)
	}
	return enc, nil
}

// Decrypt 解密 v1: 密文；无前缀输入按明文原样返回（兼容手工编辑的配置）。
func Decrypt(cipherB64 string) (string, error) {
	if cipherB64 == "" {
		return "", nil
	}
	key, err := loadOrCreateKey()
	if err != nil {
		return "", err
	}
	plain, err := decryptWithKey(key, cipherB64)
	if err != nil {
		return "", i18n.E("err.secretsDecrypt", err)
	}
	return plain, nil
}
