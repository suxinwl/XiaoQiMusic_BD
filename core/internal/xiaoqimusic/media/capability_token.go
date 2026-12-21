package media

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

var (
	ErrInvalidCapabilityToken = errors.New("invalid media capability token")
	ErrExpiredCapabilityToken = errors.New("media capability token expired")
)

// CapabilityClaims binds a short-lived HMAC token to a single media resource
// so <audio src>, <video src>, downloads, and AirPlay/Cast never carry long-lived user credentials.
type CapabilityClaims struct {
	Kind          string            `json:"k"` // stream | cover | download | mv
	URL           string            `json:"u"`
	Source        string            `json:"s,omitempty"`
	TrackID       string            `json:"id,omitempty"`
	Quality       string            `json:"q,omitempty"`
	Filename      string            `json:"fn,omitempty"`
	Referer       string            `json:"ref,omitempty"`
	Headers        map[string]string `json:"h,omitempty"`
	DecryptKeyHex  string            `json:"dk,omitempty"` // Optional AES-128 hex key for Soda CENC MP4 streams
	AppleFLACToM4A bool              `json:"af,omitempty"` // Losslessly remux raw FLAC into faststart FLAC-in-MP4 (.m4a) for Apple AVPlayer
	Exp            int64             `json:"exp"`
}

// TokenSigner signs and verifies compact URL-safe HMAC-SHA256 capability tokens.
type TokenSigner struct {
	key []byte
}

func NewTokenSigner(secret string) *TokenSigner {
	sum := sha256.Sum256([]byte("xiaoqi-music:cap-token:v1:" + strings.TrimSpace(secret)))
	return &TokenSigner{key: sum[:]}
}

// Sign encodes and MACs claims with the given TTL.
func (s *TokenSigner) Sign(claims CapabilityClaims, ttl time.Duration) (string, error) {
	if ttl <= 0 {
		ttl = 2 * time.Hour
	}
	claims.Exp = time.Now().Add(ttl).Unix()
	payload, err := json.Marshal(claims)
	if err != nil {
		return "", err
	}
	encoded := base64.RawURLEncoding.EncodeToString(payload)
	mac := hmac.New(sha256.New, s.key)
	mac.Write([]byte(encoded))
	sig := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	return encoded + "." + sig, nil
}

// Verify validates signature, expiration, and expected resource kind.
func (s *TokenSigner) Verify(token, expectedKind string) (CapabilityClaims, error) {
	parts := strings.Split(strings.TrimSpace(token), ".")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return CapabilityClaims{}, ErrInvalidCapabilityToken
	}
	mac := hmac.New(sha256.New, s.key)
	mac.Write([]byte(parts[0]))
	expectedSig := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	if !hmac.Equal([]byte(parts[1]), []byte(expectedSig)) {
		return CapabilityClaims{}, ErrInvalidCapabilityToken
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return CapabilityClaims{}, ErrInvalidCapabilityToken
	}
	var claims CapabilityClaims
	if err := json.Unmarshal(raw, &claims); err != nil {
		return CapabilityClaims{}, ErrInvalidCapabilityToken
	}
	if claims.Exp > 0 && time.Now().Unix() > claims.Exp {
		return CapabilityClaims{}, ErrExpiredCapabilityToken
	}
	if expectedKind != "" && claims.Kind != expectedKind {
		return CapabilityClaims{}, ErrInvalidCapabilityToken
	}
	if strings.TrimSpace(claims.URL) == "" {
		return CapabilityClaims{}, ErrInvalidCapabilityToken
	}
	return claims, nil
}
