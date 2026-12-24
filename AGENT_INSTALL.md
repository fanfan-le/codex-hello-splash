# AI Agent 安装指引（Windows & macOS）

本文件面向 Codex / Antigravity / Claude Code / Cursor 等 AI Agent，用于按确定步骤在用户本机完成安装与个性化配置，**严禁修改原版 Codex 客户端文件**。

---

## 安装前需向用户确认的参数（若用户提示词已提供则直接使用）

1. **开屏名称 (`name`)**：显示在 `hello <name>!` 中（支持英文、中文、中英混排，或留空仅显示 `hello!`；默认 `codex`）。
2. **中心 3D 图案 (`mascot`)**：`codex`（默认，官方风格六瓣冰晶蓝白毛玻璃云朵 + `>`）或 `cloud`（3D 透明珍珠白云朵 + 胶囊大眼）。
3. **是否开机自启 (`autoStart`)**：`true` / `false`。
4. **播放速度 (`fastMode`)**：`false`（正常）或 `true`（1.45× 快速）。

---

## Windows 安装步骤（PowerShell）

1. **获取二进制**：
   - 优先从最新 GitHub Release 下载 `Hello-Codex-Windows.zip` 并解压出 `Hello-Codex.exe`；
   - 或在仓库目录执行 `./build-windows.ps1` 本地编译（需 Go 1.22+，输出 `dist/Hello-Codex.exe`）。
2. **停止旧进程并安装到用户目录**：
   ```powershell
   Get-Process Hello-Codex -ErrorAction SilentlyContinue | Stop-Process -Force
   $installDir = Join-Path $env:LOCALAPPDATA 'HelloCodexSplash'
   New-Item -ItemType Directory -Force -Path $installDir | Out-Null
   Copy-Item '.\dist\Hello-Codex.exe' (Join-Path $installDir 'Hello-Codex.exe') -Force
   ```
3. **写入个性化配置 (`%APPDATA%\HelloCodexSplash\settings.json`)**（注意：**务必使用 UTF-8 无 BOM 编码直接写入文件**，不要在 Windows PowerShell 5.1 命令行中拼接中文字符串以免发生 GBK 乱码）：
   ```json
   {
     "name": "<用户指定名称>",
     "nameSet": true,
     "mascot": "codex",
     "fastMode": false,
     "triggerOnFocus": true,
     "autoStart": true,
     "codexAUMID": "OpenAI.Codex_2p2nqsd0c76g0!App"
   }
   ```
   > 若用户本机的 `OpenAI.Codex` 包家族名不同，可用 `(Get-AppxPackage OpenAI.Codex).PackageFamilyName + '!App'` 自动填充 `codexAUMID`。
4. **（可选）写入开机自启与开始菜单快捷方式**：
   ```powershell
   $exe = Join-Path $env:LOCALAPPDATA 'HelloCodexSplash\Hello-Codex.exe'
   # 如需开机自启：
   Set-ItemProperty -Path 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Run' -Name 'HelloCodexSplash' -Value "`"$exe`" --background"
   # 开始菜单快捷方式：
   $ws = New-Object -ComObject WScript.Shell
   $lnk = $ws.CreateShortcut("$env:APPDATA\Microsoft\Windows\Start Menu\Programs\Hello Codex 启动动画.lnk")
   $lnk.TargetPath = $exe
   $lnk.WorkingDirectory = Split-Path $exe
   $lnk.Save()
   ```
5. **预览验证并常驻后台启动**（注意：AI Agent 在沙箱/作业对象中启动常驻托盘进程时，应使用守护/常驻任务模式或提醒用户从开始菜单启动，避免命令会话结束时系统回收子进程）：
   ```powershell
   & $exe --preview --fast
   Start-Process -FilePath $exe -ArgumentList '--background'
   ```

---

## macOS 安装步骤（zsh / bash）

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
     "name": "<用户指定名称>",
     "mascot": "codex",
     "fastMode": false,
     "triggerOnFocus": true,
     "targetBundleIds": ["com.openai.codex"],
     "targetAppNames": ["Codex"]
   }
   ```
4. **（可选）写入登录自启 LaunchAgent (`~/Library/LaunchAgents/com.codex.hello-splash.plist`)**：
   可通过运行后在菜单栏勾选「随 Mac 登录启动」，或直接写入指向 `/Applications/Hello Codex.app/Contents/MacOS/HelloCodex`（参数 `--background`）的 plist。
5. **启动并验证**：
   ```bash
   open -a "/Applications/Hello Codex.app"
   ```

---

## 卸载步骤

- **Windows**：结束 `Hello-Codex` 进程，删除 `%LOCALAPPDATA%\HelloCodexSplash`、`%APPDATA%\HelloCodexSplash`、开始菜单快捷方式及 `HKCU\Software\Microsoft\Windows\CurrentVersion\Run` 下的 `HelloCodexSplash` 键。
- **macOS**：退出菜单栏 `Hello Codex`，删除 `/Applications/Hello Codex.app`、`~/Library/Application Support/HelloCodexSplash` 与 `~/Library/LaunchAgents/com.codex.hello-splash.plist`。
