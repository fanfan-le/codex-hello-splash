# hello 花海！ — Codex 双端开屏动画助手（Windows & macOS）

<p align="center">
  <img src="assets/icon.png" width="110" alt="Hello 花海 Codex Icon" />
</p>

一款独立运行的 **Windows 托盘 / macOS 菜单栏**开屏动画小助手，**不修改原版 Codex 客户端任何文件**。每次打开 Codex 时，弹出无边框圆角极光毛玻璃开屏动画：

1. **极光毛玻璃背景**：薄荷青、薰衣草紫、暖香槟蜜桃斜向高光与皇家钴蓝四区流动极光 + 抗色带细颗粒质感。
2. **真笔锋逐笔书写 & 自由自定义名称**：默认展示 `hello 花海！`（连笔英文 `hello` + 真实华文行楷逐笔 `花海`），同时支持在托盘菜单 / 菜单栏 / 预览页中**一键改为任意中文、英文或中英混排名称**（甚至留空仅显示 `hello！`），自动适配书法字体、动态居中缩放并精准衔接感叹号流光！
3. **感叹号流光变形**：感叹号化作星芒流光描边，凝结为 3D 质感中心徽标并滑入居中，附带彩色光点眨眼互动。
4. **双图案一键切换**：
   - **Codex 3D 徽标**（默认）：还原官方六瓣冰晶蓝白毛玻璃云朵 + 深海蓝圆角 `>` 符号；
   - **3D 透明小云朵**：还原经典 3D 珍珠白半透明小云朵 + 黑色胶囊大眼与彩色光点眨眼。
5. **丝滑交接与手势跳过**：支持点击、向上轻扫、滚轮上滑或按 `Space` / `Enter` / `Esc` 提前进入；结束时极光卡片先淡出、中心 3D 徽标短暂停留后无缝显露 Codex 主界面。

---

## 快速体验（网页独立预览）

直接双击打开根目录的 **`Hello-Huahai-Preview.html`**，即可在浏览器中即时预览、切换 **Codex 3D 徽标 / 3D 透明小云朵**、切换播放速度及悬浮卡片/全屏模式。

---

## 安装与使用

### Windows（Windows 10 / 11，需已安装系统自带 Edge WebView2 Runtime）

1. 从 [GitHub Releases](../../releases) 下载 `Hello-Huahai-Codex-Windows.zip` 并解压（或直接运行本地编译脚本）。
2. 双击运行 **`Hello-Huahai-Codex.exe`**（首次启动会播放一次欢迎预览并常驻右下角系统托盘）。
3. 以后照常从开始菜单、桌面或任务栏点击 **OpenAI Codex**（包括冷启动、从托盘重开、从任务栏最小化还原、以及离开 8 秒后切回 Codex 前台），都会自动触发开屏动画。
4. 右键托盘小图标可随时操作：
   - **打开 Codex（带开屏动画）**
   - **重新预览动画**
   - **自定义名称（当前：xxx）...**（弹出毛玻璃改名窗，支持中文输入法实时预览与一键预设）
   - **图案：Codex 3D 徽标 / 3D 透明小云朵**
   - **快速播放模式**（1.45×）
   - **切回 Codex 前台时也触发**（离开 Codex ≥ 8 秒后再次切回自动播放，可按需开关）
   - **随 Windows 开机自启**

> 命令行参数：`--preview`（单次预览后退出）、`--launch`（立即启动 Codex 并播放）、`--background`（静默驻留托盘）、`--name "你的名字"`、`--mascot codex|cloud`、`--fast`。

#### Windows 本地源码编译

```powershell
# 需 Go 1.22+（纯 Go 零 CGO 编译，单文件免外部 DLL）
./build-windows.ps1 -Zip
# 产物位于 dist/Hello-Huahai-Codex.exe 与 dist/Hello-Huahai-Codex-Windows.zip
```

---

### macOS（macOS 13+，Apple Silicon + Intel 双架构 Universal Binary）

1. 从 [GitHub Releases](../../releases) 下载 `Hello-Huahai-Codex-macOS.zip` 并解压。
2. 将 **`Hello Huahai Codex.app`** 拖入「应用程序」文件夹。
3. 双击运行，点击顶部菜单栏小云朵图标，选择 **「打开 Codex（带开屏动画）」**。
4. 以后照常点击原来的 Codex 图标启动或切回，即可自动播放开屏动画；菜单栏同样支持**自定义名称**、切换图案、快速播放、切回前台触发、重新预览与随 Mac 登录启动。

> 说明：本工具未购买 Apple 开发者公证签名，首次在 macOS 打开若提示“无法验证开发者”，请在「系统设置 → 隐私与安全性」点击「仍要打开」，或在终端执行 `xattr -cr "/Applications/Hello Huahai Codex.app"`。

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
codex-hello-huahai/
├── assets/
│   ├── splash.html            # 双端共用单源开屏动画（Windows go:embed & macOS Bundle）
│   ├── icon.ico               # Windows 多尺寸托盘图标
│   └── icon.png               # 512×512 透明源图标（macOS 自动生成 .icns）
├── Hello-Huahai-Preview.html  # 开箱即看的独立浏览器预览页
├── main_windows.go            # Windows 托盘常驻、单实例锁与右键菜单
├── webview_windows.go         # Windows DWM 透明无边框预热 WebView2 悬浮窗
├── watcher_windows.go         # OpenAI.Codex 窗口启动监听与 AUMID 启动器
├── settings_windows.go        # 配置持久化与开机自启注册表管理
├── build-windows.ps1          # Windows 一键编译打包脚本
├── macos/
│   ├── Sources/main.swift     # macOS 原生 AppKit + 透明 WKWebView 菜单栏助手
│   ├── Info.plist             # LSUIElement 菜单栏应用配置
│   └── build-macos.sh         # macOS Universal（arm64 + x86_64）打包脚本
└── .github/workflows/
    └── release.yml            # GitHub Actions 双端自动编译与 Release 发布
```

## License

MIT
