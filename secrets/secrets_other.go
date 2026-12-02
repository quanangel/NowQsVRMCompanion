//go:build !windows && !linux && !darwin

package secrets

import (
	"nowqsvrmcompanion/i18n"
)

var ErrUnsupported = i18n.E("err.secretsUnsupported")

func Encrypt(plain string) (string, error) { return plain, ErrUnsupported }

func Decrypt(cipherB64 string) (string, error) { return cipherB64, ErrUnsupported }
