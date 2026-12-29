package service

import (
	"context"
	"encoding/json"
	"strconv"
	"sync"
	"time"

	"monitoring/backend/internal/domain"
)

// DeviceLookup 设备归属查询端口（复用 DeviceService.Get：内部已是 GetForClient，26 号 N4 要求开流前校验归属）。
type DeviceLookup interface {
	Get(ctx context.Context, clientID, deviceID uint64) (domain.Device, error)
}

// LiveStore 实时会话的存储端口（由 repo.SessionRepo 实现）。
type LiveStore interface {
	CreateLiveSession(ctx context.Context, s domain.LiveSession, ip []byte) (uint64, error)
	CountActiveLiveSessions(ctx context.Context) (int64, error)
	GetLiveSession(ctx context.Context, clientDeviceID, id uint64) (domain.LiveSession, error)
	TouchLiveHeartbeat(ctx context.Context, clientDeviceID, id uint64, at time.Time) error
	EndLiveSession(ctx context.Context, clientDeviceID, id uint64, at time.Time, reason string) error
	MonthLiveBytes(ctx context.Context, monthStart time.Time) (uint64, error)
	ReapIdleLiveSessions(ctx context.Context, cutoff, at time.Time) (int64, error)
}

// LiveConfig 实时取流的设置读取端口。
type LiveConfig interface {
	LiveSettings(ctx context.Context) (domain.LiveSettings, error)
}

// LiveService 实时取流会话编排（26 号 M3/M4）：并发上限、月流量护栏、心跳回收。
type LiveService struct {
	mu      sync.Mutex // 串行化「计数 + 建会话」，防并发绕过并发上限（review-26 N2）
	store   LiveStore
	devices DeviceLookup
	cfg     LiveConfig
	audit   AuditWriter
	now     func() time.Time
}

// NewLiveService 构造实时会话服务。
func NewLiveService(store LiveStore) *LiveService {
	return &LiveService{store: store, now: time.Now}
}

// WithDevices 注入设备归属校验。
func (s *LiveService) WithDevices(d DeviceLookup) *LiveService { s.devices = d; return s }

// WithConfig 注入设置读取。
func (s *LiveService) WithConfig(cfg LiveConfig) *LiveService { s.cfg = cfg; return s }

// WithAudit 注入审计写入。
func (s *LiveService) WithAudit(a AuditWriter) *LiveService { s.audit = a; return s }

// Start 开始实时取流：并发上限 1、当月流量护栏、单次时长上限。
func (s *LiveService) Start(
	ctx context.Context, clientID, deviceID uint64, ip, transport string,
) (domain.LiveStartResult, error) {
	if clientID == 0 || deviceID == 0 {
		return domain.LiveStartResult{}, domain.ErrValidation
	}
	if transport == "" {
		transport = domain.LiveTransportWebRTC
	}
	settings, err := s.settings(ctx)
	if err != nil {
		return domain.LiveStartResult{}, err
	}
	now := s.now()
	s.mu.Lock()
	defer s.mu.Unlock()
	// 并发计数前先回收过期会话（26 号 M1：无心跳 90 s 回收），否则死会话永久占位
	if _, err := s.store.ReapIdleLiveSessions(ctx, now.Add(-domain.LiveHeartbeatTimeout), now); err != nil {
		return domain.LiveStartResult{}, err
	}
	active, err := s.store.CountActiveLiveSessions(ctx)
	if err != nil {
		return domain.LiveStartResult{}, err
	}
	if active >= int64(settings.MaxConcurrent) {
		return domain.LiveStartResult{}, domain.ErrConflict
	}
	if err := s.checkDevice(ctx, clientID, deviceID); err != nil {
		return domain.LiveStartResult{}, err
	}
	session := domain.LiveSession{
		ClientDeviceID: clientID, DeviceID: deviceID, Transport: transport,
		StartedAt: now, LastHeartbeat: &now,
	}
	id, err := s.store.CreateLiveSession(ctx, session, ipBytes(ip))
	if err != nil {
		return domain.LiveStartResult{}, err
	}
	session.ID = id
	res := domain.LiveStartResult{Session: session}
	degraded, degradeReason := s.monthGuard(ctx, now, settings)
	if degraded {
		res.Degraded, res.DegradeReason = true, degradeReason
		s.writeAudit(ctx, clientID, "live.degrade", map[string]string{
			"reason": degradeReason, "sessionId": strconv.FormatUint(id, 10),
		})
	}
	s.writeAudit(ctx, clientID, "live.start", map[string]string{
		"deviceId": strconv.FormatUint(deviceID, 10), "transport": transport,
		"degraded": strconv.FormatBool(res.Degraded),
	})
	return res, nil
}

// checkDevice 设备归属 + 启用状态 + 实时能力校验（26 号 N4：越权/不存在的设备不能开流）。
func (s *LiveService) checkDevice(ctx context.Context, clientID, deviceID uint64) error {
	if s.devices == nil {
		return domain.ErrForbidden
	}
	device, err := s.devices.Get(ctx, clientID, deviceID)
	if err != nil {
		return err
	}
	if device.Status != domain.DeviceStatusEnabled {
		return domain.ErrForbidden
	}
	if device.Capabilities&domain.CapLive == 0 || !device.LiveBridge {
		return domain.ErrForbidden
	}
	return nil
}

// Heartbeat 刷新心跳；超过无心跳阈值或单次上限的会话会被回收。
func (s *LiveService) Heartbeat(ctx context.Context, clientID, id uint64) (domain.LiveSession, error) {
	if clientID == 0 || id == 0 {
		return domain.LiveSession{}, domain.ErrValidation
	}
	now := s.now()
	if err := s.store.TouchLiveHeartbeat(ctx, clientID, id, now); err != nil {
		return domain.LiveSession{}, err
	}
	session, err := s.store.GetLiveSession(ctx, clientID, id)
	if err != nil {
		return domain.LiveSession{}, err
	}
	limitSettings, err := s.mustSettings(ctx)
	if err != nil {
		return domain.LiveSession{}, err
	}
	limit := time.Duration(limitSettings.SessionMaxMin) * time.Minute
	if now.Sub(session.StartedAt) >= limit {
		if err := s.store.EndLiveSession(ctx, clientID, id, now, domain.LiveEndMaxDur); err != nil {
			return domain.LiveSession{}, err
		}
		session.EndedAt, session.EndReason = &now, domain.LiveEndMaxDur
		s.writeAudit(ctx, clientID, "live.stop", map[string]string{"reason": domain.LiveEndMaxDur})
	}
	return session, nil
}

// Stop 客户端主动结束会话。
func (s *LiveService) Stop(ctx context.Context, clientID, id uint64) error {
	if clientID == 0 || id == 0 {
		return domain.ErrValidation
	}
	if err := s.store.EndLiveSession(ctx, clientID, id, s.now(), domain.LiveEndClient); err != nil {
		return err
	}
	s.writeAudit(ctx, clientID, "live.stop", map[string]string{"reason": domain.LiveEndClient})
	return nil
}

// monthGuard 当月流量护栏：超配额 70% 时降级到快照模式（26 号 M3）。
func (s *LiveService) monthGuard(ctx context.Context, now time.Time, settings domain.LiveSettings) (bool, string) {
	monthStart := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location())
	used, err := s.store.MonthLiveBytes(ctx, monthStart)
	if err != nil {
		// 读取失败不能静默当成「不降级」——月流量护栏失效要可见（review-26 N9）
		s.writeAudit(ctx, 0, "live.month_guard_error", map[string]string{"error": err.Error()})
		return false, ""
	}
	budget := uint64(settings.MonthlyBudgetGB) * 1024 * 1024 * 1024
	if budget == 0 || float64(used) < float64(budget)*domain.LiveDegradeRatio {
		return false, ""
	}
	return true, "当月流量已超过配额 70%，默认降到快照模式"
}

func (s *LiveService) settings(ctx context.Context) (domain.LiveSettings, error) {
	if s.cfg == nil {
		return domain.DefaultLiveSettings(), nil
	}
	return s.cfg.LiveSettings(ctx)
}

func (s *LiveService) mustSettings(ctx context.Context) (domain.LiveSettings, error) {
	return s.settings(ctx)
}

func (s *LiveService) writeAudit(ctx context.Context, clientID uint64, action string, detail map[string]string) {
	if s.audit == nil {
		return
	}
	payload := ""
	if len(detail) > 0 {
		if raw, err := json.Marshal(detail); err == nil {
			payload = string(raw)
		}
	}
	_ = s.audit.Write(ctx, domain.AuditLog{
		ActorType: domain.ActorClient, ActorID: clientID, Action: action,
		TargetType: "live", TargetID: strconv.FormatUint(clientID, 10),
		Result: domain.AuditOK, Detail: payload, CreatedAt: s.now(),
	})
}
