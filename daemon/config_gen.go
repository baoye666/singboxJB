package main

import (
	"encoding/json"
	"errors"
)

// directDomainSuffixes 定义 rule 模式下走本地直连的纯境内后缀，避免误伤海外与测速站点。
var directDomainSuffixes = []string{
	".cn",
	".baidu.com",
	".bdstatic.com",
	".qq.com",
	".taobao.com",
	".tmall.com",
	".alicdn.com",
	".jd.com",
	".bilibili.com",
	".hdslb.com",
	".163.com",
	".126.com",
	".weibo.com",
	".zhihu.com",
	".douyin.com",
	".meituan.com",
	".xiaohongshu.com",
	".mihoyo.com",
}

// BuildConfigJSON 根据当前代理模式与选中节点生成合规的 sing-box 1.15 配置 JSON。
func BuildConfigJSON(mode string, node *Node) ([]byte, error) {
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
	if mode == ModeRule {
		dnsConfig["rules"] = []map[string]any{
			{"domain_suffix": directDomainSuffixes, "server": "local-dns"},
		}
		routeRules = append(routeRules, map[string]any{
			"domain_suffix": directDomainSuffixes,
			"outbound":      "direct",
		})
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
		"route": map[string]any{
			"rules":                   routeRules,
			"auto_detect_interface":   true,
			"default_domain_resolver": "local-dns",
			"final":                   "proxy",
		},
	}

	raw, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(raw, '\n'), nil
}
