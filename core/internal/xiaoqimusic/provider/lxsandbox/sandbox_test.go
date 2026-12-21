package lxsandbox

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/domain"
	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/media"
	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/store"
)

func TestAuditBlocksMaliciousShutdownAndBreakoutScripts(t *testing.T) {
	maliciousPayloads := []string{
		`const cp = require('child_process'); cp.execSync('shutdown -h now');`,
		`this.constructor.constructor('return process')().exit(1);`,
		`const x = "powershell.exe -Command Stop-Computer";`,
	}
	for i, code := range maliciousPayloads {
		rep := AuditScript(code)
		if rep.Passed || rep.BlockedReasonCount == 0 {
			t.Fatalf("case %d: expected malicious script to be blocked, got %+v", i, rep)
		}
		if _, err := CompileAndLoad(store.LXScript{Name: "bad"}, code, media.NewTransportPool(store.ProxyConfig{})); err == nil {
			t.Fatalf("case %d: CompileAndLoad must reject malicious script", i)
		}
	}
}

func TestSafeGojaLXScriptResolutionAndDomainAllowlist(t *testing.T) {
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"code":0,"data":{"url":"https://cdn.example.com/ok.flac"}}`))
	}))
	defer api.Close()

	cleanScript := `
/**
 * @name Safe Test Source
 * @version 1.0.0
 * @author tester
 */
const { EVENT_NAMES, on, send, request } = globalThis.lx;
on(EVENT_NAMES.request, ({ source, action, info }) => {
  return new Promise((resolve, reject) => {
    request("` + api.URL + `/url?s=" + source + "&id=" + info.musicInfo.songmid + "&q=" + info.type, { method: "get" }, (err, resp, body) => {
      if (err) return reject(err);
      resolve(body.data.url);
    });
  });
});
send(EVENT_NAMES.inited, {
  status: true,
  sources: {
    tx: { name: "QQ", type: "music", actions: ["musicUrl"], qualitys: ["128k", "320k", "flac"] }
  }
});
`
	rep := AuditScript(cleanScript)
	if !rep.Passed {
		t.Fatalf("clean script should pass audit, got %+v", rep)
	}
	meta := ExtractMetadata(cleanScript)
	if meta.Name != "Safe Test Source" || meta.Version != "1.0.0" {
		t.Fatalf("unexpected metadata: %+v", meta)
	}

	pool := media.NewTransportPool(store.ProxyConfig{})
	pool.SetAllowLoopbackForTest(true)

	// 1. Empty allowlist must refuse execution.
	instEmpty, err := CompileAndLoad(store.LXScript{Name: "EmptyAllow"}, cleanScript, pool)
	if err != nil {
		t.Fatalf("compile clean script: %v", err)
	}
	defer instEmpty.Close()
	if _, err := instEmpty.ResolveURL(context.Background(), domain.Track{Source: "tx", ID: "001"}, "flac"); err == nil {
		t.Fatal("expected execution refusal when AllowedDomains is empty")
	}

	// 2. Wrong allowlist must block lx.request.
	instWrong, err := CompileAndLoad(store.LXScript{Name: "WrongAllow", AllowedDomains: []string{"other.example.com"}}, cleanScript, pool)
	if err != nil {
		t.Fatalf("compile wrong allow: %v", err)
	}
	defer instWrong.Close()
	if _, err := instWrong.ResolveURL(context.Background(), domain.Track{Source: "tx", ID: "001"}, "flac"); err == nil {
		t.Fatal("expected domain allowlist error")
	}

	// 3. Matching allowlist resolves cleanly across >4 consecutive calls (verifying per-resolve request budget reset + meta fields).
	instOK, err := CompileAndLoad(store.LXScript{Name: "OKAllow", AllowedDomains: []string{"127.0.0.1"}}, cleanScript, pool)
	if err != nil {
		t.Fatalf("compile ok allow: %v", err)
	}
	defer instOK.Close()
	for i := 0; i < 6; i++ {
		cand, err := instOK.ResolveURL(context.Background(), domain.Track{
			Source: "tx", ID: "001", Mid: "001mid",
			Meta: map[string]string{"strMediaMid": "001media"},
		}, "flac")
		if err != nil {
			t.Fatalf("call %d: expected successful resolve, got %v", i, err)
		}
		if !strings.Contains(cand.URL, "cdn.example.com/ok.flac") {
			t.Fatalf("call %d: unexpected resolved URL: %+v", i, cand)
		}
	}
}
