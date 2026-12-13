# Changelog

本文件依据清洗后的 Git 历史、提交信息以及各版本实际变更整理，按版本从新到旧排列。历史提交哈希为清洗后的哈希；每个版本的 annotated tag 指向对应提交。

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
