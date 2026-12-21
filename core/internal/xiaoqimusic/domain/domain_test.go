package domain

import (
	"bytes"
	"compress/zlib"
	"encoding/base64"
	"strings"
	"testing"

	"golang.org/x/text/encoding/simplifiedchinese"
)

func TestSourceAndQualityNormalization(t *testing.T) {
	if NormalizeSource("qq") != SourceTX || NormalizeSource("netease") != SourceWY {
		t.Fatal("failed to normalize client source aliases")
	}
	if ToClientSource("tx") != "qq" || ToClientSource("wy") != "netease" {
		t.Fatal("failed to map canonical sources back to client source names")
	}
	if NormalizeQuality("320mp3") != "320k" || NormalizeQuality("exhigh") != "320k" {
		t.Fatal("failed to normalize quality")
	}
	chain := QualityFallbackChain("flac", true)
	if len(chain) < 4 || chain[0] != "flac" || chain[1] != "320k" {
		t.Fatalf("unexpected quality chain: %v", chain)
	}
}

func TestZhConvertAndSongScoring(t *testing.T) {
	variants := BuildQueryVariants("黃霄雲")
	if len(variants) != 2 || variants[1] != "黄霄云" {
		t.Fatalf("unexpected variants: %v", variants)
	}
	target := Track{Name: "晴天", Artists: []string{"周杰伦"}, Album: "叶惠美", DurationSeconds: 269}
	studio := Track{Name: "晴天", Artists: []string{"周傑倫"}, Album: "葉惠美", DurationSeconds: 270}
	live := Track{Name: "晴天 (Live)", Artists: []string{"周杰伦"}, Album: "演唱会", DurationSeconds: 310}
	if ScoreSongMatch(target, studio) <= ScoreSongMatch(target, live) {
		t.Fatalf("studio match (%d) should outscore live mismatch (%d)", ScoreSongMatch(target, studio), ScoreSongMatch(target, live))
	}
	if ScoreSongMatch(target, studio) < 85 {
		t.Fatalf("expected high studio score, got %d", ScoreSongMatch(target, studio))
	}
}

func TestQRCRoundTripAndKRCDecode(t *testing.T) {
	sampleQRC := "[1000,2000]你(1000,500)好(1500,500)\n"
	enc, err := EncodeQRCForTest(sampleQRC)
	if err != nil {
		t.Fatalf("encode qrc: %v", err)
	}
	dec, err := DecodeQRC(enc)
	if err != nil || dec != sampleQRC {
		t.Fatalf("qrc round-trip mismatch: got %q err=%v", dec, err)
	}

	// KRC synthetic test.
	krcText := "[id:$00000000]\n[1000,2000]<0,500,0>Hello <500,500,0>World\n"
	var zbuf bytes.Buffer
	zw := zlib.NewWriter(&zbuf)
	_, _ = zw.Write([]byte(krcText))
	_ = zw.Close()
	xored := make([]byte, len(zbuf.Bytes())+4)
	copy(xored[:4], []byte("krc1"))
	for i, b := range zbuf.Bytes() {
		xored[i+4] = b ^ krcKey[i%len(krcKey)]
	}
	res, err := DecodeKRC(base64.StdEncoding.EncodeToString(xored))
	if err != nil {
		t.Fatalf("decode krc: %v", err)
	}
	if !strings.Contains(res.Lyric, "[00:01.000]Hello World") || !strings.Contains(res.WordByWord, "<0,500>Hello ") {
		t.Fatalf("unexpected krc result: %+v", res)
	}

	lines := ParseStructuredLyrics(res.Lyric, "[00:01.050]你好世界", "", res.WordByWord)
	if len(lines) != 1 || len(lines[0].Words) != 2 || lines[0].Translation != "你好世界" {
		t.Fatalf("unexpected parsed structured lyrics: %+v", lines)
	}
}

func TestKuwoGB18030DecodeAndExtractPlainLRCFromYRC(t *testing.T) {
	params := EncodeKuwoLyricParams("MUSIC_228908", false)
	if params == "" {
		t.Fatal("expected non-empty encoded kuwo lyric params")
	}

	gbBytes, err := simplifiedchinese.GB18030.NewEncoder().Bytes([]byte("[00:00.00]晴天 - 周杰伦\n[00:28.50]故事的小黄花\n"))
	if err != nil {
		t.Fatalf("gb18030 encode: %v", err)
	}
	var zbuf bytes.Buffer
	zw := zlib.NewWriter(&zbuf)
	_, _ = zw.Write(gbBytes)
	_ = zw.Close()

	rawResp := append([]byte("tp=content\r\nscore=5\r\n\r\n"), zbuf.Bytes()...)
	decoded, err := DecodeKuwoLRCX(rawResp, false)
	if err != nil {
		t.Fatalf("DecodeKuwoLRCX error: %v", err)
	}
	if !strings.Contains(decoded, "晴天 - 周杰伦") || !strings.Contains(decoded, "故事的小黄花") {
		t.Fatalf("expected UTF-8 decoded Chinese lyrics, got %q", decoded)
	}

	yrc := "[1000,2000](1000,500,0)晴(1500,500,0)天\n"
	plain := ExtractPlainLRCFromWordByWord(yrc)
	if plain != "[00:01.000]晴天" {
		t.Fatalf("unexpected extracted plain LRC from YRC: %q", plain)
	}
}
