package store

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"io"
	"strings"
)

// SecretBox provides authenticated AES-256-GCM encryption for storing sensitive
// platform credentials (qm_keyst, refresh_token, NetEase Cookie, lxserver tokens)
// at rest in MySQL/SQLite.
type SecretBox struct {
	key [32]byte
}

// NewSecretBox derives a 32-byte encryption key from a master secret string.
func NewSecretBox(masterSecret string) *SecretBox {
	sum := sha256.Sum256([]byte("xiaoqi-music:secretbox:v1:" + strings.TrimSpace(masterSecret)))
	return &SecretBox{key: sum}
}

// Encrypt encodes plaintext into "v1:<base64(nonce||ciphertext||tag)>".
func (b *SecretBox) Encrypt(plaintext string) (string, error) {
	if plaintext == "" {
		return "", nil
	}
	block, err := aes.NewCipher(b.key[:])
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", err
	}
	sealed := gcm.Seal(nonce, nonce, []byte(plaintext), nil)
	return "v1:" + base64.StdEncoding.EncodeToString(sealed), nil
}

// Decrypt decodes a SecretBox ciphertext back to plaintext.
func (b *SecretBox) Decrypt(encoded string) (string, error) {
	encoded = strings.TrimSpace(encoded)
	if encoded == "" {
		return "", nil
	}
	if !strings.HasPrefix(encoded, "v1:") {
		return "", errors.New("unsupported ciphertext format")
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(encoded, "v1:"))
	if err != nil {
		return "", err
	}
	block, err := aes.NewCipher(b.key[:])
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	if len(raw) < gcm.NonceSize() {
		return "", errors.New("ciphertext too short")
	}
	nonce, ct := raw[:gcm.NonceSize()], raw[gcm.NonceSize():]
	plain, err := gcm.Open(nil, nonce, ct, nil)
	if err != nil {
		return "", err
	}
	return string(plain), nil
}

// RandomHex returns n random bytes hex-encoded (length 2*n).
func RandomHex(n int) (string, error) {
	buf := make([]byte, n)
	if _, err := io.ReadFull(rand.Reader, buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

// HashToken returns a lowercase SHA-256 hex digest for storing opaque access keys.
func HashToken(token string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(token)))
	return hex.EncodeToString(sum[:])
}

// MaskIdentifier redacts middle characters of a UIN, phone, or token for safe admin display.
func MaskIdentifier(raw string) string {
	raw = strings.TrimSpace(raw)
	n := len(raw)
	if n == 0 {
		return ""
	}
	if n <= 4 {
		return strings.Repeat("*", n)
	}
	if n <= 8 {
		return raw[:2] + strings.Repeat("*", n-4) + raw[n-2:]
	}
	return raw[:3] + strings.Repeat("*", n-6) + raw[n-3:]
}
