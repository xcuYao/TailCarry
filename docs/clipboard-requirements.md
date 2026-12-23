# TailCarry 剪贴板同步功能需求

## 背景

TailCarry 现有功能：Tailscale 网络内设备间传文件和消息（CLI、Web UI、Go 原生桌面端）。
新需求：在 TailCarry 内嵌入剪贴板同步，让 tailnet 内设备共享剪贴板。
典型场景：在 Windows 上复制图片，到 Mac 上直接粘贴；反之亦然。

参考项目（思路借鉴，不要照抄代码）：
- aabedraba/tailpaste：Go + tsnet 嵌入节点，HTTP 接口 POST/GET /clip，token + tailnet 来源双重校验，fanout 转发。缺点是只支持 Mac、只支持文字、手动触发。
- CrossPaste：自动监听剪贴板、图片原图直传、防回环处理。缺点是体积大（200MB）、局域网 P2P。

## 目标

1. tailnet 内设备间自动同步剪贴板：文字 + 图片，第一版不做文件复制。
2. 复用 TailCarry 现有基础设施：peer 发现、peerapi 服务与鉴权、service 常驻与开机自启、桌面端托盘与设置页。
3. 不引入中心服务器，数据只在 tailnet 内直传。

## 功能需求

### 1. 剪贴板监听（internal/clipboard 模块）

- macOS：轮询 NSPasteboard.changeCount（建议 500ms），变化时读取内容。
- Windows：用 AddClipboardFormatListener 事件监听，或 GetClipboardSequenceNumber 轮询。
- Linux：第一版可不支持，或只支持 X11，视成本决定；不支持时功能自动禁用并在设置页提示。
- 内容类型：文字（UTF-8）、图片（统一转 PNG 传输）。
  - Windows 复制图片可能是 CF_DIB / CF_BITMAP / PNG 格式，需转成 PNG。
  - macOS 复制图片可能是 TIFF / PNG，需转成 PNG；写入时写 PNG（NSPasteboard 支持 public.png）。
  - 写入 Windows 剪贴板时同时提供 PNG 和 CF_DIB，保证老应用能粘贴。
- 图片大小上限：建议 20MB，超限不同步并记日志。

### 2. 同步协议（复用 internal/peerapi）

- 新增接口（沿用现有鉴权：tailnet 来源校验 + 现有 token/allow 机制）：
  - POST /clipboard：接收剪贴板内容，写入本机剪贴板。
    请求体建议 JSON：{ "type": "text"|"image", "content": "...", "hash": "...", "origin": "设备名", "ts": 时间戳 }
    图片 content 为 base64 PNG，或改用二进制 body + header 标注类型，二选一，优先简单。
  - GET /clipboard：返回本机当前剪贴板内容（供手动拉取和调试）。
- 剪贴板变化时，向所有在线 peer 推送（fanout）。peer 离线跳过，不重试、不排队（剪贴板只关心最新内容）。
- 防回环：内容计算 SHA-256 哈希。本机写入来自远端的内容后，记录该哈希；监听到变化时若哈希与刚写入的相同，跳过推送。origin 字段也可辅助判断：自己发出的内容被转回来时忽略。
- 多设备防扩散：每条同步带唯一事件 ID（origin 设备名 + 单调递增序号，或 UUID）。接收方只写本机剪贴板，绝不再次 fanout 转发；同一事件 ID 重复到达直接丢弃。两台以上设备时靠这一条避免 A→B→C→A 循环，光靠内容哈希不够（用户在 B 上重新复制同一内容是合法新事件）。
- 冲突处理：两台设备几乎同时复制时不做合并，以时间戳较新者为准（last-writer-wins）；收到比本机最后一次同步更旧的事件直接丢弃，避免旧内容覆盖新复制。
- 剪贴板被占用时（Windows 上 OpenClipboard 失败、Mac 上读取为空）短重试几次（如 50ms 间隔重试 5 次），仍失败就放弃本次同步并记日志，不阻塞主流程。

### 3. 开关与模式（桌面端设置页 + config）

- 总开关：剪贴板同步开/关，默认关，用户手动开启。
- 模式二选一：
  - 自动同步：复制即推送（默认模式，开启总开关后生效）。
  - 手动推送：不自动监听推送，提供托盘菜单「推送剪贴板到其他设备」和 CLI 命令手动触发（隐私敏感场景，如复制密码时不外传）。
- 配置项写入现有 internal/config，字段建议：clipboard.enabled、clipboard.mode（auto/manual）、clipboard.max_image_mb。
- 敏感内容跳过（自动模式必须，手动推送也默认跳过并提示）：密码管理器复制时会在剪贴板上打标记，检测到就不同步——
  - macOS：pasteboard types 含 `org.nspasteboard.ConcealedType` 或 `org.nspasteboard.TransientType`。
  - Windows：剪贴板含 `ExcludeClipboardContentFromMonitorProcessing` 或 `Clipboard Viewer Ignore` 格式，或 `CanIncludeInClipboardHistory` 为 0。
  这条是自动同步的安全底线：1Password 等复制密码时不该被推到所有设备。

### 4. CLI

- tailcarry clip push：把本机剪贴板推送到所有在线 peer。
- tailcarry clip pull：拉取某个 peer 的剪贴板写入本机（默认第一个在线 peer，可指定设备名）。

### 5. 桌面端

- 设置页增加剪贴板同步开关和模式选择。
- 托盘菜单增加「推送剪贴板」项（手动模式下主要入口，自动模式下也可保留）。

## 非目标（第一版不做）

- 文件复制同步（CF_HDROP / Mac 文件引用）。
- 剪贴板历史记录。
- 移动端（iOS/Android）。
- 富文本（HTML/RTF）格式保留，第一版只同步纯文字和图片。

## 验收标准

1. Windows 上复制一张图片（截图或图片文件右键复制），2 秒内在 Mac 上 Cmd+V 能粘贴出原图。
2. Mac 上复制图片，Windows 上 Ctrl+V 能粘贴。
3. 两边文字复制粘贴互通，中文不乱码。
4. 连续快速复制多次，不出现两边无限互传（CPU/网络无异常刷屏日志）。
5. 关闭开关后完全不同步；手动模式下复制不自动推送，点托盘推送才同步。
6. 一台设备离线时另一台复制不报错、不卡顿；离线设备上线后不补传旧内容（只同步上线后的新复制）。
7. 现有文件/消息功能不受影响，go test ./... 通过。
8. 密码管理器（如 1Password）复制密码时，自动模式下不推送到其他设备。
9. 三台设备同时在线时在一台复制，另外两台各收到一次，不出现循环转发或重复写入。

## 实现提示

- 剪贴板读写库可选 golang.design/x/clipboard（支持文字+图片，跨平台），或各平台原生调用；注意 CGO 依赖对现有构建流程（Makefile、release.yml、桌面端打包）的影响，优先选不破坏现有交叉编译的方案，必要时用 build tag 分平台实现。
- macOS 读图片注意 HiDPI 截图的原始分辨率，不要缩放。
- 监听轮询间隔和哈希去重要避免空转吃 CPU。
- 日志不要记录剪贴板内容本身，只记类型、大小、哈希前几位。
