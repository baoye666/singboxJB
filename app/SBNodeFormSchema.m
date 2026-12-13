#import "SBNodeFormSchema.h"

@interface SBNodeFormSchema ()
+ (NSArray<SBNodeFormProtocol *> *)buildProtocols;
@end

static SBNodeFormOption *Opt(NSString *title, NSString *value) {
	return [SBNodeFormOption optionWithTitle:title value:value];
}

static BOOL (^Visible(NSString *key, NSArray *allowed))(NSDictionary<NSString *, id> *) {
	return ^BOOL(NSDictionary<NSString *, id> *values) {
		id value = values[key];
		if (value == nil) {
			value = @"";
		}
		return [allowed containsObject:value];
	};
}

static SBNodeFormSection *TransportSection(void) {
	SBNodeFormField *type = [SBNodeFormField selectFieldWithKey:@"transport_type"
	                                                      title:@"传输方式"
	                                                    options:@[Opt(@"TCP（默认）", @"tcp"),
	                                                              Opt(@"WebSocket", @"ws"),
	                                                              Opt(@"gRPC", @"grpc"),
	                                                              Opt(@"HTTP/2", @"http"),
	                                                              Opt(@"HTTPUpgrade", @"httpupgrade")]
	                                                 defaultVal:@"tcp"];
	SBNodeFormField *path = [SBNodeFormField textFieldWithKey:@"transport_path"
	                                                    title:@"路径"
	                                              placeholder:@"/"
	                                               defaultVal:@"/"
	                                                 required:NO];
	path.visibleWhen = Visible(@"transport_type", @[@"ws", @"http", @"httpupgrade"]);
	SBNodeFormField *host = [SBNodeFormField textFieldWithKey:@"transport_host"
	                                                    title:@"Host"
	                                              placeholder:@"可留空，多个用逗号分隔"
	                                               defaultVal:@""
	                                                 required:NO];
	host.visibleWhen = Visible(@"transport_type", @[@"ws", @"http", @"httpupgrade"]);
	SBNodeFormField *service = [SBNodeFormField textFieldWithKey:@"transport_service_name"
	                                                       title:@"Service Name"
	                                                 placeholder:@"gRPC 服务名"
	                                                  defaultVal:@""
	                                                    required:NO];
	service.visibleWhen = Visible(@"transport_type", @[@"grpc"]);
	SBNodeFormField *early = [SBNodeFormField numberFieldWithKey:@"transport_early_data"
	                                                       title:@"Early Data"
	                                                 placeholder:@"0"
	                                                  defaultVal:@0
	                                                    required:NO];
	early.visibleWhen = Visible(@"transport_type", @[@"ws"]);
	SBNodeFormField *earlyHeader = [SBNodeFormField textFieldWithKey:@"transport_early_data_header"
	                                                           title:@"Early Data Header"
	                                                     placeholder:@"Sec-WebSocket-Protocol"
	                                                      defaultVal:@"Sec-WebSocket-Protocol"
	                                                        required:NO];
	earlyHeader.visibleWhen = Visible(@"transport_type", @[@"ws"]);
	return [SBNodeFormSection sectionWithTitle:@"传输层"
	                                    footer:@"TCP 不生成 transport；WebSocket 的 Host 可留空。"
	                                    fields:@[type, path, host, service, early, earlyHeader]];
}

static SBNodeFormSection *TLSModeSection(NSString *defaultMode, BOOL allowReality) {
	NSMutableArray<SBNodeFormOption *> *modes = [NSMutableArray arrayWithArray:@[Opt(@"无（none）", @"none"), Opt(@"TLS", @"tls")]];
	if (allowReality) {
		[modes addObject:Opt(@"Reality", @"reality")];
	}
	SBNodeFormField *mode = [SBNodeFormField selectFieldWithKey:@"tls_mode"
	                                                     title:@"TLS 模式"
	                                                   options:modes
	                                                defaultVal:defaultMode];
	NSArray *tlsModes = allowReality ? @[@"tls", @"reality"] : @[@"tls"];

	SBNodeFormField *sni = [SBNodeFormField textFieldWithKey:@"tls_sni"
	                                                   title:@"SNI / 服务器名"
	                                             placeholder:allowReality ? @"Reality 必填" : @"可留空"
	                                              defaultVal:@""
	                                                required:NO];
	sni.visibleWhen = Visible(@"tls_mode", tlsModes);

	SBNodeFormField *insecure = [SBNodeFormField toggleFieldWithKey:@"tls_insecure"
	                                                          title:@"允许不安全证书"
	                                                     defaultVal:NO];
	insecure.visibleWhen = Visible(@"tls_mode", @[@"tls"]);

	SBNodeFormField *alpn = [SBNodeFormField textFieldWithKey:@"tls_alpn"
	                                                    title:@"ALPN"
	                                              placeholder:@"h2,http/1.1"
	                                               defaultVal:@""
	                                                 required:NO];
	alpn.visibleWhen = Visible(@"tls_mode", tlsModes);

	SBNodeFormField *fingerprint = [SBNodeFormField selectFieldWithKey:@"tls_fingerprint"
	                                                             title:@"uTLS 指纹"
	                                                           options:@[Opt(@"默认（Reality 自动 chrome）", @""),
	                                                                     Opt(@"chrome", @"chrome"),
	                                                                     Opt(@"firefox", @"firefox"),
	                                                                     Opt(@"safari", @"safari"),
	                                                                     Opt(@"ios", @"ios"),
	                                                                     Opt(@"android", @"android"),
	                                                                     Opt(@"edge", @"edge"),
	                                                                     Opt(@"360", @"360"),
	                                                                     Opt(@"qq", @"qq"),
	                                                                     Opt(@"random", @"random"),
	                                                                     Opt(@"randomized", @"randomized")]
	                                                        defaultVal:@""];
	fingerprint.visibleWhen = Visible(@"tls_mode", tlsModes);

	SBNodeFormField *publicKey = [SBNodeFormField textFieldWithKey:@"tls_reality_public_key"
	                                                        title:@"Reality 公钥"
	                                                  placeholder:@"Base64 公钥"
	                                                   defaultVal:@""
	                                                     required:YES];
	publicKey.visibleWhen = Visible(@"tls_mode", @[@"reality"]);

	SBNodeFormField *shortID = [SBNodeFormField textFieldWithKey:@"tls_reality_short_id"
	                                                       title:@"Reality Short ID"
	                                                 placeholder:@"可选，十六进制"
	                                                  defaultVal:@""
	                                                    required:NO];
	shortID.visibleWhen = Visible(@"tls_mode", @[@"reality"]);

	NSString *footer = allowReality
		? @"Reality 必须填写公钥与 SNI；未选择指纹时后端会自动使用 chrome。"
		: @"TLS 关闭时不会生成 tls 配置。";
	return [SBNodeFormSection sectionWithTitle:@"TLS"
	                                    footer:footer
	                                    fields:@[mode, sni, insecure, alpn, fingerprint, publicKey, shortID]];
}

static SBNodeFormSection *FixedTLSSection(BOOL includeFingerprint, BOOL includeInsecure, BOOL includeALPN) {
	NSMutableArray<SBNodeFormField *> *fields = [NSMutableArray array];
	SBNodeFormField *sni = [SBNodeFormField textFieldWithKey:@"tls_sni"
	                                                   title:@"SNI / 服务器名"
	                                             placeholder:@"可留空"
	                                              defaultVal:@""
	                                                required:NO];
	[fields addObject:sni];
	if (includeInsecure) {
		[fields addObject:[SBNodeFormField toggleFieldWithKey:@"tls_insecure" title:@"允许不安全证书" defaultVal:NO]];
	}
	if (includeALPN) {
		[fields addObject:[SBNodeFormField textFieldWithKey:@"tls_alpn"
		                                             title:@"ALPN"
		                                       placeholder:@"h2,http/1.1"
		                                        defaultVal:@""
		                                          required:NO]];
	}
	if (includeFingerprint) {
		[fields addObject:[SBNodeFormField selectFieldWithKey:@"tls_fingerprint"
		                                                title:@"uTLS 指纹"
		                                              options:@[Opt(@"默认", @""),
		                                                        Opt(@"chrome", @"chrome"),
		                                                        Opt(@"firefox", @"firefox"),
		                                                        Opt(@"safari", @"safari"),
		                                                        Opt(@"ios", @"ios"),
		                                                        Opt(@"android", @"android"),
		                                                        Opt(@"edge", @"edge"),
		                                                        Opt(@"360", @"360"),
		                                                        Opt(@"qq", @"qq"),
		                                                        Opt(@"random", @"random"),
		                                                        Opt(@"randomized", @"randomized")]
		                                           defaultVal:@""]];
	}
	return [SBNodeFormSection sectionWithTitle:@"TLS"
	                                    footer:@"该协议固定启用 TLS，无法关闭。"
	                                    fields:fields];
}

static SBNodeFormSection *MuxSection(NSString *footer) {
	SBNodeFormField *enabled = [SBNodeFormField toggleFieldWithKey:@"mux_enabled" title:@"启用多路复用（Mux）" defaultVal:NO];
	SBNodeFormField *protocol = [SBNodeFormField selectFieldWithKey:@"mux_protocol"
	                                                          title:@"Mux 协议"
	                                                        options:@[Opt(@"h2mux", @"h2mux"),
	                                                                  Opt(@"smux", @"smux"),
	                                                                  Opt(@"yamux", @"yamux")]
	                                                     defaultVal:@"h2mux"];
	protocol.visibleWhen = Visible(@"mux_enabled", @[@YES]);
	SBNodeFormField *maxConn = [SBNodeFormField numberFieldWithKey:@"mux_max_connections"
	                                                         title:@"最大连接数"
	                                                   placeholder:@"8"
	                                                    defaultVal:@8
	                                                      required:NO];
	maxConn.visibleWhen = Visible(@"mux_enabled", @[@YES]);
	SBNodeFormField *padding = [SBNodeFormField toggleFieldWithKey:@"mux_padding" title:@"Padding" defaultVal:YES];
	padding.visibleWhen = Visible(@"mux_enabled", @[@YES]);
	SBNodeFormField *brutal = [SBNodeFormField toggleFieldWithKey:@"mux_brutal_enabled" title:@"Brutal 拥塞控制" defaultVal:NO];
	brutal.visibleWhen = Visible(@"mux_enabled", @[@YES]);
	SBNodeFormField *up = [SBNodeFormField numberFieldWithKey:@"mux_brutal_up"
	                                                     title:@"Brutal 上行 Mbps"
	                                               placeholder:@"必填"
	                                                defaultVal:@""
	                                                  required:YES];
	up.visibleWhen = Visible(@"mux_brutal_enabled", @[@YES]);
	SBNodeFormField *down = [SBNodeFormField numberFieldWithKey:@"mux_brutal_down"
	                                                       title:@"Brutal 下行 Mbps"
	                                                 placeholder:@"必填"
	                                                  defaultVal:@""
	                                                    required:YES];
	down.visibleWhen = Visible(@"mux_brutal_enabled", @[@YES]);
	SBNodeFormSection *section = [SBNodeFormSection sectionWithTitle:@"多路复用"
	                                                          footer:footer
	                                                          fields:@[enabled, protocol, maxConn, padding, brutal, up, down]];
	return section;
}

static SBNodeFormSection *HTTPTLSSection(void) {
	SBNodeFormField *mode = [SBNodeFormField selectFieldWithKey:@"tls_mode"
	                                                     title:@"TLS 模式"
	                                                   options:@[Opt(@"无（none）", @"none"), Opt(@"TLS", @"tls")]
	                                                defaultVal:@"none"];
	SBNodeFormField *sni = [SBNodeFormField textFieldWithKey:@"tls_sni"
	                                                   title:@"SNI / 服务器名"
	                                             placeholder:@"可留空"
	                                              defaultVal:@""
	                                                required:NO];
	sni.visibleWhen = Visible(@"tls_mode", @[@"tls"]);
	SBNodeFormField *insecure = [SBNodeFormField toggleFieldWithKey:@"tls_insecure"
	                                                          title:@"允许不安全证书"
	                                                     defaultVal:NO];
	insecure.visibleWhen = Visible(@"tls_mode", @[@"tls"]);
	return [SBNodeFormSection sectionWithTitle:@"TLS"
	                                    footer:@"HTTP 代理不支持 ALPN、uTLS 指纹与 Reality。"
	                                    fields:@[mode, sni, insecure]];
}

static SBNodeFormProtocol *Proto(NSString *type, NSString *title, NSString *subtitle, NSInteger port, BOOL common, NSArray<SBNodeFormSection *> *sections) {
	SBNodeFormProtocol *p = [[SBNodeFormProtocol alloc] init];
	p.type = type;
	p.title = title;
	p.subtitle = subtitle;
	p.defaultPort = port;
	p.common = common;
	p.sections = sections;
	return p;
}

@implementation SBNodeFormSchema

+ (NSArray<SBNodeFormProtocol *> *)allProtocols {
	static NSArray<SBNodeFormProtocol *> *protocols;
	static dispatch_once_t onceToken;
	dispatch_once(&onceToken, ^{
		protocols = [self buildProtocols];
	});
	return protocols;
}

+ (NSArray<SBNodeFormProtocol *> *)buildProtocols {
	SBNodeFormSection *vlessBasic = [SBNodeFormSection sectionWithTitle:@"VLESS"
	                                                             footer:@"xtls-rprx-vision 只能配合 TLS/Reality 与 TCP 使用。"
	                                                             fields:@[
		[SBNodeFormField textFieldWithKey:@"uuid" title:@"UUID" placeholder:@"xxxxxxxx-xxxx-xxxx-xxxx-xxxxxxxxxxxx" defaultVal:@"" required:YES],
		[SBNodeFormField selectFieldWithKey:@"flow" title:@"Flow" options:@[Opt(@"无", @""), Opt(@"xtls-rprx-vision", @"xtls-rprx-vision")] defaultVal:@""],
		[SBNodeFormField selectFieldWithKey:@"packet_encoding" title:@"Packet Encoding" options:@[Opt(@"无", @""), Opt(@"xudp", @"xudp"), Opt(@"packetaddr", @"packetaddr")] defaultVal:@""],
	]];
	SBNodeFormProtocol *vless = Proto(@"vless", @"VLESS", @"轻量级 VMess 后继协议，支持 Reality", 443, YES,
		@[vlessBasic, TransportSection(), TLSModeSection(@"none", YES), MuxSection(@"Mux 由客户端与服务器同时支持时才能启用。")]);

	SBNodeFormSection *vmessBasic = [SBNodeFormSection sectionWithTitle:@"VMess"
	                                                             footer:@"Alter ID 通常为 0；AEAD 服务端建议使用 auto。"
	                                                             fields:@[
		[SBNodeFormField textFieldWithKey:@"uuid" title:@"UUID" placeholder:@"xxxxxxxx-xxxx-xxxx-xxxx-xxxxxxxxxxxx" defaultVal:@"" required:YES],
		[SBNodeFormField selectFieldWithKey:@"security" title:@"加密方式" options:@[Opt(@"auto", @"auto"), Opt(@"none", @"none"), Opt(@"zero", @"zero"), Opt(@"aes-128-cfb", @"aes-128-cfb"), Opt(@"aes-128-gcm", @"aes-128-gcm"), Opt(@"chacha20-poly1305", @"chacha20-poly1305")] defaultVal:@"auto"],
		[SBNodeFormField numberFieldWithKey:@"alter_id" title:@"Alter ID" placeholder:@"0" defaultVal:@0 required:NO],
	]];
	SBNodeFormProtocol *vmess = Proto(@"vmess", @"VMess", @"传统 V2Ray 协议，支持 WS/gRPC", 443, YES,
		@[vmessBasic, TransportSection(), TLSModeSection(@"none", NO), MuxSection(@"Mux 由客户端与服务器同时支持时才能启用。")]);

	SBNodeFormSection *trojanBasic = [SBNodeFormSection sectionWithTitle:@"Trojan"
	                                                              footer:@"Trojan 默认启用 TLS。"
	                                                              fields:@[
		[SBNodeFormField secretFieldWithKey:@"password" title:@"密码" placeholder:@"连接密码" required:YES],
	]];
	SBNodeFormProtocol *trojan = Proto(@"trojan", @"Trojan", @"伪装为 HTTPS 的经典协议，支持 Reality", 443, YES,
		@[trojanBasic, TransportSection(), TLSModeSection(@"tls", YES), MuxSection(@"Mux 由客户端与服务器同时支持时才能启用。")]);

	SBNodeFormSection *ssBasic = [SBNodeFormSection sectionWithTitle:@"Shadowsocks"
	                                                          footer:@"插件参数会原样传给 sing-box；custom 用于填写其他插件名。"
	                                                          fields:@[
		[SBNodeFormField selectFieldWithKey:@"method" title:@"加密方法" options:@[Opt(@"aes-256-gcm", @"aes-256-gcm"), Opt(@"aes-128-gcm", @"aes-128-gcm"), Opt(@"aes-192-gcm", @"aes-192-gcm"), Opt(@"chacha20-ietf-poly1305", @"chacha20-ietf-poly1305"), Opt(@"xchacha20-ietf-poly1305", @"xchacha20-ietf-poly1305"), Opt(@"2022-blake3-aes-128-gcm", @"2022-blake3-aes-128-gcm"), Opt(@"2022-blake3-aes-256-gcm", @"2022-blake3-aes-256-gcm"), Opt(@"2022-blake3-chacha20-poly1305", @"2022-blake3-chacha20-poly1305"), Opt(@"aes-128-ctr", @"aes-128-ctr"), Opt(@"aes-192-ctr", @"aes-192-ctr"), Opt(@"aes-256-ctr", @"aes-256-ctr"), Opt(@"aes-128-cfb", @"aes-128-cfb"), Opt(@"aes-192-cfb", @"aes-192-cfb"), Opt(@"aes-256-cfb", @"aes-256-cfb"), Opt(@"rc4-md5", @"rc4-md5"), Opt(@"chacha20-ietf", @"chacha20-ietf"), Opt(@"xchacha20", @"xchacha20"), Opt(@"none", @"none")] defaultVal:@"aes-256-gcm"],
		[SBNodeFormField secretFieldWithKey:@"password" title:@"密码" placeholder:@"连接密码" required:YES],
		[SBNodeFormField selectFieldWithKey:@"plugin" title:@"插件" options:@[Opt(@"无", @"none"), Opt(@"obfs-local", @"obfs-local"), Opt(@"v2ray-plugin", @"v2ray-plugin"), Opt(@"custom", @"custom")] defaultVal:@"none"],
	]];
	SBNodeFormField *custom = [SBNodeFormField textFieldWithKey:@"plugin_custom" title:@"自定义插件名" placeholder:@"插件可执行名" defaultVal:@"" required:YES];
	custom.visibleWhen = Visible(@"plugin", @[@"custom"]);
	SBNodeFormField *opts = [SBNodeFormField textFieldWithKey:@"plugin_opts" title:@"插件参数" placeholder:@"obfs=tls;obfs-host=..." defaultVal:@"" required:NO];
	opts.visibleWhen = ^BOOL(NSDictionary<NSString *, id> *values) {
		NSString *plugin = [values[@"plugin"] isKindOfClass:[NSString class]] ? values[@"plugin"] : @"";
		return plugin.length > 0 && ![plugin isEqualToString:@"none"];
	};
	SBNodeFormSection *ssPlugin = [SBNodeFormSection sectionWithTitle:@"插件" footer:nil fields:@[custom, opts]];
	SBNodeFormProtocol *ss = Proto(@"shadowsocks", @"Shadowsocks", @"经典加密代理，支持 SIP003 插件", 8388, YES,
		@[ssBasic, ssPlugin, MuxSection(@"Shadowsocks 可启用 Mux。")]);

	SBNodeFormSection *hy2Basic = [SBNodeFormSection sectionWithTitle:@"Hysteria2"
	                                                           footer:@"端口跳跃可填 443,10000-20000；同时填写 server_port 时后端会一并保留。"
	                                                           fields:@[
		[SBNodeFormField secretFieldWithKey:@"password" title:@"密码" placeholder:@"认证密码" required:YES],
		[SBNodeFormField numberFieldWithKey:@"up_mbps" title:@"上行带宽 Mbps" placeholder:@"可留空" defaultVal:@"" required:NO],
		[SBNodeFormField numberFieldWithKey:@"down_mbps" title:@"下行带宽 Mbps" placeholder:@"可留空" defaultVal:@"" required:NO],
		[SBNodeFormField selectFieldWithKey:@"obfs_type" title:@"Obfs" options:@[Opt(@"无", @"none"), Opt(@"salamander", @"salamander")] defaultVal:@"none"],
		[SBNodeFormField textFieldWithKey:@"server_ports" title:@"端口跳跃" placeholder:@"443,10000-20000" defaultVal:@"" required:NO],
		[SBNodeFormField textFieldWithKey:@"hop_interval" title:@"跳跃间隔" placeholder:@"30s" defaultVal:@"" required:NO],
	]];
	SBNodeFormField *obfsPassword = [SBNodeFormField secretFieldWithKey:@"obfs_password" title:@"Obfs 密码" placeholder:@"salamander 密码" required:YES];
	obfsPassword.visibleWhen = Visible(@"obfs_type", @[@"salamander"]);
	SBNodeFormSection *hy2Obfs = [SBNodeFormSection sectionWithTitle:@"混淆" footer:nil fields:@[obfsPassword]];
	SBNodeFormProtocol *hy2 = Proto(@"hysteria2", @"Hysteria2", @"基于 QUIC 的高速协议，抗丢包", 443, YES,
		@[hy2Basic, hy2Obfs, FixedTLSSection(YES, YES, YES)]);

	SBNodeFormSection *tuicBasic = [SBNodeFormSection sectionWithTitle:@"TUIC"
	                                                            footer:@"UDP 转发模式 native 兼容性更好，quic 延迟更低。"
	                                                            fields:@[
		[SBNodeFormField textFieldWithKey:@"uuid" title:@"UUID" placeholder:@"xxxxxxxx-xxxx-xxxx-xxxx-xxxxxxxxxxxx" defaultVal:@"" required:YES],
		[SBNodeFormField secretFieldWithKey:@"password" title:@"密码" placeholder:@"认证密码" required:YES],
		[SBNodeFormField selectFieldWithKey:@"congestion_control" title:@"拥塞控制" options:@[Opt(@"bbr", @"bbr"), Opt(@"cubic", @"cubic"), Opt(@"new_reno", @"new_reno")] defaultVal:@"bbr"],
		[SBNodeFormField selectFieldWithKey:@"udp_relay_mode" title:@"UDP 转发模式" options:@[Opt(@"native", @"native"), Opt(@"quic", @"quic")] defaultVal:@"native"],
		[SBNodeFormField toggleFieldWithKey:@"zero_rtt_handshake" title:@"0-RTT 握手" defaultVal:NO],
	]];
	SBNodeFormProtocol *tuic = Proto(@"tuic", @"TUIC", @"基于 QUIC 的低延迟协议", 443, YES,
		@[tuicBasic, FixedTLSSection(YES, YES, YES)]);

	SBNodeFormSection *naiveBasic = [SBNodeFormSection sectionWithTitle:@"Naive"
	                                                             footer:@"Naive 不支持 tls.insecure、ALPN 与 uTLS。HTTP/2 与 HTTP/3 由 QUIC 开关决定。"
	                                                             fields:@[
		[SBNodeFormField textFieldWithKey:@"username" title:@"用户名" placeholder:@"可留空" defaultVal:@"" required:NO],
		[SBNodeFormField secretFieldWithKey:@"password" title:@"密码" placeholder:@"可留空" required:NO],
		[SBNodeFormField toggleFieldWithKey:@"quic" title:@"使用 QUIC（HTTP/3）" defaultVal:NO],
		[SBNodeFormField numberFieldWithKey:@"insecure_concurrency" title:@"并发流上限" placeholder:@"可留空" defaultVal:@"" required:NO],
		[SBNodeFormField toggleFieldWithKey:@"udp_over_tcp" title:@"UDP over TCP" defaultVal:NO],
		[SBNodeFormField multilineFieldWithKey:@"extra_headers" title:@"额外请求头" placeholder:@"每行一个，如：\nUser-Agent: Mozilla/5.0"],
	]];
	SBNodeFormField *naiveCC = [SBNodeFormField selectFieldWithKey:@"quic_congestion_control" title:@"QUIC 拥塞控制" options:@[Opt(@"bbr", @"bbr"), Opt(@"bbr2", @"bbr2"), Opt(@"cubic", @"cubic"), Opt(@"reno", @"reno")] defaultVal:@"bbr"];
	naiveCC.visibleWhen = Visible(@"quic", @[@YES]);
	SBNodeFormSection *naiveQuic = [SBNodeFormSection sectionWithTitle:@"QUIC 选项" footer:nil fields:@[naiveCC]];
	SBNodeFormSection *naiveTLS = [SBNodeFormSection sectionWithTitle:@"TLS"
	                                                           footer:@"Naive 固定启用 TLS，仅支持自定义 SNI。"
	                                                           fields:@[[SBNodeFormField textFieldWithKey:@"tls_sni" title:@"SNI / 服务器名" placeholder:@"可留空" defaultVal:@"" required:NO]]];
	SBNodeFormProtocol *naive = Proto(@"naive", @"Naive", @"基于 HTTP/2 / HTTP/3 的代理", 443, NO,
		@[naiveBasic, naiveQuic, naiveTLS]);

	SBNodeFormSection *anytlsBasic = [SBNodeFormSection sectionWithTitle:@"AnyTLS"
	                                                              footer:@"AnyTLS 固定启用 TLS。"
	                                                              fields:@[
		[SBNodeFormField secretFieldWithKey:@"password" title:@"密码" placeholder:@"认证密码" required:YES],
	]];
	SBNodeFormProtocol *anytls = Proto(@"anytls", @"AnyTLS", @"抗主动探测的 TLS 代理", 443, NO,
		@[anytlsBasic, FixedTLSSection(YES, YES, YES)]);

	SBNodeFormSection *socksBasic = [SBNodeFormSection sectionWithTitle:@"SOCKS5"
	                                                             footer:@"SOCKS5 无认证时安全性取决于服务器；请勿在不可信网络暴露。"
	                                                             fields:@[
		[SBNodeFormField textFieldWithKey:@"username" title:@"用户名" placeholder:@"可留空" defaultVal:@"" required:NO],
		[SBNodeFormField secretFieldWithKey:@"password" title:@"密码" placeholder:@"可留空" required:NO],
		[SBNodeFormField infoFieldWithText:@"版本固定为 SOCKS5。"],
	]];
	SBNodeFormProtocol *socks = Proto(@"socks", @"SOCKS5", @"通用 SOCKS5 代理", 1080, NO, @[socksBasic]);

	SBNodeFormSection *httpBasic = [SBNodeFormSection sectionWithTitle:@"HTTP"
	                                                            footer:@"HTTP 代理默认明文；开启 TLS 后为 HTTPS 代理。"
	                                                            fields:@[
		[SBNodeFormField textFieldWithKey:@"username" title:@"用户名" placeholder:@"可留空" defaultVal:@"" required:NO],
		[SBNodeFormField secretFieldWithKey:@"password" title:@"密码" placeholder:@"可留空" required:NO],
		[SBNodeFormField infoFieldWithText:@"HTTP 代理不支持传输层与 Mux。"],
	]];
	SBNodeFormProtocol *http = Proto(@"http", @"HTTP", @"HTTP / HTTPS 代理", 80, NO,
		@[httpBasic, HTTPTLSSection()]);

	return @[vless, vmess, trojan, ss, hy2, tuic, naive, anytls, socks, http];
}

+ (NSArray<SBNodeFormProtocol *> *)commonProtocols {
	NSMutableArray<SBNodeFormProtocol *> *common = [NSMutableArray array];
	for (SBNodeFormProtocol *p in [self allProtocols]) {
		if (p.common) {
			[common addObject:p];
		}
	}
	return common;
}

+ (NSArray<SBNodeFormProtocol *> *)otherProtocols {
	NSMutableArray<SBNodeFormProtocol *> *other = [NSMutableArray array];
	for (SBNodeFormProtocol *p in [self allProtocols]) {
		if (!p.common) {
			[other addObject:p];
		}
	}
	return other;
}

+ (SBNodeFormProtocol *)protocolForType:(NSString *)type {
	for (SBNodeFormProtocol *p in [self allProtocols]) {
		if ([p.type isEqualToString:type]) {
			return p;
		}
	}
	return nil;
}

+ (NSString *)displayNameForType:(NSString *)type {
	SBNodeFormProtocol *p = [self protocolForType:type];
	return p ? p.title : type.uppercaseString;
}

@end
