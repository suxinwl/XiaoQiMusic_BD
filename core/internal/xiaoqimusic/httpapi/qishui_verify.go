package httpapi

import (
	"embed"
	"encoding/json"
	"net/http"
	"strings"
	"time"
)

//go:embed qishui_verify_assets/react.min.js qishui_verify_assets/react-dom.min.js qishui_verify_assets/verify.html
var qishuiVerifyFS embed.FS

func (a *API) clientHandleQishuiVerifyAsset(r *Request) {
	file := strings.TrimSpace(r.Get("file").String())
	var embedPath string
	switch file {
	case "react.min.js":
		embedPath = "qishui_verify_assets/react.min.js"
	case "react-dom.min.js":
		embedPath = "qishui_verify_assets/react-dom.min.js"
	default:
		r.Response.WriteStatus(http.StatusNotFound, "not found")
		return
	}
	data, err := qishuiVerifyFS.ReadFile(embedPath)
	if err != nil {
		r.Response.WriteStatus(http.StatusNotFound, "not found")
		return
	}
	r.Response.Header().Set("Content-Type", "application/javascript; charset=utf-8")
	r.Response.Header().Set("Cache-Control", "public, max-age=86400")
	r.Response.WriteHeader(http.StatusOK)
	r.Response.Write(data)
}

func (a *API) clientHandleQishuiVerifyPage(r *Request) {
	id := strings.TrimSpace(r.Get("id").String())
	if _, _, err := a.registry.Qishui().GetSecondVerifyBootstrap(id); err != nil {
		r.Response.Header().Set("Content-Type", "text/html; charset=utf-8")
		r.Response.WriteHeader(http.StatusNotFound)
		r.Response.WriteString("<!doctype html><html><body style='font-family:sans-serif;padding:24px;text-align:center;color:#dc2626'>汽水二次验证会话不存在或已过期，请关闭后刷新二维码重试。</body></html>")
		return
	}
	raw, err := qishuiVerifyFS.ReadFile("qishui_verify_assets/verify.html")
	if err != nil {
		r.Response.WriteStatus(http.StatusInternalServerError, "verify template missing")
		return
	}
	sidJSON, _ := json.Marshal(id)
	assetBase := strings.TrimRight(a.pluginBase, "/") + "/api/client/login/qishui-verify-assets"
	html := strings.ReplaceAll(string(raw), "__ASSET_BASE__", assetBase)
	html = strings.ReplaceAll(html, "__SESSION_ID_JSON__", string(sidJSON))

	r.Response.Header().Set("Content-Type", "text/html; charset=utf-8")
	r.Response.Header().Set("Cache-Control", "no-store")
	r.Response.Header().Set("X-Frame-Options", "SAMEORIGIN")
	r.Response.WriteHeader(http.StatusOK)
	r.Response.WriteString(html)
}

func (a *API) clientHandleQishuiVerifyStart(r *Request) {
	id := strings.TrimSpace(r.Get("id").String())
	decision, generalParams, err := a.registry.Qishui().GetSecondVerifyBootstrap(id)
	if err != nil {
		writeAdminErr(r, http.StatusNotFound, err.Error())
		return
	}
	writeAdminOK(r, map[string]any{
		"decision":      decision,
		"generalParams": generalParams,
	})
}

func (a *API) clientHandleQishuiVerifyRequest(r *Request) {
	if !a.loginLimiter.Allow("qs_verify", clientIPFromRequest(r), 60, time.Minute) {
		writeAdminErr(r, http.StatusTooManyRequests, "验证请求过于频繁，请稍候重试")
		return
	}
	id := strings.TrimSpace(r.Get("id").String())
	var req struct {
		Method  string            `json:"method"`
		URL     string            `json:"url"`
		Headers map[string]string `json:"headers"`
		Body    string            `json:"body"`
	}
	if err := json.Unmarshal(r.GetBody(), &req); err != nil {
		writeAdminErr(r, http.StatusBadRequest, "参数解析失败")
		return
	}
	status, body, headers, finalURL, err := a.registry.Qishui().ProxySecondVerifyRequest(
		r.Context(), id, req.Method, req.URL, req.Headers, req.Body,
	)
	if err != nil {
		writeAdminErr(r, http.StatusBadGateway, err.Error())
		return
	}
	writeAdminOK(r, map[string]any{
		"status":      status,
		"body":        body,
		"headers":     headers,
		"responseURL": finalURL,
	})
}

func (a *API) clientHandleQishuiVerifyComplete(r *Request) {
	if !a.loginLimiter.Allow("qs_verify_complete", clientIPFromRequest(r), 30, time.Minute) {
		writeAdminErr(r, http.StatusTooManyRequests, "验证提交过于频繁，请稍候重试")
		return
	}
	id := strings.TrimSpace(r.Get("id").String())
	sess, err := a.registry.Qishui().CompleteSecondVerify(r.Context(), id)
	if err != nil {
		writeAdminErr(r, http.StatusBadGateway, err.Error())
		return
	}
	writeAdminOK(r, map[string]any{
		"sessionId": sess.ID,
		"status":    sess.Status,
		"message":   sess.Message,
	})
}
