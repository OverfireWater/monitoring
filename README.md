# Monitoring

自建的家庭摄像头监控客户端：Android 手机看实时画面，Go 服务端 + Vue 管理端自托管。
设备指纹准入、免账号；实时画面在 Android 原生播放页里通过设备 P2P（PPCS）直连摄像头。

> **非官方项目**：与摄像头厂商及 PPCS SDK 供应商无关联、未获其背书。仓库**不包含**原厂 APK、厂商 SDK 二进制（`libPPCS_API.so` / `libopenssl.so`）、设备凭据、账号口令与任何真实用户数据；这些内容必须由使用者自行准备且遵守所在地法律与厂商条款。

## 功能

- 设备准入：指纹注册 → 管理端放行 → 短期票据；支持多台设备与设备能力矩阵。
- 实时画面：Android 原生播放页（HEVC / MediaCodec / SurfaceView，PPCS 直连）、多镜头通道切换、云台方向 / 数字变焦 / AOV 校准流程、机型门控。
- APK 更新：每次冷启动查询 Gitee 发布仓最新 Release；有更高版本时弹窗展示更新说明，提供「下载」「暂不下载」，下载通过系统浏览器完成。
- 管理端：概览 / 设备 / 客户端准入 / 审计 / 设置（Vue 3 + Element Plus）。
- 服务端：Go + Gin + GORM + MySQL 5.7，goose 迁移，审计、限流、CSRF、来源白名单、CORS 白名单。

## 仓库结构

| 路径 | 说明 |
| --- | --- |
| `backend/` | Go API（客户端 `/api/v1`、管理端 `/admin/v1`）、迁移、门禁脚本、docker-compose |
| `admin-ui/` | 管理端（Vue 3 + Element Plus，构建产物由 Nginx 托管） |
| `web-ui/` | 页面端（React + Vite）与 Android 原生壳（Capacitor）；桌面 Tauri 壳保留 |
| `android-bridge/` | 旧「桥接 APK」方案，保留备查（当前 App 已改为原生直连） |
| `tools/` | Android 构建环境与发布辅助脚本 |
| 内部文档 | 设计/取证/运维文档不在公开仓库（`docs/` 为内部目录） |

## 快速开始

前置：Go 1.26+、Node.js ≥20、MySQL 5.7；Android 构建另需 JDK 21 与 Android SDK；Docker 可选。

### 服务端

```bash
cd backend
cp .env.example .env     # 填 DB_DSN、APP_ENC_KEY（base64 的 32 字节随机密钥）等
go run ./cmd/migrate -cmd up
echo '<口令>' | go run ./cmd/admin-passwd -username admin   # 初始化管理员
go run ./cmd/api
```

更多（容器部署、门禁脚本、路由清单）：见 `backend/README.md`。生产环境请使用 HTTPS 反代，不要把管理端 8081 或 API 直接暴露到公网。

### 管理端

```bash
cd admin-ui && npm ci && npm run dev     # http://127.0.0.1:5174
```

生产：`backend/docker-compose.yml` 同时构建 api + admin-ui（Nginx 只监听 `127.0.0.1:8081`，同源反代 `/admin/v1/`）。

**管理端**：由部署者自行配置访问地址（不随仓库公开）。

### Android / 页面端

```bash
cd web-ui && npm ci
export ANDROID_SDK_DIR=<sdk>; source ../tools/android-env.sh   # 暴露 ANDROID_SDK_ROOT / adb

# 1) 自备厂商 SDK（仓库不含）：放到 web-ui/android/app/src/main/jniLibs/<abi>/
#    libPPCS_API.so、libopenssl.so；并自备 PPCS_INIT_KEY / PPCS_INIT_STR 等初始化参数
export PPCS_INIT_KEY='<PPCS_INIT_KEY>' PPCS_INIT_STR='<PPCS_INIT_STR>'
export PPCS_MODE=94 PPCS_RES=2 PPCS_USER_ID=0

# 2) 同步 web 资源并构建（后端基址与更新检查的发布仓）
export VITE_API_BASE='https://<your-backend>'
export VITE_GITEE_REPO='kz_y/monitoring-releases'   # 默认即此值
npm run cap:sync

# 3) debug / release
cd android && ./gradlew assembleDebug
# release 另需 MONITORING_KEYSTORE_FILE / MONITORING_KEYSTORE_PASSWORD / MONITORING_KEYSTORE_ALIAS
```

版本号唯一真源是 `web-ui/package.json` 的 `version`；`versionCode` 取 `build-number.json` 的 `buildNumber`。构建细节见 `web-ui/README.md`。

### 下载与更新

- 发行版下载：<https://gitee.com/kz_y/monitoring-releases>（每个 Release 的正文是更新说明，附件至少一个 `.apk`）。
- 发布规则：tag 形如 `vX.Y.Z` 且与 `web-ui/package.json` 的 `version` 一致；`build-number.json` 每次发版 +1 → `versionCode`。
- 客户端在构建期用 `VITE_GITEE_REPO=kz_y/monitoring-releases` 指定发布仓，每次冷启动查询 `GET https://gitee.com/api/v5/repos/{owner}/{repo}/releases/latest`；tag 更高且带 `.apk` 附件时弹出更新说明与「下载 / 暂不下载」。
- 旧的服务端发布管理（管理端「发布」页、`/api/v1/updates`、`/admin/v1/releases`、`app_releases` 表）已删除。

## 安全与隐私

- 不采集遥测；数据与凭据存于你自建的 MySQL 与本地环境变量（`.env` 等不入库）。
- 管理端与 API 请通过 HTTPS 反代暴露；保持 `ADMIN_ALLOW_CIDRS`/`CORS_ORIGINS` 最小化。
- 发现安全问题请通过 GitHub 私下渠道联系维护者，不要在公开 issue 贴设备凭据、token 或截图。

## 许可与使用声明

本项目采用 MIT 许可证（见 [LICENSE](LICENSE)），并附加以下使用声明：

- 本项目为非盈利项目，仅供学习、研究、个人自用；请勿用于任何商业盈利、违法、黑产或其他不当用途。
- 因使用、修改或分发本项目及其衍生内容所造成的一切问题与后果，由使用者自行承担；作者不承担任何责任。
- 如本项目内容侵犯了您的合法权益，请通过 GitHub / Gitee 联系作者，作者将在核实后尽快删除相关内容。
