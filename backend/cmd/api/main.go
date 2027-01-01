package main

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"monitoring/backend/internal/admin"
	adminhandler "monitoring/backend/internal/admin/handler"
	adminservice "monitoring/backend/internal/admin/service"
	"monitoring/backend/internal/api"
	apihandler "monitoring/backend/internal/api/handler"
	apiservice "monitoring/backend/internal/api/service"
	"monitoring/backend/internal/config"
	"monitoring/backend/internal/crypto"
	"monitoring/backend/internal/domain"
	"monitoring/backend/internal/httpapi"
	"monitoring/backend/internal/infra/audit"
	"monitoring/backend/internal/infra/settings"
	"monitoring/backend/internal/livepipe"
	"monitoring/backend/internal/repo"
)

func main() {
	cfg := config.Load()
	if cfg.DBDSN == "" {
		slog.Error("DB_DSN 未配置（检查 backend/.env）")
		os.Exit(1)
	}
	encKey, err := crypto.ParseKey(cfg.EncKey)
	if err != nil {
		// 设备凭据无法解密就不启动，不静默降级；ParseKey 的错误不含密钥内容
		slog.Error("APP_ENC_KEY 未配置或非法，设备凭据无法解密", "err", err)
		os.Exit(1)
	}
	allowCIDRs, err := httpapi.ParseCIDRs(cfg.AdminAllowCIDRs)
	if err != nil {
		slog.Error("管理端来源白名单配置非法", "err", err)
		os.Exit(1)
	}
	log := newLogger(cfg.Env)
	if len(cfg.TrustedProxies) == 0 {
		log.Warn("TRUSTED_PROXIES 为空：不信任任何转发头；若经反代访问，来源白名单与限流会按反代 IP 判定")
	}
	db, err := repo.Open(cfg.DBDSN, cfg.Env, log)
	if err != nil {
		log.Error("连接数据库失败", "err", err)
		os.Exit(1)
	}
	engine, livePipe, startJanitor := mustEngine(cfg, db, log, allowCIDRs, encKey)
	janitorCtx, stopJanitor := context.WithCancel(context.Background())
	go startJanitor(janitorCtx)
	serve(engine, cfg, log)
	stopJanitor()
	livePipe.Close() // 进程退出时统一关桥接连接与 ffmpeg
}

// mustEngine 装配失败直接退出（配置错误不带着半成品对外服务）。
func mustEngine(
	cfg config.Config, db *gorm.DB, log *slog.Logger, allowCIDRs []*net.IPNet, encKey []byte,
) (*gin.Engine, *livepipe.Manager, func(context.Context)) {
	engine, pipe, janitor, err := newEngine(cfg, db, log, allowCIDRs, encKey)
	if err != nil {
		log.Error("装配失败", "err", err)
		os.Exit(1)
	}
	return engine, pipe, janitor
}

// newEngine 只做装配：仓储 → 服务 → handler → 路由分组（21 号 M2：不写业务判断）。
func newEngine(
	cfg config.Config, db *gorm.DB, log *slog.Logger, allowCIDRs []*net.IPNet, encKey []byte,
) (*gin.Engine, *livepipe.Manager, func(context.Context), error) {
	deviceRepo := repo.NewDeviceRepo(db)
	healthRepo := repo.NewHealthRepo(db)
	sessionRepo := repo.NewSessionRepo(db)
	adminRepo := repo.NewAdminRepo(db)
	clientRepo := repo.NewClientRepo(db)
	auditRepo := repo.NewAuditRepo(db)
	settingRepo := repo.NewSettingRepo(db)
	settingsSvc := settings.NewService(settingRepo)
	tx := repo.NewTxManager(db)
	auditSink := audit.NewSink(auditRepo)

	livePipe, janitor := buildLivePipe(cfg, sessionRepo, settingsSvc, log)

	if cfg.GiteeToken == "" {
		log.Warn("GITEE_TOKEN 未配置：更新检查代理将匿名请求 Gitee，可能触发 IP 限流")
	}
	clientDeps := buildClientDeps(clientDepsIn{
		deviceSvc:   apiservice.NewDeviceService(deviceRepo),
		deviceRepo:  deviceRepo,
		encKey:      encKey,
		sessionRepo: sessionRepo, healthRepo: healthRepo,
		clientRepo:  clientRepo,
		settingsSvc: settingsSvc, auditRepo: auditRepo,
		auditSink: auditSink, log: log, livePipe: livePipe,
		updateSvc: apiservice.NewUpdateService(cfg.GiteeAPIBase, cfg.GiteeToken, cfg.GiteeRepo),
	})
	sessionSvc := adminservice.NewSessionService(adminRepo, auditRepo, log)
	adminDeps := admin.Deps{
		Session: adminhandler.NewSessionHandler(sessionSvc, cfg.Env != "dev"),
		Devices: adminhandler.NewDeviceHandler(adminservice.NewDeviceService(deviceRepo, deviceRepo, tx, auditRepo)),
		Clients: adminhandler.NewClientHandler(adminservice.NewClientService(clientRepo, tx, auditRepo, deviceRepo)),
		AuditH:  adminhandler.NewAuditHandler(adminservice.NewAuditService(auditRepo)),
		Overview: adminhandler.NewOverviewHandler(
			adminservice.NewOverviewService(overviewStore{deviceRepo, clientRepo, sessionRepo}, auditRepo),
		),
		Settings:   adminhandler.NewSettingHandler(adminservice.NewSettingService(settingRepo, tx, auditRepo, settingsSvc)),
		Auth:       sessionRepo,
		Renewer:    sessionSvc,
		Secure:     cfg.Env != "dev",
		AllowCIDRs: allowCIDRs,
		Audit:      auditSink,
		Log:        log,
	}

	gin.SetMode(modeOf(cfg.Env))
	engine := gin.New()
	if err := engine.SetTrustedProxies(cfg.TrustedProxies); err != nil {
		return nil, livePipe, nil, err
	}
	// 跨源放行（3 号 M1）：engine 级，覆盖无 OPTIONS 路由的预检；不进 api/admin 分组链。
	engine.Use(httpapi.CORS(cfg.CORSOrigins, 600*time.Second))
	api.RegisterPublic(engine, clientDeps)
	api.Register(engine, clientDeps)
	admin.Register(engine, adminDeps)
	return engine, livePipe, janitor, nil
}

// clientDepsIn 客户端装配的依赖集合（抽出来只为控制函数长度）。
type clientDepsIn struct {
	deviceSvc   *apiservice.DeviceService
	deviceRepo  *repo.DeviceRepo
	encKey      []byte
	sessionRepo *repo.SessionRepo
	healthRepo  *repo.HealthRepo
	clientRepo  *repo.ClientRepo
	settingsSvc *settings.Service
	auditRepo   *repo.AuditRepo
	auditSink   audit.Sink
	log         *slog.Logger
	livePipe    apihandler.LivePipe
	updateSvc   *apiservice.UpdateService
}

// buildClientDeps 组装客户端分组依赖（26 号起含实时会话与更新检查）。
func buildClientDeps(in clientDepsIn) api.Deps {
	return api.Deps{
		Devices:  apihandler.NewDeviceHandler(in.deviceSvc),
		Playback: apihandler.NewPlaybackHandler(in.deviceSvc),
		Credentials: apihandler.NewCredentialHandler(
			apiservice.NewCredentialService(in.deviceRepo, in.encKey).WithAudit(in.auditRepo),
		),
		Live: apihandler.NewLiveHandler(
			apiservice.NewLiveService(in.sessionRepo).
				WithDevices(in.deviceSvc).
				WithConfig(in.settingsSvc).
				WithAudit(in.auditRepo),
		),
		Stream: apihandler.NewStreamHandler(in.deviceSvc, in.livePipe),
		Health: apihandler.NewHealthHandler(apiservice.NewHealthService(in.healthRepo)),
		Enroll: apihandler.NewEnrollHandler(
			apiservice.NewEnrollService(in.clientRepo).WithConfig(in.settingsSvc).WithAudit(in.auditRepo),
		),
		Update: apihandler.NewUpdateHandler(in.updateSvc),
		Ticket: in.sessionRepo,
		Audit:  in.auditSink,
		Log:    in.log,
	}
}

// overviewStore 把两个仓储拼成概览端口（只做适配，不含业务）。
type overviewStore struct {
	devices  *repo.DeviceRepo
	clients  *repo.ClientRepo
	sessions *repo.SessionRepo
}

func (o overviewStore) DeviceCountByStatus(ctx context.Context) (map[int8]int64, error) {
	return o.devices.CountByStatus(ctx)
}

func (o overviewStore) ClientCountByStatus(ctx context.Context) (map[int8]int64, error) {
	return o.clients.CountByStatus(ctx)
}

// CountActiveLiveSessions 概览里的「当前实时会话数」。
func (o overviewStore) CountActiveLiveSessions(ctx context.Context) (int64, error) {
	return o.sessions.CountActiveLiveSessions(ctx)
}

// MonthLiveBytes 概览里的「本月出流量」。
func (o overviewStore) MonthLiveBytes(ctx context.Context, monthStart time.Time) (uint64, error) {
	return o.sessions.MonthLiveBytes(ctx, monthStart)
}

func modeOf(env string) string {
	if env == "dev" {
		return gin.DebugMode
	}
	return gin.ReleaseMode
}

func newLogger(env string) *slog.Logger {
	level := slog.LevelInfo
	if env == "dev" {
		level = slog.LevelDebug
	}
	return slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: level}))
}

func serve(engine *gin.Engine, cfg config.Config, log *slog.Logger) {
	srv := &http.Server{Addr: cfg.Addr, Handler: engine, ReadHeaderTimeout: 10 * time.Second}
	go func() {
		log.Info("monitoring api 启动", "addr", cfg.Addr, "env", cfg.Env)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Error("监听失败", "err", err)
			os.Exit(1)
		}
	}()
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	<-stop
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil {
		log.Error("优雅退出失败", "err", err)
	}
}

// buildLivePipe 造实时管线与台账/回收任务：媒体会话写 live_bridge_sessions，
// 后台每分钟回收无心跳与超时长的会话（26 号 M3）。
func buildLivePipe(
	cfg config.Config, sessionRepo *repo.SessionRepo, settings *settings.Service, log *slog.Logger,
) (*livepipe.Manager, func(context.Context)) {
	// 单次时长上限只有这一个来源：settings 里的 live.session_max_minutes（缺省 30 分钟）。
	// 之前 janitor 用常量、API 用 settings，两边会打架，这里统一。
	maxMin := domain.DefaultLiveSessionMaxMin
	got, err := settings.LiveSettings(context.Background())
	if err != nil {
		// 读不到设置就不猜：直接用默认值并留下明确日志（不静默）
		log.Warn("读取实时会话时长设置失败，按默认值处理", "default_minutes", maxMin, "err", err.Error())
	} else if got.SessionMaxMin > 0 {
		maxMin = got.SessionMaxMin
	}
	maxDur := time.Duration(maxMin) * time.Minute

	recorder := apiservice.NewLiveSessionRecorder(sessionRepo, log)
	pipe := livepipe.NewManagerWithObserver(livepipe.Config{
		FFmpeg: cfg.FFmpegPath, Height: cfg.LiveHeight, FPS: cfg.LiveFPS, MaxDuration: maxDur,
	}, func(id uint64) (string, bool) {
		addr, ok := cfg.LiveBridges[id]
		return addr, ok
	}, log, recorder)
	janitor := func(ctx context.Context) {
		apiservice.StartLiveJanitor(ctx, sessionRepo, log, time.Minute, domain.LiveHeartbeatTimeout, maxDur)
	}
	return pipe, janitor
}
