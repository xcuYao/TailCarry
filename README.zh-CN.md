<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="./assets/icon-dark.png" />
    <source media="(prefers-color-scheme: light)" srcset="./assets/icon.png" />
    <img src="./assets/icon.png" alt="TailCarry icon" width="96" />
  </picture>
</p>

<h1 align="center">TailCarry</h1>

<p align="center">
  <strong>基于 Tailscale 的 macOS / Windows 跨设备剪贴板同步、文件快传与网络工具箱。</strong>
</p>

<p align="center">
  <a href="./README.md">English</a> | <strong>简体中文</strong>
</p>

---

**TailCarry** 是一款轻量、零 CGO 的纯 Go 原生桌面工具，直接复用本机已安装的 [Tailscale](https://tailscale.com) 网络。无需中心服务器、不塞 Electron（单包约 17 MB）、免手动配对，同 tailnet 内设备通过 WireGuard 点对点加密直连。

## 功能预览

### 1. 跨设备剪贴板共享 & 最近 20 条历史
双向同步纯文字与原图 PNG（含 Retina 截图、单张图片文件复制），顶部一键开关与自动/手动模式切换，自动跳过 1Password 等密码管理器敏感内容，并展示全链路分阶段同步耗时。

<p align="center">
  <img src="./assets/screenshot-clipboard.png" alt="TailCarry 剪贴板共享与历史记录" width="840" />
</p>

### 2. 点对点文件快传
选择在线设备后拖拽文件即刻直传，支持多文件批量发送、实时传输进度与 SHA-256 校验，收到的文件一键在 Finder / 资源管理器中定位。

<p align="center">
  <img src="./assets/screenshot-files.png" alt="TailCarry 点对点文件快传" width="840" />
</p>

### 3. 网络体检与全球 3D DERP 拓扑地球
内置 Tailscale 诊断工具箱：交互式 3D DERP 延迟地球仪、UDP / NAT 类型体检、在线设备测速、一键 SSH、服务共享（Serve）、出口节点切换与 DNS 诊断。

<p align="center">
  <img src="./assets/screenshot-netcheck.png" alt="TailCarry 网络体检与 3D DERP 拓扑视图" width="840" />
</p>

## 核心功能

- **剪贴板同步 & 最近 20 条历史（默认主视图）**
  - 双向同步 **纯文字（UTF-8）** 与 **原图 PNG**（支持 Retina 高分屏截图、Windows 截图及单张图片文件右键复制，Windows 写入同时提供 PNG 与 `CF_DIB` 兼容老应用）。
  - 顶部内联**同步总开关**与**自动同步 / 手动推送**模式切换，托盘菜单支持一键推送。
  - **敏感内容自动跳过**：识别 1Password / Bitwarden 等密码管理器保护标记，避免密码外传。
  - **20 条内存历史记录**（不落盘，退出即清空）：支持关键词搜索、全部/文字/图片筛选、图片缩略图与分辨率预览、全链路分阶段耗时统计，点击任意卡片即可写回本机剪贴板直接粘贴。
- **独立传文件**
  - 告别聊天气泡：顶部直接选择在线目标设备，拖拽一个或多个文件到投放区即刻直传，实时显示传输进度并自动做 SHA-256 完整性校验。
  - 接收的文件自动保存至 `~/Downloads/TailCarry/`，在收发记录中点击即可在 Finder / 资源管理器中定位。
- **设备与 Tailscale 工具箱**
  - **在线设备总览**：集中查看所有 Tailnet 设备的 P2P/DERP 状态、全员测速、一键唤起 SSH 终端与节点深度详情。
  - **网络体检**：交互式 3D 全球 DERP 延迟地球仪、UDP 与 NAT 类型检测。
  - **服务共享（Serve）**、**出口节点（Exit Node）** 切换与 **MagicDNS** 诊断。
- **轻量原生桌面体验**
  - 基于 [MyGo](https://mygo.run) 渲染（macOS Metal / Windows Direct3D 11），无 WebView 内存负担。
  - 内置一键自动更新（macOS 自动读取系统代理，无需开 TUN 模式即可更新）。

## 下载安装

前往 [GitHub Releases](https://github.com/xcuYao/TailCarry/releases/latest) 下载对应安装包：

| 平台 | 文件名 | 说明 |
| --- | --- | --- |
| **macOS (Apple Silicon)** | `tailcarry-desktop-macos-arm64.dmg` | 打开后将 `TailCarry.app` 拖入「应用程序」 |
| **Windows (x64)** | `tailcarry-desktop-windows-amd64.exe` | 绿色单文件，双击直接运行 |

> Releases 中的 `tailcarry-desktop-darwin-arm64` 与 `checksums.txt` 供客户端内置的一键自动更新使用，无需手动下载。

## 快速开始

1. 确保 Mac 与 Windows 均已安装并登录 **Tailscale**。
2. 在两台电脑上运行 **TailCarry**（自动监听 Tailscale IP 的 `7799` 端口，复用 Tailscale WhoIs 鉴权）。
3. 在首页**「剪贴板」**顶部打开同步开关，在任意一台设备复制文字或图片，另一台即可直接粘贴。
4. 切换到**「传文件」**标签，选择目标设备后直接拖入文件即可点对点发送。

## 从源码构建

需要 Go 1.24+：

```bash
# 编译当前平台桌面端
make desktop

# 运行单元测试与竞态检测
make test

# 交叉编译 macOS (arm64) DMG 与 Windows (amd64) 桌面端
make dist
```

## 开源协议

MIT
