//go:build windows

package secrets

import (
	"encoding/base64"
	"unsafe"

	"golang.org/x/sys/windows"

	"nowqsvrmcompanion/i18n"
)

// entropy 刻意保留改名前的旧值：DPAPI 附加熵一旦变化，已保存的 API Key 将无法解密。
const entropy = "vrm-companion:llm-api-key"

// Encrypt 使用 Windows DPAPI（用户级）加密文本，返回 base64。
func Encrypt(plain string) (string, error) {
	if plain == "" {
		return "", nil
	}
	in := make([]byte, len(plain))
	copy(in, plain)
	blobIn := windows.DataBlob{Size: uint32(len(in)), Data: &in[0]}
	entropyBytes := []byte(entropy)
	blobEntropy := windows.DataBlob{Size: uint32(len(entropyBytes)), Data: &entropyBytes[0]}
	var blobOut windows.DataBlob
	if err := windows.CryptProtectData(&blobIn, nil, &blobEntropy, 0, nil, 0, &blobOut); err != nil {
		return "", i18n.E("err.dpapiEncrypt", err)
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(blobOut.Data)))
	out := make([]byte, blobOut.Size)
	copy(out, unsafe.Slice(blobOut.Data, blobOut.Size))
	return base64.StdEncoding.EncodeToString(out), nil
}

// Decrypt 解密 DPAPI 加密的 base64 文本。
func Decrypt(cipherB64 string) (string, error) {
	if cipherB64 == "" {
		return "", nil
	}
	data, err := base64.StdEncoding.DecodeString(cipherB64)
	if err != nil {
		return "", i18n.E("err.dpapiDecode", err)
	}
	if len(data) == 0 {
		return "", nil
	}
	blobIn := windows.DataBlob{Size: uint32(len(data)), Data: &data[0]}
	entropyBytes := []byte(entropy)
	blobEntropy := windows.DataBlob{Size: uint32(len(entropyBytes)), Data: &entropyBytes[0]}
	var blobOut windows.DataBlob
	if err := windows.CryptUnprotectData(&blobIn, nil, &blobEntropy, 0, nil, 0, &blobOut); err != nil {
		return "", i18n.E("err.dpapiDecrypt", err)
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(blobOut.Data)))
	return string(unsafe.Slice(blobOut.Data, blobOut.Size)), nil
}
