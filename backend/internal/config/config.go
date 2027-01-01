package config

import (
	"bufio"
	"os"
	"strconv"
	"strings"
)

type Config struct {
	Addr  string
	DBDSN string
	// EncKey 设备取流凭据加密密钥（APP_ENC_KEY，base64，解码后 32 字节；缺失时 api 拒绝启动）
	EncKey          string
	Env             string
	AdminAllowCIDRs string
	TrustedProxies  []string
	CORSOrigins     []string
	// LiveBridges 设备 id → Android 桥接 TCP 地址（LIVE_BRIDGES="1=127.0.0.1:8081,2=..."）
	LiveBridges map[uint64]string
	FFmpegPath  string
	LiveHeight  string
	LiveFPS     int
	// Gitee 更新检查代理配置（token 只在服务端使用，不进客户端）。
	GiteeAPIBase string
	GiteeToken   string
	GiteeRepo    string
}

// Load 读取 .env（若存在）再读环境变量；环境变量优先。
func Load() Config {
	loadDotEnv(".env")
	return Config{
		Addr:            getenv("APP_ADDR", "0.0.0.0:8080"),
		DBDSN:           os.Getenv("DB_DSN"),
		EncKey:          getenv("APP_ENC_KEY", ""),
		Env:             getenv("APP_ENV", "dev"),
		AdminAllowCIDRs: getenv("ADMIN_ALLOW_CIDRS", "127.0.0.1/32,::1/128"),
		TrustedProxies:  splitList(os.Getenv("TRUSTED_PROXIES")),
		CORSOrigins:     splitList(os.Getenv("CORS_ORIGINS")),
		LiveBridges:     parseBridgeMap(os.Getenv("LIVE_BRIDGES")),
		FFmpegPath:      getenv("FFMPEG_PATH", "ffmpeg"),
		LiveHeight:      getenv("LIVE_HEIGHT", "360"),
		LiveFPS:         atoiDefault(os.Getenv("LIVE_FPS"), 12),
		GiteeAPIBase:    getenv("GITEE_API_BASE", "https://gitee.com/api/v5"),
		GiteeToken:      getenv("GITEE_TOKEN", ""),
		GiteeRepo:       getenv("GITEE_REPO", "kz_y/monitoring-releases"),
	}
}

// parseBridgeMap 解析 LIVE_BRIDGES="1=host:port,2=host:port"；非法项直接跳过（不猜）。
func parseBridgeMap(raw string) map[uint64]string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	out := map[uint64]string{}
	for _, item := range splitList(raw) {
		id, addr, ok := strings.Cut(item, "=")
		if !ok {
			continue
		}
		n, err := strconv.ParseUint(strings.TrimSpace(id), 10, 64)
		if err != nil || n == 0 || strings.TrimSpace(addr) == "" {
			continue
		}
		out[n] = strings.TrimSpace(addr)
	}
	return out
}

// atoiDefault 数字环境变量，非法值回落默认。
func atoiDefault(raw string, def int) int {
	if raw == "" {
		return def
	}
	n, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil {
		return def
	}
	return n
}

// splitList 逗号分隔配置项；空值返回 nil（gin.SetTrustedProxies(nil) = 不信任任何转发头）。
func splitList(raw string) []string {
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		if v := strings.TrimSpace(part); v != "" {
			out = append(out, v)
		}
	}
	return out
}

func getenv(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func loadDotEnv(path string) {
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer func() { _ = f.Close() }()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		if os.Getenv(strings.TrimSpace(k)) == "" {
			_ = os.Setenv(strings.TrimSpace(k), strings.TrimSpace(v))
		}
	}
}
