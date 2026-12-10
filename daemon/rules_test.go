package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sagernet/sing-box"
	"github.com/sagernet/sing-box/common/srs"
	C "github.com/sagernet/sing-box/constant"
	"github.com/sagernet/sing-box/option"
	"github.com/sagernet/sing/common/json"
	"github.com/sagernet/sing/service"
)

func pbTag(fieldNum uint64, wireType uint8) []byte {
	var buf [binary.MaxVarintLen64]byte
	n := binary.PutUvarint(buf[:], (fieldNum<<3)|uint64(wireType))
	return buf[:n]
}

func pbVarint(fieldNum uint64, v uint64) []byte {
	var buf [binary.MaxVarintLen64]byte
	n := binary.PutUvarint(buf[:], v)
	return append(pbTag(fieldNum, 0), buf[:n]...)
}

func pbBytes(fieldNum uint64, data []byte) []byte {
	var lenBuf [binary.MaxVarintLen64]byte
	n := binary.PutUvarint(lenBuf[:], uint64(len(data)))
	out := append(pbTag(fieldNum, 2), lenBuf[:n]...)
	return append(out, data...)
}

type testProtoDomain struct {
	typ   uint64
	value string
	attrs []string
}

func encodeTestGeoSiteDat(entries map[string][]testProtoDomain) []byte {
	var list bytes.Buffer
	for code, domains := range entries {
		var entry bytes.Buffer
		entry.Write(pbBytes(1, []byte(code)))
		for _, d := range domains {
			var dom bytes.Buffer
			if d.typ != 0 {
				dom.Write(pbVarint(1, d.typ))
			}
			dom.Write(pbBytes(2, []byte(d.value)))
			for _, attr := range d.attrs {
				ab := pbBytes(1, []byte(attr))
				dom.Write(pbBytes(3, ab))
			}
			entry.Write(pbBytes(2, dom.Bytes()))
		}
		list.Write(pbBytes(1, entry.Bytes()))
	}
	return list.Bytes()
}

func encodeTestGeoIPDat(entries map[string][]string) []byte {
	var list bytes.Buffer
	for code, cidrs := range entries {
		var entry bytes.Buffer
		entry.Write(pbBytes(1, []byte(code)))
		for _, c := range cidrs {
			p := netip.MustParsePrefix(c)
			var cidrBuf bytes.Buffer
			cidrBuf.Write(pbBytes(1, p.Addr().AsSlice()))
			cidrBuf.Write(pbVarint(2, uint64(p.Bits())))
			entry.Write(pbBytes(2, cidrBuf.Bytes()))
		}
		list.Write(pbBytes(1, entry.Bytes()))
	}
	return list.Bytes()
}

func TestDefaultRoutingRulesHaveAdsEnabled(t *testing.T) {
	defaults := DefaultRoutingRules()
	foundAds := false
	foundCN := false
	foundGeoIPCN := false
	for _, r := range defaults {
		if r.MatchType == RuleMatchGeosite && r.Value == "category-ads-all" {
			foundAds = true
			if !r.Enabled || r.Action != RuleActionReject {
				t.Fatalf("expected ads blocking enabled with reject action, got %+v", r)
			}
		}
		if r.MatchType == RuleMatchGeosite && r.Value == "cn" && r.Enabled && r.Action == RuleActionDirect {
			foundCN = true
		}
		if r.MatchType == RuleMatchGeoIP && r.Value == "cn" && r.Enabled && r.Action == RuleActionDirect {
			foundGeoIPCN = true
		}
	}
	if !foundAds || !foundCN || !foundGeoIPCN {
		t.Fatalf("missing required default rules: ads=%v cn=%v geoip_cn=%v", foundAds, foundCN, foundGeoIPCN)
	}

	presets := CommonRulePresets()
	appleIdx, appleCNIdx := -1, -1
	for i, p := range presets {
		if p.MatchType == RuleMatchGeosite && p.Value == "apple" && p.Action == RuleActionDirect {
			appleIdx = i
		}
		if p.MatchType == RuleMatchGeosite && p.Value == "apple-cn" {
			appleCNIdx = i
		}
	}
	if appleIdx < 0 || appleCNIdx < 0 || appleIdx >= appleCNIdx {
		t.Fatalf("expected geosite:apple preset before geosite:apple-cn, got apple=%d apple-cn=%d", appleIdx, appleCNIdx)
	}
}

func TestCompileLoyalsoldierDatToSRSAndBuildConfig(t *testing.T) {
	geositeDat := encodeTestGeoSiteDat(map[string][]testProtoDomain{
		"CATEGORY-ADS-ALL": {
			{typ: 2, value: "doubleclick.net"},
			{typ: 3, value: "ads.example.com"},
		},
		"PRIVATE": {
			{typ: 2, value: "localhost"},
		},
		"GEOLOCATION-!CN": {
			{typ: 2, value: "google.com"},
			{typ: 0, value: "openai"},
		},
		"CN": {
			{typ: 2, value: "baidu.com"},
			{typ: 2, value: "qq.com"},
		},
		"GOOGLE": {
			{typ: 2, value: "google.cn", attrs: []string{"cn"}},
			{typ: 2, value: "google.com"},
		},
	})
	geoipDat := encodeTestGeoIPDat(map[string][]string{
		"PRIVATE": {"127.0.0.0/8", "192.168.0.0/16"},
		"CN":      {"1.2.3.0/24", "223.5.5.0/24"},
	})

	// 1. 验证属性过滤与 SRS 解析
	compiledGS, err := CompileGeositeDatToSRS(geositeDat, []string{"category-ads-all", "cn", "google@cn"})
	if err != nil {
		t.Fatalf("CompileGeositeDatToSRS failed: %v", err)
	}
	adsCompat, err := srs.Read(bytes.NewReader(compiledGS["category-ads-all"]), true)
	if err != nil {
		t.Fatalf("srs.Read ads failed: %v", err)
	}
	if len(adsCompat.Options.Rules) != 1 || len(adsCompat.Options.Rules[0].DefaultOptions.DomainSuffix) == 0 {
		t.Fatalf("unexpected ads SRS rule content: %+v", adsCompat.Options.Rules)
	}
	googleCNCompat, err := srs.Read(bytes.NewReader(compiledGS["google@cn"]), true)
	if err != nil {
		t.Fatalf("srs.Read google@cn failed: %v", err)
	}
	if len(googleCNCompat.Options.Rules[0].DefaultOptions.DomainSuffix) != 1 ||
		googleCNCompat.Options.Rules[0].DefaultOptions.DomainSuffix[0] != "google.cn" {
		t.Fatalf("expected google@cn attribute filter to match only google.cn, got %+v", googleCNCompat.Options.Rules[0].DefaultOptions)
	}

	// 2. 通过模拟 Loyalsoldier 镜像服务器测试完整 UpdateFromRemote 流程
	cnGeoIPSRS, err := CompileGeoIPDatToSRS(geoipDat, []string{"cn"})
	if err != nil {
		t.Fatalf("CompileGeoIPDatToSRS failed: %v", err)
	}
	privGeoIPSRS, err := CompileGeoIPDatToSRS(geoipDat, []string{"private"})
	if err != nil {
		t.Fatalf("CompileGeoIPDatToSRS private failed: %v", err)
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/geosite.dat":
			_, _ = w.Write(geositeDat)
		case "/geoip.dat":
			_, _ = w.Write(geoipDat)
		case "/srs/cn.srs":
			_, _ = w.Write(cnGeoIPSRS["cn"])
		case "/srs/private.srs":
			_, _ = w.Write(privGeoIPSRS["private"])
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	origGS := geositeDatMirrors
	origGI := geoipDatMirrors
	origGISRS := geoipSRSMirrorTemplates
	defer func() {
		geositeDatMirrors = origGS
		geoipDatMirrors = origGI
		geoipSRSMirrorTemplates = origGISRS
	}()
	geositeDatMirrors = []string{srv.URL + "/geosite.dat"}
	geoipDatMirrors = []string{srv.URL + "/geoip.dat"}
	geoipSRSMirrorTemplates = []string{srv.URL + "/srs/%s.srs"}

	tmp := t.TempDir()
	logs, _ := NewLogStore(filepath.Join(tmp, "test.log"))
	defer logs.Close()

	mgr, err := NewRuleResourceManager(tmp, logs)
	if err != nil {
		t.Fatalf("NewRuleResourceManager failed: %v", err)
	}
	rules := append(DefaultRoutingRules(), RoutingRule{
		ID:        "custom_1",
		Enabled:   true,
		MatchType: RuleMatchDomainSuffix,
		Value:     ".mycorp.internal,custom.example.com",
		Action:    RuleActionDirect,
		Note:      "自定义后缀",
	}, RoutingRule{
		ID:        "custom_2",
		Enabled:   true,
		MatchType: RuleMatchIPCIDR,
		Value:     "1.1.1.1",
		Action:    RuleActionProxy,
	})
	normalized := make([]RoutingRule, 0, len(rules))
	for _, r := range rules {
		nr, valErr := ValidateAndNormalizeRoutingRule(r)
		if valErr != nil {
			t.Fatalf("ValidateAndNormalizeRoutingRule failed: %v", valErr)
		}
		normalized = append(normalized, nr)
	}

	st, err := mgr.UpdateFromRemote(context.Background(), normalized, false)
	if err != nil {
		t.Fatalf("UpdateFromRemote failed: %v", err)
	}
	if !st.Ready || len(st.MissingSets) != 0 || len(st.CompiledSets) < 6 {
		t.Fatalf("expected all rule sets ready, got: %+v", st)
	}

	// 3. 验证生成的 sing-box 1.15 配置（含 local rule_set + 自定义规则）可直接被 sing-box 解析并构建实例
	nodes, err := ParseImportContent("vless://11111111-1111-1111-1111-111111111111@vless.example.com:443?security=tls&sni=vless.example.com#Node1")
	if err != nil {
		t.Fatalf("ParseImportContent failed: %v", err)
	}
	cfgJSON, err := BuildConfigJSONWithRules(ModeRule, &nodes[0], normalized, mgr)
	if err != nil {
		t.Fatalf("BuildConfigJSONWithRules failed: %v", err)
	}
	cfgStr := string(cfgJSON)
	for _, expected := range []string{`"geosite-category-ads-all"`, `"geosite-cn"`, `"geoip-cn"`, `"mycorp.internal"`, `"1.1.1.1/32"`, `"action": "reject"`} {
		if !strings.Contains(cfgStr, expected) {
			t.Fatalf("expected %s in generated config:\n%s", expected, cfgStr)
		}
	}

	boxCtx := service.ExtendContext(newBoxContext())
	opts, err := json.UnmarshalExtendedContext[option.Options](boxCtx, cfgJSON)
	if err != nil {
		t.Fatalf("UnmarshalExtendedContext failed: %v\n%s", err, cfgStr)
	}
	// 替换为 mixed-only inbound 验证 box.New 能真实加载本地 .srs 规则集
	opts.Inbounds = []option.Inbound{{
		Type: C.TypeMixed,
		Tag:  "mixed-in",
		Options: &option.HTTPMixedInboundOptions{
			ListenOptions: option.ListenOptions{
				ListenPort: 0,
			},
		},
	}}
	instance, err := box.New(box.Options{
		Context: boxCtx,
		Options: opts,
	})
	if err != nil {
		t.Fatalf("box.New with compiled Loyalsoldier .srs failed: %v", err)
	}
	if err := instance.Start(); err != nil {
		t.Fatalf("box.Start with compiled Loyalsoldier .srs failed: %v", err)
	}
	_ = instance.Close()
}
