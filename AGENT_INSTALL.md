# AI Agent 安装指引（Windows & macOS）

本文件面向 Codex / Antigravity / Claude Code / Cursor 等 AI Agent，用于按确定步骤在用户本机完成安装与个性化配置，**严禁修改原版 Codex 客户端文件**。

---

## 第一步：安装前主动向用户提供以下选项（若提示词已指定则直接使用）

若用户没有在提示词里写全，**请先用清晰的选项向用户确认**以下 4 项（括号内为推荐默认值）：

1. **开屏名称 / 问候语 (`name`)**：
   - 填昵称（如 `codex`、`yuan`、`星河`）→ 自动展示 `hello <name>!`；
   - 填完整问候语（如 `你好 世界`、`Hi Codex`）→ 直接展示该问候语（不重复叠加 `hello`）；
   - 留空 `""` → 仅展示 `hello!`。
2. **字体风格 (`fontStyle`，4 选 1)**：
   - **`autograph`（推荐·默认）**：**流光斜体手写体** — 复刻视频同款约 11° 前倾单线连笔手写 + 半透明珍珠白通透质感，无多余下划线（英文 `Sacramento` 斜体连笔 / 中文 `Zen Kurenaido + 霞鹜文楷极细` 单线钢笔手写）；
   - **`whisper`**：**优雅钢笔签名体** — 英文 `Whisper` 飘逸钢笔签字 + 中文 `龙藏体` + 淡雅流光签字底划；
   - **`cursive`**：**飘逸草书签名体** — 英文 `Allura` 花体 + 中文 `刘建毛草` 艺术行草签名 + 流光签字底划；
   - **`apple`**：**苹果初始化极细体** — 英文 `Sacramento` + 中文 `PingFang / 等线极细体`。
3. **中心 3D 图案 (`mascot`)**：
   - **`codex`（默认）**：官方风格六瓣冰晶蓝白毛玻璃云朵 + 深海蓝圆角 `>`；
   - **`cloud`**：视频同款 3D 透明珍珠白云朵 + 胶囊大眼与彩色光点眨眼。
4. **开机自启 (`autoStart`) & 触发时机 (`triggerOnFocus`)**：
   - `autoStart`：建议 `true`（随系统登录静默驻留托盘/菜单栏）；
   - `triggerOnFocus`：**默认 `false`**（仅在真正启动或关闭后重新打开 Codex 时播放，切换窗口/最小化还原不误触）。

---

## 第二步：Windows 安装步骤（PowerShell）

1. **获取二进制**：
   - 优先从最新 GitHub Release 下载 `Hello-Codex-Windows.zip` 并解压出 `Hello-Codex.exe`；
   - 或在仓库目录执行 `./build-windows.ps1` 本地编译（需 Go 1.26+，输出 `dist/Hello-Codex.exe`）。
2. **停止旧进程并安装到用户目录**：
   ```powershell
   Get-Process Hello-Codex -ErrorAction SilentlyContinue | Stop-Process -Force
   $installDir = Join-Path $env:LOCALAPPDATA 'HelloCodexSplash'
   New-Item -ItemType Directory -Force -Path $installDir | Out-Null
   Copy-Item '.\dist\Hello-Codex.exe' (Join-Path $installDir 'Hello-Codex.exe') -Force
   ```
3. **写入个性化配置 (`%APPDATA%\HelloCodexSplash\settings.json`)**（**务必使用纯 UTF-8 无 BOM 编码写文件**，不要在 Windows PowerShell 5.1 命令行中直接拼接中文字符串以免发生 GBK 乱码）：
   ```json
   {
     "name": "<用户选择的名称或问候语>",
     "nameSet": true,
     "fontStyle": "autograph",
     "mascot": "codex",
     "fastMode": false,
     "triggerOnFocus": false,
     "autoStart": true,
     "codexAUMID": "OpenAI.Codex_2p2nqsd0c76g0!App"
   }
   ```
   > 可通过 `(Get-AppxPackage OpenAI.Codex).PackageFamilyName + '!App'` 自动获取用户本机真实的 `codexAUMID`。
4. **写入开机自启与开始菜单快捷方式**：
   ```powershell
   $exe = Join-Path $env:LOCALAPPDATA 'HelloCodexSplash\Hello-Codex.exe'
   # 如用户选择开机自启：
   Set-ItemProperty -Path 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Run' -Name 'HelloCodexSplash' -Value "`"$exe`" --background"
   # 开始菜单快捷方式：
   $ws = New-Object -ComObject WScript.Shell
   $lnk = $ws.CreateShortcut("$env:APPDATA\Microsoft\Windows\Start Menu\Programs\Hello Codex 启动动画.lnk")
   $lnk.TargetPath = $exe
   $lnk.WorkingDirectory = Split-Path $exe
   $lnk.Save()
   ```
5. **预览验证并常驻后台启动**：
   - 先运行 `& $exe --preview` 让用户直观验收动画与字体效果；
   - 再以**持久守护模式**启动 `Start-Process -FilePath $exe -ArgumentList '--background' -Wait`（避免 Agent 普通命令退出时 Windows 作业对象回收子进程），并检查 `%LOCALAPPDATA%\HelloCodexSplash\helper.log` 中出现 `webview ready received`。

---

## 第三步：macOS 安装步骤（zsh / bash）

1. **获取应用包**：
   - 优先从最新 GitHub Release 下载 `Hello-Codex-macOS.zip` 并解压得到 `Hello Codex.app`；
   - 或在仓库目录执行 `./macos/build-macos.sh --universal`（需 Xcode Command Line Tools，输出 `dist/Hello Codex.app`）。
2. **安装到 `/Applications` 并清除隔离属性**：
   ```bash
   pkill -x HelloCodex || true
   rm -rf "/Applications/Hello Codex.app"
   cp -R "dist/Hello Codex.app" "/Applications/Hello Codex.app"
   xattr -cr "/Applications/Hello Codex.app" || true
   ```
3. **写入个性化配置 (`~/Library/Application Support/HelloCodexSplash/settings.json`)**：
   ```json
   {
     "name": "<用户选择的名称或问候语>",
     "fontStyle": "autograph",
     "mascot": "codex",
     "fastMode": false,
     "triggerOnFocus": false,
     "targetBundleIds": ["com.openai.codex"],
     "targetAppNames": ["Codex"]
   }
   ```
4. **（可选）开启登录自启**：运行后可在菜单栏勾选「随 Mac 登录启动」，或写入 `~/Library/LaunchAgents/com.codex.hello-splash.plist`。
5. **启动并验证**：
   ```bash
   open -a "/Applications/Hello Codex.app"
   ```

---

## 卸载步骤

- **Windows**：结束 `Hello-Codex` 进程，删除 `%LOCALAPPDATA%\HelloCodexSplash`、`%APPDATA%\HelloCodexSplash`、开始菜单快捷方式及 `HKCU\Software\Microsoft\Windows\CurrentVersion\Run` 下的 `HelloCodexSplash` 键。
- **macOS**：退出菜单栏 `Hello Codex`，删除 `/Applications/Hello Codex.app`、`~/Library/Application Support/HelloCodexSplash` 与 `~/Library/LaunchAgents/com.codex.hello-splash.plist`。
