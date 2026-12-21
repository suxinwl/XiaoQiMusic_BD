package oomusic

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// VIPStatus 表示从 SRFVipQuery_V2 解析出的 QQ 音乐会员状态、等级与到期时间。
type VIPStatus struct {
	Active    bool
	Level     int    // 3=超级会员, 2=豪华绿钻, 1=绿钻VIP, 0=普通用户
	Label     string // 超级会员 | 豪华绿钻 | 绿钻VIP | 普通用户
	ExpiresAt int64  // Unix 秒时间戳；无明确到期时间时为 0
}

type qqVIPQueryResponse struct {
	InfoMap map[string]qqVIPInfoRaw `json:"infoMap"`
}

type qqVIPInfoRaw struct {
	// 官方 SRFVipQuery_V2 驼峰字段
	IVipFlag     json.Number `json:"iVipFlag"`
	INewVip      json.Number `json:"iNewVip"`
	ISuperVip    json.Number `json:"iSuperVip"`
	INewSuperVip json.Number `json:"iNewSuperVip"`
	HugeVip      json.Number `json:"HugeVip"`
	LMFlag       json.Number `json:"LMFlag"`
	SuperEndTime string      `json:"superEndTime"`
	OverDateTime string      `json:"sOverDateTime"`
	HugeVipEnd   string      `json:"HugeVipEnd"`
	LMEnd        string      `json:"LMEnd"`
	EightEndTime string      `json:"eightEndTime"`

	// 兼容旧式下划线字段
	SuperVipFlagSnake json.Number `json:"super_vip_flag"`
	SvipSnake         json.Number `json:"svip"`
	HugeVipFlagSnake  json.Number `json:"huge_vip_flag"`
	VipFlagSnake      json.Number `json:"vip_flag"`
	GreenVipFlagSnake json.Number `json:"green_vip_flag"`
	SuperEndSnake     string      `json:"super_end_time"`
	VipEndSnake       string      `json:"vip_end_time"`
	EndTimeSnake      string      `json:"end_time"`
}

var shanghaiTZ = time.FixedZone("Asia/Shanghai", 8*60*60)

// ParseVIPStatus 解析 userInfo.VipQueryServer/SRFVipQuery_V2 的响应 data，
// 返回规范化的会员激活状态、等级（0~3）、文案与到期 Unix 时间戳。
func ParseVIPStatus(data []byte, uin string, now time.Time) (VIPStatus, error) {
	if now.IsZero() {
		now = time.Now().UTC()
	} else {
		now = now.UTC()
	}
	var response qqVIPQueryResponse
	if err := json.Unmarshal(data, &response); err != nil {
		return VIPStatus{Label: "普通用户"}, fmt.Errorf("decode QQ Music VIP status: %w", err)
	}
	var (
		info qqVIPInfoRaw
		ok   bool
	)
	uin = strings.TrimSpace(uin)
	if len(response.InfoMap) > 0 {
		if uin != "" {
			info, ok = response.InfoMap[uin]
		}
		if !ok {
			if len(response.InfoMap) != 1 {
				return VIPStatus{Label: "普通用户"}, errors.New("QQ Music VIP status did not contain the current account")
			}
			for _, value := range response.InfoMap {
				info = value
				ok = true
			}
		}
	} else {
		// 兼容无 infoMap 包裹的扁平结构（例如部分历史测试样本或网关响应）
		if err := json.Unmarshal(data, &info); err == nil {
			ok = true
		}
	}
	if !ok {
		return VIPStatus{Label: "普通用户"}, errors.New("QQ Music VIP status did not contain account info")
	}

	// 按权益等级从高到低判定：若某档会员存在专属到期字段（如 superEndTime / HugeVipEnd），
	// 则优先以该专属字段判定，避免过期超级会员被绿钻 sOverDateTime 误判为仍生效。
	if qqVIPFlagEnabled(info.ISuperVip, info.INewSuperVip, info.SuperVipFlagSnake, info.SvipSnake) {
		if active, exp := qqVIPTierActive([]string{info.SuperEndTime, info.SuperEndSnake}, []string{info.OverDateTime, info.VipEndSnake, info.EndTimeSnake}, now); active {
			return VIPStatus{Active: true, Level: 3, Label: "超级会员", ExpiresAt: exp}, nil
		}
	}
	if qqVIPFlagEnabled(info.HugeVip, info.LMFlag, info.HugeVipFlagSnake) {
		if active, exp := qqVIPTierActive([]string{info.HugeVipEnd, info.LMEnd}, []string{info.OverDateTime, info.VipEndSnake, info.EndTimeSnake}, now); active {
			return VIPStatus{Active: true, Level: 2, Label: "豪华绿钻", ExpiresAt: exp}, nil
		}
	}
	if qqVIPFlagEnabled(info.IVipFlag, info.INewVip, info.VipFlagSnake, info.GreenVipFlagSnake) {
		if active, exp := qqVIPTierActive([]string{info.OverDateTime, info.EightEndTime, info.VipEndSnake, info.EndTimeSnake}, nil, now); active {
			return VIPStatus{Active: true, Level: 1, Label: "绿钻VIP", ExpiresAt: exp}, nil
		}
	}
	return VIPStatus{Active: false, Level: 0, Label: "普通用户", ExpiresAt: 0}, nil
}

func qqVIPFlagEnabled(values ...json.Number) bool {
	for _, value := range values {
		raw := strings.TrimSpace(value.String())
		if raw == "" {
			continue
		}
		if parsed, err := strconv.ParseFloat(raw, 64); err == nil && parsed > 0 {
			return true
		}
	}
	return false
}

func qqVIPTierActive(primaryExpiries, fallbackExpiries []string, now time.Time) (bool, int64) {
	if latest, hasAny := latestQQVIPExpiry(primaryExpiries); hasAny {
		if latest.After(now) {
			return true, latest.Unix()
		}
		return false, 0
	}
	if latest, hasAny := latestQQVIPExpiry(fallbackExpiries); hasAny {
		if latest.After(now) {
			return true, latest.Unix()
		}
		return false, 0
	}
	// 标识位开启但未提供任何可解析的到期时间字段，按生效处理（到期时间为 0 表示未知）。
	return true, 0
}

func latestQQVIPExpiry(expiryValues []string) (time.Time, bool) {
	var (
		latest time.Time
		hasAny bool
	)
	for _, raw := range expiryValues {
		parsed, ok := parseQQVIPExpiryTime(raw)
		if !ok {
			continue
		}
		if !hasAny || parsed.After(latest) {
			latest = parsed
			hasAny = true
		}
	}
	return latest, hasAny
}

func parseQQVIPExpiryTime(raw string) (time.Time, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "0" || strings.HasPrefix(raw, "0000-") {
		return time.Time{}, false
	}
	if unixSec, err := strconv.ParseInt(raw, 10, 64); err == nil {
		if unixSec > 1000000000000 {
			unixSec /= 1000
		}
		if unixSec > 946684800 { // > 2000-01-01
			return time.Unix(unixSec, 0).UTC(), true
		}
		return time.Time{}, false
	}
	for _, layout := range []string{time.DateTime, "2006-01-02"} {
		if parsed, err := time.ParseInLocation(layout, raw, shanghaiTZ); err == nil {
			if layout == "2006-01-02" {
				// 仅日期时视为当日东八区 23:59:59 到期。
				parsed = parsed.Add(23*time.Hour + 59*time.Minute + 59*time.Second)
			}
			if parsed.Year() >= 2000 {
				return parsed.UTC(), true
			}
			return time.Time{}, false
		}
	}
	if parsed, err := time.Parse(time.RFC3339, raw); err == nil && parsed.Year() >= 2000 {
		return parsed.UTC(), true
	}
	return time.Time{}, false
}

func (c *Client) effectiveUIN(uin string) (string, error) {
	uin = firstNonEmpty(strings.TrimSpace(uin), c.session.uin)
	if uin == "" {
		return "", errors.New("QQ UIN is required")
	}
	return uin, nil
}

// GetVipStatus 调用 userInfo.VipQueryServer/SRFVipQuery_V2。
// uin 留空时使用客户端已配置的登录 UIN。
func (c *Client) GetVipStatus(ctx context.Context, uin string) (*CallResult, error) {
	uin, err := c.effectiveUIN(uin)
	if err != nil {
		return nil, err
	}
	return c.CallQQ(ctx, "userInfo.VipQueryServer", "SRFVipQuery_V2", map[string]any{
		"uin_list": []string{uin},
	})
}

// GetUserBaseInfo 调用 userInfo.BaseUserInfoServer/get_user_baseinfo_v2。
// uin 留空时使用客户端已配置的登录 UIN。
func (c *Client) GetUserBaseInfo(ctx context.Context, uin string) (*CallResult, error) {
	uin, err := c.effectiveUIN(uin)
	if err != nil {
		return nil, err
	}
	return c.CallQQ(ctx, "userInfo.BaseUserInfoServer", "get_user_baseinfo_v2", map[string]any{
		"vec_uin": []string{uin},
	})
}

// GetFavorList 调用 music.favor_system_read/get_favor_list。
// favType 为 1 时表示歌曲；userID 留空时使用客户端已配置的登录 UIN。
func (c *Client) GetFavorList(ctx context.Context, userID string, favType int) (*CallResult, error) {
	userID, err := c.effectiveUIN(userID)
	if err != nil {
		return nil, err
	}
	if favType == 0 {
		favType = 1
	}
	return c.CallQQ(ctx, "music.favor_system_read", "get_favor_list", map[string]any{
		"userid":   userID,
		"fav_type": favType,
	})
}

// GetChargeAccount 调用
// music.paycenterapi.LoginStateVerificationApi/GetChargeAccount，
// 查询当前登录账号的官方计费账户状态。
func (c *Client) GetChargeAccount(ctx context.Context) (*CallResult, error) {
	return c.CallQQ(ctx, "music.paycenterapi.LoginStateVerificationApi", "GetChargeAccount", map[string]any{
		"appid": "mlive",
	})
}
