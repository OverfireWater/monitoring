package service

import (
	"context"
	"regexp"
	"time"

	"monitoring/backend/internal/domain"
)

// fpPattern 客户端指纹哈希：SHA-256 十六进制 64 位（客户端计算，服务端只收哈希）。
var fpPattern = regexp.MustCompile(`^[0-9a-f]{64}$`)

// EnrollStore 客户端准入端口（由 repo.ClientRepo 实现）。
type EnrollStore interface {
	GetByFP(ctx context.Context, fpHash string) (domain.ClientDevice, error)
	GetByInstallHash(ctx context.Context, installHash string) (domain.ClientDevice, error)
	BindInstallHash(ctx context.Context, id uint64, installHash string) error
	Create(ctx context.Context, c domain.ClientDevice, ip []byte) (uint64, error)
	CreateSession(ctx context.Context, clientID uint64, tokenHash string, ip []byte, expiresAt time.Time) error
	RecordSeen(ctx context.Context, id uint64, ip []byte, at time.Time) (bool, error)
}

// ConfigProvider 设置读取端口（票据 TTL 等，15 号设置页）。
type ConfigProvider interface {
	TicketTTL(ctx context.Context) (time.Duration, error)
}

// AuditWriter 审计写入端口（由 repo.AuditRepo 实现；nil 表示不写）。
type AuditWriter interface {
	Write(ctx context.Context, e domain.AuditLog) error
}

// EnrollService 客户端无密码注册与取票（14 号：全端人工审核）。
type EnrollService struct {
	store EnrollStore
	cfg   ConfigProvider
	audit AuditWriter
	now   func() time.Time
}

// NewEnrollService 构造准入服务。
func NewEnrollService(store EnrollStore) *EnrollService {
	return &EnrollService{store: store, now: time.Now}
}

// WithConfig 注入设置读取器（票据 TTL 等）。
func (s *EnrollService) WithConfig(cfg ConfigProvider) *EnrollService {
	s.cfg = cfg
	return s
}

// WithAudit 注入审计写入器（14 号 M7：准入判定与票据签发必须留痕）。
func (s *EnrollService) WithAudit(w AuditWriter) *EnrollService {
	s.audit = w
	return s
}

// EnrollInput 客户端上报的设备信息（MAC 已掩码、IP 由服务端从连接获取）。
type EnrollInput struct {
	FPHash      string
	InstallHash string
	Model       string
	OSVersion   string
	AppVersion  string
	MACMasked   string
	IP          string
}

// EnrollResult 注册结果：状态 + 禁用原因 +（已放行时）同响应下发的票据。
type EnrollResult struct {
	Status         int8
	DisabledReason string
	ClientID       uint64
	CreatedAt      time.Time
	Token          string
	ExpiresIn      int
	// Audited 表示本次请求已由 service 写过审计；handler 据此决定是否抑制中间件那条，
	// 避免「service 没写 + 中间件被抑制 = 零审计」（review-14c P-03）。
	Audited bool
}

// Enroll 上报设备指纹：不存在则建待审核记录；已存在则刷新访问并返回当前状态。
// 已放行时同一次响应直接下发票据，避免客户端二次请求（14 号 M3 第 2 条）。
func (s *EnrollService) Enroll(ctx context.Context, in EnrollInput) (EnrollResult, error) {
	if err := validateEnrollInput(in); err != nil {
		return EnrollResult{}, err
	}
	existing, err := s.resolveClient(ctx, in.FPHash, in.InstallHash)
	switch {
	case err == nil:
		return s.refreshExisting(ctx, existing, in.IP)
	case err != domain.ErrNotFound:
		return EnrollResult{}, err
	}
	var installHash *string
	if in.InstallHash != "" {
		hash := in.InstallHash
		installHash = &hash
	}
	id, err := s.store.Create(ctx, domain.ClientDevice{
		FPHash: in.FPHash, InstallHash: installHash, Model: in.Model, OSVersion: in.OSVersion,
		AppVersion: in.AppVersion, MACMasked: in.MACMasked,
		Status: domain.ClientStatusPending,
	}, ipBytes(in.IP))
	if err != nil {
		// 并发注册同一安装/指纹：唯一键冲突时回读已存在记录，保持幂等（返回当前状态）
		if err == domain.ErrConflict {
			existing, getErr := s.resolveClient(ctx, in.FPHash, in.InstallHash)
			if getErr != nil {
				return EnrollResult{}, getErr
			}
			return s.refreshExisting(ctx, existing, in.IP)
		}
		return EnrollResult{}, err
	}
	s.writeAudit(ctx, id, "client.enroll", map[string]string{"model": in.Model})
	return EnrollResult{
		Status: domain.ClientStatusPending, ClientID: id, CreatedAt: s.now(), Audited: true,
	}, nil
}

// resolveClient 优先按稳定安装身份查找；旧记录按指纹回退并绑定安装身份。
func (s *EnrollService) resolveClient(
	ctx context.Context, fpHash, installHash string,
) (domain.ClientDevice, error) {
	if installHash != "" {
		c, err := s.store.GetByInstallHash(ctx, installHash)
		if err == nil {
			return c, nil
		}
		if err != domain.ErrNotFound {
			return domain.ClientDevice{}, err
		}
	}
	c, err := s.store.GetByFP(ctx, fpHash)
	if err != nil {
		return domain.ClientDevice{}, err
	}
	if installHash == "" {
		return c, nil
	}
	if c.InstallHash != nil {
		if *c.InstallHash == installHash {
			return c, nil
		}
		return domain.ClientDevice{}, domain.ErrConflict
	}
	if err := s.store.BindInstallHash(ctx, c.ID, installHash); err != nil {
		if err == domain.ErrConflict {
			return s.store.GetByInstallHash(ctx, installHash)
		}
		return domain.ClientDevice{}, err
	}
	c.InstallHash = &installHash
	return c, nil
}

// refreshExisting 已注册设备：记录访问与 IP 变化审计；已放行时同响应下发票据。
// 不再因使用时长、出口 IP 数量或版本变化降级。
func (s *EnrollService) refreshExisting(
	ctx context.Context, c domain.ClientDevice, ip string,
) (EnrollResult, error) {
	now := s.now()
	changed, err := s.store.RecordSeen(ctx, c.ID, ipBytes(ip), now)
	if err != nil {
		return EnrollResult{}, err
	}
	if changed {
		s.writeAudit(ctx, c.ID, "client.ip.change", nil)
	}
	if c.Status != domain.ClientStatusApproved {
		return s.notApprovedResult(c), nil
	}
	ticket, err := s.issueTicket(ctx, c, ip, now)
	if err != nil {
		return EnrollResult{}, err
	}
	return EnrollResult{
		Status: c.Status, ClientID: c.ID, CreatedAt: c.CreatedAt, Audited: true,
		Token: ticket.Token, ExpiresIn: ticket.ExpiresIn,
	}, nil
}

// notApprovedResult 组装 pending/disabled 的返回。
// 待审核/禁用客户端每 30 秒轮询一次，逐条写审计会到 ~2880 条/天（review-14c P-03），
// 因此这类「稳态轮询」不再写 service 审计，并且一律抑制中间件的 api:POST（Audited=true），
// 把留痕降级为访问日志（AccessLog 仍记录每次请求的 route/status/ms/掩码 IP）。
// 真正需要审计的时点——IP 变化（client.ip.change）——在上游写过。
func (s *EnrollService) notApprovedResult(c domain.ClientDevice) EnrollResult {
	res := EnrollResult{Status: c.Status, ClientID: c.ID, CreatedAt: c.CreatedAt, Audited: true}
	if c.Status == domain.ClientStatusDisabled {
		res.DisabledReason = c.DisabledReason
	}
	return res
}
