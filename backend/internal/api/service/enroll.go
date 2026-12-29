package service

import (
	"context"
	"regexp"
	"strconv"
	"time"

	"monitoring/backend/internal/domain"
)

// fpPattern 客户端指纹哈希：SHA-256 十六进制 64 位（客户端计算，服务端只收哈希）。
var fpPattern = regexp.MustCompile(`^[0-9a-f]{64}$`)

// maxDistinctIPsPerDay 24 小时内不同出口 IP 达到该数量时转待审核（14 号 D14-3）。
const maxDistinctIPsPerDay = 3

// EnrollStore 客户端准入端口（由 repo.ClientRepo 实现）。
type EnrollStore interface {
	GetByFP(ctx context.Context, fpHash string) (domain.ClientDevice, error)
	Create(ctx context.Context, c domain.ClientDevice, ip []byte) (uint64, error)
	CreateSession(ctx context.Context, clientID uint64, tokenHash string, ip []byte, expiresAt time.Time) error
	RecordSeen(ctx context.Context, id uint64, ip []byte, at time.Time) (bool, error)
	CountDistinctIPsSince(ctx context.Context, id uint64, since time.Time) (int64, error)
	SetTicketChain(ctx context.Context, id uint64, at time.Time) error
	DemoteToPending(ctx context.Context, id uint64, at time.Time) error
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
	FPHash     string
	Model      string
	OSVersion  string
	AppVersion string
	MACMasked  string
	IP         string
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
	existing, err := s.store.GetByFP(ctx, in.FPHash)
	switch {
	case err == nil:
		return s.refreshExisting(ctx, existing, in.IP)
	case err != domain.ErrNotFound:
		return EnrollResult{}, err
	}
	id, err := s.store.Create(ctx, domain.ClientDevice{
		FPHash: in.FPHash, Model: in.Model, OSVersion: in.OSVersion,
		AppVersion: in.AppVersion, MACMasked: in.MACMasked,
		Status: domain.ClientStatusPending,
	}, ipBytes(in.IP))
	if err != nil {
		// 并发注册同一指纹：唯一键冲突时回读已存在记录，保持幂等（返回当前状态）
		if err == domain.ErrConflict {
			existing, getErr := s.store.GetByFP(ctx, in.FPHash)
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

// refreshExisting 已注册设备：记录访问与 IP 变化（24h 内 >=3 个出口 IP 转待审核）；
// 已放行时重开续期链并同响应下发票据。
func (s *EnrollService) refreshExisting(
	ctx context.Context, c domain.ClientDevice, ip string,
) (EnrollResult, error) {
	now := s.now()
	changed, err := s.store.RecordSeen(ctx, c.ID, ipBytes(ip), now)
	if err != nil {
		return EnrollResult{}, err
	}
	status := c.Status
	audited := false
	if changed {
		s.writeAudit(ctx, c.ID, "client.ip.change", nil)
		audited = true
		if status == domain.ClientStatusApproved {
			demoted, err := s.checkIPDrift(ctx, c, now)
			if err != nil {
				return EnrollResult{}, err
			}
			if demoted {
				status = domain.ClientStatusPending
				audited = true
			}
		}
	}
	if status != domain.ClientStatusApproved {
		return s.notApprovedResult(ctx, c, status, audited), nil
	}
	// 7 天绝对上限：超限不再「重开续期链」，而是降级为待审核并吊销票据，
	// 必须由管理员重新放行——否则客户端只要调 enroll 就能无限续期（14 号 M3 / N-01）。
	if c.TicketChainAt != nil && now.Sub(*c.TicketChainAt) >= domain.TicketChainMaxTTL {
		if err := s.demoteToPending(ctx, c.ID, now, "client.ticket.chain_exceeded", nil); err != nil {
			return EnrollResult{}, err
		}
		return EnrollResult{
			Status: domain.ClientStatusPending, ClientID: c.ID, CreatedAt: c.CreatedAt,
		}, nil
	}
	// 首次签发票据才建立续期链起点；重复 enroll 不重置起点（N12）
	if c.TicketChainAt == nil {
		if err := s.store.SetTicketChain(ctx, c.ID, now); err != nil {
			return EnrollResult{}, err
		}
		c.TicketChainAt = &now
	}
	ticket, err := s.issueTicket(ctx, c, ip, now)
	if err != nil {
		return EnrollResult{}, err
	}
	return EnrollResult{
		Status: status, ClientID: c.ID, CreatedAt: c.CreatedAt, Audited: true,
		Token: ticket.Token, ExpiresIn: ticket.ExpiresIn,
	}, nil
}

// notApprovedResult 组装 pending/disabled 的返回。
// 待审核/禁用客户端每 30 秒轮询一次，逐条写审计会到 ~2880 条/天（review-14c P-03），
// 因此这类「稳态轮询」不再写 service 审计，并且一律抑制中间件的 api:POST（Audited=true），
// 把留痕降级为访问日志（AccessLog 仍记录每次请求的 route/status/ms/掩码 IP）。
// 真正需要审计的时点——IP 变化（client.ip.change）与降级（client.pending.on_ip_change）——都在上游写过。
func (s *EnrollService) notApprovedResult(
	_ context.Context, c domain.ClientDevice, status int8, _ bool,
) EnrollResult {
	res := EnrollResult{Status: status, ClientID: c.ID, CreatedAt: c.CreatedAt, Audited: true}
	if status == domain.ClientStatusDisabled {
		res.DisabledReason = c.DisabledReason
	}
	return res
}

// checkIPDrift 统计「最近一次放行之后」的不同出口 IP，达到阈值则降级待审核。
// 只从 approved_at 起算：等待审核期间开关 Wi-Fi 攒的 IP 不算，否则放行后立刻又被降级（14 号 N-06）。
// 返回 true 表示已降级。
func (s *EnrollService) checkIPDrift(
	ctx context.Context, c domain.ClientDevice, now time.Time,
) (bool, error) {
	since := now.Add(-24 * time.Hour)
	if c.ApprovedAt != nil && c.ApprovedAt.After(since) {
		// 放行时已清空该设备的 ip_log（见 ClientRepo.SetStatus），所以放行之后写入的每一行都精确可数，
		// 直接用 approved_at 作起点即可，不再需要 +1s 的近似（review-14c P-02）。
		since = *c.ApprovedAt
	}
	distinct, err := s.store.CountDistinctIPsSince(ctx, c.ID, since)
	if err != nil {
		return false, err
	}
	if distinct < maxDistinctIPsPerDay {
		return false, nil
	}
	detail := map[string]string{"distinctIps": strconv.FormatInt(distinct, 10)}
	if err := s.demoteToPending(ctx, c.ID, now, "client.pending.on_ip_change", detail); err != nil {
		return false, err
	}
	return true, nil
}

// demoteToPending 把客户端降级为待审核：改状态 + 吊销全部票据（仓储层单事务）+ 写审计。
// 前两件必须原子完成，否则「状态改了但票据没吊销」会在重新放行时让旧票复活（N-02 / review-14b 3）。
func (s *EnrollService) demoteToPending(
	ctx context.Context, id uint64, now time.Time, action string, detail map[string]string,
) error {
	if err := s.store.DemoteToPending(ctx, id, now); err != nil {
		return err
	}
	s.writeAudit(ctx, id, action, detail)
	return nil
}
