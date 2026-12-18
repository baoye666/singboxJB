package main

import (
	"encoding/json"
	"errors"
)

// directDomainSuffixes 在尚未下载 Loyalsoldier .srs 资源时提供基础直连域名兜底，避免规则模式下常见国内域名无法直连。
var directDomainSuffixes = []string{
	"cn",
	"baidu.com",
	"bdstatic.com",
	"qq.com",
	"taobao.com",
	"tmall.com",
	"alicdn.com",
	"jd.com",
	"bilibili.com",
	"hdslb.com",
	"163.com",
	"126.com",
	"weibo.com",
	"zhihu.com",
	"douyin.com",
	"meituan.com",
	"xiaohongshu.com",
	"mihoyo.com",
}

// BuildConfigJSON 使用默认设置与默认兜底规则生成配置（兼容无规则管理器的单测调用）。
func BuildConfigJSON(mode string, node *Node) ([]byte, error) {
	return BuildConfigJSONWithRules(mode, node, nil, nil)
}

// BuildConfigJSONWithRules 使用默认设置生成配置。
func BuildConfigJSONWithRules(mode string, node *Node, rules []RoutingRule, ruleMgr *RuleResourceManager) ([]byte, error) {
	return BuildConfigJSONWithSettings(mode, node, rules, ruleMgr, DefaultSettings())
}

// BuildConfigJSONWithSettings 根据代理模式、选中节点、用户路由规则与设置生成 sing-box 1.15 配置 JSON。
func BuildConfigJSONWithSettings(mode string, node *Node, rules []RoutingRule, ruleMgr *RuleResourceManager, settings Settings) ([]byte, error) {
	if err := validateSettings(&settings); err != nil {
		return nil, err
	}
	switch mode {
	case ModeDirect:
		return buildDirectConfigJSON(settings)
	case ModeCustom:
		return nil, errors.New("custom mode uses saved config.json directly")
	case ModeRule, ModeGlobal:
		if node == nil {
			return nil, errors.New("请先在“节点”页导入并选择一个代理节点")
		}
	default:
		return nil, errors.New("unsupported mode: " + mode)
	}

	var proxyOutbound map[string]any
	if err := json.Unmarshal(node.Outbound, &proxyOutbound); err != nil {
		return nil, err
	}
	proxyOutbound["tag"] = "proxy"

	fakeIP := mode == ModeRule && settings.FakeIPEnabled
	disableIPv6 := settings.IPv6Mode == settingsIPv6ModeDisableIPv6
	dnsConfig, defaultResolver, err := buildDNSConfig(settings, fakeIP, disableIPv6)
	if err != nil {
		return nil, err
	}

	routeRules := baseRouteRules(settings)

	var localRuleSets []map[string]any
	addedRuleSetTags := make(map[string]struct{})
	var dnsRules []map[string]any

	if mode == ModeRule {
		activeRules := rules
		if activeRules == nil {
			activeRules = DefaultRoutingRules()
		}
		hasGeositeSRS := false

		for _, r := range activeRules {
			if !r.Enabled {
				continue
			}
			switch r.MatchType {
			case RuleMatchGeosite, RuleMatchGeoIP:
				srsPath, ok := ruleMgr.RuleSetPathIfReady(r.MatchType, r.Value)
				if !ok {
					continue
				}
				tag := RuleSetTag(r.MatchType, r.Value)
				if _, exists := addedRuleSetTags[tag]; !exists {
					addedRuleSetTags[tag] = struct{}{}
					localRuleSets = append(localRuleSets, map[string]any{
						"tag":    tag,
						"type":   "local",
						"format": "binary",
						"path":   srsPath,
					})
				}
				routeRule := map[string]any{
					"rule_set": []string{tag},
				}
				applyRouteRuleAction(routeRule, r.Action)
				routeRules = append(routeRules, routeRule)

				if r.MatchType == RuleMatchGeosite {
					hasGeositeSRS = true
					dnsRule := map[string]any{
						"rule_set": []string{tag},
					}
					applyDNSRuleAction(dnsRule, r.Action)
					dnsRules = append(dnsRules, dnsRule)
				}

			case RuleMatchDomain, RuleMatchDomainSuffix, RuleMatchDomainKeyword, RuleMatchDomainRegex, RuleMatchIPCIDR:
				vals := splitCSV(r.Value)
				if len(vals) == 0 {
					continue
				}
				routeRule := map[string]any{
					r.MatchType: vals,
				}
				applyRouteRuleAction(routeRule, r.Action)
				routeRules = append(routeRules, routeRule)

				if r.MatchType != RuleMatchIPCIDR {
					dnsRule := map[string]any{
						r.MatchType: vals,
					}
					applyDNSRuleAction(dnsRule, r.Action)
					dnsRules = append(dnsRules, dnsRule)
				}
			}
		}

		// 若尚未下载 Loyalsoldier geosite .srs，注入轻量基础直连域名兜底。
		if !hasGeositeSRS {
			dnsRules = append(dnsRules, map[string]any{
				"domain_suffix": directDomainSuffixes,
				"server":        "local-dns",
			})
			routeRules = append(routeRules, map[string]any{
				"domain_suffix": directDomainSuffixes,
				"outbound":      "direct",
			})
		}

		// FakeIP 仅用于规则模式；DNS 规则必须排在直连/CN/兜底规则之后，且不设为 final。
		if fakeIP {
			queryTypes := []string{"A", "AAAA"}
			if disableIPv6 {
				queryTypes = []string{"A"}
			}
			dnsRules = append(dnsRules, map[string]any{
				"query_type": queryTypes,
				"server":     "fakeip",
			})
		}

		if len(dnsRules) > 0 {
			dnsConfig["rules"] = dnsRules
		}
	}

	routeSection := map[string]any{
		"rules":                   routeRules,
		"auto_detect_interface":   true,
		"default_domain_resolver": defaultResolver,
		"final":                   "proxy",
	}
	if len(localRuleSets) > 0 {
		routeSection["rule_set"] = localRuleSets
	}

	inbounds := []map[string]any{
		buildTunInbound(settings),
	}
	if settings.MixedEnabled {
		inbounds = append(inbounds, buildMixedInbound(settings))
	}

	cfg := map[string]any{
		"log": map[string]any{
			"level":     settings.LogLevel,
			"timestamp": false,
		},
		"dns":      dnsConfig,
		"inbounds": inbounds,
		"outbounds": []any{
			proxyOutbound,
			map[string]any{
				"type": "direct",
				"tag":  "direct",
			},
		},
		"route": routeSection,
	}

	raw, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(raw, '\n'), nil
}

func buildDirectConfigJSON(settings Settings) ([]byte, error) {
	disableIPv6 := settings.IPv6Mode == settingsIPv6ModeDisableIPv6
	local, err := parseDNSEndpoint(settings.LocalDNS, "local-dns")
	if err != nil {
		return nil, &settingsValidationError{Field: "local_dns", Message: "本机 DNS 格式无效，仅支持 IP[:端口] 或 udp://、tcp://、tls://、https:// 地址"}
	}
	servers := []map[string]any{local.singBoxServer(false)}
	defaultResolver := "local-dns"
	if local.hostIsDomain {
		servers = append(servers, map[string]any{
			"tag":         "bootstrap-dns",
			"type":        "udp",
			"server":      "223.5.5.5",
			"server_port": 53,
		})
		defaultResolver = "bootstrap-dns"
	}
	strategy := "ipv4_only"
	switch settings.IPv6Mode {
	case settingsIPv6ModePreferIPv4:
		strategy = "prefer_ipv4"
	case settingsIPv6ModePreferIPv6:
		strategy = "prefer_ipv6"
	}
	dnsConfig := map[string]any{
		"servers":  servers,
		"final":    "local-dns",
		"strategy": strategy,
	}
	inbounds := []map[string]any{
		buildTunInbound(settings),
	}
	if settings.MixedEnabled {
		inbounds = append(inbounds, buildMixedInbound(settings))
	}
	routeSection := map[string]any{
		"rules":                   baseRouteRules(settings),
		"auto_detect_interface":   true,
		"default_domain_resolver": defaultResolver,
		"final":                   "direct",
	}
	_ = disableIPv6
	cfg := map[string]any{
		"log": map[string]any{
			"level":     settings.LogLevel,
			"timestamp": false,
		},
		"dns":      dnsConfig,
		"inbounds": inbounds,
		"outbounds": []any{
			map[string]any{
				"type": "direct",
				"tag":  "direct",
			},
		},
		"route": routeSection,
	}
	raw, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(raw, '\n'), nil
}

func baseRouteRules(settings Settings) []map[string]any {
	rules := make([]map[string]any, 0, 3)
	if settings.SniffEnabled {
		rules = append(rules, map[string]any{"action": "sniff"})
	}
	rules = append(rules, map[string]any{"protocol": "dns", "action": "hijack-dns"})
	if settings.BypassLAN {
		rules = append(rules, map[string]any{"ip_is_private": true, "outbound": "direct"})
	}
	return rules
}

func buildTunInbound(settings Settings) map[string]any {
	addresses := []string{"172.19.0.1/30"}
	excludes := []string{
		"127.0.0.0/8",
		"169.254.0.0/16",
		"224.0.0.0/4",
		"255.255.255.255/32",
	}
	if settings.IPv6Mode != settingsIPv6ModeDisableIPv6 {
		addresses = append(addresses, "fdfe:dcba:9876::1/126")
		excludes = append(excludes, "::1/128", "fe80::/10", "ff00::/8")
	}
	return map[string]any{
		"type":                  "tun",
		"tag":                   "tun-in",
		"address":               addresses,
		"mtu":                   settings.MTU,
		"auto_route":            true,
		"strict_route":          false,
		"route_exclude_address": excludes,
	}
}

func buildMixedInbound(settings Settings) map[string]any {
	listen := "127.0.0.1"
	if settings.MixedAllowLAN {
		listen = "0.0.0.0"
	}
	return map[string]any{
		"type":        "mixed",
		"tag":         "mixed-in",
		"listen":      listen,
		"listen_port": settings.MixedPort,
	}
}

func applyRouteRuleAction(rule map[string]any, action string) {
	if action == RuleActionReject {
		rule["action"] = "reject"
		return
	}
	rule["outbound"] = action
}

func applyDNSRuleAction(rule map[string]any, action string) {
	switch action {
	case RuleActionReject:
		rule["action"] = "reject"
	case RuleActionDirect:
		rule["server"] = "local-dns"
	default:
		rule["server"] = "remote-dns"
	}
}
