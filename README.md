这是一份可以直接提交到 `baoye666/singboxJB` 的暂行版 `README.md`，内容基于目前 `v0.3.5` 的实际功能与构建约束编写，你可以按需微调细节：

```markdown
# singboxJB

> ⚠️ **项目处于早期活跃开发阶段（当前版本：`v0.3.5`）**  
> 本说明文档为暂行版本，功能、接口及配置结构后续可能会有调整，详细更新记录请见 [CHANGELOG.md](./CHANGELOG.md)。

**singboxJB** 是一个面向越狱 iOS 设备的 `sing-box` 代理守护进程与系统集成工具（Go + Objective-C），提供后台服务管理与控制中心原生快捷控制。

---

## 当前特性

- **守护进程管理**：在越狱环境下运行与管理 `sing-box` 后台代理服务。
- **控制中心原生模块（CC Module）**：
  - 点击快速启停代理守护进程，并与主界面状态保持同步。
  - 长按呼出原生节点切换菜单，支持在代理停止状态下直接切换目标节点（不触发自动启动）。
- **轻量化打包**：编译阶段启用 `-ldflags "-s -w"` 裁剪符号表，减小 `.deb` 安装包体积。

## 运行环境

- **设备与系统**：已越狱的 iOS 设备（实测环境：iOS 16 / Dopamine Rootless 越狱）
- **依赖组件**：控制中心模块需配合越狱控制中心扩展框架（如 `CCSupport`）使用

## 安装方法

1. 前往本仓库的 [Releases](https://github.com/baoye666/singboxJB/releases) 页面，下载最新版本的 `.deb` 安装包。
2. 通过 **Sileo / Zebra** 直接导入安装，或通过 SSH 传输至设备后执行：
   ```bash
   dpkg -i singboxjb_*.deb
   sbreload

```

3. 注销重启桌面（Respring）后，前往 **系统设置 -> 控制中心** 添加对应模块即可使用。

## 从源码构建

完整安装包（含控制中心模块）**仅支持在 macOS 环境下构建**，以避免非 Darwin 环境下因 SDK 与指针认证（`arm64e` PAC）差异导致控制中心模块异常。

```bash
# 仅构建核心包
./scripts/build_deb.sh

# 在 macOS 上构建包含控制中心模块的完整 Deb 包
./scripts/build_deb.sh --with-cc

```

> 构建产物默认输出至 `packages/` 目录（已加入 `.gitignore`）。

## 后续计划

* [ ] 补充完整的配置说明与界面截图
* [ ] 完善节点分组与更多运行状态展示
* [ ] 持续优化多版本越狱环境兼容性

## 免责声明

本项目仅供学习与技术研究使用，请严格遵守当地法律法规。使用本项目所产生的一切后果由使用者自行承担。

## License

待补充（如 MIT / GPL-3.0）

```

---

提交前顺手核对三处细节即可：
1. **包文件名**：安装命令里的 `singboxjb_*.deb` 改成你 `scripts/build_deb.sh` 实际输出的包名前缀。
2. **控制中心依赖**：如果你在 `control` 文件里声明的不是 `CCSupport`（例如 `com.opa334.ccsupport` 或其他依赖），把“运行环境”一栏对齐。
3. **开源协议**：确认打算采用 MIT 还是 GPL-3.0 后，顺便在仓库根目录补一个 `LICENSE` 文件。

```
