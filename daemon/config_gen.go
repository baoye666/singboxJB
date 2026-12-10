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

// BuildConfigJSON 使用默认兜底规则生成配置（兼容无规则管理器的单测调用）。
func BuildConfigJSON(mode string, node *Node) ([]byte, error) {
	return BuildConfigJSONWithRules(mode, node, nil, nil)
}

// BuildConfigJSONWithRules 根据当前代理模式、选中节点以及用户配置的路由规则/Loyalsoldier .srs 规则集生成 sing-box 1.15 配置 JSON。
func BuildConfigJSONWithRules(mode string, node *Node, rules []RoutingRule, ruleMgr *RuleResourceManager) ([]byte, error) {
	switch mode {
	case ModeDirect:
		return []byte(DefaultConfigJSON), nil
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

	// remote-dns 采用 TCP 53 经代理查询，确保兼容不支持 UDP 转发的出站协议（如 HTTP、未开 UoT 的 Naive）。
	dnsConfig := map[string]any{
		"servers": []map[string]any{
			{
				"tag":    "local-dns",
				"type":   "udp",
				"server": "223.5.5.5",
			},
			{
				"tag":    "remote-dns",
				"type":   "tcp",
				"server": "8.8.8.8",
				"detour": "proxy",
			},
		},
		"final":    "remote-dns",
		"strategy": "ipv4_only",
	}

	routeRules := []map[string]any{
		{"action": "sniff"},
		{"protocol": "dns", "action": "hijack-dns"},
		{"ip_is_private": true, "outbound": "direct"},
	}

	var localRuleSets []map[string]any
	addedRuleSetTags := make(map[string]struct{})

	if mode == ModeRule {
		activeRules := rules
		if activeRules == nil {
			activeRules = DefaultRoutingRules()
		}
		var dnsRules []map[string]any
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

		// 若尚未下载 Loyalsoldier geosite .srs，注入轻量基础直连域名兜底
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

		if len(dnsRules) > 0 {
			dnsConfig["rules"] = dnsRules
		}
	}

	routeSection := map[string]any{
		"rules":                   routeRules,
		"auto_detect_interface":   true,
		"default_domain_resolver": "local-dns",
		"final":                   "proxy",
	}
	if len(localRuleSets) > 0 {
		routeSection["rule_set"] = localRuleSets
	}

	cfg := map[string]any{
		"log": map[string]any{
			"level":     "info",
			"timestamp": false,
		},
		"dns": dnsConfig,
		"inbounds": []map[string]any{
			{
				"type":         "tun",
				"tag":          "tun-in",
				"address":      []string{"172.19.0.1/30", "fdfe:dcba:9876::1/126"},
				"mtu":          1500,
				"auto_route":   true,
				"strict_route": false,
				"route_exclude_address": []string{
					"127.0.0.0/8",
					"169.254.0.0/16",
					"224.0.0.0/4",
					"255.255.255.255/32",
					"::1/128",
					"fe80::/10",
					"ff00::/8",
				},
			},
			{
				"type":        "mixed",
				"tag":         "mixed-in",
				"listen":      "127.0.0.1",
				"listen_port": 7890,
			},
		},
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
