package httpapi

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/store"
)

func TestCustomReleaseMirrors(t *testing.T) {
	srv, st := setupTestAPI(t)
	const (
		old  = "https://down.szputy.com/releases/legacy"
		ipa  = "https://ipa.suxinwl.com/example.ipa"
		main = "https://qq.suxinwl.com/downloads/files/example.apk"
	)
	// Simulate existing records, including an older valid Android build.
	seed := func(platform string, build int, links ...string) {
		t.Helper()
		data, err := json.Marshal(links)
		if err != nil {
			t.Fatal(err)
		}
		_, err = st.DB().Exec(`INSERT INTO suxin_music_app_releases
			(platform,version,build_number,notes,urls_json) VALUES (?,?,?,'',?)`,
			platform, "1.3.0", build, string(data))
		if err != nil {
			t.Fatal(err)
		}
	}
	seed("android-custom", 9, main)
	seed("android-custom", 10, old, " ")
	seed("ios-custom", 10, ipa, "https://DOWN.SZPUTY.COM.:443/ios")
	seed("android", 24, main)
	seed("ios", 24, ipa, main)
	get := func(path string, out any) {
		t.Helper()
		res := httptest.NewRecorder()
		srv.ServeHTTP(res, httptest.NewRequest(http.MethodGet, path, nil))
		if res.Code != http.StatusOK {
			t.Fatalf("%s returned %d", path, res.Code)
		}
		if err := json.Unmarshal(res.Body.Bytes(), out); err != nil {
			t.Fatal(err)
		}
	}
	var list struct {
		Data struct {
			Latest map[string]store.AppRelease
			Items  []store.AppRelease
		}
	}
	get("/music/api/v1/releases", &list)
	if len(list.Data.Latest) != 3 || len(list.Data.Items) != 3 {
		t.Fatalf("unexpected download list: %+v", list.Data)
	}
	want := map[string][]string{"android": {main}, "ios": {ipa, main}, "ios-custom": {ipa}}
	for i, platform := range []string{"android", "ios", "ios-custom"} {
		item := list.Data.Items[i]
		if item.Platform != platform || !slices.Equal(item.URLs, want[platform]) ||
			!slices.Equal(list.Data.Latest[platform].URLs, want[platform]) {
			t.Fatalf("unexpected release for %s: %+v", platform, list.Data)
		}
	}
	for query, links := range map[string][]string{
		"android-custom&build=8": nil,
		"ios-custom&build=9":     {ipa},
		"ios-custom&build=10":    nil,
		"android&build=23":       {main},
		"ios&build=23":           {ipa, main},
	} {
		var result struct {
			Available bool
			URLs      []string
		}
		get("/music/api/client/app-update?platform="+query, &result)
		if result.Available != (len(links) > 0) || !slices.Equal(result.URLs, links) {
			t.Fatalf("%s: %+v", query, result)
		}
	}
	body, err := json.Marshal(store.AppRelease{
		Platform: " IOS-CUSTOM ", Version: "1.4.0", BuildNumber: 11, URLs: []string{ipa, old},
	})
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/admin/xiaoqimusic/app-releases", bytes.NewReader(body))
	req.Header.Set("X-Test-Admin", "1")
	req.Header.Set("Content-Type", "application/json")
	res := httptest.NewRecorder()
	srv.ServeHTTP(res, req)
	if res.Code != http.StatusBadRequest {
		t.Fatalf("admin accepted retired mirror: %d", res.Code)
	}
	history, err := st.ListAppReleases(t.Context(), "")
	if err != nil || len(history) != 5 || !slices.Contains(history[1].URLs, old) {
		t.Fatalf("unexpected admin history: %+v, %v", history, err)
	}
}

func TestCustomReleaseHostScope(t *testing.T) {
	links := []string{
		"https://down.szputy.com.other.test/file",
		"https://other.test/?ref=down.szputy.com",
		"/downloads/files/ok.apk",
		"https://other.test/down.szputy.com/file",
	}
	retired := []string{"//down.szputy.com/a", "down.szputy.com/a", " https://DOWN.szputy.com.:443/a "}
	for _, platform := range []string{"android-custom", "ios-custom", "android", "ios", "windows"} {
		original := append(slices.Clone(links), retired...)
		r := store.AppRelease{Platform: platform, URLs: slices.Clone(original)}
		got, ok := r.ForDownload()
		want := original
		if platform == "android-custom" || platform == "ios-custom" {
			want = links
		}
		if !ok || !slices.Equal(got.URLs, want) || !slices.Equal(original, r.URLs) {
			t.Fatalf("%s: URLs=%v, original=%v", platform, got.URLs, r.URLs)
		}
	}
}
