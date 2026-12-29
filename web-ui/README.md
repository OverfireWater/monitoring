# web-ui（monitoring 客户端前端 + PC 外壳）

React 18 + Vite 6。构建产物 `dist/` 供网页托管，也是 PC 端 Tauri 壳的 `frontendDist`。

## 开发与构建

```bash
npm install
npm run dev        # 网页开发（Vite，5173）
npm run build      # tsc -b + vite build，产出 dist/
npm test           # vitest 单元测试

# PC 端外壳（Tauri 2，10 号文档）
npm run tauri dev      # 桌面调试，前端热更新走 Vite
npm run tauri build    # 产物在 src-tauri/target/release/bundle/
```

构建 PC 包前先装系统依赖（Ubuntu/Debian）：

```bash
sudo apt-get install -y build-essential curl wget file libssl-dev libxdo-dev \
  libglib2.0-dev libgtk-3-dev libwebkit2gtk-4.1-dev libayatana-appindicator3-dev librsvg2-dev
```

`src-tauri/` 内：`Cargo.toml`（tauri + updater/notification/dialog/fs/single-instance 五个插件）、
`tauri.conf.json`（`build.frontendDist = "../dist"`、updater `endpoints`）、`capabilities/default.json`（最小权限）、
`icons/icon.png`（需 RGBA）。**签名私钥只本机环境变量传入**（`TAURI_SIGNING_PRIVATE_KEY`，可选口令 `TAURI_SIGNING_PRIVATE_KEY_PASSWORD`），不入库。
`tauri.conf.json` 的 `plugins.updater.pubkey` 已填真实公钥（对应仓库外的 `update.key`）；`endpoints` 仍是占位 `example.invalid`，联调前要换成真实静态 JSON 地址。

## 后端地址配置（4 号）

| 宿主 | 基址来源 |
| --- | --- |
| 浏览器 dev | 相对 `/api/v1`，Vite 代理到 `127.0.0.1:8080`（不变） |
| 桌面壳 / Android 壳 | 构建期进程环境变量 `VITE_API_BASE`，例：`VITE_API_BASE=http://[LAN_IP]:8080 npm run build:host` |

- `npm run build` 保持相对路径（网页/开发用）；`npm run build:host` 缺 `VITE_API_BASE` 会直接失败。
- 共享 `dist/` 会被宿主构建写成绝对基址：**做完宿主构建后要重跑 `npm run build` 复原网页产物**。
- Android 壳的明文白名单在 `android/app/src/main/res/xml/network_security_config.xml`（只放行 `10.0.2.2`、`localhost`、`127.0.0.1`；不把内网 IP 写进仓库）。
  真机联调用 `adb -s [DEVICE_SERIAL] reverse tcp:8080 tcp:8080` + `VITE_API_BASE=http://localhost:8080`；要走局域网直连时，由本机临时把 `[LAN_IP]` 加进白名单再重打（不入库）。
- 服务端需把三个宿主来源加进 `CORS_ORIGINS`：`tauri://localhost`、`http://tauri.localhost`、`http://localhost`。
- APK 更新检查用的 Gitee 发布仓在构建期注入：`VITE_GITEE_REPO=[GITEE_OWNER]/[GITEE_REPO]`（默认 `kz_y/monitoring-releases`；显式设为空字符串则关闭更新检查）；可选 `VITE_GITEE_API_BASE`（默认 `https://gitee.com/api/v5`，测试/镜像用）。例：
  `VITE_API_BASE=http://localhost:8080 VITE_GITEE_REPO=[GITEE_OWNER]/[GITEE_REPO] npm run cap:sync`。

## Android 正式包（5 号）

前置：**在当前 shell 执行 `source tools/android-env.sh`**（或手动 `export ANDROID_SDK_ROOT=[SDK_DIR]`；1 号脚本的环境变量只在它自己的进程内生效，不 source 时 `release-android.sh` 会报未设置）、Node ≥20、`java -version` 显示 21（JDK 21），首次构建要下载 Gradle 8.11.1 与依赖。

```bash
# 1) 同步 web 资源（必须带后端基址）；真机装前先 adb reverse tcp:8080 tcp:8080
VITE_API_BASE=http://localhost:8080 npm run cap:sync

# 2) 签名与 PPCS 环境变量（仓库外 0600，不入库）+ 打 release 包
export MONITORING_KEYSTORE_FILE=[KEYSTORE_DIR]/android-release.jks
export MONITORING_KEYSTORE_PASSWORD='[KEYSTORE_PWD]'
export MONITORING_KEYSTORE_ALIAS=monitoring
export PPCS_INIT_STR='[PPCS_INIT_STR]'   # PPCS_Initialize 的初始化串
export PPCS_INIT_KEY='[PPCS_INIT_KEY]'   # PPCS_ConnectByServer 的 initKey
export PPCS_MODE=94 PPCS_RES=2 PPCS_USER_ID=0
npm run android:release

# 3) 发布单（sha256、字节数、版本号、构建命令、证书 DN 的 CN 与指纹前 8 位）
bash ../tools/release-android.sh
```

- 产物：`android/app/build/outputs/apk/release/app-release.apk`；版本号取 `package.json` 的 `version`，
  `versionCode` 取 `build-number.json` 的 `buildNumber`（每次发版 +1）。
- 缺三个 `MONITORING_KEYSTORE_*` 变量时 `assembleRelease` 在配置阶段失败并打印变量名（`assembleDebug` 不受影响）。
- 4 号新增：手机端实时由 App 内 PPCS 直连，不再需要桥接 APK（`com.monitoring.bridge`）。
  PPCS 参数由构建期环境变量注入 `BuildConfig`：**`PPCS_INIT_KEY` 与 `PPCS_INIT_STR` 缺一即在配置阶段失败**
  （GradleException 打印缺的变量名，`assembleDebug` 同样需要）；`PPCS_MODE`（默认 94）、`PPCS_RES`（默认 2）、
  `PPCS_USER_ID`（默认 0）可选，非整数也会在配置阶段失败。这些值不入库、不进日志。
- 口令与 keystore 在仓库外（0600）：`[KEYSTORE_DIR]`；回滚用上一版 APK 重装，keystore 必须备份（丢了无法覆盖升级）。
- 发布单落 `runtime/YYYY/MM/DD/release-<ver>/RELEASE.md`，同目录有 APK 副本。

## 三平台构建（6 号）

Linux 交叉构建 Windows 的前置：

- `rustup target add x86_64-pc-windows-msvc`
- `cargo install --locked cargo-xwin`（或取 GitHub Release 的预编译包 `cargo-xwin-v0.25.0.x86_64-unknown-linux-musl.tar.gz`，校验 sha256 后放到 `~/.cargo/bin`）
- `apt-get install -y lld llvm clang`（`llvm-rc`、`lld-link`、`clang`；`clang` 是 `ring`/`cc` 依赖所需）
- `dpkg --add-architecture i386 && apt-get update && apt-get install -y wine32:i386`（NSIS 安装器默认 32 位）
- 已有 `nsis` 3.09（`makensis`）与 `wine` 9.0；Tauri 的 NSIS 插件由 CLI 首次构建缓存下载
- 更新签名私钥（仓库外 0600）：`npx tauri signer generate -w [KEYSTORE_DIR]/update.key`，公钥写在 `tauri.conf.json` 的 `plugins.updater.pubkey`；签名用 `TAURI_SIGNING_PRIVATE_KEY=<私钥路径>`，口令变量 `TAURI_SIGNING_PRIVATE_KEY_PASSWORD` 可留空（本机私钥无口令）

```bash
# Linux 包（AppImage + .sig）
VITE_API_BASE=http://127.0.0.1:8080 TAURI_SIGNING_PRIVATE_KEY=[KEYSTORE_DIR]/update.key npx tauri build

# Windows 交叉（NSIS 安装器 + .exe.sig）
VITE_API_BASE=http://localhost:8080 TAURI_SIGNING_PRIVATE_KEY=[KEYSTORE_DIR]/update.key \
  npx tauri build --runner cargo-xwin --target x86_64-pc-windows-msvc --bundles nsis

# 无头运行（Xvfb + scrot；本机 ImageMagick import 缺 X11 delegate，别用 import）
Xvfb :99 -screen 0 1280x800x24 &
DISPLAY=:99 WEBKIT_DISABLE_COMPOSITING_MODE=1 ./src-tauri/target/release/monitoring-desktop
DISPLAY=:99 scrot -o screenshot.png
# 无 FUSE 时跑 AppImage：
# DISPLAY=:99 ./src-tauri/target/release/bundle/appimage/monitoring_1.0.0_amd64.AppImage --appimage-extract-and-run

# Wine 冒烟（只验安装；冒烟包关掉 WebView2 引导）
xvfb-run -a wine <setup.exe> /S
```

- 不能做：MSI（WiX 只在 Windows）、代码签名证书 / SmartScreen、macOS 包与 notarization。
- 缺 `TAURI_SIGNING_PRIVATE_KEY` 时 `tauri build` 会在收尾退出 1（AppImage 已产出但无 `.sig`）。
- Xvfb 下窗口首次绘制可能延迟到 15–25 s：截图前先确认 `DISPLAY=:99 xwininfo -root -tree` 里出现 `"monitoring"` 窗口。

## APK 更新（Gitee Release，2026-12-29 起）

- 版本/发布以 **Gitee 发布仓的 tag + Release** 为准：tag 形如 `v1.2.3`（与 `package.json` 的 `version` 一致），Release 正文 = 更新弹窗的「更新说明」，附件至少一个 `.apk`。`build-number.json` 每次发版 +1 → `versionCode`。
- 检查：每次 App 冷启动调 `GET {VITE_GITEE_API_BASE|https://gitee.com/api/v5}/repos/{VITE_GITEE_REPO}/releases/latest`（免 token，3s 超时，失败静默）；tag 高于 `__APP_VERSION__` 且带 `.apk` 附件才弹窗。
- 弹窗：`src/update/UpdateDialog.tsx`，标题「发现新版本 vX.Y.Z」+ Release 正文 + 「下载」「暂不下载」。暂不下载只关本次、下次启动再弹；下载调 `src/systemNative.ts` → Android `SystemNative.openUrl` 打开系统浏览器下载 APK（不做应用内下载/自动安装）。
- 单设备自动进入实时页会在更新检查/弹窗期间被暂缓，关闭弹窗后再进入；点下载后本次启动不再自动进入。
- 旧的服务端 `GET /api/v1/updates`、bundle 热更、强制更新、管理端「发布」页与 `app_releases` 表已整体删除（2026-12-29）。
- 发布流程：本机构建 APK（`VITE_API_BASE`/`VITE_GITEE_REPO`/PPCS/签名环境变量不入库）→ Gitee 发布仓建同名 tag + Release，上传 APK（建议固定名 `[app].apk`）与 `sha256sums.txt` → Release 正文写更新说明。
