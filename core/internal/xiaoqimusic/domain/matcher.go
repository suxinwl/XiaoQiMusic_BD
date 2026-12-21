package domain

import (
	"math"
	"regexp"
	"strings"
	"unicode"
)

// t2sMap is a lightweight zero-dependency Traditional-to-Simplified Chinese lookup table
// adapted from lxserver's zhConvert.ts to dramatically boost cross-source search & matching recall.
var t2sMap = map[rune]rune{
	'黃': '黄', '劉': '刘', '張': '张', '陳': '陈', '楊': '杨', '趙': '赵', '吳': '吴', '週': '周',
	'倫': '伦', '榮': '荣', '灣': '湾', '臺': '台', '純': '纯', '聲': '声', '韻': '韵', '響': '响',
	'鄭': '郑', '馮': '冯', '鄧': '邓', '韓': '韩', '羅': '罗', '謝': '谢', '蘇': '苏', '葉': '叶',
	'許': '许', '馬': '马', '龍': '龙', '鳳': '凤', '齊': '齐', '魯': '鲁', '衛': '卫', '華': '华',
	'國': '国', '學': '学', '實': '实', '機': '机', '網': '网', '電': '电', '語': '语', '時': '时',
	'間': '间', '現': '现', '點': '点', '線': '线', '後': '后', '裡': '里', '麵': '面', '髮': '发',
	'準': '准', '啟': '启', '豐': '丰', '澤': '泽', '慶': '庆', '盡': '尽', '雙': '双', '邊': '边',
	'達': '达', '際': '际', '傑': '杰', '偉': '伟', '東': '东', '雲': '云', '頌': '颂', '瑤': '瑶',
	'濤': '涛', '艷': '艳', '麗': '丽', '詩': '诗', '詞': '词', '議': '议', '談': '谈',
	'講': '讲', '記': '记', '認': '认', '識': '识', '憶': '忆', '責': '责', '謙': '谦', '讓': '让',
	'誰': '谁', '說': '说', '讀': '读', '寫': '写', '聽': '听', '覺': '觉', '與': '与',
	'選': '选', '過': '过', '遠': '远', '運': '运', '園': '园', '聞': '闻', '問': '问', '關': '关',
	'開': '开', '門': '门', '見': '见', '貝': '贝', '頁': '页', '風': '风', '飛': '飞', '長': '长',
	'車': '车', '鳥': '鸟', '魚': '鱼', '貴': '贵', '買': '买', '賣': '卖', '資': '资',
	'賽': '赛', '讚': '赞', '贏': '赢', '輸': '输', '轉': '转', '輕': '轻', '載': '载', '較': '较',
	'輪': '轮', '輛': '辆', '農': '农', '產': '产', '業': '业', '專': '专', '區': '区', '醫': '医',
	'藥': '药', '體': '体', '檢': '检', '驗': '验', '證': '证', '單': '单', '價': '价', '億': '亿',
	'萬': '万', '積': '积', '稱': '称', '種': '种', '類': '类', '樣': '样', '數': '数', '據': '据',
	'統': '统', '計': '计', '備': '备', '營': '营', '隊': '队', '員': '员', '團': '团',
	'師': '师', '軍': '军', '戰': '战', '勝': '胜', '敗': '败', '鬥': '斗', '劍': '剑', '槍': '枪',
	'彈': '弹', '殺': '杀', '傷': '伤', '斷': '断', '續': '续', '結': '结', '緣': '缘', '約': '约',
	'絕': '绝', '終': '终', '經': '经', '歷': '历', '錯': '错', '對': '对', '應': '应', '該': '该',
	'話': '话', '請': '请', '願': '愿', '夢': '梦', '愛': '爱', '戀': '恋', '歡': '欢', '樂': '乐',
	'畫': '画', '藝': '艺', '術': '术', '戲': '戏', '劇': '剧', '場': '场',
	'館': '馆', '樓': '楼', '廳': '厅', '廚': '厨', '櫃': '柜', '燈': '灯', '燦': '灿', '爛': '烂',
	'陽': '阳', '陰': '阴', '霧': '雾', '霜': '霜', '靜': '静', '塵': '尘', '纖': '纤', '絲': '丝',
	'紙': '纸', '繪': '绘', '筆': '笔', '書': '书', '報': '报', '雜': '杂',
	'誌': '志', '錄': '录', '輯': '辑', '編': '编', '織': '织', '紀': '纪', '級': '级',
	'紅': '红', '綠': '绿', '藍': '蓝', '銀': '银', '鐵': '铁', '銅': '铜', '鋼': '钢',
	'錢': '钱', '財': '财', '贈': '赠', '負': '负', '擔': '担', '壓': '压',
	'勢': '势', '動': '动', '進': '进', '遷': '迁', '適': '适', '處': '处', '觸': '触',
	'隱': '隐', '藏': '藏', '尋': '寻', '覓': '觅', '遺': '遗', '忘': '忘', '懷': '怀',
	'恆': '恒', '態': '态', '懇': '恳', '懼': '惧', '驚': '惊', '慌': '慌', '鬆': '松',
	'緊': '紧', '緩': '缓', '縱': '纵', '橫': '横', '擴': '扩', '縮': '缩', '擠': '挤',
}

var s2tMap map[rune]rune

func init() {
	s2tMap = make(map[rune]rune, len(t2sMap))
	for t, s := range t2sMap {
		if _, exists := s2tMap[s]; !exists {
			s2tMap[s] = t
		}
	}
}

// ToSimplified converts common Traditional Chinese characters to Simplified Chinese.
func ToSimplified(text string) string {
	var b strings.Builder
	b.Grow(len(text))
	for _, r := range text {
		if s, ok := t2sMap[r]; ok {
			b.WriteRune(s)
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// ToTraditional converts common Simplified Chinese characters to Traditional Chinese.
func ToTraditional(text string) string {
	var b strings.Builder
	b.Grow(len(text))
	for _, r := range text {
		if t, ok := s2tMap[r]; ok {
			b.WriteRune(t)
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// BuildQueryVariants returns the original query plus its Simplified/Traditional counterpart if different.
func BuildQueryVariants(query string) []string {
	q := strings.TrimSpace(query)
	if q == "" {
		return nil
	}
	out := []string{q}
	hasTrad := false
	hasSimp := false
	for _, r := range q {
		if _, ok := t2sMap[r]; ok {
			hasTrad = true
		}
		if _, ok := s2tMap[r]; ok {
			hasSimp = true
		}
	}
	if hasTrad {
		if s := ToSimplified(q); s != "" && s != q {
			out = append(out, s)
		}
	} else if hasSimp {
		if t := ToTraditional(q); t != "" && t != q {
			out = append(out, t)
		}
	}
	return out
}

var (
	bracketedRe    = regexp.MustCompile(`[\(（\[【][^\)）\]】]*[\)）\]】]`)
	singerSplitRe  = regexp.MustCompile(`[/、,&，;；]+|\s+(?:feat\.?|ft\.?|x|×)\s+`)
	versionTokenRe = regexp.MustCompile(`(?i)\b(live|dj|remix|mix|demo|acoustic|instrumental|karaoke|cover|ver\.?|version|edit|sped\s*up|slowed)\b|现场|翻唱|伴奏|纯音乐|消音|电音|串烧|片段|铃声|合唱`)
)

// SplitSingers splits a composite artist string into trimmed individual singer names.
func SplitSingers(raw string) []string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	parts := singerSplitRe.Split(raw, -1)
	seen := make(map[string]struct{}, len(parts))
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		k := strings.ToLower(ToSimplified(p))
		if _, dup := seen[k]; dup {
			continue
		}
		seen[k] = struct{}{}
		out = append(out, p)
	}
	return out
}

// NormalizeMatchText normalizes text for cross-platform song comparison.
func NormalizeMatchText(s string) string {
	s = strings.ToLower(ToSimplified(strings.TrimSpace(s)))
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// StripVersionSuffix removes parenthesized edition tags for base-title comparison.
func StripVersionSuffix(title string) string {
	cleaned := bracketedRe.ReplaceAllString(title, "")
	return NormalizeMatchText(cleaned)
}

// ExtractVersionFlags detects special edition keywords (Live, DJ, Remix, 伴奏, 翻唱, etc.).
func ExtractVersionFlags(title string) map[string]bool {
	matches := versionTokenRe.FindAllString(strings.ToLower(ToSimplified(title)), -1)
	if len(matches) == 0 {
		return nil
	}
	flags := make(map[string]bool, len(matches))
	for _, m := range matches {
		m = strings.TrimSpace(m)
		switch m {
		case "现场":
			m = "live"
		case "翻唱":
			m = "cover"
		case "伴奏", "纯音乐", "消音":
			m = "instrumental"
		case "电音":
			m = "dj"
		}
		flags[m] = true
	}
	return flags
}

// ScoreSongMatch computes a deterministic similarity score (higher is better; >= 60 is acceptable)
// inspired by lxserver's getSongMatchScore with title, artist, duration, album, and version-tag checks.
func ScoreSongMatch(target, candidate Track) int {
	score := 0

	tFull := NormalizeMatchText(target.Name)
	cFull := NormalizeMatchText(candidate.Name)
	tBase := StripVersionSuffix(target.Name)
	cBase := StripVersionSuffix(candidate.Name)

	if tFull == "" || cFull == "" {
		return 0
	}

	switch {
	case tFull == cFull:
		score += 55
	case tBase != "" && tBase == cBase:
		score += 45
	case strings.Contains(cFull, tFull) || strings.Contains(tFull, cFull):
		score += 32
	case tBase != "" && cBase != "" && (strings.Contains(cBase, tBase) || strings.Contains(tBase, cBase)):
		score += 24
	default:
		return 0
	}

	// Version mismatch penalty: avoid substituting original studio track with Live/DJ/Cover/Instrumental.
	tFlags := ExtractVersionFlags(target.Name)
	cFlags := ExtractVersionFlags(candidate.Name)
	for flag := range cFlags {
		if !tFlags[flag] {
			score -= 22
		}
	}
	for flag := range tFlags {
		if !cFlags[flag] {
			score -= 14
		}
	}

	// Artist overlap scoring.
	tSingers := target.Artists
	if len(tSingers) == 0 {
		tSingers = SplitSingers(target.ArtistText)
	}
	cSingers := candidate.Artists
	if len(cSingers) == 0 {
		cSingers = SplitSingers(candidate.ArtistText)
	}
	if len(tSingers) > 0 && len(cSingers) > 0 {
		tSet := make(map[string]struct{}, len(tSingers))
		for _, s := range tSingers {
			if n := NormalizeMatchText(s); n != "" {
				tSet[n] = struct{}{}
			}
		}
		overlap := 0
		for _, s := range cSingers {
			cn := NormalizeMatchText(s)
			if cn == "" {
				continue
			}
			if _, ok := tSet[cn]; ok {
				overlap++
				continue
			}
			for tn := range tSet {
				if len(tn) >= 2 && len(cn) >= 2 && (strings.Contains(cn, tn) || strings.Contains(tn, cn)) {
					overlap++
					break
				}
			}
		}
		if overlap > 0 {
			ratio := float64(overlap) / float64(len(tSet))
			score += int(math.Round(30 * math.Min(1.0, ratio)))
		} else {
			score -= 25
		}
	}

	// Duration consistency check (<= 8s tolerance).
	if target.DurationSeconds > 0 && candidate.DurationSeconds > 0 {
		diff := target.DurationSeconds - candidate.DurationSeconds
		if diff < 0 {
			diff = -diff
		}
		switch {
		case diff <= 2:
			score += 15
		case diff <= 5:
			score += 10
		case diff <= 8:
			score += 5
		case diff <= 15:
			score -= 5
		default:
			score -= 20
		}
	}

	// Album bonus.
	tAlbum := NormalizeMatchText(target.Album)
	cAlbum := NormalizeMatchText(candidate.Album)
	if tAlbum != "" && cAlbum != "" {
		if tAlbum == cAlbum {
			score += 10
		} else if strings.Contains(cAlbum, tAlbum) || strings.Contains(tAlbum, cAlbum) {
			score += 5
		}
	}

	return score
}
