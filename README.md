# SingBoxJB

> 当前版本：`v0.3.9`。详细变更记录见 [CHANGELOG.md](./CHANGELOG.md)。

**SingBoxJB** 是面向 Rootless 越狱 iOS 设备的 `sing-box` 代理守护进程与原生管理客户端（Go + Objective-C），提供后台代理服务、节点与订阅管理、实时连接监控，以及控制中心快捷控制。

## 当前特性

### 守护进程与网络

- **后台守护进程**：`singboxd` LaunchDaemon 内置 `sing-box`，在 Rootless 环境（`/var/jb`）下管理代理生命周期，默认监听 `127.0.0.1:19099` 本地 HTTP API。
- **配置模式**：支持 `direct`、`rule` 与自定义配置，规则引擎支持 `geosite` / `geoip` 路由、域名与 IP 规则及 `direct` / `proxy` / `reject` 动作。
- **设置中心**：节点页导航栏齿轮进入分组设置页，可调 TUN MTU、日志级别、绕过局域网、流量嗅探开关、IPv6 四种模式、本机/远程 DNS（udp/tcp/tls/https，域名型自动引导解析）、规则模式 FakeIP（内存型）、本地混合代理开关/端口/局域网、批量测速并发、网络自愈与订阅自动刷新间隔（6/12/24 小时）。设置保存在独立 `settings.json`，保存不会自动启动或重启内核；自定义模式不改写 `config.json`。
- **系统 DNS 接管**：运行期间通过 `SCDynamicStore` 将系统 DNS 指向 TUN 内置 DNS，停止或异常退出后自动恢复原始配置。
- **切网自愈**：核心运行态下监听主网络服务、主接口、默认路由与接口地址变化（2 秒轮询、2 秒稳定防抖、10 秒冷却），有效切网或路由变化时调用内核 `ResetNetwork` 清理滞留连接并刷新 DNS/路由状态。不会重启 `sing-box` 进程；停止态不触发任何动作。重置记录仅保存在内存中并通过状态与连接接口展示。
- **手动重置网络**：App「连接」页提供一键「重置网络」，运行中立即执行一次网络重置，并显示上次重置时间、原因与结果；核心停止时返回明确提示，不会自动拉起核心。
- **实时流量与连接监控**：主界面与小组件展示代理/直连速率及会话累计流量；「连接」页展示活跃连接、命中规则、出站、时长与流量，支持搜索、筛选、单条断开与全部断开。Clash API 仅绑定 `127.0.0.1` 并使用每次启动随机生成的密钥，不写入配置文件与日志。

### 节点、订阅与工具

- **多协议节点**：支持 VLESS、VMess、Trojan、Shadowsocks、Hysteria2、TUIC、Naive、AnyTLS、SOCKS、HTTP 的分享链接、订阅导入与手动节点表单（v0.3.6 起，字段按协议交叉校验）。
- **订阅管理增强**：解析 `subscription-userinfo` 响应头并持久化流量（已用/总量与进度）和到期时间，缺失字段自动隐藏；更新全部订阅时并发 3 路、逐条隔离结果，并保持当前选中节点（优先按名称匹配，同名再按协议/服务器/端口；节点消失时回退并提示）。更新不会自动重启核心；停止态不会启动核心。
- **自动刷新订阅**：App 启动与回到前台时按设置中的 6/12/24 小时间隔（默认 6 小时）静默检查更新（不做 daemon 后台定时任务）；开关与间隔在设置页配置并由后端 `settings.json` 保存。
- **测速与排序**：批量并发测速任务（并发数可在设置中调整为 1–12，默认 6；单次 3 秒超时、仅超时重试一次），节点列表支持按延迟升序排列。
- **克隆与分享**：节点可克隆为手动节点，生成标准分享链接与离线二维码（纯 CPU `qrcodegen`），支持复制、系统分享与保存到相册。
- **隐私保护**：订阅 URL、响应头、节点密钥与 Token 不会写入日志或持久化为错误提示文本；错误信息与日志会隐藏链接与敏感参数。

### 控制中心与日志

- **控制中心原生模块（CC Module）**：短按启停代理并与 App 状态同步；长按呼出节点切换菜单，停止态切换节点不会自动启动核心；需要 `CCSupport`。
- **日志自动清理与轮转**：`singbox.log` 单文件上限 2 MB，超过阈值自动轮转为 `singbox.log.1`（最多保留 1 份历史归档）；LaunchDaemon 的 `daemon-stdout.log` / `daemon-stderr.log` 单文件上限 512 KB，采用 `copytruncate` 安全轮转（不 unlink 已打开的句柄），最多保留 1 份归档；归档超过 7 天自动删除。守护进程启动时与运行期间每 10 分钟检查一次，仅处理自身日志目录内文件，不会触碰系统 CrashReporter 的 `.ips` 日志。

## 运行环境

- **设备与系统**：Rootless 越狱的 `arm64` iOS 设备；实测环境为 iOS 16 / Dopamine Rootless（`/var/jb`）。
- **安装包依赖**：`firmware (>= 15.0)`；控制中心模块需配合越狱控制中心扩展框架（如 `CCSupport`）使用。

## 安装方法

1. 前往仓库 [Releases](https://github.com/baoye666/singboxJB/releases) 下载最新版本安装包，或从源码构建。
2. 通过 **Sileo / Zebra** 导入安装，或经 SSH 传输到设备后执行：

   ```bash
   dpkg -i com.baoye.singboxjb_*.deb
   sbreload
   ```

3. 前往 **系统设置 → 控制中心** 添加「代理」模块即可使用（需已安装 `CCSupport`）。

## 从源码构建

完整安装包（含控制中心模块）**仅支持在 macOS 环境下构建**。Linux/WSL 下传入 `--with-cc` 或 `INCLUDE_CC=1` 会直接报错退出：非 Darwin 工具链不会为 Objective-C 元数据签发 `arm64e` ptrauth 重定位，产物在 iOS 16 SpringBoard 装载时会异常。

```bash
# 仅构建 daemon + App + Widget（不含控制中心模块）
bash scripts/build_deb.sh

# 在 macOS 上构建包含控制中心模块的完整安装包
bash scripts/build_deb.sh --with-cc
```

- 构建依赖：Theos、iOS 16.5 SDK、Go、Python 3、rsync；构建产物输出到 `packages/`（已加入 `.gitignore`）。
- `scripts/build_deb.sh` 会校验包内 `singboxd`、`SingBoxJB` 与 Widget 的签名 entitlement。
- **权限重签防呆**：脚本根据 `entitlements/` 内容哈希决定是否清理 `$BUILD_DIR/.theos`。首次构建或权限文件相对上次成功构建发生变化时会自动清缓存强制重签；未变化时保留缓存。哈希文件仅在整包打包与签名校验全部通过后更新。
- 单独运行 Go 单元测试（Linux/WSL 可执行，不需要 macOS）：

  ```bash
  cd daemon
  go test -tags "with_gvisor,with_quic,with_dhcp,with_wireguard,with_utls,with_clash_api" ./...
  ```

## 目录结构

- `daemon/`：Go 守护进程（HTTP API、订阅解析与更新、节点存储、配置生成、DNS 接管、网络自愈、日志存储与清理、连接/流量/延迟统计）。
- `app/`：UIKit 主 App、节点/订阅/路由/连接/分享、手动节点表单与设置页面、Widget 扩展。
- `cc/`：控制中心模块，由 macOS 工具链单独构建后打入安装包。
- `entitlements/`、`layout/`、`control`：Rootless 安装布局与权限声明。
- `scripts/`：构建脚本与 CC 工具链准备脚本。

## 后续计划

- [ ] 补充完整的配置说明与界面截图
- [ ] 持续优化多版本越狱环境兼容性

## 免责声明

本项目仅供学习与技术研究使用，请严格遵守当地法律法规及网络服务提供方的使用条款。使用本项目所产生的一切后果由使用者自行承担。

## License

本项目以 **GPL-3.0-or-later** 许可发布，完整协议文本见 [LICENSE](./LICENSE)。

- 守护进程内置并依赖 [sing-box](https://github.com/SagerNet/sing-box)（Copyright (C) 2022 nekohasekai），同样按 GPL-3.0-or-later 授权。根据其上游附加声明：**未经事先许可，任何衍生作品不得使用该名称或暗示与该应用存在关联**。SingBoxJB 并非 sing-box 官方发行版，与上游项目不存在隶属或背书关系。
- `daemon/third_party/sing-tun` 为仓库内置的第三方代码，保留其原有 [LICENSE](./daemon/third_party/sing-tun/LICENSE)。
- App 内置的二维码编码器 `qrcodegen` 按 MIT 许可分发。
