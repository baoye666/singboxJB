# Changelog

本文件依据清洗后的 Git 历史、提交信息以及各版本实际变更整理，按版本从新到旧排列。历史提交哈希为清洗后的哈希；每个版本的 annotated tag 指向对应提交。

## v0.3.9 (2026-12-19)

### 新增

- **统一设置中心与持久化设置**：首屏节点页导航栏新增齿轮入口（不新增 Tab），提供分组设置页：TUN MTU（1280–9000，默认 1500）、日志级别（warn/info/debug）、绕过局域网、流量嗅探开关、IPv6 模式（仅 IPv4 解析（默认）/禁用 IPv6/优先 IPv4/优先 IPv6）、本机与远程 DNS、规则模式 FakeIP、批量测速并发数（1–12，默认 6）、网络自愈开关、本地混合代理（启用、端口、允许局域网连接）及订阅自动刷新（开关、6/12/24 小时间隔）。设置单独持久化到数据目录 settings.json（临时文件 + fsync + rename 原子写入，0600），不写入 profiles.json；新增 `GET /api/settings`、`PUT /api/settings` 与 `POST /api/settings/reset`。
- **DNS 地址与 DoH/DoT**：本机/远程 DNS 支持裸 IP[:端口] 及 udp://、tcp://、tls://（DoT）、https://（DoH）格式，按 sing-box v1.15 schema 生成 server/server_port/tls/path（DoH 默认 /dns-query，默认端口 53/53/853/443）；域名型 DNS 自动附加 IP 型 223.5.5.5 的 bootstrap-dns 引导解析，避免解析循环；远程 DNS 保持 detour proxy。
- **FakeIP（规则模式）**：仅在规则模式且显式开启时生成内存型 fakeip DNS 服务器（IPv4 198.18.0.0/15，默认含 IPv6 2001:2::/48；禁用 IPv6 时省略 IPv6 范围与 AAAA），不写入 cache_file；DNS 规则追加在直连/CN 及回退规则之后，fakeip 不作为 final。
- **动态状态与重启提示**：状态接口新增 mixed_enabled、mixed_listen、mixed_port、settings_restart_required；App 首屏与主界面不再硬编码 Mixed 127.0.0.1:7890，按运行状态显示当前 Mixed 监听地址或「Mixed 已关闭」；设置页明确保存不会自动启动或重启内核，改动仅在手动重启后生效（网络自愈、测速并发、订阅自动刷新立即生效）。
- **版本声明升至 0.3.9**：`control`、`Resources/Info.plist`、`cc/Resources/Info.plist`（`CFBundleVersion` 14 → 15）及 `daemon/rules.go` 两处 `SingBoxJB/0.3.9` User-Agent。

### 变更

- 配置生成统一读取设置：默认仅使用内置 Go 协议栈（不写入已弃用的 stack 字段）；流量嗅探仅开关（无已移除的覆盖目标选项）；绕过局域网只控制生成的 ip_is_private 直连规则；IPv6 四种模式映射为 TUN 双栈/IPv4-only 与 DNS 策略 ipv4_only/prefer_ipv4/prefer_ipv6，禁用 IPv6 时同时使用 IPv4-only TUN、去掉 IPv6 路由排除与 AAAA 查询。
- 本地混合代理默认值：全新安装与恢复默认设置默认关闭、端口 10808；从旧版升级（存在 profiles.json 且无 settings.json）一次性保留开启与端口 7890。关闭时不再生成 mixed 入站，订阅与规则下载也不再硬编码回退 127.0.0.1:7890，而是按当前生效的 mixed 配置决定本地代理回退（自定义模式仅在其配置包含回环可达 mixed 入站时启用）。
- 订阅自动刷新开关与间隔改存后端设置：App 启动/回到前台时读取后端设置并按 6/12/24 小时间隔检查，仍不做 daemon 定时任务；旧版 UserDefaults 开关首次迁移仅在后端 PUT 成功后标记完成并清理旧键。
- 设置保存前会对生成配置做 sing-box JSON 结构校验，不绑定端口、不拉起 TUN；校验失败时不回显 DNS 原文或凭据；settings.json 单字段非法时逐字段回退默认值并记录脱敏警告；自定义模式保存设置不会改写或覆盖 config.json，恢复默认设置仅重置设置项，不影响节点、订阅、路由规则或自定义配置。

### 主要涉及

`daemon/settings.go`、`daemon/settings_service.go`、`daemon/config_gen.go`、`daemon/service.go`、`daemon/api.go`、`daemon/ping_job.go`、`daemon/network_selfheal.go`、`daemon/rules.go`、`daemon/latency.go`、`daemon/subscription_update.go`、`app/SBModels.{h,m}`、`app/SBDaemonClient.{h,m}`、`app/SBSettingsViewController.{h,m}`、`app/SBNodesViewController.m`、`app/SBMainViewController.m`、`app/SBSubscriptionsViewController.{h,m}`、`Makefile`、`control`、`Resources/Info.plist`、`cc/Resources/Info.plist`、`README.md`。

## v0.3.8 (2026-12-18)

### 新增

- **切网自愈**：核心运行期间通过 `SCDynamicStore` 监听主网络服务、主接口、默认路由与主接口地址变化，采用 2 秒轮询、2 秒稳定防抖与 10 秒冷却；有效切网或路由变化时调用 `sing-box` 内核 `ResetNetwork`（3 秒超时）清理滞留连接、通知出站/入站接口更新并重置 DNS/HTTP 客户端，随后重新确保系统 DNS 接管与系统 DNS 缓存刷新。不会重启 `sing-box` 进程，不改写配置文件；停止态不监听也不触发，严禁自动拉起核心。新增平台监听文件 `network_ios.go` / `network_other.go` 与状态机 `network_selfheal.go`，过滤自身 `utun*` 隧道接口，写入 DNS 不参与变化签名，避免自触发循环。
- **手动重置网络**：新增 `POST /api/network/reset`；核心运行中立即执行一次网络重置并返回最新状态，停止态返回 HTTP 409（`code: core_not_running`）且不启动核心、不写记录。最近一次自动/手动重置的时间、原因与错误仅记录在内存中（`last_network_reset_at/kind/reason/error`），随 `GET /api/status` 与 `GET /api/connections` 返回；App「连接」页新增「重置网络」按钮与上次重置信息展示。
- **订阅流量与到期信息**：解析订阅响应头 `subscription-userinfo`（`upload`、`download`、`total`、`expire`），向后兼容地持久化到 `profiles.json` 的 `userinfo` 字段；订阅页显示已用/总流量与进度、到期时间（或已到期日期），字段缺失或缺失响应头时隐藏，不显示占位错误。更新成功且响应头缺失时清空旧信息，更新失败保留旧值，编辑订阅 URL 时立即清空。
- **一键更新全部订阅**：`POST /api/subscriptions/update` 单次请求更新全部订阅，并发度 3、单订阅 12 秒超时（含本地代理回退）、整批 50 秒预算，单条失败不影响其他订阅；返回 HTTP 200 与逐条结果（`id`、`name`、`ok`、`node_count`、`selection_changed`、`warning`、`error`）及 `success_count`、`failed_count`。App 订阅页聚合展示成功/失败数量与逐条详情，下拉刷新与「全部更新」共用该链路；同订阅单飞合并请求，落库前校验订阅仍存在且 URL 未变。
- **App 自动刷新订阅**：启动与回到前台时按 6 小时间隔静默检查更新（仅存上次尝试时间戳，不做 daemon 后台定时任务）；订阅页新增「自动刷新（每 6 小时）」开关，默认开启，状态存 `UserDefaults`；后台无界面提示，不打断当前操作。
- **日志自动清理与轮转**：`singbox.log` 单文件上限 2 MB，超限轮转为 `singbox.log.1`，最多保留 1 份历史归档；LaunchDaemon 的 `daemon-stdout.log` / `daemon-stderr.log` 单文件上限 512 KB，采用 `copytruncate` 生成 `.old` 归档并截断活跃文件，绝不 unlink 已打开文件；归档超过 7 天删除；启动时与每 10 分钟检查一次。仅清理自身日志目录内的上述文件，绝不触碰 CrashReporter `.ips` 日志。
- **构建权限防呆**：`scripts/build_deb.sh` 对 `entitlements/` 内容计算排序 SHA-256 并缓存到 `$BUILD_DIR/.entitlements.sha256`；首次无哈希或相对上次成功构建发生变化时清理 `$BUILD_DIR/.theos` 强制重签，未变化时保留缓存；哈希仅在整包打包与 `verify_ents.py` 校验全部通过后更新。
- **仓库文档与许可**：重写 `README.md` 至 v0.3.8（补齐手动节点表单、批量测速、克隆分享、连接监控、切网自愈、订阅增强、日志清理与控制中心说明），修正安装包名示例为 `com.baoye.singboxjb_*.deb`；新增根目录 `LICENSE`（GPL-3.0-or-later 全文），并在 README 保留 `sing-box` 上游版权与名称/关联限制说明，不删除 vendored `sing-tun` 的 `LICENSE`。

### 变更

- 订阅更新中的选中节点保护：保留手动节点与其他订阅节点；选中节点不在本次更新的订阅中时保持不变；原选中节点仍存在则优先按名称匹配新 ID（同名多个再按协议/服务器/端口匹配）并保持当前模式；节点消失时按该订阅新节点首项、现有保留节点首项顺序回退并生成提示，无可用节点时清空选择。原先无选中节点时不再自动选中新节点，也不会把 `direct` 模式自动改为 `rule`。
- 更新当前订阅时若核心正在运行，不自动重启核心，仅提示配置将在重启或手动切换节点后生效；停止态不启动核心。
- 订阅抓取错误、解析/校验错误与持久化的 `LastError` 统一脱敏：隐藏 URL、查询参数与 `token`/`key`/`secret` 等敏感字段，不向日志打印订阅链接、响应头原文或凭据。
- 订阅更新成功后即使响应头缺失也清空 `userinfo`；HTTP 成功后若解析或校验失败，仍按当前订阅保存本次响应头信息（若期间 URL 已改或订阅已删除则忽略）。
- 版本声明升至 0.3.8：`control`、`Resources/Info.plist`、`cc/Resources/Info.plist`（`CFBundleVersion` 13 → 14）及 `daemon/rules.go` 两处 `SingBoxJB/0.3.8` User-Agent。

### 修复

- 修复订阅更新失败时错误文本可能包含完整订阅 URL（含 Token 查询参数）并进入日志与 `profiles.json` 的问题。
- 修复并行/重复点击或自动刷新与手动更新同一订阅时的竞态覆盖问题：按订阅 ID 单飞并在落库前校验订阅存在与 URL 一致。
- 修复订阅更新无选中节点时意外自动选中首节点并将 `direct` 模式改为 `rule` 的副作用。
- 修复仅修改 `entitlements/` 时 Theos 使用旧缓存跳过 App 重签导致权限不生效的问题。

### 主要涉及

`daemon/log_cleanup.go`、`daemon/network_selfheal.go`、`daemon/network_ios.go`、`daemon/network_other.go`、`daemon/dns_ios.go`、`daemon/dns_other.go`、`daemon/subscription_update.go`、`daemon/latency.go`、`daemon/store.go`、`daemon/service.go`、`daemon/clash_runtime.go`、`daemon/api.go`、`daemon/rules.go`、`app/SBModels.{h,m}`、`app/SBDaemonClient.{h,m}`、`app/SBConnectionsViewController.m`、`app/SBSubscriptionsViewController.{h,m}`、`app/SBAppDelegate.m`、`app/SBQRScannerViewController.m`、`scripts/build_deb.sh`、`control`、`Resources/Info.plist`、`cc/Resources/Info.plist`、`README.md`、`LICENSE`。

## v0.3.7 (2026-12-15)

### 新增

- 节点页批量并发测速：支持当前分组或全部节点，新增异步测速任务 API（`POST /api/nodes/ping/jobs`、`GET /api/nodes/ping/jobs/{id}`、`POST /api/nodes/ping/jobs/{id}/cancel`）；后端并发 6、单次超时 3 秒、仅超时重试一次、任务硬超时 180 秒，结果仅在任务结束或取消时写回延迟。
- 节点列表支持「默认顺序 / 延迟升序」排序：成功按延迟升序，未测速与失败排在末尾；仅影响展示，不改变订阅顺序、节点 ID、当前选择或配置文件。
- 节点克隆与分享：新增 `POST /api/nodes/clone` 与 `GET /api/nodes/share`；任意节点可克隆为手动节点（默认名称「原名 - 副本」，不自动选中、不切换模式、不启停核心）；10 种协议优先生成标准分享 URI，无法无损表达时回退单节点 sing-box JSON。
- App 节点侧滑新增「克隆」与「分享」；分享页支持复制链接、本地生成二维码并通过系统分享面板保存或分享。二维码由内置的纯 CPU 编码器（MIT 许可的 qrcodegen）渲染，不依赖 GPU/CoreImage；链接与二维码仅在内存中处理，不写盘、不打印日志。
- 实时连接与流量监控：新增 `GET /api/connections`、`DELETE /api/connections` 与 `DELETE /api/connections/{id}`；daemon 在核心启动时将 Clash API 严格绑定到 `127.0.0.1` 并使用每次启动随机生成的密钥，App 只访问 daemon 的聚合接口。
- App 新增第五个「连接」标签页：显示代理/直连实时速率与会话累计流量、活跃连接（目标、端口、命中规则、出站、连接时长与流量），支持关键词搜索、全部/代理/直连筛选、单条断开与全部断开；页面不可见或 App 进入后台时停止轮询并取消在途请求。

### 修复

- 修复分享页点击「保存/分享二维码」闪退：系统分享面板为「隔空投送」等生成图标时会创建 `CIContext`，App 缺少 `com.apple.security.iokit-user-client-class` 权限导致 `IOSurfaceRootUserClient`、`AGXDeviceUserClient` 被内核拒绝，Metal 无可用渲染器并在 GLContext 初始化时崩溃。已在 `entitlements/app.plist` 补充这两个 IOKit user client 授权，保留系统原生分享面板与隔空投送，不再通过排除 AirDrop 规避。

### 变更

- 手动节点详情接口新增 `editable` 与 `unsupported_fields`；克隆节点若包含表单无法表达的字段，则禁止通过表单编辑并提示，避免保存时丢失字段。
- 连接监控在配置校验后以内存覆盖方式注入，不写入 `config.json` 或日志；若带监控启动失败会自动重试一次无监控配置，避免影响代理启动。
- 保持 v0.3.5 控制中心启停与长按切节点、v0.3.6 手动节点表单兼容；控制中心源码未改动。
- 版本声明升至 0.3.7（`control`、App 与 CC 的 Info.plist、资源 User-Agent）。

### 主要涉及

`daemon/ping_job.go`、`daemon/node_share.go`、`daemon/clash_runtime.go`、`daemon/manual_node.go`、`daemon/manual_service.go`、`daemon/service.go`、`daemon/api.go`、`daemon/store.go`、`app/SBConnectionsViewController.{h,m}`、`app/SBNodeShareViewController.{h,m}`、`app/SBQRCodeEncoder.{h,m}`、`app/third_party/qrcodegen/{qrcodegen.c,qrcodegen.h}`、`app/SBNodesViewController.m`、`app/SBDaemonClient.{h,m}`、`app/SBModels.{h,m}`、`app/SBAppDelegate.m`、`entitlements/app.plist`、`Makefile`。

## v0.3.6 (2026-12-13)

### 新增

- App 节点页右上角菜单新增「手动添加节点」：先选择协议，再进入分组表单填写服务器、端口与协议专属字段；覆盖仓库支持的 10 种出站：VLESS、VMess、Trojan、Shadowsocks、Hysteria2、TUIC、Naive、AnyTLS、SOCKS、HTTP。
- 表单由数据驱动 schema 渲染，支持文本、密码、数字、开关、单选、多行与说明行；传输层、TLS/Reality、Mux 等字段按协议与前置选择级联显隐。
- daemon 新增 `GET /api/nodes/manual/detail?id=` 与 `POST /api/nodes/manual/save`；后端负责字段白名单、协议交叉校验、sing-box 配置构建与结构校验，错误通过 `field` 定位到表单字段。
- 手动节点支持侧滑「编辑」与表单内删除；编辑时回填已有 outbound 字段。

### 变更

- 新增或编辑非选中节点只更新存储，不自动选中、不重写配置、不启动代理；编辑当前选中且运行中的节点会热重载一次。
- 删除当前选中且运行中的手动节点时先停止核心，再删除并清空选择，不自动切换到其他节点。
- Reality 未指定指纹时后端兜底 `chrome` 并开启 uTLS；VLESS `xtls-rprx-vision` 强制要求 TLS/Reality 且传输层为 TCP；Hysteria2 允许 `server_port` 与 `server_ports` 并存。
- 新建节点表单左上角为「返回」，点击回到协议选择页重新选协议；退出整个添加流程统一使用协议选择页的「取消」。编辑已有节点仍为「取消」直接返回节点列表。
- 版本声明升至 0.3.6。

### 主要涉及

`daemon/manual_node.go`、`daemon/manual_service.go`、`daemon/manual_node_test.go`、`daemon/store.go`、`daemon/api.go`、`app/SBNodeForm*.{h,m}`、`app/SBProtocolPickerViewController.{h,m}`、`app/SBFormOptionPickerViewController.{h,m}`、`app/SBNodesViewController.m`、`app/SBDaemonClient.{h,m}`。

## v0.3.5 (2026-12-12) - `45bfc72`

### 新增

- 控制中心「代理」按钮支持长按展开原生菜单：节点列表、当前节点勾选、协议副标题、底部代理开关；短按仍直接启停代理。
- daemon 新增只读 `GET /api/nodes`，返回 `running`、`mode`、`selected_node_id` 及节点摘要（`id`、`name`、`type`、`group_name`、`latency_ms`）；不返回 `RawURI`、`Outbound` 或任何密钥。
- CC 菜单支持缓存秒渲染、后台 2 秒刷新、无缓存占位、加载失败重试、`_busy` 防重入；最多显示 30 项，当前节点始终置顶，其余按分组和有效延迟排序，溢出项不可点击。

### 变更

- CC 模块由单一 `CCUIToggleModule` 改为 `NSObject <CCUIContentModule>` + `CCUIMenuModuleViewController`（Option 2），通过 Non-Fragile ABI 偏移访问父类私有视图。
- 关闭态切换节点只更新选择，不自动启动代理；运行态切换节点使用 `restart_if_running=true` 热重载。
- 版本声明升至 0.3.5；macOS `--with-cc` 构建整包并在真机验收。

### 主要涉及

`daemon/api.go`、`daemon/service.go`、`daemon/service_test.go`、`cc/SingBoxJBCCMenuViewController.m`、`cc/CCUIMenuPrivate.h`、`cc/SingBoxJBCCModule.m`、`cc/SBCCDaemonClient.m`。

## v0.3.4 (2026-12-12) - `16dbb79`

### 新增

- 控制中心「代理」开关模块首次随包发布（需要 CCSupport）：短按启停代理，状态与 App 双向同步。
- `scripts/build_deb.sh` 增加 macOS 构建分支：使用 Xcode clang 生成原生 arm64e，基于 codesign 的 ldid shim 签名，gzip 打包；打包后校验 daemon、app、appex 的 XML 与 DER entitlement。
- 新增 `--with-cc` 可选构建开关（默认 `INCLUDE_CC=0`），CC 模块按需打入安装包。

### 修复

- 删除 `SBCCDebugTrace` / `SBCCMark` 调试写盘：发布版 CC 不再在 SpringBoard 主线程执行 `fopen/fprintf`，消除 `isSelected` 写 `/var/mobile/sbcc_trace.log` 造成的卡顿风险。
- Linux/WSL 下传入 `--with-cc` 或 `INCLUDE_CC=1` 时直接报错退出：WSL clang 不为 Objective-C 元数据签发 arm64e ptrauth 重定位，产物会使 iOS 16 SpringBoard 在装载期触发 SIGBUS，并可能被 MobileSafety 的 `enterSafeMode` 重入死锁；CC 必须在 macOS 构建。
- 打包阶段固定 CC 资源权限为 644、目录与二进制为 755。

### 主要涉及

`cc/`、`scripts/build_deb.sh`、`Makefile`、`scripts/setup_cc_toolchain.sh`、`control`、`Resources/Info.plist`。

### 说明

- `16dbb79` 为 v0.3.4 最终提交；其前置基线 `dbcaeef` 已包含 0.3.4 版本号、macOS 构建分支和 CC WIP，但仍存在调试写盘且 CC 未完成真机验收，因此不作为 v0.3.4 发布点。
- 本地归档中体积 18,155,784 B 的所谓 0.3.4 包实际是 0.3.5 S1 空壳测试时覆写的假节点测试包，不能作为正式 v0.3.4 制品。

## v0.3.3 (2026-12-10) - `1396aa1`

### 新增

- Today view 小组件：显示当前节点，以及代理通道、直连通道的实时下行/上行速度和会话累计流量。
- 小组件独立的 daemon 客户端与 1 秒刷新定时器；daemon 不可用或停止时显示占位符。

### 变更

- `Makefile` 增加 widget 扩展构建与打包；新增 `app/widget/` 下的 Info.plist、客户端和视图控制器。
- 版本声明升至 0.3.3，资源 User-Agent 同步。

## v0.3.2 (2026-12-10) - `f92be60`

### 新增

- daemon 实时流量统计：`TrafficStats` 实现 `adapter.ConnectionTracker`，按最终出站 tag 将流量分为直连与代理两个通道；1 秒采样并持久化到 `traffic.json`；新增 `GET /api/traffic`；删除节点时同步清理节点统计。
- App 主界面新增流量卡（下行/上行速度、会话累计），节点列表增加单节点流量行；仅对可见 cell 做 1 秒轮询。
- 停止状态显示 `~`，零流量行自动隐藏。

### 变更

- 版本声明升至 0.3.2（control、Info.plist、资源 User-Agent）。

### 主要涉及

`daemon/traffic.go`、`daemon/traffic_test.go`、`daemon/api.go`、`app/SBModels.m`、`app/SBNodesViewController.m`。

## v0.3.1 (2026-12-10) - `393c5ad`

### 新增

- 二维码导入：相机扫码与相册图片识别，用于导入节点链接或订阅链接；Info.plist 增加相机、相册权限说明。
- 路由设置页与 daemon 规则引擎：支持 `geosite`、`geoip` 匹配和 `direct` / `proxy` / `reject` 动作。
- 接入 Loyalsoldier `v2ray-rules-dat` / `geoip` 数据源，支持下载、缓存及按需编译本地 `.srs` 规则集。
- 内置 `geosite:apple` 预设、常用分类快捷项和自定义规则编辑。

### 说明

- 默认规则覆盖广告拦截、大陆域名/IP 直连、非大陆域名代理、GFW/Google/OpenAI/Telegram 等分类。
- `geosite:apple` 与 `geosite:apple-cn` 语义不同：前者包含 App Store 等 Apple 全服务，后者只覆盖少量精确直连域；直连规则必须排在 `geosite:geolocation-!cn` 之前，否则会被代理规则先行命中。
- 主要涉及 `app/SBQRScannerViewController.m`、`app/SBRoutingViewController.m`、`daemon/rules.go`、`daemon/rules_test.go`。

## v0.2.1 (2026-12-10) - `bce68b1`

### 新增

- 多协议节点导入与订阅管理：支持 `vless`、`vmess`、`trojan`、`shadowsocks`、`hysteria2`、`tuic`、`naive`、`anytls`、`socks`、`http` 分享链接，兼容 Base64 订阅和 Clash/Mihomo YAML `proxies`。
- 新增节点列表与订阅列表页面：单节点导入、订阅添加/编辑/全部更新/删除、分组筛选、节点选择与延迟测速。
- daemon 新增订阅解析、节点存储、配置生成和延迟测试模块。

### 修复

- iOS DNS 接管：通过 SCDynamicStore 修改当前网络服务的 DNS 指向 utun DNS，并在停止或异常退出后恢复原配置；启动时检查并恢复上次遗留的 DNS 备份。
- 双栈 tun-in 修复，补齐 IPv4/IPv6 入站地址处理。

### 说明

- 该版本 `control` 为 0.2.1，但 App 的 Info.plist 仍为 0.1.0；版本号以 `control` 和提交信息为准。
- 主要涉及 `daemon/parser.go`、`daemon/config_gen.go`、`daemon/dns_ios.go`、`daemon/store.go`、`app/SBNodesViewController.m`、`app/SBSubscriptionsViewController.m`。

## v0.1.1 (2026-12-10) - `6406f20`

### 新增

- 首个可构建的 Rootless iOS 版本：sing-box utun 守护进程、默认配置、启动/停止与日志 HTTP API。
- UIKit 客户端骨架：状态卡、启动/停止按钮、内核日志控制台（复制/清空/自动滚屏）、配置编辑页、系统 VPN 冲突检测。
- Rootless Theos 打包骨架：application、entitlements、launchd 守护进程与安装布局。

### 修复/加固

- daemon 启动时将 Jetsam 内存限额从默认约 6 MB 提升到 256 MB，并设置 Go 内存软上限 96 MB，避免 iOS 直接强杀。
- HTTP API 提供 `/api/status`、`/api/config`、`/api/config/reset`、`/api/start`、`/api/stop`、`/api/logs`、`/api/logs/clear`。

### 说明

- 该版本为 utun + UIKit 骨架，节点、订阅、路由和流量统计分别在 v0.2.1、v0.3.1、v0.3.2 引入。
- `control` 为 0.1.1，App 的 Info.plist 为 0.1.0；版本号以 `control` 和提交信息为准。

## 版本号与构建说明

- v0.1.1、v0.2.1 的 Info.plist 未同步 `control` 版本，均显示 0.1.0；v0.3.1 起 Info.plist 与 `control` 同步。
- v0.3.4 起 CC 模块只能使用 macOS Xcode clang 构建；Linux/WSL 构建的 Objective-C 元数据缺少 arm64e ptrauth 重定位，禁止通过 `--with-cc` 打入安装包。
- 控制中心按钮依赖 CCSupport；未安装 CCSupport 时 App 与 daemon 仍可正常使用。
