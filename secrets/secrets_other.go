//go:build !windows

package secrets

import "errors"

var ErrUnsupported = errors.New("secrets: 当前平台未实现安全存储")

func Encrypt(plain string) (string, error) { return plain, ErrUnsupported }

func Decrypt(cipherB64 string) (string, error) { return cipherB64, ErrUnsupported }
