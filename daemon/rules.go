package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime/debug"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/sagernet/sing-box/common/srs"
	C "github.com/sagernet/sing-box/constant"
	"github.com/sagernet/sing-box/option"
	"github.com/sagernet/sing/common/json/badoption"
)

const (
	RuleMatchGeosite       = "geosite"
	RuleMatchGeoIP         = "geoip"
	RuleMatchDomain        = "domain"
	RuleMatchDomainSuffix  = "domain_suffix"
	RuleMatchDomainKeyword = "domain_keyword"
	RuleMatchDomainRegex   = "domain_regex"
	RuleMatchIPCIDR        = "ip_cidr"

	RuleActionDirect = "direct"
	RuleActionProxy  = "proxy"
	RuleActionReject = "reject"

	maxGeoDatDownloadBytes = 64 * 1024 * 1024
	maxSRSFileBytes        = 16 * 1024 * 1024
)

var (
	geositeDatMirrors = []string{
		"https://cdn.jsdelivr.net/gh/Loyalsoldier/v2ray-rules-dat@release/geosite.dat",
		"https://fastly.jsdelivr.net/gh/Loyalsoldier/v2ray-rules-dat@release/geosite.dat",
		"https://github.com/Loyalsoldier/v2ray-rules-dat/releases/latest/download/geosite.dat",
	}
	geoipDatMirrors = []string{
		"https://cdn.jsdelivr.net/gh/Loyalsoldier/geoip@release/geoip.dat",
		"https://fastly.jsdelivr.net/gh/Loyalsoldier/geoip@release/geoip.dat",
		"https://github.com/Loyalsoldier/geoip/releases/latest/download/geoip.dat",
	}
	geoipSRSMirrorTemplates = []string{
		"https://cdn.jsdelivr.net/gh/Loyalsoldier/geoip@release/srs/%s.srs",
		"https://fastly.jsdelivr.net/gh/Loyalsoldier/geoip@release/srs/%s.srs",
		"https://raw.githubusercontent.com/Loyalsoldier/geoip/release/srs/%s.srs",
	}
)

// RoutingRule 表示规则模式下的一条用户可管理导流规则。
type RoutingRule struct {
	ID        string `json:"id"`
	Enabled   bool   `json:"enabled"`
	MatchType string `json:"match_type"`
	Value     string `json:"value"`
	Action    string `json:"action"`
	Note      string `json:"note,omitempty"`
}

// CompiledRuleSetInfo 描述已编译/缓存的本地 .srs 规则集状态。
type CompiledRuleSetInfo struct {
	Tag       string `json:"tag"`
	Kind      string `json:"kind"`
	Category  string `json:"category"`
	Source    string `json:"source"`
	SizeBytes int64  `json:"size_bytes"`
	UpdatedAt string `json:"updated_at"`
}

// RoutingResourceStatus 描述 Loyalsoldier 本地路由资源与编译后规则集状态。
type RoutingResourceStatus struct {
	Source        string                `json:"source"`
	Ready         bool                  `json:"ready"`
	UpdatedAt     string                `json:"updated_at"`
	GeositeCached bool                  `json:"geosite_cached"`
	GeositeBytes  int64                 `json:"geosite_bytes"`
	GeoIPCached   bool                  `json:"geoip_cached"`
	GeoIPBytes    int64                 `json:"geoip_bytes"`
	TotalSRSBytes int64                 `json:"total_srs_bytes"`
	CompiledSets  []CompiledRuleSetInfo `json:"compiled_sets"`
	MissingSets   []string              `json:"missing_sets"`
	LastError     string                `json:"last_error,omitempty"`
}

// RulePresetOption 描述 UI 中常用的 Loyalsoldier 分类快捷推荐项。
type RulePresetOption struct {
	MatchType string `json:"match_type"`
	Value     string `json:"value"`
	Action    string `json:"action"`
	Label     string `json:"label"`
}

// DefaultRoutingRules 返回规则模式的默认分流规则（含启用广告拦截与 Loyalsoldier 国内/海外分流）。
func DefaultRoutingRules() []RoutingRule {
	return []RoutingRule{
		{
			ID:        "rule_default_ads",
			Enabled:   true,
			MatchType: RuleMatchGeosite,
			Value:     "category-ads-all",
			Action:    RuleActionReject,
			Note:      "Loyalsoldier 广告与追踪域名拦截",
		},
		{
			ID:        "rule_default_gs_private",
			Enabled:   true,
			MatchType: RuleMatchGeosite,
			Value:     "private",
			Action:    RuleActionDirect,
			Note:      "私有及局域网域名直连",
		},
		{
			ID:        "rule_default_gs_proxy",
			Enabled:   true,
			MatchType: RuleMatchGeosite,
			Value:     "geolocation-!cn",
			Action:    RuleActionProxy,
			Note:      "Loyalsoldier 非大陆常见域名走代理",
		},
		{
			ID:        "rule_default_gs_cn",
			Enabled:   true,
			MatchType: RuleMatchGeosite,
			Value:     "cn",
			Action:    RuleActionDirect,
			Note:      "Loyalsoldier 大陆域名直连",
		},
		{
			ID:        "rule_default_gi_private",
			Enabled:   true,
			MatchType: RuleMatchGeoIP,
			Value:     "private",
			Action:    RuleActionDirect,
			Note:      "私有 IP 段直连",
		},
		{
			ID:        "rule_default_gi_cn",
			Enabled:   true,
			MatchType: RuleMatchGeoIP,
			Value:     "cn",
			Action:    RuleActionDirect,
			Note:      "Loyalsoldier 中国大陆 IP 直连",
		},
	}
}

// CommonRulePresets 返回供客户端“自定义/添加规则”参考的常用推荐预设。
func CommonRulePresets() []RulePresetOption {
	return []RulePresetOption{
		{MatchType: RuleMatchGeosite, Value: "category-ads-all", Action: RuleActionReject, Label: "广告拦截 (geosite:category-ads-all)"},
		{MatchType: RuleMatchGeosite, Value: "cn", Action: RuleActionDirect, Label: "中国大陆域名 (geosite:cn)"},
		{MatchType: RuleMatchGeosite, Value: "geolocation-!cn", Action: RuleActionProxy, Label: "非大陆海外域名 (geosite:geolocation-!cn)"},
		{MatchType: RuleMatchGeosite, Value: "gfw", Action: RuleActionProxy, Label: "GFW 列表域名 (geosite:gfw)"},
		{MatchType: RuleMatchGeosite, Value: "google", Action: RuleActionProxy, Label: "Google 服务 (geosite:google)"},
		{MatchType: RuleMatchGeosite, Value: "openai", Action: RuleActionProxy, Label: "OpenAI / ChatGPT (geosite:openai)"},
		{MatchType: RuleMatchGeosite, Value: "telegram", Action: RuleActionProxy, Label: "Telegram 域名 (geosite:telegram)"},
		{MatchType: RuleMatchGeosite, Value: "apple", Action: RuleActionDirect, Label: "Apple 全服务直连 (geosite:apple，含 App Store)"},
		{MatchType: RuleMatchGeosite, Value: "apple-cn", Action: RuleActionDirect, Label: "Apple 少数精确直连域 (geosite:apple-cn，不含 App Store 搜索)"},
		{MatchType: RuleMatchGeosite, Value: "google-cn", Action: RuleActionDirect, Label: "Google 中国可用域 (geosite:google-cn)"},
		{MatchType: RuleMatchGeoIP, Value: "cn", Action: RuleActionDirect, Label: "中国大陆 IP (geoip:cn)"},
		{MatchType: RuleMatchGeoIP, Value: "telegram", Action: RuleActionProxy, Label: "Telegram IP (geoip:telegram)"},
		{MatchType: RuleMatchGeoIP, Value: "google", Action: RuleActionProxy, Label: "Google IP (geoip:google)"},
	}
}

// ValidateAndNormalizeRoutingRule 校验并标准化单条路由规则。
func ValidateAndNormalizeRoutingRule(r RoutingRule) (RoutingRule, error) {
	r.MatchType = strings.ToLower(strings.TrimSpace(r.MatchType))
	r.Action = strings.ToLower(strings.TrimSpace(r.Action))
	r.Value = strings.TrimSpace(r.Value)
	r.Note = strings.TrimSpace(r.Note)

	switch r.Action {
	case RuleActionDirect, RuleActionProxy, RuleActionReject:
	default:
		return RoutingRule{}, fmt.Errorf("不支持的路由动作: %s（支持 direct / proxy / reject）", r.Action)
	}
	if r.Value == "" {
		return RoutingRule{}, errors.New("规则匹配值不能为空")
	}

	switch r.MatchType {
	case RuleMatchGeosite, RuleMatchGeoIP:
		cat := strings.ToLower(r.Value)
		cat = strings.TrimPrefix(cat, r.MatchType+":")
		cat = strings.TrimSpace(cat)
		if cat == "" || strings.ContainsAny(cat, " \t\r\n/\\") {
			return RoutingRule{}, fmt.Errorf("无效的 %s 分类名: %q", r.MatchType, r.Value)
		}
		r.Value = cat
	case RuleMatchDomain, RuleMatchDomainSuffix, RuleMatchDomainKeyword:
		items := splitCSV(r.Value)
		if len(items) == 0 {
			return RoutingRule{}, errors.New("域名规则不能为空")
		}
		cleaned := make([]string, 0, len(items))
		for _, item := range items {
			v := strings.ToLower(strings.TrimSpace(item))
			if r.MatchType == RuleMatchDomainSuffix {
				v = strings.TrimPrefix(v, ".")
			}
			if v == "" || strings.ContainsAny(v, " \t\r\n") {
				return RoutingRule{}, fmt.Errorf("无效的域名匹配项: %q", item)
			}
			cleaned = append(cleaned, v)
		}
		r.Value = strings.Join(cleaned, ",")
	case RuleMatchDomainRegex:
		items := splitCSV(r.Value)
		if len(items) == 0 {
			return RoutingRule{}, errors.New("正则表达式不能为空")
		}
		for _, item := range items {
			if _, err := regexp.Compile(item); err != nil {
				return RoutingRule{}, fmt.Errorf("无效的正则表达式 %q: %w", item, err)
			}
		}
		r.Value = strings.Join(items, ",")
	case RuleMatchIPCIDR:
		items := splitCSV(r.Value)
		if len(items) == 0 {
			return RoutingRule{}, errors.New("IP CIDR 不能为空")
		}
		cleaned := make([]string, 0, len(items))
		for _, item := range items {
			if !strings.Contains(item, "/") {
				if addr, err := netip.ParseAddr(item); err == nil {
					if addr.Is4() {
						item += "/32"
					} else {
						item += "/128"
					}
				}
			}
			prefix, err := netip.ParsePrefix(item)
			if err != nil {
				return RoutingRule{}, fmt.Errorf("无效的 IP/CIDR %q: %w", item, err)
			}
			cleaned = append(cleaned, prefix.Masked().String())
		}
		r.Value = strings.Join(cleaned, ",")
	default:
		return RoutingRule{}, fmt.Errorf("不支持的匹配类型: %s", r.MatchType)
	}

	if r.ID == "" {
		r.ID = newID("rule")
	}
	return r, nil
}

// RuleSetTag 返回规则对应的本地 rule_set tag（例如 geosite-cn / geoip-cn）。
func RuleSetTag(matchType, category string) string {
	sanitized := strings.NewReplacer(
		"@", "_at_",
		"!", "not_",
		":", "_",
		"/", "_",
		"\\", "_",
		" ", "_",
	).Replace(strings.ToLower(strings.TrimSpace(category)))
	return strings.ToLower(strings.TrimSpace(matchType)) + "-" + sanitized
}

// RuleResourceManager 管理 Loyalsoldier geosite/geoip 资源的下载、缓存与按需 .srs 编译。
type RuleResourceManager struct {
	mu       sync.Mutex
	rulesDir string
	metaPath string
	logs     *LogStore
}

// NewRuleResourceManager 创建路由资源管理器。
func NewRuleResourceManager(dataDir string, logs *LogStore) (*RuleResourceManager, error) {
	rulesDir := filepath.Join(dataDir, "rules")
	if err := os.MkdirAll(rulesDir, 0o755); err != nil {
		return nil, err
	}
	return &RuleResourceManager{
		rulesDir: rulesDir,
		metaPath: filepath.Join(rulesDir, "metadata.json"),
		logs:     logs,
	}, nil
}

// RulesDir 返回规则集存储目录。
func (m *RuleResourceManager) RulesDir() string {
	return m.rulesDir
}

// RuleSetPathIfReady 当指定分类对应的本地 .srs 存在且非空时返回其路径。
func (m *RuleResourceManager) RuleSetPathIfReady(matchType, category string) (string, bool) {
	if m == nil {
		return "", false
	}
	path := filepath.Join(m.rulesDir, RuleSetTag(matchType, category)+".srs")
	info, err := os.Stat(path)
	if err != nil || info.IsDir() || info.Size() == 0 {
		return "", false
	}
	return path, true
}

// Status 返回当前本地 Loyalsoldier 路由资源状态，并检查传入规则是否有缺失的 .srs 文件。
func (m *RuleResourceManager) Status(rules []RoutingRule) RoutingResourceStatus {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.buildStatusLocked(rules)
}

func (m *RuleResourceManager) buildStatusLocked(rules []RoutingRule) RoutingResourceStatus {
	st := m.readMetadataLocked()
	st.Source = "Loyalsoldier (v2ray-rules-dat & geoip)"

	if info, err := os.Stat(filepath.Join(m.rulesDir, "geosite.dat")); err == nil && info.Size() > 0 {
		st.GeositeCached = true
		st.GeositeBytes = info.Size()
	} else {
		st.GeositeCached = false
		st.GeositeBytes = 0
	}
	if info, err := os.Stat(filepath.Join(m.rulesDir, "geoip.dat")); err == nil && info.Size() > 0 {
		st.GeoIPCached = true
		st.GeoIPBytes = info.Size()
	} else {
		st.GeoIPCached = false
		st.GeoIPBytes = 0
	}

	entries, _ := os.ReadDir(m.rulesDir)
	existingTags := make(map[string]CompiledRuleSetInfo)
	for _, c := range st.CompiledSets {
		existingTags[c.Tag] = c
	}

	var compiled []CompiledRuleSetInfo
	var totalSRS int64
	for _, ent := range entries {
		if ent.IsDir() || !strings.HasSuffix(ent.Name(), ".srs") {
			continue
		}
		info, err := ent.Info()
		if err != nil || info.Size() == 0 {
			continue
		}
		tag := strings.TrimSuffix(ent.Name(), ".srs")
		totalSRS += info.Size()
		item, ok := existingTags[tag]
		if !ok {
			kind := RuleMatchGeosite
			cat := strings.TrimPrefix(tag, "geosite-")
			if strings.HasPrefix(tag, "geoip-") {
				kind = RuleMatchGeoIP
				cat = strings.TrimPrefix(tag, "geoip-")
			}
			item = CompiledRuleSetInfo{
				Tag:      tag,
				Kind:     kind,
				Category: cat,
				Source:   "Loyalsoldier",
			}
		}
		item.SizeBytes = info.Size()
		if item.UpdatedAt == "" {
			item.UpdatedAt = info.ModTime().Format("2006-01-02 15:04:05")
		}
		compiled = append(compiled, item)
	}
	sort.Slice(compiled, func(i, j int) bool {
		return compiled[i].Tag < compiled[j].Tag
	})
	st.CompiledSets = compiled
	st.TotalSRSBytes = totalSRS

	var missing []string
	seenMissing := make(map[string]struct{})
	for _, r := range rules {
		if !r.Enabled {
			continue
		}
		if r.MatchType != RuleMatchGeosite && r.MatchType != RuleMatchGeoIP {
			continue
		}
		tag := RuleSetTag(r.MatchType, r.Value)
		if _, ok := seenMissing[tag]; ok {
			continue
		}
		path := filepath.Join(m.rulesDir, tag+".srs")
		if info, err := os.Stat(path); err != nil || info.Size() == 0 {
			seenMissing[tag] = struct{}{}
			missing = append(missing, r.MatchType+":"+r.Value)
		}
	}
	st.MissingSets = missing
	st.Ready = len(compiled) > 0 && len(missing) == 0
	return st
}

func (m *RuleResourceManager) readMetadataLocked() RoutingResourceStatus {
	raw, err := os.ReadFile(m.metaPath)
	if err != nil || len(raw) == 0 {
		return RoutingResourceStatus{}
	}
	var st RoutingResourceStatus
	if err := json.Unmarshal(raw, &st); err != nil {
		return RoutingResourceStatus{}
	}
	return st
}

func (m *RuleResourceManager) writeMetadataLocked(st RoutingResourceStatus) {
	raw, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return
	}
	tmp := m.metaPath + ".tmp"
	if err := os.WriteFile(tmp, append(raw, '\n'), 0o644); err == nil {
		_ = os.Rename(tmp, m.metaPath)
	}
}

func collectRequiredCategories(rules []RoutingRule, includeDefaults bool) (geositeCats, geoipCats []string) {
	gsSet := make(map[string]struct{})
	giSet := make(map[string]struct{})
	addRuleList := func(list []RoutingRule) {
		for _, r := range list {
			switch r.MatchType {
			case RuleMatchGeosite:
				if cat := strings.ToLower(strings.TrimSpace(r.Value)); cat != "" {
					gsSet[cat] = struct{}{}
				}
			case RuleMatchGeoIP:
				if cat := strings.ToLower(strings.TrimSpace(r.Value)); cat != "" {
					giSet[cat] = struct{}{}
				}
			}
		}
	}
	addRuleList(rules)
	if includeDefaults {
		addRuleList(DefaultRoutingRules())
	}

	for cat := range gsSet {
		geositeCats = append(geositeCats, cat)
	}
	for cat := range giSet {
		geoipCats = append(geoipCats, cat)
	}
	sort.Strings(geositeCats)
	sort.Strings(geoipCats)
	return geositeCats, geoipCats
}

// UpdateFromRemote 从 Loyalsoldier 官方源拉取最新路由资源并编译当前规则集需要的 .srs 文件。
func (m *RuleResourceManager) UpdateFromRemote(ctx context.Context, rules []RoutingRule, proxyURL string) (RoutingResourceStatus, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	geositeCats, geoipCats := collectRequiredCategories(rules, true)
	metaMap := make(map[string]CompiledRuleSetInfo)
	nowStr := time.Now().Format("2006-01-02 15:04:05")

	// 1. 拉取并编译 Loyalsoldier geosite.dat
	if len(geositeCats) > 0 {
		geositePath := filepath.Join(m.rulesDir, "geosite.dat")
		geositeTmp := geositePath + ".tmp"
		if err := downloadFirstValidFile(ctx, geositeDatMirrors, geositeTmp, proxyURL, maxGeoDatDownloadBytes); err != nil {
			st := m.buildStatusLocked(rules)
			st.LastError = "下载 Loyalsoldier geosite.dat 失败: " + err.Error()
			m.writeMetadataLocked(st)
			return st, errors.New(st.LastError)
		}
		if err := os.Rename(geositeTmp, geositePath); err != nil {
			_ = os.Remove(geositeTmp)
			return m.buildStatusLocked(rules), err
		}
		compiled, err := m.compileGeositeCategoriesLocked(geositePath, geositeCats, nowStr)
		if err != nil {
			st := m.buildStatusLocked(rules)
			st.LastError = "编译 geosite.srs 失败: " + err.Error()
			m.writeMetadataLocked(st)
			return st, errors.New(st.LastError)
		}
		for _, c := range compiled {
			metaMap[c.Tag] = c
		}
	}

	// 2. 拉取 Loyalsoldier/geoip 原生 .srs（缺失冷门分类时回退下载 geoip.dat 提取）
	if len(geoipCats) > 0 {
		var fallbackCats []string
		for _, cat := range geoipCats {
			if info, ok := m.fetchAndSaveGeoIPSRS(ctx, cat, nowStr, proxyURL); ok {
				metaMap[info.Tag] = info
			} else {
				fallbackCats = append(fallbackCats, cat)
			}
		}
		if len(fallbackCats) > 0 {
			geoipPath := filepath.Join(m.rulesDir, "geoip.dat")
			geoipTmp := geoipPath + ".tmp"
			if err := downloadFirstValidFile(ctx, geoipDatMirrors, geoipTmp, proxyURL, maxGeoDatDownloadBytes); err != nil {
				st := m.buildStatusLocked(rules)
				st.LastError = fmt.Sprintf("获取 geoip (%s) 失败: %v", strings.Join(fallbackCats, ","), err)
				m.writeMetadataLocked(st)
				return st, errors.New(st.LastError)
			}
			if err := os.Rename(geoipTmp, geoipPath); err != nil {
				_ = os.Remove(geoipTmp)
				return m.buildStatusLocked(rules), err
			}
			compiled, err := m.compileGeoIPCategoriesLocked(geoipPath, fallbackCats, nowStr)
			if err != nil {
				st := m.buildStatusLocked(rules)
				st.LastError = "编译 geoip.srs 失败: " + err.Error()
				m.writeMetadataLocked(st)
				return st, errors.New(st.LastError)
			}
			for _, c := range compiled {
				metaMap[c.Tag] = c
			}
		}
	}

	debug.FreeOSMemory()

	st := m.readMetadataLocked()
	st.UpdatedAt = nowStr
	st.LastError = ""
	compiledSlice := make([]CompiledRuleSetInfo, 0, len(metaMap))
	for _, v := range metaMap {
		compiledSlice = append(compiledSlice, v)
	}
	st.CompiledSets = compiledSlice
	m.writeMetadataLocked(st)

	finalStatus := m.buildStatusLocked(rules)
	if m.logs != nil {
		m.logs.AppendSystem("info", fmt.Sprintf("Loyalsoldier 路由资源更新完成: %d 个 .srs 规则集（总计 %d KB）",
			len(finalStatus.CompiledSets), finalStatus.TotalSRSBytes/1024))
	}
	return finalStatus, nil
}

// EnsureMissingForRules 为用户新增/修改的规则确保本地 .srs 存在：
// 优先从本地 geosite.dat / geoip.dat 毫秒级提取；对于缺失的 geoip 分类尝试按需拉取对应 .srs。
func (m *RuleResourceManager) EnsureMissingForRules(ctx context.Context, rules []RoutingRule, proxyURL string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	var missingGS, missingGI []string
	seen := make(map[string]struct{})
	for _, r := range rules {
		if !r.Enabled {
			continue
		}
		if r.MatchType != RuleMatchGeosite && r.MatchType != RuleMatchGeoIP {
			continue
		}
		tag := RuleSetTag(r.MatchType, r.Value)
		if _, ok := seen[tag]; ok {
			continue
		}
		seen[tag] = struct{}{}
		if info, err := os.Stat(filepath.Join(m.rulesDir, tag+".srs")); err == nil && info.Size() > 0 {
			continue
		}
		if r.MatchType == RuleMatchGeosite {
			missingGS = append(missingGS, r.Value)
		} else {
			missingGI = append(missingGI, r.Value)
		}
	}
	if len(missingGS) == 0 && len(missingGI) == 0 {
		return nil
	}

	nowStr := time.Now().Format("2006-01-02 15:04:05")
	if len(missingGS) > 0 {
		geositePath := filepath.Join(m.rulesDir, "geosite.dat")
		if info, err := os.Stat(geositePath); err == nil && info.Size() > 0 {
			if _, err := m.compileGeositeCategoriesLocked(geositePath, missingGS, nowStr); err != nil {
				return err
			}
		}
	}
	if len(missingGI) > 0 {
		geoipPath := filepath.Join(m.rulesDir, "geoip.dat")
		hasLocalDat := false
		if info, err := os.Stat(geoipPath); err == nil && info.Size() > 0 {
			hasLocalDat = true
		}
		var stillMissing []string
		for _, cat := range missingGI {
			if _, ok := m.fetchAndSaveGeoIPSRS(ctx, cat, nowStr, proxyURL); !ok {
				stillMissing = append(stillMissing, cat)
			}
		}
		if len(stillMissing) > 0 && hasLocalDat {
			if _, err := m.compileGeoIPCategoriesLocked(geoipPath, stillMissing, nowStr); err != nil {
				return err
			}
		}
	}
	debug.FreeOSMemory()
	return nil
}

func (m *RuleResourceManager) fetchAndSaveGeoIPSRS(ctx context.Context, cat, nowStr string, proxyURL string) (CompiledRuleSetInfo, bool) {
	if strings.ContainsAny(cat, "@!") {
		return CompiledRuleSetInfo{}, false
	}
	tag := RuleSetTag(RuleMatchGeoIP, cat)
	outPath := filepath.Join(m.rulesDir, tag+".srs")
	urls := make([]string, 0, len(geoipSRSMirrorTemplates))
	for _, tpl := range geoipSRSMirrorTemplates {
		urls = append(urls, fmt.Sprintf(tpl, url.PathEscape(cat)))
	}
	data, err := fetchFirstValidSRS(ctx, urls, proxyURL)
	if err != nil {
		return CompiledRuleSetInfo{}, false
	}
	if err := writeFileAtomic(outPath, data); err != nil {
		return CompiledRuleSetInfo{}, false
	}
	return CompiledRuleSetInfo{
		Tag:       tag,
		Kind:      RuleMatchGeoIP,
		Category:  cat,
		Source:    "Loyalsoldier/geoip (srs)",
		SizeBytes: int64(len(data)),
		UpdatedAt: nowStr,
	}, true
}

func (m *RuleResourceManager) compileGeositeCategoriesLocked(datPath string, categories []string, nowStr string) ([]CompiledRuleSetInfo, error) {
	raw, err := os.ReadFile(datPath)
	if err != nil {
		return nil, err
	}
	defer func() {
		raw = nil
	}()

	compiledMap, err := CompileGeositeDatToSRS(raw, categories)
	if err != nil {
		return nil, err
	}
	out := make([]CompiledRuleSetInfo, 0, len(compiledMap))
	for _, cat := range categories {
		srsData, ok := compiledMap[cat]
		if !ok {
			return nil, fmt.Errorf("geosite.dat 中未找到分类 %q", cat)
		}
		tag := RuleSetTag(RuleMatchGeosite, cat)
		if err := writeFileAtomic(filepath.Join(m.rulesDir, tag+".srs"), srsData); err != nil {
			return nil, err
		}
		out = append(out, CompiledRuleSetInfo{
			Tag:       tag,
			Kind:      RuleMatchGeosite,
			Category:  cat,
			Source:    "Loyalsoldier/v2ray-rules-dat",
			SizeBytes: int64(len(srsData)),
			UpdatedAt: nowStr,
		})
	}
	return out, nil
}

func (m *RuleResourceManager) compileGeoIPCategoriesLocked(datPath string, categories []string, nowStr string) ([]CompiledRuleSetInfo, error) {
	raw, err := os.ReadFile(datPath)
	if err != nil {
		return nil, err
	}
	defer func() {
		raw = nil
	}()

	compiledMap, err := CompileGeoIPDatToSRS(raw, categories)
	if err != nil {
		return nil, err
	}
	out := make([]CompiledRuleSetInfo, 0, len(compiledMap))
	for _, cat := range categories {
		srsData, ok := compiledMap[cat]
		if !ok {
			return nil, fmt.Errorf("geoip.dat 中未找到分类 %q", cat)
		}
		tag := RuleSetTag(RuleMatchGeoIP, cat)
		if err := writeFileAtomic(filepath.Join(m.rulesDir, tag+".srs"), srsData); err != nil {
			return nil, err
		}
		out = append(out, CompiledRuleSetInfo{
			Tag:       tag,
			Kind:      RuleMatchGeoIP,
			Category:  cat,
			Source:    "Loyalsoldier/geoip",
			SizeBytes: int64(len(srsData)),
			UpdatedAt: nowStr,
		})
	}
	return out, nil
}

// ---------- V2Ray geosite.dat / geoip.dat 零依赖 Protobuf 解析与 SRS 编译 ----------

type geositeTargetSpec struct {
	raw        string
	baseCode   string
	wantAttrs  []string
	excludeSet map[string]struct{}
}

func parseGeositeTargetSpec(cat string) geositeTargetSpec {
	lower := strings.ToLower(strings.TrimSpace(cat))
	parts := strings.Split(lower, "@")
	spec := geositeTargetSpec{
		raw:        lower,
		baseCode:   strings.TrimSpace(parts[0]),
		excludeSet: make(map[string]struct{}),
	}
	for _, attr := range parts[1:] {
		attr = strings.TrimSpace(attr)
		if attr == "" {
			continue
		}
		if strings.HasPrefix(attr, "!") {
			if a := strings.TrimSpace(attr[1:]); a != "" {
				spec.excludeSet[a] = struct{}{}
			}
		} else {
			spec.wantAttrs = append(spec.wantAttrs, attr)
		}
	}
	return spec
}

// CompileGeositeDatToSRS 从 geosite.dat 中按需流式提取指定分类并编译为 sing-box 二进制 .srs。
func CompileGeositeDatToSRS(datBytes []byte, categories []string) (map[string][]byte, error) {
	byCode := make(map[string][]geositeTargetSpec)
	for _, cat := range categories {
		spec := parseGeositeTargetSpec(cat)
		if spec.baseCode == "" {
			continue
		}
		byCode[spec.baseCode] = append(byCode[spec.baseCode], spec)
	}
	result := make(map[string][]byte, len(categories))
	if len(byCode) == 0 {
		return result, nil
	}

	err := walkProtoBytes(datBytes, func(fieldNum uint64, wireType uint8, valBytes []byte, _ uint64) error {
		if fieldNum != 1 || wireType != 2 {
			return nil
		}
		code, err := peekProtoCountryCode(valBytes)
		if err != nil {
			return err
		}
		specs := byCode[code]
		if len(specs) == 0 {
			return nil
		}
		domains, err := decodeGeoSiteDomains(valBytes)
		if err != nil {
			return err
		}
		for _, spec := range specs {
			srsBytes, err := buildGeositeSRS(domains, spec)
			if err != nil {
				return fmt.Errorf("%s: %w", spec.raw, err)
			}
			result[spec.raw] = srsBytes
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

// CompileGeoIPDatToSRS 从 geoip.dat 中按需流式提取指定分类并编译为 sing-box 二进制 .srs。
func CompileGeoIPDatToSRS(datBytes []byte, categories []string) (map[string][]byte, error) {
	want := make(map[string]struct{}, len(categories))
	for _, cat := range categories {
		clean := strings.ToLower(strings.TrimSpace(cat))
		if clean != "" {
			want[clean] = struct{}{}
		}
	}
	result := make(map[string][]byte, len(want))
	if len(want) == 0 {
		return result, nil
	}

	err := walkProtoBytes(datBytes, func(fieldNum uint64, wireType uint8, valBytes []byte, _ uint64) error {
		if fieldNum != 1 || wireType != 2 {
			return nil
		}
		code, err := peekProtoCountryCode(valBytes)
		if err != nil {
			return err
		}
		if _, ok := want[code]; !ok {
			return nil
		}
		prefixes, inverse, err := decodeGeoIPPrefixes(valBytes)
		if err != nil {
			return err
		}
		srsBytes, err := buildGeoIPSRS(prefixes, inverse)
		if err != nil {
			return fmt.Errorf("%s: %w", code, err)
		}
		result[code] = srsBytes
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

type protoGeoDomain struct {
	typ   uint64
	value string
	attrs map[string]struct{}
}

func peekProtoCountryCode(entryBytes []byte) (string, error) {
	var code, fallback string
	err := walkProtoBytes(entryBytes, func(fieldNum uint64, wireType uint8, valBytes []byte, _ uint64) error {
		if wireType != 2 {
			return nil
		}
		if fieldNum == 1 {
			code = strings.ToLower(strings.TrimSpace(string(valBytes)))
			if code != "" {
				return errStopProtoWalk
			}
		} else if fieldNum == 4 || fieldNum == 5 {
			if fallback == "" {
				fallback = strings.ToLower(strings.TrimSpace(string(valBytes)))
			}
		}
		return nil
	})
	if err != nil && !errors.Is(err, errStopProtoWalk) {
		return "", err
	}
	if code != "" {
		return code, nil
	}
	return fallback, nil
}

func decodeGeoSiteDomains(entryBytes []byte) ([]protoGeoDomain, error) {
	var out []protoGeoDomain
	err := walkProtoBytes(entryBytes, func(fieldNum uint64, wireType uint8, valBytes []byte, _ uint64) error {
		if fieldNum != 2 || wireType != 2 {
			return nil
		}
		var item protoGeoDomain
		if err := walkProtoBytes(valBytes, func(df uint64, dw uint8, dv []byte, dNum uint64) error {
			switch {
			case df == 1 && dw == 0:
				item.typ = dNum
			case df == 2 && dw == 2:
				item.value = string(dv)
			case df == 3 && dw == 2:
				if item.attrs == nil {
					item.attrs = make(map[string]struct{})
				}
				_ = walkProtoBytes(dv, func(af uint64, aw uint8, av []byte, _ uint64) error {
					if af == 1 && aw == 2 {
						k := strings.ToLower(strings.TrimSpace(string(av)))
						if k != "" {
							item.attrs[k] = struct{}{}
						}
						return errStopProtoWalk
					}
					return nil
				})
			}
			return nil
		}); err != nil {
			return err
		}
		if item.value != "" {
			out = append(out, item)
		}
		return nil
	})
	return out, err
}

func decodeGeoIPPrefixes(entryBytes []byte) ([]*badoption.Prefixable, bool, error) {
	var out []*badoption.Prefixable
	var inverse bool
	err := walkProtoBytes(entryBytes, func(fieldNum uint64, wireType uint8, valBytes []byte, num uint64) error {
		switch {
		case fieldNum == 2 && wireType == 2:
			var ipBytes []byte
			var prefix uint64
			if err := walkProtoBytes(valBytes, func(cf uint64, cw uint8, cv []byte, cNum uint64) error {
				switch {
				case cf == 1 && cw == 2:
					ipBytes = cv
				case cf == 2 && cw == 0:
					prefix = cNum
				}
				return nil
			}); err != nil {
				return err
			}
			addr, ok := netip.AddrFromSlice(ipBytes)
			if !ok {
				return nil
			}
			addr = addr.Unmap()
			p := netip.PrefixFrom(addr, int(prefix))
			if p.IsValid() {
				out = append(out, (*badoption.Prefixable)(&p))
			}
		case fieldNum == 3 && wireType == 0:
			inverse = num != 0
		}
		return nil
	})
	return out, inverse, err
}

func buildGeositeSRS(domains []protoGeoDomain, spec geositeTargetSpec) ([]byte, error) {
	var rule option.DefaultHeadlessRule
	seen := make(map[string]struct{})
	appendUnique := func(dst *badoption.Listable[string], prefix, val string) {
		key := prefix + ":" + val
		if _, ok := seen[key]; ok {
			return
		}
		seen[key] = struct{}{}
		*dst = append(*dst, val)
	}

	for _, d := range domains {
		if !matchDomainAttrs(d.attrs, spec) {
			continue
		}
		val := strings.TrimSpace(d.value)
		if val == "" || strings.ContainsAny(val, "\r\n\x00") {
			continue
		}
		switch d.typ {
		case 0: // Plain (domain_keyword)
			appendUnique(&rule.DomainKeyword, "k", strings.ToLower(val))
		case 1: // Regex (domain_regex)
			if _, err := regexp.Compile(val); err == nil {
				appendUnique(&rule.DomainRegex, "r", val)
			}
		case 2: // RootDomain (domain_suffix)
			if v := strings.TrimPrefix(strings.ToLower(val), "."); v != "" {
				appendUnique(&rule.DomainSuffix, "s", v)
			}
		case 3: // Full (domain)
			appendUnique(&rule.Domain, "d", strings.ToLower(val))
		}
	}

	if len(rule.Domain) == 0 && len(rule.DomainSuffix) == 0 && len(rule.DomainKeyword) == 0 && len(rule.DomainRegex) == 0 {
		return nil, fmt.Errorf("分类 %q 在筛选条件后规则为空", spec.raw)
	}

	var buf bytes.Buffer
	plain := option.PlainRuleSet{
		Rules: []option.HeadlessRule{
			{
				Type:           C.RuleTypeDefault,
				DefaultOptions: rule,
			},
		},
	}
	if err := srs.Write(&buf, plain, C.RuleSetVersionCurrent); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func buildGeoIPSRS(prefixes []*badoption.Prefixable, inverse bool) ([]byte, error) {
	if len(prefixes) == 0 {
		return nil, errors.New("geoip 分类不含有效 CIDR 条目")
	}
	var buf bytes.Buffer
	plain := option.PlainRuleSet{
		Rules: []option.HeadlessRule{
			{
				Type: C.RuleTypeDefault,
				DefaultOptions: option.DefaultHeadlessRule{
					IPCIDR: prefixes,
					Invert: inverse,
				},
			},
		},
	}
	if err := srs.Write(&buf, plain, C.RuleSetVersionCurrent); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func matchDomainAttrs(attrs map[string]struct{}, spec geositeTargetSpec) bool {
	for _, req := range spec.wantAttrs {
		if _, ok := attrs[req]; !ok {
			return false
		}
	}
	for exc := range spec.excludeSet {
		if _, ok := attrs[exc]; ok {
			return false
		}
	}
	return true
}

var errStopProtoWalk = errors.New("stop proto walk")

func walkProtoBytes(buf []byte, fn func(fieldNum uint64, wireType uint8, valBytes []byte, varintVal uint64) error) error {
	pos := 0
	for pos < len(buf) {
		tag, n := binary.Uvarint(buf[pos:])
		if n <= 0 {
			return errors.New("invalid protobuf varint tag")
		}
		pos += n
		fieldNum := tag >> 3
		wireType := uint8(tag & 0x7)

		switch wireType {
		case 0: // Varint
			val, vn := binary.Uvarint(buf[pos:])
			if vn <= 0 {
				return errors.New("invalid protobuf varint value")
			}
			pos += vn
			if err := fn(fieldNum, wireType, nil, val); err != nil {
				return err
			}
		case 1: // 64-bit
			if pos+8 > len(buf) {
				return io.ErrUnexpectedEOF
			}
			val := binary.LittleEndian.Uint64(buf[pos : pos+8])
			pos += 8
			if err := fn(fieldNum, wireType, nil, val); err != nil {
				return err
			}
		case 2: // Length-delimited
			length, ln := binary.Uvarint(buf[pos:])
			if ln <= 0 {
				return errors.New("invalid protobuf length")
			}
			pos += ln
			if pos+int(length) > len(buf) {
				return io.ErrUnexpectedEOF
			}
			slice := buf[pos : pos+int(length)]
			pos += int(length)
			if err := fn(fieldNum, wireType, slice, 0); err != nil {
				return err
			}
		case 5: // 32-bit
			if pos+4 > len(buf) {
				return io.ErrUnexpectedEOF
			}
			val := uint64(binary.LittleEndian.Uint32(buf[pos : pos+4]))
			pos += 4
			if err := fn(fieldNum, wireType, nil, val); err != nil {
				return err
			}
		default:
			return fmt.Errorf("unsupported protobuf wire type: %d", wireType)
		}
	}
	return nil
}

// ---------- 网络下载与校验辅助 ----------

func fetchFirstValidSRS(ctx context.Context, urls []string, proxyURL string) ([]byte, error) {
	var lastErr error
	for _, u := range urls {
		data, err := fetchURLBytes(ctx, u, proxyURL, maxSRSFileBytes)
		if err != nil {
			lastErr = err
			continue
		}
		if _, err := srs.Read(bytes.NewReader(data), false); err != nil {
			lastErr = fmt.Errorf("invalid srs from %s: %w", u, err)
			continue
		}
		return data, nil
	}
	if lastErr == nil {
		lastErr = errors.New("no available srs mirrors")
	}
	return nil, lastErr
}

func downloadFirstValidFile(ctx context.Context, urls []string, destPath string, proxyURL string, maxBytes int64) error {
	var lastErr error
	for _, u := range urls {
		if err := downloadURLToFile(ctx, u, destPath, proxyURL, maxBytes); err != nil {
			lastErr = err
			_ = os.Remove(destPath)
			continue
		}
		return nil
	}
	if lastErr == nil {
		lastErr = errors.New("no available download mirrors")
	}
	return lastErr
}

func runWithProxyFallback(proxyAddress string, fn func(transport *http.Transport) error) error {
	err := fn(nil)
	if err == nil || proxyAddress == "" {
		return err
	}
	parsedProxy, parseErr := url.Parse(proxyAddress)
	if parseErr != nil || parsedProxy.Scheme == "" || parsedProxy.Host == "" {
		return err
	}
	proxyTransport := &http.Transport{Proxy: http.ProxyURL(parsedProxy)}
	defer proxyTransport.CloseIdleConnections()
	if proxyErr := fn(proxyTransport); proxyErr == nil {
		return nil
	}
	return err
}

func fetchURLBytes(ctx context.Context, targetURL string, proxyURL string, maxBytes int64) ([]byte, error) {
	var result []byte
	err := runWithProxyFallback(proxyURL, func(transport *http.Transport) error {
		data, err := fetchBytesWithTransport(ctx, targetURL, transport, maxBytes)
		if err == nil {
			result = data
		}
		return err
	})
	return result, err
}

func fetchBytesWithTransport(ctx context.Context, targetURL string, transport *http.Transport, maxBytes int64) ([]byte, error) {
	client := &http.Client{Timeout: 25 * time.Second}
	if transport != nil {
		client.Transport = transport
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "SingBoxJB/0.3.9")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes))
	if err != nil {
		return nil, err
	}
	if len(data) == 0 {
		return nil, errors.New("empty response body")
	}
	return data, nil
}

func downloadURLToFile(ctx context.Context, targetURL, destPath string, proxyURL string, maxBytes int64) error {
	return runWithProxyFallback(proxyURL, func(transport *http.Transport) error {
		return downloadToFileWithTransport(ctx, targetURL, destPath, transport, maxBytes)
	})
}

func downloadToFileWithTransport(ctx context.Context, targetURL, destPath string, transport *http.Transport, maxBytes int64) error {
	client := &http.Client{Timeout: 90 * time.Second}
	if transport != nil {
		client.Transport = transport
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "SingBoxJB/0.3.9")
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}

	f, err := os.Create(destPath)
	if err != nil {
		return err
	}
	n, copyErr := io.Copy(f, io.LimitReader(resp.Body, maxBytes+1))
	closeErr := f.Close()
	if copyErr != nil {
		return copyErr
	}
	if closeErr != nil {
		return closeErr
	}
	if n == 0 {
		return errors.New("downloaded file is empty")
	}
	if n > maxBytes {
		return errors.New("downloaded file exceeds size limit")
	}
	return nil
}

func writeFileAtomic(path string, data []byte) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
