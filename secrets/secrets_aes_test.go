package secrets

import (
	"bytes"
	"crypto/rand"
	"strings"
	"testing"
)

func testKey(t *testing.T) []byte {
	t.Helper()
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		t.Fatal(err)
	}
	return key
}

func TestAESRoundtrip(t *testing.T) {
	key := testKey(t)
	for _, plain := range []string{"sk-abc123", "你好，世界", strings.Repeat("x", 4096)} {
		enc, err := encryptWithKey(key, plain)
		if err != nil {
			t.Fatalf("encrypt: %v", err)
		}
		if !strings.HasPrefix(enc, aesPrefix) {
			t.Fatalf("missing prefix: %q", enc)
		}
		if strings.Contains(enc, plain) {
			t.Fatal("ciphertext leaks plaintext")
		}
		got, err := decryptWithKey(key, enc)
		if err != nil {
			t.Fatalf("decrypt: %v", err)
		}
		if got != plain {
			t.Fatalf("roundtrip mismatch: %q != %q", got, plain)
		}
	}
}

func TestAESEmpty(t *testing.T) {
	key := testKey(t)
	if enc, err := encryptWithKey(key, ""); err != nil || enc != "" {
		t.Fatalf("encrypt empty = %q, %v", enc, err)
	}
	if got, err := decryptWithKey(key, ""); err != nil || got != "" {
		t.Fatalf("decrypt empty = %q, %v", got, err)
	}
}

func TestAESNonceUnique(t *testing.T) {
	key := testKey(t)
	a, _ := encryptWithKey(key, "same")
	b, _ := encryptWithKey(key, "same")
	if a == b {
		t.Fatal("nonce reused: identical ciphertexts")
	}
}

func TestAESWrongKey(t *testing.T) {
	enc, err := encryptWithKey(testKey(t), "secret")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := decryptWithKey(testKey(t), enc); err == nil {
		t.Fatal("decrypt with wrong key should fail")
	}
}

func TestAESTamper(t *testing.T) {
	key := testKey(t)
	enc, err := encryptWithKey(key, "secret")
	if err != nil {
		t.Fatal(err)
	}
	raw := []byte(enc)
	raw[len(raw)-2] ^= 0x01 // 破坏 base64 尾部 → 密文被篡改
	if _, err := decryptWithKey(key, string(raw)); err == nil {
		t.Fatal("tampered ciphertext should fail")
	}
}

func TestAESPlaintextPassthrough(t *testing.T) {
	key := testKey(t)
	got, err := decryptWithKey(key, "sk-manual-plaintext")
	if err != nil || got != "sk-manual-plaintext" {
		t.Fatalf("passthrough = %q, %v", got, err)
	}
}

func TestAESShortCiphertext(t *testing.T) {
	key := testKey(t)
	if _, err := decryptWithKey(key, aesPrefix+"AAAA"); err == nil {
		t.Fatal("short ciphertext should fail")
	}
}

func TestAESKeySize(t *testing.T) {
	if _, err := encryptWithKey(bytes.Repeat([]byte{1}, 16), "x"); err != nil {
		t.Fatalf("16-byte key (AES-128) should work: %v", err)
	}
	if _, err := encryptWithKey(bytes.Repeat([]byte{1}, 7), "x"); err == nil {
		t.Fatal("invalid key size should fail")
	}
}
