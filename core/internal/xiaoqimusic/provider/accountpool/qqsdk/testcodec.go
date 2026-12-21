package qqsdk

import (
	qqcrypto "github.com/xiaoqi-music/local-core/internal/xiaoqimusic/provider/accountpool/qqsdk/internal/crypto"
)

// DecryptRequestBase64ForTest decrypts an ag-1 base64 QQ request body in mock server tests.
func DecryptRequestBase64ForTest(encoded string) ([]byte, error) {
	return qqcrypto.DecryptBase64(encoded)
}

// EncodeResponseForTest encodes plaintext JSON into the QQ masked response wire format for mock server tests.
func EncodeResponseForTest(plain []byte) ([]byte, error) {
	return qqcrypto.EncodeResponse(plain)
}
