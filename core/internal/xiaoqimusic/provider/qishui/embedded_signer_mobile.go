//go:build android || ios

package qishui

import (
	"context"
	"errors"
)

const embeddedSignerSentinel = "embedded://cdp"

type embeddedSigner struct{}

func newEmbeddedSigner() *embeddedSigner {
	return &embeddedSigner{}
}

func (s *embeddedSigner) Available() bool {
	return false
}

func (s *embeddedSigner) DoRequest(
	ctx context.Context,
	sessionKey, method, targetURL string,
	headers map[string]string,
	cookies []signerCookieItem,
	body, msToken string,
	requireABogus bool,
) (signerResponse, error) {
	return signerResponse{}, errors.New("移动端本地模式不支持内置无头浏览器签名，请改用 Cookie/sessionid 或在桌面端扫码后导入配置")
}

func (s *embeddedSigner) CloseSession(rawKey string) bool {
	return false
}

func (s *embeddedSigner) Close() {}
