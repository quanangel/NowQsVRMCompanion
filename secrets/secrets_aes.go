package secrets

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"strings"
)

// aesPrefix 标识本包 AES-GCM 密文格式：v1:base64(nonce||sealed)。
// Windows 走 DPAPI（无此前缀），其余平台走 AES-GCM 本地密钥文件。
const aesPrefix = "v1:"

// encryptWithKey 用 32 字节密钥做 AES-256-GCM 加密，返回 v1:base64(nonce||sealed)。
// 纯函数，不依赖平台 API，便于全平台单测。
func encryptWithKey(key []byte, plain string) (string, error) {
	if plain == "" {
		return "", nil
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	sealed := gcm.Seal(nonce, nonce, []byte(plain), nil)
	return aesPrefix + base64.StdEncoding.EncodeToString(sealed), nil
}

// decryptWithKey 解密 encryptWithKey 的产物。
// 无 v1: 前缀的输入按明文原样返回（兼容手工编辑配置/旧数据），不视为错误。
func decryptWithKey(key []byte, stored string) (string, error) {
	if stored == "" {
		return "", nil
	}
	if !strings.HasPrefix(stored, aesPrefix) {
		return stored, nil
	}
	data, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(stored, aesPrefix))
	if err != nil {
		return "", err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	if len(data) < gcm.NonceSize() {
		return "", errors.New("secrets: ciphertext too short")
	}
	nonce, sealed := data[:gcm.NonceSize()], data[gcm.NonceSize():]
	plain, err := gcm.Open(nil, nonce, sealed, nil)
	if err != nil {
		return "", err
	}
	return string(plain), nil
}
