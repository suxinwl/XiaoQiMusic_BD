package registry

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/domain"
)

var discoverAllowedDomains = []string{
	"music.163.com",
	"u.y.qq.com",
	"mobilecdn.kugou.com",
	"kbangserver.kuwo.cn",
	"qukudata.kuwo.cn",
	"app.c.nf.migu.cn",
	"beta-luna.douyin.com",
	"music.douyin.com",
	"api.qishui.com",
}

type discoverCacheEntry struct {
	expiresAt time.Time
	value     any
}

var (
	discoverCacheMu sync.RWMutex
	discoverCache   = map[string]discoverCacheEntry{}
)

func getDiscoverCache[T any](key string) (T, bool) {
	discoverCacheMu.RLock()
	ent, ok := discoverCache[key]
	discoverCacheMu.RUnlock()
	if !ok || time.Now().After(ent.expiresAt) {
		var zero T
		return zero, false
	}
	v, ok := ent.value.(T)
	return v, ok
}

func setDiscoverCache(key string, val any, ttl time.Duration) {
	discoverCacheMu.Lock()
	discoverCache[key] = discoverCacheEntry{expiresAt: time.Now().Add(ttl), value: val}
	discoverCacheMu.Unlock()
}

func (r *Registry) discoverHTTP(timeout time.Duration) *http.Client {
	return r.netPool.NewClient("music", timeout, timeout, discoverAllowedDomains)
}

func (r *Registry) fetchJSON(ctx context.Context, method, endpoint string, body []byte, headers map[string]string, timeout time.Duration) ([]byte, error) {
	var bodyReader io.Reader
	if len(body) > 0 {
		bodyReader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, bodyReader)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := r.discoverHTTP(timeout).Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("discover upstream http %d", resp.StatusCode)
	}
	return raw, nil
}

// =============================================================================
// Built-in Official Platform Leaderboards (Pure Go, Zero JS, 5 Platforms)
// =============================================================================

func defaultWYLeaderboards() []domain.Leaderboard {
	return []domain.Leaderboard{
		{Source: domain.SourceWY, ID: "2250011882", BangID: "2250011882", Name: "抖音排行榜", Update: "每日更新", CoverURL: "https://p1.music.126.net/8sRm2fQNh_KZeWmJ1sRhQQ==/109951165611408950.jpg"},
		{Source: domain.SourceWY, ID: "19723756", BangID: "19723756", Name: "网易云飙升榜", Update: "每日更新", CoverURL: "https://p2.music.126.net/rIi7Qzy2i2Y_1QD7cd0GgA==/109951170048506929.jpg"},
		{Source: domain.SourceWY, ID: "3779629", BangID: "3779629", Name: "网易云新歌榜", Update: "每日更新", CoverURL: "https://p2.music.126.net/5guhqPBTcIrrhLBotgaTjg==/109951170048511751.jpg"},
		{Source: domain.SourceWY, ID: "3778678", BangID: "3778678", Name: "网易云热歌榜", Update: "每周四更新", CoverURL: "https://p1.music.126.net/0SUEG8yDACfx0Bw2MYFv4Q==/109951170048519512.jpg"},
		{Source: domain.SourceWY, ID: "2884035", BangID: "2884035", Name: "网易云原创榜", Update: "每周四更新", CoverURL: "https://p2.music.126.net/BaP9nrocNTL3gGT4rY4Q2A==/109951170048518508.jpg"},
		{Source: domain.SourceWY, ID: "991319590", BangID: "991319590", Name: "网易云中文说唱榜", Update: "每日更新"},
		{Source: domain.SourceWY, ID: "1978921795", BangID: "1978921795", Name: "网易云电音榜", Update: "每周五更新"},
		{Source: domain.SourceWY, ID: "71385702", BangID: "71385702", Name: "网易云ACG榜", Update: "每周四更新"},
	}
}

func defaultTXLeaderboards() []domain.Leaderboard {
	return []domain.Leaderboard{
		{Source: domain.SourceTX, ID: "62", BangID: "62", Name: "QQ飙升榜", Update: "每日更新"},
		{Source: domain.SourceTX, ID: "26", BangID: "26", Name: "QQ热歌榜", Update: "每日更新"},
		{Source: domain.SourceTX, ID: "27", BangID: "27", Name: "QQ新歌榜", Update: "每日更新"},
		{Source: domain.SourceTX, ID: "4", BangID: "4", Name: "流行指数榜", Update: "每日更新"},
		{Source: domain.SourceTX, ID: "60", BangID: "60", Name: "抖音排行榜", Update: "每日更新"},
		{Source: domain.SourceTX, ID: "67", BangID: "67", Name: "听歌识曲榜", Update: "每日更新"},
		{Source: domain.SourceTX, ID: "5", BangID: "5", Name: "内地榜", Update: "每周更新"},
		{Source: domain.SourceTX, ID: "59", BangID: "59", Name: "香港地区榜", Update: "每周更新"},
	}
}

func defaultKGLeaderboards() []domain.Leaderboard {
	return []domain.Leaderboard{
		{Source: domain.SourceKG, ID: "52144", BangID: "52144", Name: "酷狗抖音热歌榜", Update: "每日更新"},
		{Source: domain.SourceKG, ID: "8888", BangID: "8888", Name: "酷狗TOP500", Update: "每日更新"},
		{Source: domain.SourceKG, ID: "6666", BangID: "6666", Name: "酷狗飙升榜", Update: "每日更新"},
		{Source: domain.SourceKG, ID: "74534", BangID: "74534", Name: "酷狗新歌榜", Update: "每日更新"},
		{Source: domain.SourceKG, ID: "31308", BangID: "31308", Name: "酷狗内地榜", Update: "每日更新"},
		{Source: domain.SourceKG, ID: "100530", BangID: "100530", Name: "视频号热歌榜", Update: "每日更新"},
		{Source: domain.SourceKG, ID: "85897", BangID: "85897", Name: "国潮音乐榜", Update: "每周更新"},
		{Source: domain.SourceKG, ID: "51341", BangID: "51341", Name: "酷狗民谣榜", Update: "每周更新"},
	}
}

func defaultKWLeaderboards() []domain.Leaderboard {
	return []domain.Leaderboard{
		{Source: domain.SourceKW, ID: "158", BangID: "158", Name: "抖音热歌榜", Update: "每日更新"},
		{Source: domain.SourceKW, ID: "16", BangID: "16", Name: "酷我热歌榜", Update: "每日更新"},
		{Source: domain.SourceKW, ID: "17", BangID: "17", Name: "酷我新歌榜", Update: "每日更新"},
		{Source: domain.SourceKW, ID: "93", BangID: "93", Name: "酷我飙升榜", Update: "每日更新"},
		{Source: domain.SourceKW, ID: "278", BangID: "278", Name: "快手热歌榜", Update: "每日更新"},
		{Source: domain.SourceKW, ID: "145", BangID: "145", Name: "怀旧金曲榜", Update: "每日更新"},
		{Source: domain.SourceKW, ID: "176", BangID: "176", Name: "DJ嗨歌榜", Update: "每周更新"},
		{Source: domain.SourceKW, ID: "64", BangID: "64", Name: "影视金曲榜", Update: "每周更新"},
	}
}

func defaultMGLeaderboards() []domain.Leaderboard {
	return []domain.Leaderboard{
		{Source: domain.SourceMG, ID: "27186466", BangID: "27186466", Name: "咪咕尖叫热歌榜", Update: "每日更新"},
		{Source: domain.SourceMG, ID: "27553319", BangID: "27553319", Name: "咪咕尖叫新歌榜", Update: "每日更新"},
		{Source: domain.SourceMG, ID: "27553408", BangID: "27553408", Name: "咪咕尖叫原创榜", Update: "每周更新"},
		{Source: domain.SourceMG, ID: "23603703", BangID: "23603703", Name: "咪咕音乐榜", Update: "每日更新"},
		{Source: domain.SourceMG, ID: "23603721", BangID: "23603721", Name: "咪咕影视榜", Update: "每周更新"},
		{Source: domain.SourceMG, ID: "23603926", BangID: "23603926", Name: "咪咕港台榜", Update: "每周更新"},
	}
}

func (r *Registry) nativeLeaderboards(ctx context.Context, source string) []domain.Leaderboard {
	norm := strings.ToLower(strings.TrimSpace(source))
	if norm == "" || norm == "all" {
		if cached, ok := getDiscoverCache[[]domain.Leaderboard]("lb:all"); ok {
			return cached
		}
		sources := []struct {
			src string
			cnt int
		}{
			{domain.SourceWY, 4},
			{domain.SourceTX, 4},
			{domain.SourceKG, 3},
			{domain.SourceKW, 3},
			{domain.SourceMG, 3},
			{domain.SourceQS, 3},
		}
		results := make([][]domain.Leaderboard, len(sources))
		var wg sync.WaitGroup
		for i, s := range sources {
			wg.Add(1)
			go func(idx int, src string) {
				defer wg.Done()
				subCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
				defer cancel()
				results[idx] = r.nativeLeaderboards(subCtx, src)
			}(i, s.src)
		}
		wg.Wait()
		out := make([]domain.Leaderboard, 0, 20)
		for i, s := range sources {
			list := results[i]
			for j := 0; j < len(list) && j < s.cnt; j++ {
				out = append(out, list[j])
			}
		}
		if len(out) > 0 {
			setDiscoverCache("lb:all", out, 10*time.Minute)
		}
		return out
	}

	norm = domain.NormalizeSource(norm)
	cacheKey := "lb:" + norm
	if cached, ok := getDiscoverCache[[]domain.Leaderboard](cacheKey); ok {
		return cached
	}

	var result []domain.Leaderboard
	switch norm {
	case domain.SourceWY:
		result = r.fetchWYLeaderboards(ctx)
	case domain.SourceTX:
		result = r.fetchTXLeaderboards(ctx)
	case domain.SourceKG:
		result = r.fetchKGLeaderboards(ctx)
	case domain.SourceKW:
		result = r.fetchKWLeaderboards(ctx)
	case domain.SourceMG:
		result = r.fetchMGLeaderboards(ctx)
	case domain.SourceQS:
		result = r.fetchQSLeaderboards(ctx)
	}
	if len(result) > 0 {
		setDiscoverCache(cacheKey, result, 10*time.Minute)
	}
	return result
}

func isNoisyWYChart(name string) bool {
	for _, kw := range []string{"小天才", "车友", "听书", "播客", "有声", "儿童", "助眠", "白噪音"} {
		if strings.Contains(name, kw) {
			return true
		}
	}
	return false
}

func (r *Registry) fetchWYLeaderboards(ctx context.Context) []domain.Leaderboard {
	raw, err := r.fetchJSON(ctx, http.MethodGet, "https://music.163.com/api/toplist", nil, map[string]string{
		"Referer": "https://music.163.com/",
	}, 8*time.Second)
	if err != nil {
		return defaultWYLeaderboards()
	}
	var parsed struct {
		List []struct {
			ID              int64  `json:"id"`
			Name            string `json:"name"`
			CoverImgURL     string `json:"coverImgUrl"`
			UpdateFrequency string `json:"updateFrequency"`
		} `json:"list"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil || len(parsed.List) == 0 {
		return defaultWYLeaderboards()
	}
	out := make([]domain.Leaderboard, 0, 26)
	seen := map[string]bool{}
	// Prioritize iconic official charts (飙升/新歌/热歌/原创/抖音/黑胶VIP系列/国风/摇滚/民谣/说唱/电音/ACG/网络热歌/听歌识曲/实时热度/欧美/KTV).
	pinned := []int64{
		19723756,    // 飙升榜
		3779629,     // 新歌榜
		3778678,     // 热歌榜
		2884035,     // 原创榜
		2250011882,  // 抖音排行榜
		7785066739,  // 黑胶VIP热歌榜
		7785123708,  // 黑胶VIP新歌榜
		5453912201,  // 黑胶VIP爱听榜
		12344472377, // 黑胶VIP限免榜
		5059642708,  // 网易云国风榜
		5059633707,  // 网易云摇滚榜
		5059661515,  // 网易云民谣榜
		991319590,   // 云音乐说唱榜
		1978921795,  // 云音乐电音榜
		71385702,    // 云音乐ACG榜
		6723173524,  // 网络热歌榜
		6688069460,  // 听歌识曲榜
		8246775932,  // 实时热度榜
		2809513713,  // 云音乐欧美热歌榜
		21845217,    // KTV唛榜
	}
	byID := map[int64]domain.Leaderboard{}
	for _, it := range parsed.List {
		idStr := strconv.FormatInt(it.ID, 10)
		byID[it.ID] = domain.Leaderboard{
			Source:   domain.SourceWY,
			ID:       idStr,
			BangID:   idStr,
			Name:     strings.TrimSpace(it.Name),
			CoverURL: strings.Replace(strings.TrimSpace(it.CoverImgURL), "http://", "https://", 1),
			Update:   strings.TrimSpace(it.UpdateFrequency),
		}
	}
	for _, pid := range pinned {
		if lb, ok := byID[pid]; ok {
			out = append(out, lb)
			seen[lb.BangID] = true
		} else if pid == 2250011882 {
			out = append(out, defaultWYLeaderboards()[0])
			seen["2250011882"] = true
		}
	}

	// Enrich with curated NetEase scene charts (漫游·华语金曲 / 新歌新碟 / 国风摇滚 / 华语情歌 / 经典老歌回忆) backed by real NetEase hot playlists.
	sceneSpecs := []struct {
		title string
		cat   string
		badge string
	}{
		{title: "漫游 · 华语金曲循环", cat: "华语", badge: "精选漫游"},
		{title: "新歌新碟首发", cat: "流行", badge: "新歌新碟"},
		{title: "国风摇滚精选", cat: "古风", badge: "国风场景"},
		{title: "华语情歌精选", cat: "浪漫", badge: "情歌精选"},
		{title: "经典老歌回忆", cat: "怀旧", badge: "经典回忆"},
	}
	sceneOut := make([]domain.Leaderboard, len(sceneSpecs))
	var swg sync.WaitGroup
	for idx, sp := range sceneSpecs {
		swg.Add(1)
		go func(i int, title, cat, badge string) {
			defer swg.Done()
			subCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
			defer cancel()
			lists := r.fetchWYPlaylistsByCat(subCtx, cat, 3, 0)
			for _, pl := range lists {
				if pl.ID != "" && pl.CoverURL != "" {
					sceneOut[i] = domain.Leaderboard{
						Source:   domain.SourceWY,
						ID:       pl.ID,
						BangID:   pl.ID,
						Name:     title,
						CoverURL: pl.CoverURL,
						Update:   badge,
					}
					return
				}
			}
		}(idx, sp.title, sp.cat, sp.badge)
	}
	swg.Wait()
	for _, slb := range sceneOut {
		if slb.BangID != "" && !seen[slb.BangID] {
			seen[slb.BangID] = true
			out = append(out, slb)
		}
	}

	for _, it := range parsed.List {
		if len(out) >= 26 {
			break
		}
		idStr := strconv.FormatInt(it.ID, 10)
		name := strings.TrimSpace(it.Name)
		if seen[idStr] || name == "" || isNoisyWYChart(name) {
			continue
		}
		seen[idStr] = true
		out = append(out, byID[it.ID])
	}
	return out
}

func (r *Registry) fetchKWLeaderboards(ctx context.Context) []domain.Leaderboard {
	raw, err := r.fetchJSON(ctx, http.MethodGet,
		"http://qukudata.kuwo.cn/q.k?op=query&cont=tree&node=2&pn=0&rn=30&fmt=json&level=2",
		nil, map[string]string{"Referer": "https://www.kuwo.cn/"}, 8*time.Second)
	if err == nil && len(raw) > 0 {
		var parsed struct {
			Child []struct {
				SourceID string `json:"sourceid"`
				ID       string `json:"id"`
				Name     string `json:"name"`
				Pic      string `json:"pic"`
				Pic2     string `json:"pic2"`
				Pic5     string `json:"pic5"`
				Info     string `json:"info"`
			} `json:"child"`
		}
		if json.Unmarshal(raw, &parsed) == nil && len(parsed.Child) > 0 {
			byID := map[string]domain.Leaderboard{}
			order := make([]string, 0, len(parsed.Child))
			for _, it := range parsed.Child {
				bid := strings.TrimSpace(it.SourceID)
				if bid == "" {
					bid = strings.TrimSpace(it.ID)
				}
				name := strings.TrimSpace(it.Name)
				if bid == "" || name == "" {
					continue
				}
				cover := strings.TrimSpace(it.Pic5)
				if cover == "" {
					cover = strings.TrimSpace(it.Pic2)
				}
				if cover == "" {
					cover = strings.TrimSpace(it.Pic)
				}
				update := strings.TrimSpace(it.Info)
				if update == "" {
					update = "每日更新"
				}
				if _, exists := byID[bid]; !exists {
					order = append(order, bid)
					byID[bid] = domain.Leaderboard{
						Source:   domain.SourceKW,
						ID:       bid,
						BangID:   bid,
						Name:     name,
						CoverURL: cover,
						Update:   update,
					}
				}
			}
			out := make([]domain.Leaderboard, 0, 18)
			seen := map[string]bool{}
			for _, pid := range []string{"158", "16", "17", "93", "278", "145", "176", "64"} {
				if lb, ok := byID[pid]; ok {
					out = append(out, lb)
					seen[pid] = true
				}
			}
			for _, bid := range order {
				if len(out) >= 18 {
					break
				}
				if seen[bid] {
					continue
				}
				seen[bid] = true
				out = append(out, byID[bid])
			}
			if len(out) > 0 {
				return out
			}
		}
	}
	// Fallback: default Kuwo charts enriched with #1 track cover.
	defaults := defaultKWLeaderboards()
	var wg sync.WaitGroup
	for i := range defaults {
		if defaults[i].CoverURL != "" {
			continue
		}
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			subCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
			defer cancel()
			if sr, err := r.fetchKWLeaderboardTracks(subCtx, defaults[idx].BangID, 1); err == nil {
				for _, tr := range sr.Items {
					if strings.TrimSpace(tr.CoverURL) != "" {
						defaults[idx].CoverURL = tr.CoverURL
						return
					}
				}
			}
		}(i)
	}
	wg.Wait()
	return defaults
}

func (r *Registry) fetchMGLeaderboards(ctx context.Context) []domain.Leaderboard {
	list := defaultMGLeaderboards()
	var wg sync.WaitGroup
	for i := range list {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			subCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
			defer cancel()
			if sr, err := r.fetchMGLeaderboardTracks(subCtx, list[idx].BangID, 1); err == nil {
				for _, tr := range sr.Items {
					if strings.TrimSpace(tr.CoverURL) != "" {
						list[idx].CoverURL = tr.CoverURL
						return
					}
				}
			}
		}(i)
	}
	wg.Wait()
	return list
}

func (r *Registry) fetchQSLeaderboards(ctx context.Context) []domain.Leaderboard {
	if r.qsClient == nil {
		return nil
	}
	list, err := r.qsClient.GetLeaderboards(ctx)
	if err != nil {
		return nil
	}
	return list
}

func (r *Registry) fetchTXLeaderboards(ctx context.Context) []domain.Leaderboard {
	reqBody, _ := json.Marshal(map[string]any{
		"comm": map[string]any{"ct": 24, "cv": 0},
		"toplist": map[string]any{
			"module": "musicToplist.ToplistInfoServer",
			"method": "GetAll",
			"param":  map[string]any{},
		},
	})
	raw, err := r.fetchJSON(ctx, http.MethodPost, "https://u.y.qq.com/cgi-bin/musicu.fcg", reqBody, map[string]string{
		"Referer":      "https://y.qq.com/",
		"Content-Type": "application/json",
	}, 8*time.Second)
	if err != nil {
		return defaultTXLeaderboards()
	}
	var parsed struct {
		Toplist struct {
			Data struct {
				Group []struct {
					Toplist []struct {
						TopID       int    `json:"topId"`
						Title       string `json:"title"`
						FrontPicURL string `json:"frontPicUrl"`
						HeadPicURL  string `json:"headPicUrl"`
						UpdateTips  string `json:"updateTips"`
					} `json:"toplist"`
				} `json:"group"`
			} `json:"data"`
		} `json:"toplist"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return defaultTXLeaderboards()
	}
	out := make([]domain.Leaderboard, 0, 16)
	seen := map[int]bool{}
	for _, g := range parsed.Toplist.Data.Group {
		for _, t := range g.Toplist {
			if len(out) >= 16 {
				break
			}
			if t.TopID <= 0 || t.TopID == 201 || seen[t.TopID] { // skip MV-only chart 201
				continue
			}
			seen[t.TopID] = true
			cover := strings.Replace(strings.TrimSpace(t.FrontPicURL), "http://", "https://", 1)
			if cover == "" {
				cover = strings.Replace(strings.TrimSpace(t.HeadPicURL), "http://", "https://", 1)
			}
			idStr := strconv.Itoa(t.TopID)
			out = append(out, domain.Leaderboard{
				Source:   domain.SourceTX,
				ID:       idStr,
				BangID:   idStr,
				Name:     strings.TrimSpace(t.Title),
				CoverURL: cover,
				Update:   strings.TrimSpace(t.UpdateTips),
			})
		}
	}
	if len(out) == 0 {
		return defaultTXLeaderboards()
	}
	return out
}

func (r *Registry) fetchKGLeaderboards(ctx context.Context) []domain.Leaderboard {
	raw, err := r.fetchJSON(ctx, http.MethodGet,
		"http://mobilecdn.kugou.com/api/v3/rank/list?plat=0&withsong=1&showtype=2&parentid=0&apiver=6&area_code=1&version=9108",
		nil, nil, 8*time.Second)
	if err != nil {
		return defaultKGLeaderboards()
	}
	var parsed struct {
		Data struct {
			Info []struct {
				RankID          int    `json:"rankid"`
				RankName        string `json:"rankname"`
				ImgURL          string `json:"imgurl"`
				UpdateFrequency string `json:"update_frequency"`
			} `json:"info"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil || len(parsed.Data.Info) == 0 {
		return defaultKGLeaderboards()
	}
	byID := map[int]domain.Leaderboard{}
	for _, it := range parsed.Data.Info {
		if it.RankID <= 0 {
			continue
		}
		cover := strings.ReplaceAll(strings.TrimSpace(it.ImgURL), "{size}", "400")
		cover = strings.Replace(cover, "http://", "https://", 1)
		idStr := strconv.Itoa(it.RankID)
		byID[it.RankID] = domain.Leaderboard{
			Source:   domain.SourceKG,
			ID:       idStr,
			BangID:   idStr,
			Name:     strings.TrimSpace(it.RankName),
			CoverURL: cover,
			Update:   strings.TrimSpace(it.UpdateFrequency),
		}
	}
	out := make([]domain.Leaderboard, 0, 16)
	seen := map[int]bool{}
	for _, pid := range []int{52144, 8888, 6666, 74534, 31308, 100530} {
		if lb, ok := byID[pid]; ok {
			out = append(out, lb)
			seen[pid] = true
		} else if pid == 52144 {
			out = append(out, defaultKGLeaderboards()[0])
			seen[52144] = true
		}
	}
	for _, it := range parsed.Data.Info {
		if len(out) >= 16 {
			break
		}
		if it.RankID <= 0 || seen[it.RankID] || strings.TrimSpace(it.RankName) == "" {
			continue
		}
		seen[it.RankID] = true
		out = append(out, byID[it.RankID])
	}
	return out
}

// =============================================================================
// Native Leaderboard Tracks Fetching (5 Platforms)
// =============================================================================

func (r *Registry) nativeLeaderboardTracks(ctx context.Context, source, bangID string, page int) (domain.SearchResult, error) {
	if page < 1 {
		page = 1
	}
	norm := domain.NormalizeSource(source)
	bangID = strings.TrimSpace(bangID)
	cacheKey := fmt.Sprintf("lbt:%s:%s:%d", norm, bangID, page)
	if cached, ok := getDiscoverCache[domain.SearchResult](cacheKey); ok {
		return cached, nil
	}

	var sr domain.SearchResult
	var err error
	switch norm {
	case domain.SourceWY:
		sr, err = r.fetchWYLeaderboardTracks(ctx, bangID, page)
	case domain.SourceTX:
		sr, err = r.fetchTXLeaderboardTracks(ctx, bangID, page)
	case domain.SourceKG:
		sr, err = r.fetchKGLeaderboardTracks(ctx, bangID, page)
	case domain.SourceKW:
		sr, err = r.fetchKWLeaderboardTracks(ctx, bangID, page)
	case domain.SourceMG:
		sr, err = r.fetchMGLeaderboardTracks(ctx, bangID, page)
	case domain.SourceQS:
		if r.qsClient == nil {
			return domain.SearchResult{Source: norm, Page: page, Items: []domain.Track{}}, fmt.Errorf("汽水音乐客户端未初始化")
		}
		sr, err = r.qsClient.GetLeaderboardTracks(ctx, bangID, page)
	default:
		return domain.SearchResult{Source: norm, Page: page, Items: []domain.Track{}}, fmt.Errorf("不支持的榜单平台: %s", source)
	}
	if err == nil && len(sr.Items) > 0 {
		setDiscoverCache(cacheKey, sr, 5*time.Minute)
	}
	return sr, err
}

func (r *Registry) fetchWYLeaderboardTracks(ctx context.Context, bangID string, page int) (domain.SearchResult, error) {
	if r.accountPool != nil {
		if _, tracks, err := r.accountPool.GetPublicPlaylist(ctx, domain.SourceWY, bangID); err == nil && len(tracks) > 0 {
			return paginateTracks(domain.SourceWY, tracks, page, 30), nil
		}
	}
	raw, err := r.fetchJSON(ctx, http.MethodGet,
		fmt.Sprintf("https://music.163.com/api/v6/playlist/detail?id=%s&n=100", bangID),
		nil, map[string]string{"Referer": "https://music.163.com/"}, 10*time.Second)
	if err != nil {
		return domain.SearchResult{}, err
	}
	var parsed struct {
		Playlist struct {
			Tracks []struct {
				ID int64  `json:"id"`
				Name string `json:"name"`
				DT int    `json:"dt"`
				MV int64  `json:"mv"`
				AR []struct {
					Name string `json:"name"`
				} `json:"ar"`
				AL struct {
					ID     int64  `json:"id"`
					Name   string `json:"name"`
					PicURL string `json:"picUrl"`
				} `json:"al"`
			} `json:"tracks"`
		} `json:"playlist"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return domain.SearchResult{}, err
	}
	items := make([]domain.Track, 0, len(parsed.Playlist.Tracks))
	for _, t := range parsed.Playlist.Tracks {
		if t.ID <= 0 {
			continue
		}
		artists := make([]string, 0, len(t.AR))
		for _, a := range t.AR {
			if strings.TrimSpace(a.Name) != "" {
				artists = append(artists, strings.TrimSpace(a.Name))
			}
		}
		idStr := strconv.FormatInt(t.ID, 10)
		tr := domain.Track{
			Source:             domain.SourceWY,
			ID:                 idStr,
			NumericID:          t.ID,
			Mid:                idStr,
			Name:               strings.TrimSpace(t.Name),
			Artists:            artists,
			Album:              strings.TrimSpace(t.AL.Name),
			AlbumID:            strconv.FormatInt(t.AL.ID, 10),
			CoverURL:           strings.Replace(strings.TrimSpace(t.AL.PicURL), "http://", "https://", 1),
			DurationSeconds:    t.DT / 1000,
			HasMV:              t.MV > 0,
			MvID:               strconv.FormatInt(t.MV, 10),
			AvailableQualities: []string{"master", "flac", "320k", "128k"},
		}
		tr.EnsureNormalized()
		items = append(items, tr)
	}
	return paginateTracks(domain.SourceWY, items, page, 30), nil
}

func (r *Registry) fetchTXLeaderboardTracks(ctx context.Context, bangID string, page int) (domain.SearchResult, error) {
	topID, _ := strconv.Atoi(bangID)
	if topID <= 0 {
		topID = 26
	}
	pageSize := 30
	offset := (page - 1) * pageSize
	reqBody, _ := json.Marshal(map[string]any{
		"comm": map[string]any{"ct": 24, "cv": 0},
		"toplist": map[string]any{
			"module": "musicToplist.ToplistInfoServer",
			"method": "GetDetail",
			"param":  map[string]any{"topId": topID, "offset": offset, "num": pageSize},
		},
	})
	raw, err := r.fetchJSON(ctx, http.MethodPost, "https://u.y.qq.com/cgi-bin/musicu.fcg", reqBody, map[string]string{
		"Referer":      "https://y.qq.com/",
		"Content-Type": "application/json",
	}, 10*time.Second)
	if err != nil {
		return domain.SearchResult{}, err
	}
	var parsed struct {
		Toplist struct {
			Data struct {
				Data struct {
					TotalNum int `json:"totalNum"`
				} `json:"data"`
				SongInfoList []struct {
					ID       int64  `json:"id"`
					Mid      string `json:"mid"`
					Name     string `json:"name"`
					Interval int    `json:"interval"`
					Album    struct {
						ID   int64  `json:"id"`
						Mid  string `json:"mid"`
						Name string `json:"name"`
					} `json:"album"`
					MV struct {
						VID string `json:"vid"`
					} `json:"mv"`
					Singer []struct {
						Name string `json:"name"`
					} `json:"singer"`
				} `json:"songInfoList"`
			} `json:"data"`
		} `json:"toplist"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return domain.SearchResult{}, err
	}
	items := make([]domain.Track, 0, len(parsed.Toplist.Data.SongInfoList))
	for _, s := range parsed.Toplist.Data.SongInfoList {
		if s.ID <= 0 && s.Mid == "" {
			continue
		}
		artists := make([]string, 0, len(s.Singer))
		for _, a := range s.Singer {
			if strings.TrimSpace(a.Name) != "" {
				artists = append(artists, strings.TrimSpace(a.Name))
			}
		}
		cover := ""
		if strings.TrimSpace(s.Album.Mid) != "" {
			cover = fmt.Sprintf("https://y.gtimg.cn/music/photo_new/T002R300x300M000%s.jpg", strings.TrimSpace(s.Album.Mid))
		}
		idStr := strconv.FormatInt(s.ID, 10)
		if s.ID <= 0 {
			idStr = s.Mid
		}
		tr := domain.Track{
			Source:             domain.SourceTX,
			ID:                 idStr,
			NumericID:          s.ID,
			Mid:                strings.TrimSpace(s.Mid),
			Name:               strings.TrimSpace(s.Name),
			Artists:            artists,
			Album:              strings.TrimSpace(s.Album.Name),
			AlbumID:            strconv.FormatInt(s.Album.ID, 10),
			AlbumMid:           strings.TrimSpace(s.Album.Mid),
			CoverURL:           cover,
			DurationSeconds:    s.Interval,
			HasMV:              strings.TrimSpace(s.MV.VID) != "",
			MvID:               strings.TrimSpace(s.MV.VID),
			AvailableQualities: []string{"master", "flac", "320k", "128k"},
		}
		tr.EnsureNormalized()
		items = append(items, tr)
	}
	total := parsed.Toplist.Data.Data.TotalNum
	if total < len(items) {
		total = len(items)
	}
	return domain.SearchResult{
		Source:   domain.SourceTX,
		Page:     page,
		PageSize: pageSize,
		Total:    total,
		HasMore:  offset+len(items) < total,
		Items:    items,
	}, nil
}

func (r *Registry) fetchKGLeaderboardTracks(ctx context.Context, bangID string, page int) (domain.SearchResult, error) {
	pageSize := 30
	u := fmt.Sprintf(
		"http://mobilecdn.kugou.com/api/v3/rank/song?version=9108&ranktype=1&plat=0&pagesize=%d&area_code=1&page=%d&rankid=%s&with_res_tag=0",
		pageSize, page, bangID,
	)
	raw, err := r.fetchJSON(ctx, http.MethodGet, u, nil, nil, 10*time.Second)
	if err != nil {
		return domain.SearchResult{}, err
	}
	var parsed struct {
		Data struct {
			Total int `json:"total"`
			Info  []struct {
				Hash              string `json:"hash"`
				SQHash            string `json:"sqhash"`
				Hash320           string `json:"320hash"`
				Filename          string `json:"filename"`
				SongName          string `json:"songname"`
				SingerName        string `json:"singername"`
				AlbumID           string `json:"album_id"`
				Remark            string `json:"remark"`
				Duration          int    `json:"duration"`
				AlbumSizableCover string `json:"album_sizable_cover"`
				Authors           []struct {
					AuthorName string `json:"author_name"`
				} `json:"authors"`
				TransParam struct {
					UnionCover string `json:"union_cover"`
				} `json:"trans_param"`
			} `json:"info"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return domain.SearchResult{}, err
	}
	items := make([]domain.Track, 0, len(parsed.Data.Info))
	for _, s := range parsed.Data.Info {
		hash := strings.TrimSpace(s.Hash)
		if hash == "" {
			continue
		}
		name := strings.TrimSpace(s.SongName)
		artists := []string{}
		for _, a := range s.Authors {
			if strings.TrimSpace(a.AuthorName) != "" {
				artists = append(artists, strings.TrimSpace(a.AuthorName))
			}
		}
		if len(artists) == 0 && strings.TrimSpace(s.SingerName) != "" {
			artists = append(artists, strings.TrimSpace(s.SingerName))
		}
		if (name == "" || len(artists) == 0) && strings.Contains(s.Filename, " - ") {
			parts := strings.SplitN(s.Filename, " - ", 2)
			if len(artists) == 0 && strings.TrimSpace(parts[0]) != "" {
				artists = append(artists, strings.TrimSpace(parts[0]))
			}
			if name == "" && strings.TrimSpace(parts[1]) != "" {
				name = strings.TrimSpace(parts[1])
			}
		}
		if name == "" {
			name = strings.TrimSpace(s.Filename)
		}
		cover := strings.TrimSpace(s.AlbumSizableCover)
		if cover == "" {
			cover = strings.TrimSpace(s.TransParam.UnionCover)
		}
		cover = strings.ReplaceAll(cover, "{size}", "400")
		cover = strings.Replace(cover, "http://", "https://", 1)
		tr := domain.Track{
			Source:             domain.SourceKG,
			ID:                 hash,
			Mid:                hash,
			Name:               name,
			Artists:            artists,
			Album:              strings.TrimSpace(s.Remark),
			AlbumID:            strings.TrimSpace(s.AlbumID),
			CoverURL:           cover,
			DurationSeconds:    s.Duration,
			AvailableQualities: []string{"flac", "320k", "128k"},
		}
		tr.EnsureNormalized()
		items = append(items, tr)
	}
	return domain.SearchResult{
		Source:   domain.SourceKG,
		Page:     page,
		PageSize: pageSize,
		Total:    parsed.Data.Total,
		HasMore:  page*pageSize < parsed.Data.Total,
		Items:    items,
	}, nil
}

func (r *Registry) fetchKWLeaderboardTracks(ctx context.Context, bangID string, page int) (domain.SearchResult, error) {
	pageSize := 30
	u := fmt.Sprintf(
		"http://kbangserver.kuwo.cn/ksong.s?from=pc&fmt=json&pn=%d&rn=%d&type=bang&data=content&id=%s&show_copyright_off=0&pcmp4=1&isbang=1",
		page-1, pageSize, bangID,
	)
	raw, err := r.fetchJSON(ctx, http.MethodGet, u, nil, map[string]string{
		"Referer": "https://www.kuwo.cn/",
	}, 10*time.Second)
	if err != nil {
		return domain.SearchResult{}, err
	}
	var parsed struct {
		Num       string `json:"num"`
		MusicList []struct {
			ID           string `json:"id"`
			Name         string `json:"name"`
			Artist       string `json:"artist"`
			Album        string `json:"album"`
			AlbumID      string `json:"albumid"`
			SongDuration string `json:"song_duration"`
			Pic          string `json:"pic"`
		} `json:"musiclist"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return domain.SearchResult{}, err
	}
	total, _ := strconv.Atoi(strings.TrimSpace(parsed.Num))
	items := make([]domain.Track, 0, len(parsed.MusicList))
	for _, s := range parsed.MusicList {
		rid := strings.TrimPrefix(strings.TrimSpace(s.ID), "MUSIC_")
		if rid == "" {
			continue
		}
		dur, _ := strconv.Atoi(strings.TrimSpace(s.SongDuration))
		artist := html.UnescapeString(strings.ReplaceAll(strings.TrimSpace(s.Artist), "&", " / "))
		tr := domain.Track{
			Source:             domain.SourceKW,
			ID:                 rid,
			Mid:                rid,
			Name:               html.UnescapeString(strings.TrimSpace(s.Name)),
			ArtistText:         artist,
			Artists:            strings.Split(artist, " / "),
			Album:              html.UnescapeString(strings.TrimSpace(s.Album)),
			AlbumID:            strings.TrimSpace(s.AlbumID),
			CoverURL:           strings.Replace(strings.TrimSpace(s.Pic), "http://", "https://", 1),
			DurationSeconds:    dur,
			AvailableQualities: []string{"flac", "320k", "128k"},
		}
		tr.EnsureNormalized()
		items = append(items, tr)
	}
	if total < len(items) {
		total = len(items)
	}
	return domain.SearchResult{
		Source:   domain.SourceKW,
		Page:     page,
		PageSize: pageSize,
		Total:    total,
		HasMore:  page*pageSize < total,
		Items:    items,
	}, nil
}

func (r *Registry) fetchMGLeaderboardTracks(ctx context.Context, bangID string, page int) (domain.SearchResult, error) {
	u := fmt.Sprintf("https://app.c.nf.migu.cn/MIGUM2.0/v1.0/content/querycontentbyId.do?columnId=%s&needAll=0", bangID)
	raw, err := r.fetchJSON(ctx, http.MethodGet, u, nil, map[string]string{
		"Referer": "https://music.migu.cn/",
	}, 10*time.Second)
	if err != nil {
		return domain.SearchResult{}, err
	}
	var parsed struct {
		ColumnInfo struct {
			Contents []struct {
				ObjectInfo struct {
					CopyrightID string `json:"copyrightId"`
					SongID      string `json:"songId"`
					SongName    string `json:"songName"`
					Singer      string `json:"singer"`
					Album       string `json:"album"`
					Length      string `json:"length"`
					AlbumImgs   []struct {
						Img string `json:"img"`
					} `json:"albumImgs"`
				} `json:"objectInfo"`
			} `json:"contents"`
		} `json:"columnInfo"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return domain.SearchResult{}, err
	}
	items := make([]domain.Track, 0, len(parsed.ColumnInfo.Contents))
	for _, c := range parsed.ColumnInfo.Contents {
		o := c.ObjectInfo
		cid := strings.TrimSpace(o.CopyrightID)
		if cid == "" {
			cid = strings.TrimSpace(o.SongID)
		}
		if cid == "" || strings.TrimSpace(o.SongName) == "" {
			continue
		}
		cover := ""
		for _, img := range o.AlbumImgs {
			if strings.TrimSpace(img.Img) != "" {
				cover = strings.Replace(strings.TrimSpace(img.Img), "http://", "https://", 1)
				break
			}
		}
		dur := parseHHMMSS(o.Length)
		artist := strings.ReplaceAll(strings.TrimSpace(o.Singer), "|", " / ")
		tr := domain.Track{
			Source:             domain.SourceMG,
			ID:                 cid,
			Mid:                strings.TrimSpace(o.SongID),
			Name:               strings.TrimSpace(o.SongName),
			ArtistText:         artist,
			Artists:            strings.Split(artist, " / "),
			Album:              strings.TrimSpace(o.Album),
			CoverURL:           cover,
			DurationSeconds:    dur,
			AvailableQualities: []string{"flac", "320k", "128k"},
		}
		tr.EnsureNormalized()
		items = append(items, tr)
	}
	return paginateTracks(domain.SourceMG, items, page, 30), nil
}

// =============================================================================
// Native Curated SongLists (Playlists Square) & Detail
// =============================================================================

func normalizeWYCategory(tagID string) string {
	t := strings.TrimSpace(tagID)
	if t == "" || t == "all" || t == "全部" {
		return "全部"
	}
	switch t {
	case "漫游", "华语金曲", "华语金曲循环":
		return "华语"
	case "新歌", "新歌新碟":
		return "流行"
	case "国风", "国风榜":
		return "古风"
	case "国风摇滚":
		return "摇滚"
	case "情歌", "华语情歌":
		return "浪漫"
	case "经典老歌", "经典老歌回忆", "经典怀旧":
		return "怀旧"
	default:
		return t
	}
}

func (r *Registry) fetchWYPlaylistsByCat(ctx context.Context, cat string, limit, offset int) []domain.SongListSummary {
	if limit <= 0 {
		limit = 18
	}
	u := fmt.Sprintf("https://music.163.com/api/playlist/list?cat=%s&order=hot&limit=%d&offset=%d",
		url.QueryEscape(normalizeWYCategory(cat)), limit, offset)
	raw, err := r.fetchJSON(ctx, http.MethodGet, u, nil, map[string]string{
		"Referer": "https://music.163.com/",
	}, 8*time.Second)
	if err != nil {
		return nil
	}
	var parsed struct {
		Playlists []struct {
			ID          int64  `json:"id"`
			Name        string `json:"name"`
			CoverImgURL string `json:"coverImgUrl"`
			PlayCount   int64  `json:"playCount"`
			Creator     struct {
				Nickname string `json:"nickname"`
			} `json:"creator"`
		} `json:"playlists"`
	}
	if json.Unmarshal(raw, &parsed) != nil {
		return nil
	}
	out := make([]domain.SongListSummary, 0, len(parsed.Playlists))
	for _, pl := range parsed.Playlists {
		if pl.ID <= 0 {
			continue
		}
		out = append(out, domain.SongListSummary{
			Source:    domain.SourceWY,
			ID:        strconv.FormatInt(pl.ID, 10),
			Name:      strings.TrimSpace(pl.Name),
			Author:    strings.TrimSpace(pl.Creator.Nickname),
			CoverURL:  strings.Replace(strings.TrimSpace(pl.CoverImgURL), "http://", "https://", 1),
			PlayCount: formatPlayCount(pl.PlayCount),
		})
	}
	return out
}

func (r *Registry) nativeSongLists(ctx context.Context, source, tagID string, page int) []domain.SongListSummary {
	if page < 1 {
		page = 1
	}
	rawSrc := strings.ToLower(strings.TrimSpace(source))
	tag := strings.TrimSpace(tagID)
	if rawSrc == "" || rawSrc == "all" {
		cacheKey := fmt.Sprintf("sl:all:%s:%d", tag, page)
		if cached, ok := getDiscoverCache[[]domain.SongListSummary](cacheKey); ok {
			return cached
		}
		// Cross-6-platform curated square (interleaved round-robin, all with real covers).
		type bucket struct {
			items []domain.SongListSummary
		}
		platOrder := []string{domain.SourceWY, domain.SourceQS, domain.SourceTX, domain.SourceKG, domain.SourceKW, domain.SourceMG}
		buckets := make([]bucket, len(platOrder))
		var wg sync.WaitGroup
		for idx, p := range platOrder {
			wg.Add(1)
			go func(i int, plat string) {
				defer wg.Done()
				subCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
				defer cancel()
				buckets[i].items = r.nativeSongLists(subCtx, plat, tag, page)
			}(idx, p)
		}
		wg.Wait()
		out := make([]domain.SongListSummary, 0, 24)
		seen := map[string]bool{}
		for round := 0; len(out) < 24; round++ {
			progressed := false
			for i := range buckets {
				if round < len(buckets[i].items) {
					progressed = true
					it := buckets[i].items[round]
					k := it.Source + ":" + it.ID
					if !seen[k] {
						seen[k] = true
						out = append(out, it)
						if len(out) >= 24 {
							break
						}
					}
				}
			}
			if !progressed {
				break
			}
		}
		if len(out) > 0 {
			setDiscoverCache(cacheKey, out, 10*time.Minute)
		}
		return out
	}

	norm := domain.NormalizeSource(rawSrc)
	cacheKey := fmt.Sprintf("sl:%s:%s:%d", norm, tag, page)
	if cached, ok := getDiscoverCache[[]domain.SongListSummary](cacheKey); ok {
		return cached
	}

	var out []domain.SongListSummary
	switch norm {
	case domain.SourceWY:
		offset := (page - 1) * 18
		out = r.fetchWYPlaylistsByCat(ctx, tag, 18, offset)
	case domain.SourceQS:
		if r.qsClient != nil {
			if list, err := r.qsClient.GetDiscoverSongLists(ctx, 18); err == nil {
				out = list
			}
		}
	}

	// For TX / KG / KW / MG (or upstream fallback), surface cover-guaranteed official charts as browsable playlists.
	if len(out) == 0 {
		boards := r.nativeLeaderboards(ctx, norm)
		for _, b := range boards {
			out = append(out, domain.SongListSummary{
				Source:    b.Source,
				ID:        "bang:" + b.BangID,
				Name:      b.Name,
				Author:    domain.SourceDisplayName(b.Source) + "官方精选",
				CoverURL:  b.CoverURL,
				PlayCount: b.Update,
			})
		}
	}
	if len(out) > 0 {
		setDiscoverCache(cacheKey, out, 10*time.Minute)
	}
	return out
}

func (r *Registry) nativeSongListDetail(ctx context.Context, source, listID string, page int) (domain.SongListDetail, error) {
	norm := domain.NormalizeSource(source)
	listID = strings.TrimSpace(listID)
	if strings.HasPrefix(listID, "bang:") {
		bangID := strings.TrimPrefix(listID, "bang:")
		sr, err := r.nativeLeaderboardTracks(ctx, norm, bangID, page)
		if err != nil {
			return domain.SongListDetail{}, err
		}
		return domain.SongListDetail{
			SongListSummary: domain.SongListSummary{Source: norm, ID: listID, Total: sr.Total},
			Tracks:          sr.Items,
		}, nil
	}
	_, title, tracks, err := r.ImportPlaylistByLink(ctx, norm, listID)
	if err != nil {
		// Fallback to direct NetEase v6 playlist detail if accountPool failed.
		if norm == domain.SourceWY {
			if sr, fbErr := r.fetchWYLeaderboardTracks(ctx, listID, page); fbErr == nil {
				return domain.SongListDetail{
					SongListSummary: domain.SongListSummary{Source: norm, ID: listID, Total: sr.Total},
					Tracks:          sr.Items,
				}, nil
			}
		}
		return domain.SongListDetail{}, err
	}
	return domain.SongListDetail{
		SongListSummary: domain.SongListSummary{Source: norm, ID: listID, Name: title, Total: len(tracks)},
		Tracks:          tracks,
	}, nil
}

func paginateTracks(source string, all []domain.Track, page, pageSize int) domain.SearchResult {
	if page < 1 {
		page = 1
	}
	start := (page - 1) * pageSize
	if start >= len(all) {
		return domain.SearchResult{Source: source, Page: page, PageSize: pageSize, Total: len(all), Items: []domain.Track{}}
	}
	end := start + pageSize
	if end > len(all) {
		end = len(all)
	}
	return domain.SearchResult{
		Source:   source,
		Page:     page,
		PageSize: pageSize,
		Total:    len(all),
		HasMore:  end < len(all),
		Items:    all[start:end],
	}
}

func parseHHMMSS(raw string) int {
	parts := strings.Split(strings.TrimSpace(raw), ":")
	switch len(parts) {
	case 3:
		h, _ := strconv.Atoi(parts[0])
		m, _ := strconv.Atoi(parts[1])
		s, _ := strconv.Atoi(parts[2])
		return h*3600 + m*60 + s
	case 2:
		m, _ := strconv.Atoi(parts[0])
		s, _ := strconv.Atoi(parts[1])
		return m*60 + s
	default:
		s, _ := strconv.Atoi(strings.TrimSpace(raw))
		return s
	}
}

func formatPlayCount(n int64) string {
	if n >= 100000000 {
		return fmt.Sprintf("%.1f亿", float64(n)/100000000)
	}
	if n >= 10000 {
		return fmt.Sprintf("%.1f万", float64(n)/10000)
	}
	if n > 0 {
		return strconv.FormatInt(n, 10)
	}
	return ""
}
