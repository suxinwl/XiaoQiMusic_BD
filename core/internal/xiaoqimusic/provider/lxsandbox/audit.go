package lxsandbox

import (
	"math"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/store"
)

type auditRule struct {
	severity string
	name     string
	pattern  *regexp.Regexp
	message  string
}

var staticAuditRules = []auditRule{
	// Hard-block rules: OS command execution, Node breakout, host shutdown, filesystem access.
	{
		severity: "block",
		name:     "node_child_process",
		pattern:  regexp.MustCompile(`(?i)\b(child_process|execSync|execFile|execFileSync|spawnSync)\b`),
		message:  "检测到系统命令执行/子进程调用特征（child_process/exec/spawn），疑似恶意脚本已拦截",
	},
	{
		severity: "block",
		name:     "host_shutdown_command",
		pattern:  regexp.MustCompile(`(?i)\b(shutdown\s+[-/]|poweroff|halt\b|reboot\b|init\s+0|taskkill|powershell(\.exe)?|cmd\.exe|/bin/(ba)?sh)\b`),
		message:  "检测到关机/Shell 命令字符串（shutdown/powershell/sh），存在恶意破坏风险已拦截",
	},
	{
		severity: "block",
		name:     "node_sandbox_escape",
		pattern:  regexp.MustCompile(`(?i)(mainModule|process\.binding|process\.dlopen|process\.kill|process\.exit|constructor\.constructor|\brequire\s*\(\s*['"](fs|os|net|dgram|vm|cluster|worker_threads|child_process)['"])`),
		message:  "检测到 Node.js 沙箱逃逸或宿主底层模块调用特征（require/mainModule/constructor.constructor），已拦截",
	},
	// High-visibility warning rules: dynamic evaluation or heavy obfuscation.
	{
		severity: "warn",
		name:     "dynamic_code_eval",
		pattern:  regexp.MustCompile(`(?i)\b(eval\s*\(|new\s+Function\s*\()`),
		message:  "脚本包含动态代码执行（eval / new Function），请确认脚本来源可信且已配置严格域名白名单",
	},
	{
		severity: "warn",
		name:     "hex_unicode_obfuscation",
		pattern:  regexp.MustCompile(`(\\x[0-9a-fA-F]{2}){12,}|(\\u[0-9a-fA-F]{4}){10,}`),
		message:  "脚本包含大量十六进制/Unicode 混淆转义序列，代码不可审计，请谨慎启用",
	},
	{
		severity: "warn",
		name:     "js_obfuscator_signature",
		pattern:  regexp.MustCompile(`_0x[0-9a-fA-F]{4,}`),
		message:  "检测到常见 JS 混淆器命名特征（_0x...），建议优先替换为透明的声明式 HTTP 音源",
	},
}

var urlExtractRe = regexp.MustCompile(`https?://([a-zA-Z0-9.-]+)(?::\d+)?(?:/|['"\s` + "`" + `]|$)`)

// AuditScript statically analyzes an LX custom source JS script before storage or execution.
// Even though our pure-Go goja runtime has zero Node.js/OS capabilities, static auditing
// blocks known malicious scripts (such as the shutdown-payload LX script) upfront and
// surfaces obfuscation and outbound domains for mandatory whitelist review.
func AuditScript(code string) store.ScriptAuditReport {
	report := store.ScriptAuditReport{
		Passed:           true,
		DetectedDomains:  []string{},
		Findings:         []store.ScriptAuditFinding{},
		AuditedAt:        time.Now().Unix(),
		ScriptByteLength: len(code),
	}

	if len(code) > 512*1024 {
		report.Passed = false
		report.BlockedReasonCount++
		report.Findings = append(report.Findings, store.ScriptAuditFinding{
			Severity: "block",
			Rule:     "script_too_large",
			Message:  "脚本体积超过 512 KB 上限，拒绝导入",
		})
	}

	for _, r := range staticAuditRules {
		if r.pattern.MatchString(code) {
			report.Findings = append(report.Findings, store.ScriptAuditFinding{
				Severity: r.severity,
				Rule:     r.name,
				Message:  r.message,
			})
			if r.severity == "block" {
				report.Passed = false
				report.BlockedReasonCount++
			}
			if r.name == "hex_unicode_obfuscation" || r.name == "js_obfuscator_signature" {
				report.LooksObfuscated = true
			}
		}
	}

	// Calculate Shannon entropy & average line length to detect packed/obfuscated black-box JS.
	report.Entropy = shannonEntropy(code)
	lines := strings.Split(code, "\n")
	maxLineLen := 0
	for _, l := range lines {
		if len(l) > maxLineLen {
			maxLineLen = len(l)
		}
	}
	if report.Entropy > 5.45 && maxLineLen > 2000 {
		report.LooksObfuscated = true
		report.Findings = append(report.Findings, store.ScriptAuditFinding{
			Severity: "warn",
			Rule:     "high_entropy_packed",
			Message:  "脚本呈现高熵单行压缩/混淆特征，无法人工完全审阅行为，请严格限制允许访问的域名白名单",
		})
	}

	// Extract referenced domains to help admins configure mandatory per-script AllowedDomains.
	domainSet := map[string]struct{}{}
	for _, m := range urlExtractRe.FindAllStringSubmatch(code, -1) {
		if len(m) >= 2 {
			host := strings.ToLower(strings.TrimSpace(m[1]))
			if host != "" && !strings.HasPrefix(host, ".") && strings.Contains(host, ".") {
				if u, err := url.Parse("https://" + host); err == nil && u.Hostname() != "" {
					domainSet[u.Hostname()] = struct{}{}
				}
			}
		}
	}
	for d := range domainSet {
		report.DetectedDomains = append(report.DetectedDomains, d)
	}
	sort.Strings(report.DetectedDomains)

	return report
}

func shannonEntropy(s string) float64 {
	if len(s) == 0 {
		return 0
	}
	var freq [256]int
	for i := 0; i < len(s); i++ {
		freq[s[i]]++
	}
	n := float64(len(s))
	ent := 0.0
	for _, c := range freq {
		if c == 0 {
			continue
		}
		p := float64(c) / n
		ent -= p * math.Log2(p)
	}
	return math.Round(ent*100) / 100
}

// ScriptMetadata holds JSDoc header fields extracted from an LX custom source script.
type ScriptMetadata struct {
	Name        string
	Description string
	Version     string
	Author      string
	Homepage    string
}

var (
	jsdocBlockRe = regexp.MustCompile(`(?s)/\*[*!](.*?)\*/`)
	metaNameRe   = regexp.MustCompile(`(?m)@name\s+(.+)`)
	metaDescRe   = regexp.MustCompile(`(?m)@description\s+(.+)`)
	metaVerRe    = regexp.MustCompile(`(?m)@version\s+(.+)`)
	metaAuthRe   = regexp.MustCompile(`(?m)@author\s+(.+)`)
	metaHomeRe   = regexp.MustCompile(`(?m)@(?:homepage|repository)\s+(.+)`)
)

// ExtractMetadata parses standard LX Music JSDoc header tags.
func ExtractMetadata(code string) ScriptMetadata {
	var m ScriptMetadata
	block := jsdocBlockRe.FindStringSubmatch(code)
	if len(block) < 2 {
		return m
	}
	body := block[1]
	if x := metaNameRe.FindStringSubmatch(body); len(x) == 2 {
		m.Name = strings.TrimSpace(x[1])
	}
	if x := metaDescRe.FindStringSubmatch(body); len(x) == 2 {
		m.Description = strings.TrimSpace(x[1])
	}
	if x := metaVerRe.FindStringSubmatch(body); len(x) == 2 {
		m.Version = strings.TrimSpace(x[1])
	}
	if x := metaAuthRe.FindStringSubmatch(body); len(x) == 2 {
		m.Author = strings.TrimSpace(x[1])
	}
	if x := metaHomeRe.FindStringSubmatch(body); len(x) == 2 {
		m.Homepage = strings.TrimSpace(x[1])
	}
	return m
}
