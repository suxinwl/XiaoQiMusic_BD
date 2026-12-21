package accountpool

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/domain"
	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/media"
	qqsdk "github.com/xiaoqi-music/local-core/internal/xiaoqimusic/provider/accountpool/qqsdk"
	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/store"
)

func openPoolTestEnv(t *testing.T) (*Pool, *store.Store) {
	t.Helper()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })

	st := store.New(db, store.DialectSQLite, "suxin_", "pool-test-master-secret-0123456789")
	if err := st.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	netPool := media.NewTransportPool(store.ProxyConfig{})
	netPool.SetAllowLoopbackForTest(true)
	pool, err := NewPool(st, netPool, nil)
	if err != nil {
		t.Fatal(err)
	}
	return pool, st
}

type mockQQReq struct {
	Comm struct {
		UIN string `json:"uin"`
	} `json:"comm"`
	Req1 struct {
		Module string         `json:"module"`
		Method string         `json:"method"`
		Param  map[string]any `json:"param"`
	} `json:"req_1"`
}

func decodeMockQQCall(t *testing.T, r *http.Request) mockQQReq {
	t.Helper()
	body, err := io.ReadAll(r.Body)
	if err != nil {
		t.Fatal(err)
	}
	plain, err := qqsdk.DecryptRequestBase64ForTest(string(body))
	if err != nil {
		t.Fatal(err)
	}
	var env mockQQReq
	if err := json.Unmarshal(plain, &env); err != nil {
		t.Fatal(err)
	}
	return env
}

func writeQQMaskedJSON(w http.ResponseWriter, payload string) {
	wire, err := qqsdk.EncodeResponseForTest([]byte(payload))
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	_, _ = w.Write(wire)
}

func TestQQPoolVIPParsingAndExpiryRanking(t *testing.T) {
	pool, st := openPoolTestEnv(t)
	now := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	pool.nowFn = func() time.Time { return now }

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		call := decodeMockQQCall(t, r)
		uin := call.Comm.UIN
		switch call.Req1.Method {
		case "SRFVipQuery_V2":
			if uin == "10001" {
				// Expired VIP
				writeQQMaskedJSON(w, `{"code":0,"req_1":{"code":0,"data":{"infoMap":{"10001":{"iVipFlag":1,"sOverDateTime":"2026-11-01 00:00:00"}}}}}`)
				return
			}
			// Active green diamond VIP with future Shanghai expiry
			writeQQMaskedJSON(w, `{"code":0,"req_1":{"code":0,"data":{"infoMap":{"`+uin+`":{"iVipFlag":1,"sOverDateTime":"2026-12-05 20:00:00"}}}}}`)
		case "get_user_baseinfo_v2":
			writeQQMaskedJSON(w, `{"code":0,"req_1":{"code":0,"data":{"map_login":{"`+uin+`":{"nick":"QQ_`+uin+`","headurl":"http://example.com/a.jpg"}}}}}`)
		default:
			http.Error(w, "unexpected method "+call.Req1.Method, http.StatusBadRequest)
		}
	}))
	defer srv.Close()
	pool.SetQQEndpointForTest(srv.URL)

	ctx := context.Background()
	acc1, _, err := st.UpsertPoolAccount(ctx, store.PoolAccount{
		Source: "tx", AccountID: "10001", Credential: store.PlatformCredential{UIN: "10001", QMKeyst: "k1"},
		LoginValid: true, PoolEnabled: true,
	}, true)
	if err != nil {
		t.Fatal(err)
	}
	acc2, _, err := st.UpsertPoolAccount(ctx, store.PoolAccount{
		Source: "tx", AccountID: "10002", Credential: store.PlatformCredential{UIN: "10002", QMKeyst: "k2"},
		LoginValid: true, PoolEnabled: true,
	}, true)
	if err != nil {
		t.Fatal(err)
	}

	ref1, err := pool.RefreshAccount(ctx, acc1.ID)
	if err != nil {
		t.Fatal(err)
	}
	if ref1.VIPLevel != 0 || ref1.VIPLabel != "普通用户" || ref1.VIPExpiresAt != 0 {
		t.Fatalf("expected expired VIP to normalize to level 0, got %+v", ref1)
	}

	ref2, err := pool.RefreshAccount(ctx, acc2.ID)
	if err != nil {
		t.Fatal(err)
	}
	if ref2.VIPLevel != 1 || ref2.VIPLabel != "绿钻VIP" || ref2.VIPExpiresAt <= now.Unix() {
		t.Fatalf("expected active VIP with parsed expiry, got %+v", ref2)
	}

	best, ok, err := st.SelectBestPoolAccount(ctx, "tx")
	if err != nil || !ok || best.AccountID != "10002" {
		t.Fatalf("expected unexpired VIP 10002 to rank first, got ok=%v acc=%+v err=%v", ok, best, err)
	}
}

func TestQQPoolPlaybackRoundRobinFailoverAndTrialSkip(t *testing.T) {
	pool, st := openPoolTestEnv(t)
	now := time.Now()
	pool.nowFn = func() time.Time { return now }

	trialData := bytes.Repeat([]byte("A"), 120*1024)    // 120KB trial clip (< 650KB)
	fullData := bytes.Repeat([]byte("B"), 2*1024*1024)  // 2MB full track

	var (
		mu       sync.Mutex
		hitOrder []string
		mode     = "failover"
	)

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/trial.flac":
			w.Header().Set("Content-Type", "audio/flac")
			http.ServeContent(w, r, "trial.flac", time.Unix(1700000000, 0), bytes.NewReader(trialData))
			return
		case "/full.flac":
			w.Header().Set("Content-Type", "audio/flac")
			http.ServeContent(w, r, "full.flac", time.Unix(1700000000, 0), bytes.NewReader(fullData))
			return
		}
		call := decodeMockQQCall(t, r)
		uin := call.Comm.UIN
		switch call.Req1.Method {
		case "CgiGetTrackInfo":
			writeQQMaskedJSON(w, `{"code":0,"req_1":{"code":0,"data":{"tracks":[{"id":97773,"mid":"0039MnYb0qxYhV","vs":["064YyRNb0gDV4P"],"interval":269,"file":{"size_flac":2097152}}]}}}`)
		case "GetUrl":
			mu.Lock()
			hitOrder = append(hitOrder, uin)
			curMode := mode
			mu.Unlock()
			if curMode == "failover" {
				switch uin {
				case "20001":
					writeQQMaskedJSON(w, fmt.Sprintf(`{"code":0,"req_1":{"code":0,"data":{"sip":[%q],"midurlinfo":[{"purl":"/trial.flac"}]}}}`, srv.URL))
				case "20002":
					writeQQMaskedJSON(w, `{"code":0,"req_1":{"code":0,"data":{"sip":[],"midurlinfo":[{"purl":""}]}}}`)
				case "20003":
					writeQQMaskedJSON(w, fmt.Sprintf(`{"code":0,"req_1":{"code":0,"data":{"sip":[%q],"midurlinfo":[{"purl":"/full.flac"}]}}}`, srv.URL))
				}
				return
			}
			// Round-robin mode: all active VIPs succeed with full track.
			writeQQMaskedJSON(w, fmt.Sprintf(`{"code":0,"req_1":{"code":0,"data":{"sip":[%q],"midurlinfo":[{"purl":"/full.flac?u=%s"}]}}}`, srv.URL, uin))
		default:
			http.Error(w, "unexpected method "+call.Req1.Method, http.StatusBadRequest)
		}
	}))
	defer srv.Close()
	pool.SetQQEndpointForTest(srv.URL)

	ctx := context.Background()
	exp := now.Add(72 * time.Hour).Unix()
	for _, uin := range []string{"20001", "20002", "20003"} {
		_, _, err := st.UpsertPoolAccount(ctx, store.PoolAccount{
			Source: "tx", AccountID: uin, Nickname: "VIP_" + uin,
			Credential:   store.PlatformCredential{UIN: uin, QMKeyst: "key_" + uin},
			VIPLevel:     1, VIPLabel: "绿钻VIP", VIPExpiresAt: exp,
			LoginValid: true, PoolEnabled: true,
		}, true)
		if err != nil {
			t.Fatal(err)
		}
	}

	track := domain.Track{
		Source: "tx", ID: "97773", NumericID: 97773, Mid: "0039MnYb0qxYhV",
		DurationSeconds: 269, Meta: map[string]string{"strMediaMid": "064YyRNb0gDV4P"},
	}

	// 1. Failover test: VIP 20001 (trial clip) & 20002 (empty-purl) should fail over to VIP 20003 (full track).
	cand, err := pool.ResolveURL(ctx, track, "flac")
	if err != nil || cand == nil || !strings.HasSuffix(cand.URL, "/full.flac") {
		t.Fatalf("expected failover to full.flac, got cand=%+v err=%v", cand, err)
	}
	if len(hitOrder) != 3 {
		t.Fatalf("expected all 3 VIP accounts tried until full track succeeded, got %v", hitOrder)
	}

	// 2. Round-robin test: clear cooldowns and verify consecutive calls distribute across multiple VIP accounts.
	pool.mu.Lock()
	pool.qqCooldown = map[int64]time.Time{}
	pool.mu.Unlock()
	mu.Lock()
	mode = "rr"
	hitOrder = nil
	mu.Unlock()

	seen := map[string]bool{}
	for i := 0; i < 6; i++ {
		c, err := pool.ResolveURL(ctx, track, "flac")
		if err != nil || c == nil {
			t.Fatalf("rr call %d failed: %v", i, err)
		}
		for _, uin := range []string{"20001", "20002", "20003"} {
			if strings.Contains(c.URL, "u="+uin) {
				seen[uin] = true
			}
		}
	}
	if len(seen) < 3 {
		t.Fatalf("expected round-robin across all 3 active VIP accounts, only saw %v", seen)
	}
}

func TestQQExperienceCardPoolCheckManualClaimAndRotationRelay(t *testing.T) {
	pool, st := openPoolTestEnv(t)
	now := time.Date(2026, 11, 10, 10, 0, 0, 0, time.UTC)
	pool.nowFn = func() time.Time { return now }

	var (
		mu           sync.Mutex
		vipEndByUIN  = map[string]string{}
		cardLeft     = map[string]int{"card-A": 1, "card-B": 2}
		cardClaimers = map[string][]string{}
	)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		call := decodeMockQQCall(t, r)
		uin := call.Comm.UIN
		switch call.Req1.Method {
		case "SRFVipQuery_V2":
			mu.Lock()
			endStr := vipEndByUIN[uin]
			mu.Unlock()
			if endStr != "" {
				writeQQMaskedJSON(w, `{"code":0,"req_1":{"code":0,"data":{"infoMap":{"`+uin+`":{"iVipFlag":1,"sOverDateTime":"`+endStr+`"}}}}}`)
			} else {
				writeQQMaskedJSON(w, `{"code":0,"req_1":{"code":0,"data":{"infoMap":{"`+uin+`":{"iVipFlag":0}}}}}`)
			}
		case "get_user_baseinfo_v2":
			writeQQMaskedJSON(w, `{"code":0,"req_1":{"code":0,"data":{"map_login":{"`+uin+`":{"nick":"User_`+uin+`","headurl":""}}}}}`)
		case "CheckCard":
			cardID, _ := call.Req1.Param["cardID"].(string)
			mu.Lock()
			left := cardLeft[cardID]
			claimers := append([]string(nil), cardClaimers[cardID]...)
			mu.Unlock()
			recips := make([]string, 0, len(claimers))
			for _, cu := range claimers {
				recips = append(recips, fmt.Sprintf(`{"uin":%q,"nic":"U"}`, cu))
			}
			writeQQMaskedJSON(w, fmt.Sprintf(`{"code":0,"req_1":{"code":0,"data":{"cardInfo":{"giftID":%q,"status":0,"sum":3,"left":%d,"ownerUin":"90001","ownerInfo":{"uin":"90001","nic":"Friend"},"reciveUinList":[%s],"msg":{"title":"3天豪华绿钻体验卡"}}}}}`, cardID, left, strings.Join(recips, ",")))
		case "GetCard":
			cardID, _ := call.Req1.Param["cardID"].(string)
			if uin == "30001" {
				// Simulate Tencent monthly limit (100205) for first account.
				writeQQMaskedJSON(w, `{"code":0,"req_1":{"code":100205,"data":{"msg":"monthly limit"}}}`)
				return
			}
			mu.Lock()
			left := cardLeft[cardID]
			if left <= 0 {
				mu.Unlock()
				writeQQMaskedJSON(w, `{"code":0,"req_1":{"code":100211,"data":{"msg":"no quota"}}}`)
				return
			}
			cardLeft[cardID] = left - 1
			cardClaimers[cardID] = append(cardClaimers[cardID], uin)
			// Grant 3-day VIP starting from mock `now` in Shanghai time.
			expStr := pool.now().Add(72 * time.Hour).In(shanghaiLocation).Format(time.DateTime)
			vipEndByUIN[uin] = expStr
			newLeft := cardLeft[cardID]
			mu.Unlock()
			writeQQMaskedJSON(w, fmt.Sprintf(`{"code":0,"req_1":{"code":0,"data":{"cardInfo":{"giftID":%q,"status":0,"sum":3,"left":%d,"ownerUin":"90001","ownerInfo":{"uin":"90001","nic":"Friend"},"reciveUinList":[{"uin":%q,"nic":"Claimer"}],"msg":{"title":"3天豪华绿钻体验卡"}}}}}`, cardID, newLeft, uin))
		default:
			http.Error(w, "unexpected method "+call.Req1.Method, http.StatusBadRequest)
		}
	}))
	defer srv.Close()
	pool.SetQQEndpointForTest(srv.URL)

	ctx := context.Background()
	var acctIDs []int64
	for _, uin := range []string{"30001", "30002", "30003"} {
		acc, _, err := st.UpsertPoolAccount(ctx, store.PoolAccount{
			Source: "tx", AccountID: uin, Nickname: "User_" + uin,
			Credential: store.PlatformCredential{UIN: uin, QMKeyst: "key_" + uin},
			LoginValid: true, PoolEnabled: true,
		}, true)
		if err != nil {
			t.Fatal(err)
		}
		acctIDs = append(acctIDs, acc.ID)
	}

	// Import two official experience card links and verify CheckCard metadata population.
	cards, parseErrs, err := pool.AddQQExperienceCardLinks(ctx, []string{
		"https://y.qq.com/m/basic/client/experience_card/index.html?ADTAG=yy_gnyy_hytyk&from=share&cardid=card-A",
		"card-B",
	}, true)
	if err != nil || len(parseErrs) != 0 || len(cards) != 2 {
		t.Fatalf("add cards failed: cards=%+v errs=%v err=%v", cards, parseErrs, err)
	}
	if cards[0].Title != "3天豪华绿钻体验卡" || cards[0].LeftQuota != 1 {
		t.Fatalf("expected CheckCard metadata, got %+v", cards[0])
	}

	// 1. Default setting EnableExperienceCard=false must refuse manual claim and skip auto relay.
	if _, _, err := pool.ClaimQQExperienceCardForAccount(ctx, cards[0].ID, "", acctIDs[1], "manual"); err == nil {
		t.Fatal("expected error when EnableExperienceCard is false")
	}
	autoRep, err := pool.RunQQExperienceCardRelay(ctx, QQExperienceRelayOptions{TriggerMode: "auto_relay"})
	if err != nil || !autoRep.Skipped {
		t.Fatalf("expected auto_relay skipped when disabled, got %+v err=%v", autoRep, err)
	}

	// 2. Enable experience card + relay (target=1 active VIP, lead=6h).
	cfg, _ := st.GetSettings(ctx)
	cfg.EnableExperienceCard = true
	cfg.ExperienceCardAutoRelay = true
	cfg.ExperienceCardMinActiveVIPs = 1
	cfg.ExperienceCardLeadHours = 6
	if err := st.SaveSettings(ctx, cfg); err != nil {
		t.Fatal(err)
	}

	// Run first relay: 30001 hits 100205 monthly limit -> automatically rotates to 30002 -> claims card-A -> stops!
	rep1, err := pool.RunQQExperienceCardRelay(ctx, QQExperienceRelayOptions{TriggerMode: "manual_relay"})
	if err != nil {
		t.Fatalf("relay 1 failed: %v", err)
	}
	if rep1.ClaimedCount != 1 || rep1.CoveredAfter != 1 || len(rep1.Attempts) != 2 {
		t.Fatalf("unexpected relay 1 report: %+v", rep1)
	}
	if rep1.Attempts[0].Status != store.QQClaimStatusMonthlyLimit || rep1.Attempts[1].Status != store.QQClaimStatusClaimed {
		t.Fatalf("unexpected attempt statuses: %+v", rep1.Attempts)
	}

	// card-A had left=1 and is now exhausted.
	cardA, _ := st.GetQQExperienceCardByCardID(ctx, "card-A")
	if cardA.Status != store.QQCardStatusExhausted || cardA.LeftQuota != 0 {
		t.Fatalf("expected card-A to be marked exhausted, got %+v", cardA)
	}

	// 3. Running relay again while 30002 still has >6h left MUST skip (do not waste card-B on 30003).
	rep2, err := pool.RunQQExperienceCardRelay(ctx, QQExperienceRelayOptions{TriggerMode: "auto_relay"})
	if err != nil || !rep2.Skipped || rep2.ClaimedCount != 0 {
		t.Fatalf("expected relay 2 to skip while VIP is covered, got %+v err=%v", rep2, err)
	}

	// 4. Advance clock to 2 hours before 30002 expires (< LeadHours=6): relay must seamlessly hand off to 30003 using card-B
	//    while skipping 30001 (monthly_limit cooldown) and 30002 (still active VIP).
	now = now.Add(70 * time.Hour)
	rep3, err := pool.RunQQExperienceCardRelay(ctx, QQExperienceRelayOptions{TriggerMode: "auto_relay"})
	if err != nil {
		t.Fatalf("relay 3 failed: %v", err)
	}
	if rep3.ClaimedCount != 1 || len(rep3.Attempts) != 1 || rep3.Attempts[0].AccountDBID != acctIDs[2] || rep3.Attempts[0].CardID != "card-B" {
		t.Fatalf("expected relay 3 to rotate directly to 30003 with card-B, got %+v", rep3)
	}

	summary, err := pool.GetQQExperienceCardSummary(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if summary.MonthlyCooldownCount != 1 || summary.CoveredVIPCount != 1 || summary.ActiveCardCount != 1 || summary.KnownRemainingQuota != 1 {
		t.Fatalf("unexpected summary after handoff: %+v", summary)
	}
}

func TestAutoIssueFromVIPAndRelayConsumption(t *testing.T) {
	ctx := context.Background()
	pool, st := openPoolTestEnv(t)
	now := time.Date(2026, 11, 30, 10, 0, 0, 0, time.FixedZone("Asia/Shanghai", 8*3600))

	createdCalls := 0
	claimedBy := map[string]bool{}
	qqSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		env := decodeMockQQCall(t, r)
		uin := env.Comm.UIN
		switch env.Req1.Method {
		case "CheckCurrentCardList":
			writeQQMaskedJSON(w, `{"code":0,"req_1":{"code":0,"data":{"cardInfoList":[]}}}`)
		case "CreatCard":
			createdCalls++
			writeQQMaskedJSON(w, `{"code":0,"req_1":{"code":0,"data":{"cardID":"auto-card-01"}}}`)
		case "CheckCard":
			left := 3
			if claimedBy["40002"] {
				left = 2
			}
			writeQQMaskedJSON(w, fmt.Sprintf(`{"code":0,"req_1":{"code":0,"data":{"cardInfo":{"giftID":"auto-card-01","status":0,"sum":3,"left":%d,"ownerUin":"40001","ownerInfo":{"uin":"40001","nic":"VIPDonor"},"reciveUinList":[],"msg":{"title":"3份3天豪华绿钻"}}}}}`, left))
		case "SRFVipQuery_V2":
			if uin == "40001" || claimedBy[uin] {
				exp := now.Add(72 * time.Hour).Format("2006-01-02 15:04:05")
				writeQQMaskedJSON(w, fmt.Sprintf(`{"code":0,"req_1":{"code":0,"data":{"infoMap":{"%s":{"iVipFlag":1,"sOverDateTime":"%s"}}}}}`, uin, exp))
				return
			}
			writeQQMaskedJSON(w, fmt.Sprintf(`{"code":0,"req_1":{"code":0,"data":{"infoMap":{"%s":{"iVipFlag":0}}}}}`, uin))
		case "GetCard":
			claimedBy[uin] = true
			writeQQMaskedJSON(w, fmt.Sprintf(`{"code":0,"req_1":{"code":0,"data":{"cardInfo":{"giftID":"auto-card-01","status":0,"sum":3,"left":2,"ownerUin":"40001","ownerInfo":{"uin":"40001","nic":"VIPDonor"},"reciveUinList":[{"uin":"%s","nic":"Receiver"}],"msg":{"title":"3份3天豪华绿钻"}}}}}`, uin))
		case "GetUserInfo", "get_user_baseinfo_v2":
			writeQQMaskedJSON(w, `{"code":0,"req_1":{"code":0,"data":{"map_userinfo":{"40002":{"nick":"Receiver","headurl":""}}}}}`)
		default:
			t.Fatalf("unexpected QQ RPC method: %s", env.Req1.Method)
		}
	}))
	defer qqSrv.Close()

	// Seed 1 active QQ VIP donor (40001) and 1 non-VIP QQ receiver (40002).
	donor, _, err := st.UpsertPoolAccount(ctx, store.PoolAccount{
		Source: domain.SourceTX, AccountID: "40001", Nickname: "VIPDonor",
		VIPLevel: 2, VIPLabel: "豪华绿钻", VIPExpiresAt: now.Add(30 * 24 * time.Hour).Unix(),
		LoginValid: true, PoolEnabled: true,
		Credential: store.PlatformCredential{UIN: "40001", QMKeyst: "k-donor"},
	}, true)
	if err != nil {
		t.Fatal(err)
	}
	receiver, _, err := st.UpsertPoolAccount(ctx, store.PoolAccount{
		Source: domain.SourceTX, AccountID: "40002", Nickname: "Receiver",
		VIPLevel: 0, VIPLabel: "普通用户", LoginValid: true, PoolEnabled: true,
		Credential: store.PlatformCredential{UIN: "40002", QMKeyst: "k-recv"},
	}, true)
	if err != nil {
		t.Fatal(err)
	}

	pool.SetQQEndpointForTest(qqSrv.URL)
	pool.nowFn = func() time.Time { return now }

	// 1. Auto-issue scans existing VIP (40001) -> calls CreatCard -> saves auto-card-01 into pool.
	issueRep, err := pool.AutoIssueVIPExperienceCards(ctx, domain.SourceTX, "manual")
	if err != nil || issueRep.CreatedCount != 1 || createdCalls != 1 {
		t.Fatalf("unexpected auto-issue report: %+v createdCalls=%d err=%v", issueRep, createdCalls, err)
	}
	storedCard, err := st.GetQQExperienceCardByCardID(ctx, "auto-card-01")
	if err != nil || !storedCard.AutoGenerated || storedCard.IssuerAccountID != donor.ID || storedCard.LeftQuota != 3 {
		t.Fatalf("unexpected stored auto-generated card: %+v err=%v", storedCard, err)
	}

	// 2. Second auto-issue pass skips 40001 because auto-card-01 still has LeftQuota > 0!
	issueRep2, err := pool.AutoIssueVIPExperienceCards(ctx, domain.SourceTX, "auto")
	if err != nil || issueRep2.SkippedCount != 1 || createdCalls != 1 {
		t.Fatalf("expected second auto-issue to skip active issuer, got %+v createdCalls=%d err=%v", issueRep2, createdCalls, err)
	}

	// 3. Remove donor from pool (pool_enabled=false) to verify SetPoolAccountEnabled + relay picks up auto-card-01 for receiver!
	if _, err := st.SetPoolAccountEnabled(ctx, donor.ID, false); err != nil {
		t.Fatal(err)
	}
	cfg, _ := st.GetSettings(ctx)
	cfg.EnableExperienceCard = true
	cfg.ExperienceCardAutoIssue = true
	cfg.ExperienceCardAutoRelay = true
	cfg.ExperienceCardMinActiveVIPs = 1
	_ = st.SaveSettings(ctx, cfg)

	relayRep, err := pool.RunQQExperienceCardRelay(ctx, QQExperienceRelayOptions{Source: domain.SourceTX, TriggerMode: "auto_relay"})
	if err != nil || relayRep.ClaimedCount != 1 || len(relayRep.Attempts) != 1 || relayRep.Attempts[0].AccountDBID != receiver.ID || relayRep.Attempts[0].CardID != "auto-card-01" {
		t.Fatalf("expected receiver to consume auto-generated card in relay, got %+v err=%v", relayRep, err)
	}
}

func TestPoolGetLyrics_QQMidFromIDAndPublicFallback(t *testing.T) {
	pool, _ := openPoolTestEnv(t)

	// Primary musicu endpoint fails -> forces fallback to c.y.qq.com public lyric endpoint.
	badSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "upstream error", http.StatusBadGateway)
	}))
	defer badSrv.Close()

	fbSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/lyric/fcgi-bin/fcg_query_lyric_new.fcg" && r.URL.Query().Get("songmid") == "0039MnYb0qxYhV" {
			_, _ = w.Write([]byte(`{"retcode":0,"code":0,"lyric":"[00:00.00]It&apos;s Sunny\n[00:10.00]晴天","trans":"[00:10.00]Sunny Day"}`))
			return
		}
		http.NotFound(w, r)
	}))
	defer fbSrv.Close()

	pool.SetQQEndpointForTest(badSrv.URL)
	pool.qqLyricFallback = fbSrv.URL

	// Pass 14-char songMid ONLY in track.ID (track.Mid empty, NumericID=0) to verify ID->Mid fallback!
	lyr, err := pool.GetLyrics(context.Background(), domain.Track{Source: "tx", ID: "0039MnYb0qxYhV", Name: "晴天"})
	if err != nil {
		t.Fatalf("expected QQ public fallback lyric success, got err=%v", err)
	}
	if !strings.Contains(lyr.Lyric, "It's Sunny") || !strings.Contains(lyr.Lyric, "晴天") || lyr.SongMid != "0039MnYb0qxYhV" || len(lyr.Lines) < 2 {
		t.Fatalf("unexpected QQ fallback lyric: %+v", lyr)
	}
}
