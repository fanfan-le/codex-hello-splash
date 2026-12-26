# Hello Codex — 苹果风 Codex 双端开屏启动动画助手（Windows & macOS）

<p align="center">
  <img src="assets/icon.png" width="110" alt="Hello Codex Icon" />
</p>

一款独立运行的 **Windows 系统托盘 / macOS 菜单栏**开屏启动动画小助手，**不修改原版 Codex 客户端任何文件**。默认在启动或关闭窗口后重开 Codex 时，弹出参考 Apple 初始化「Hello」风格的无边框圆角极光毛玻璃开屏动画：

## 🎬 效果演示（60fps 实机动画）

<p align="center">
  <img src="docs/media/demo-preview.gif" width="760" alt="Hello Codex 60fps 开屏动画演示" />
</p>

<p align="center">
  <a href="docs/media/Hello-Codex-Demo-16x9.mp4"><b>▶ 观看 / 下载 16:9 横屏 60fps 完整有声版（1080p MP4）</b></a>
  &nbsp;·&nbsp;
  <a href="docs/media/Hello-Codex-Douyin-9x16.mp4"><b>📱 下载 9:16 抖音竖屏 60fps 版（1080×1920 MP4）</b></a>
  &nbsp;·&nbsp;
  <a href="docs/media/Hello-Codex-Douyin-Cover.png"><b>🖼 抖音竖屏封面图</b></a>
</p>

1. **4 套手写签名 / 苹果风字体自由选**：默认 **流光斜体手写体**（复刻参考图约 11° 前倾单线连笔 + 半透明珍珠白通透质感，英文 `Sacramento` / 中文 `Zen Kurenaido + 霞鹜文楷极细`，无多余下划线），并内置 **优雅钢笔签名（Whisper + 龙藏）**、**飘逸草书签名（Allura + 刘建毛草）**、**苹果极细体** 随时一键切换；支持**自由自定义任意中英文名称或完整问候语**。
2. **四区流动极光毛玻璃背景**：薄荷青、薰衣草紫、暖香槟蜜桃斜向高光与皇家钴蓝平滑融合 + 抗色带细颗粒质感。
3. **感叹号流光变形 & 双 3D 图案一键切换**：
   - **Codex 3D 徽标（默认）**：六瓣冰晶蓝白毛玻璃云朵 + 深海蓝圆角 `>`；
   - **3D 透明小云朵**：3D 珍珠白半透明小云朵 + 黑色胶囊大眼与彩色光点眨眼。
4. **只在启动时优雅触发**：默认仅在**冷启动或关闭(`X`)后重新打开 Codex** 时触发（切窗口、最小化还原不打扰）；支持点按、向上轻扫、滚轮上滑或按 `Space` / `Enter` / `Esc` 随时跳过。

中文手写字体会将去重、排序后的字符放入 Google Fonts 请求，连接失败时会尝试 fonts.loli.net。网络较慢时先用本机字体播放。若不希望请求在线字体，请选择「苹果极细体」。

---

## 🤖 使用 AI Agent 一键安装（推荐提示词）

如果你正在使用 **Codex / Antigravity / Claude Code / Cursor** 等 AI Agent，**直接复制下面任意一段提示词发给它**，Agent 会自动按 [AGENT_INSTALL.md](AGENT_INSTALL.md) 适配你的 Windows 或 macOS 系统完成安装和自定义配置：

### 1. 一键安装并自定义你的专属名称

```text
请帮我从 GitHub 仓库 https://github.com/fanfan-le/codex-hello-splash 安装 Codex 开屏启动动画助手（严格遵循仓库内 AGENT_INSTALL.md 指引，不要修改原版 Codex 程序）：
1. 安装前请先向我提供选项确认：开屏名称/问候语、字体风格（流光斜体手写 / 优雅钢笔签名 / 飘逸草书签名 / 苹果极细体）、中心 3D 图案（Codex 3D 徽标 / 3D 透明小云朵）以及是否开机自启；
2. 根据我当前系统（Windows 或 macOS）下载最新 Release 或本地编译安装；
3. 仅在启动或关闭后重开 Codex 时显示（切窗口不弹出），完成后启动到系统托盘/菜单栏并帮我预览验证。
```

### 2. 已安装后，让 Agent 帮你改名或升级到最新版

```text
请帮我把本机已安装的 Codex 开屏启动动画助手（https://github.com/fanfan-le/codex-hello-splash）更新到最新版本，并将开屏名称修改为「新名字」，重启托盘助手后预览一次。
```

### 3. 一键彻底卸载提示词

```text
请参照 https://github.com/fanfan-le/codex-hello-splash 的 AGENT_INSTALL.md 卸载指引，帮我彻底停止并清理本机的 Hello Codex 开屏启动动画助手、开机自启项与配置文件（保留原版 Codex 不动）。
```

---

## 快速体验（网页独立预览）

直接双击打开根目录的 **`Hello-Codex-Preview.html`**，即可在浏览器中即时体验：
- 点击顶部悬浮栏 **`✎ 改名称`** 随时输入任意中英文名称；
- 一键切换 **Codex 3D 徽标 / 3D 透明小云朵**、**正常 / 快速**、**悬浮卡片 / 全屏**。

---

## 手动安装与源码编译

### Windows（Windows 10 / 11，需系统自带 Edge WebView2 Runtime）

1. 从 [GitHub Releases](../../releases) 下载 `Hello-Codex-Windows.zip` 并解压。
2. 双击运行 **`Hello-Codex.exe`**（首次启动播放一次预览并常驻右下角系统托盘）。
3. 默认仅在启动或关闭窗口后重开 **OpenAI Codex** 时播放。切回前台触发可在托盘菜单中开启。
4. 右键托盘小图标可随时操作：
   - **打开 Codex（带开屏动画）**
   - **重新预览动画**
   - **自定义名称（当前：xxx）...**（弹出毛玻璃改名窗，支持中文输入法与实时预览）
   - **图案：Codex 3D 徽标 / 3D 透明小云朵**
   - **快速播放模式**（1.45×）
   - **切回 Codex 前台时也触发**（离开 Codex ≥ 8 秒后切回触发，可按需开关）
   - **随 Windows 开机自启**

> 命令行参数：`--preview`（单次预览后退出）、`--launch`（启动 Codex 并播放）、`--background`（静默驻留托盘）、`--name "你的名字"`、`--font autograph|whisper|cursive|apple`、`--mascot codex|cloud`、`--fast`。

#### Windows 本地源码编译

```powershell
# 需 Go 1.26+（纯 Go 零 CGO 编译，单文件免外部 DLL）
./build-windows.ps1 -Zip
# 产物位于 dist/Hello-Codex.exe 与 dist/Hello-Codex-Windows.zip
```

---

### macOS（macOS 13+，Apple Silicon + Intel 双架构 Universal Binary）

1. 从 [GitHub Releases](../../releases) 下载 `Hello-Codex-macOS.zip` 并解压。
2. 将 **`Hello Codex.app`** 拖入「应用程序」文件夹。
3. 双击运行，点击顶部菜单栏小云朵图标，选择 **「自定义名称…」** 或 **「打开 Codex（带开屏动画）」**。
4. 默认仅在启动或关闭窗口后重开 Codex 时播放。切回前台触发可在菜单栏中开启。

> 说明：本工具未购买 Apple 开发者公证签名，首次在 macOS 打开若提示“无法验证开发者”，请在「系统设置 → 隐私与安全性」点击「仍要打开」，或在终端执行 `xattr -cr "/Applications/Hello Codex.app"`。

#### macOS 本地源码编译

```bash
# 仅需系统 Xcode Command Line Tools（swiftc），零第三方依赖
chmod +x macos/build-macos.sh

# 编译双架构 Universal Binary（arm64 + x86_64）并打包 zip：
./macos/build-macos.sh --universal --zip

# 或仅编译当前芯片架构：
./macos/build-macos.sh
```

---

## 项目结构

```text
codex-hello-splash/
├── assets/
│   ├── splash.html            # 双端共用单源开屏动画（内嵌 Apple Hello 风格手写字体）
│   ├── icon.ico               # Windows 多尺寸托盘图标
│   └── icon.png               # 512×512 透明源图标（macOS 自动生成 .icns）
├── docs/
│   └── media/                 # 60fps 横屏演示视频、9:16 抖音竖屏版、封面图与 README 动图预览
├── Hello-Codex-Preview.html   # 开箱即看的独立浏览器预览页
├── AGENT_INSTALL.md           # 供 AI Agent 自动执行的双端标准安装/卸载指引
├── main_windows.go            # Windows 托盘常驻、单实例锁与右键菜单
├── webview_windows.go         # Windows DWM 透明无边框预热 WebView2 悬浮窗 & 毛玻璃改名窗
├── watcher_windows.go         # OpenAI.Codex 冷启动/还原/切回前台智能监听
├── settings_windows.go        # 配置持久化与开机自启注册表管理
├── build-windows.ps1          # Windows 一键编译打包脚本
├── macos/
│   ├── Sources/main.swift     # macOS 原生 AppKit + 透明 WKWebView 菜单栏助手
│   ├── Sources/WindowPresence.swift  # 窗口出现、最小化还原和重开判定
│   ├── Info.plist             # LSUIElement 菜单栏应用配置
│   └── build-macos.sh         # macOS Universal（arm64 + x86_64）打包脚本
└── .github/workflows/
    └── release.yml            # GitHub Actions 双端自动编译与 Release 发布
```

## License

MIT
