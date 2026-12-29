package repo

import (
	"context"
	"time"

	"gorm.io/gorm"

	"monitoring/backend/internal/domain"
	"monitoring/backend/internal/model"
)

// SessionRepo 票据/会话查询（端口实现见 httpapi.TicketVerifier / AdminAuthenticator）。
// 只做数据访问：有效期与吊销判定由调用方传入的条件表达，业务结论在中间件/服务层。
type SessionRepo struct{ db *gorm.DB }

// NewSessionRepo 构造会话仓储。
func NewSessionRepo(db *gorm.DB) *SessionRepo { return &SessionRepo{db: db} }

// VerifyTicket 查询「哈希匹配、未吊销、未过期」的客户端会话。
func (r *SessionRepo) VerifyTicket(ctx context.Context, ticket string) (uint64, error) {
	hash := domain.HashToken(ticket)
	if hash == "" {
		return 0, domain.ErrValidation
	}
	var row model.ClientSession
	err := conn(ctx, r.db).
		Model(&model.ClientSession{}).
		Joins("JOIN client_devices ON client_devices.id = client_sessions.client_device_id").
		Where("client_sessions.token_hash = ?", hash).
		Where("client_sessions.revoked_at IS NULL").
		Where("client_sessions.expires_at > ?", time.Now()).
		Where("client_devices.status = ?", domain.ClientStatusApproved).
		Take(&row).Error
	if err != nil {
		return 0, mapErr(err)
	}
	return row.ClientDeviceID, nil
}

// VerifySession 查询「哈希匹配、未吊销、未过期」的管理员会话。
func (r *SessionRepo) VerifySession(ctx context.Context, token string) (uint64, error) {
	hash := domain.HashToken(token)
	if hash == "" {
		return 0, domain.ErrValidation
	}
	var row model.AdminSession
	err := conn(ctx, r.db).
		Model(&model.AdminSession{}).
		Joins("JOIN admins ON admins.id = admin_sessions.admin_id").
		Where("admin_sessions.token_hash = ?", hash).
		Where("admin_sessions.revoked_at IS NULL").
		Where("admin_sessions.expires_at > ?", time.Now()).
		Where("admins.status = ?", domain.AdminStatusEnabled).
		Take(&row).Error
	if err != nil {
		return 0, mapErr(err)
	}
	return row.AdminID, nil
}

// ---- 实时桥接会话（26 号） ----

// CreateLiveSession 新建一条未结束的实时会话，返回主键。
func (r *SessionRepo) CreateLiveSession(ctx context.Context, s domain.LiveSession, ip []byte) (uint64, error) {
	row := model.LiveBridgeSession{
		ClientDeviceID: s.ClientDeviceID, DeviceID: s.DeviceID, Transport: s.Transport,
		StartedAt: s.StartedAt, LastHeartbeat: s.LastHeartbeat, IP: ip,
	}
	if err := conn(ctx, r.db).Create(&row).Error; err != nil {
		return 0, mapErr(err)
	}
	return row.ID, nil
}

// CountActiveLiveSessions 统计当前未结束的实时会话总数（26 号 M3：全局并发上限 1，不是每设备 1）。
func (r *SessionRepo) CountActiveLiveSessions(ctx context.Context) (int64, error) {
	var n int64
	err := conn(ctx, r.db).Model(&model.LiveBridgeSession{}).
		Where("ended_at IS NULL").Count(&n).Error
	return n, mapErr(err)
}

// ReapIdleLiveSessions 回收无心跳的会话（26 号 M1/M3：无心跳 90 s 回收），返回回收条数。
func (r *SessionRepo) ReapIdleLiveSessions(ctx context.Context, cutoff, at time.Time) (int64, error) {
	res := conn(ctx, r.db).Model(&model.LiveBridgeSession{}).
		Where("ended_at IS NULL").
		Where("last_heartbeat_at IS NOT NULL AND last_heartbeat_at < ?", cutoff).
		Updates(map[string]any{"ended_at": at, "end_reason": domain.LiveEndTimeout})
	if res.Error != nil {
		return 0, mapErr(res.Error)
	}
	return res.RowsAffected, nil
}

// UpdateLiveUsage 更新会话出流量与丢帧统计（媒体层/worker 调用；当前 worker 未实现，供 26 号接线用）。
func (r *SessionRepo) UpdateLiveUsage(ctx context.Context, id uint64, bytesOut, framesDropped uint64) error {
	return mapErr(conn(ctx, r.db).Model(&model.LiveBridgeSession{}).
		Where("id = ?", id).
		Updates(map[string]any{"bytes_out": bytesOut, "frames_dropped": framesDropped}).Error)
}

// GetLiveSession 取单个实时会话（按 id 与客户端校验归属）。
func (r *SessionRepo) GetLiveSession(ctx context.Context, clientDeviceID, id uint64) (domain.LiveSession, error) {
	var row model.LiveBridgeSession
	err := conn(ctx, r.db).Model(&model.LiveBridgeSession{}).
		Where("id = ?", id).Where("client_device_id = ?", clientDeviceID).Take(&row).Error
	if err != nil {
		return domain.LiveSession{}, mapErr(err)
	}
	return toLiveSession(row), nil
}

// TouchLiveHeartbeat 刷新心跳时刻（仅未结束的会话）。
// 不用 RowsAffected 判存在：last_heartbeat_at 是 DATETIME(0)，同一秒重复写同值会返回 0 行，
// 会被误判成 404（review-26 N1）。改为先 COUNT 确认再更新。
func (r *SessionRepo) TouchLiveHeartbeat(ctx context.Context, clientDeviceID, id uint64, at time.Time) error {
	var n int64
	if err := conn(ctx, r.db).Model(&model.LiveBridgeSession{}).
		Where("id = ?", id).Where("client_device_id = ?", clientDeviceID).
		Where("ended_at IS NULL").Count(&n).Error; err != nil {
		return mapErr(err)
	}
	if n == 0 {
		return domain.ErrNotFound
	}
	return mapErr(conn(ctx, r.db).Model(&model.LiveBridgeSession{}).
		Where("id = ?", id).Where("client_device_id = ?", clientDeviceID).
		Where("ended_at IS NULL").Update("last_heartbeat_at", at).Error)
}

// EndLiveSession 结束实时会话（幂等：已结束的再调返回 nil）。
func (r *SessionRepo) EndLiveSession(
	ctx context.Context, clientDeviceID, id uint64, at time.Time, reason string,
) error {
	res := conn(ctx, r.db).Model(&model.LiveBridgeSession{}).
		Where("id = ?", id).Where("client_device_id = ?", clientDeviceID).
		Where("ended_at IS NULL").
		Updates(map[string]any{"ended_at": at, "end_reason": reason})
	if res.Error != nil {
		return mapErr(res.Error)
	}
	if res.RowsAffected == 0 {
		if _, err := r.GetLiveSession(ctx, clientDeviceID, id); err != nil {
			return err
		}
	}
	return nil
}

// MonthLiveBytes 统计某时刻所在自然月已结束/进行中的出流量（字节）。
// 用 Row() 取单值（门禁只允许 rows/row/rs 接收者调 Scan）。
func (r *SessionRepo) MonthLiveBytes(ctx context.Context, monthStart time.Time) (uint64, error) {
	var total uint64
	row := conn(ctx, r.db).Model(&model.LiveBridgeSession{}).
		Select("COALESCE(SUM(bytes_out), 0)").
		Where("started_at >= ?", monthStart).Row()
	if err := row.Scan(&total); err != nil {
		return 0, mapErr(err)
	}
	return total, nil
}

func toLiveSession(row model.LiveBridgeSession) domain.LiveSession {
	return domain.LiveSession{
		ID: row.ID, ClientDeviceID: row.ClientDeviceID, DeviceID: row.DeviceID,
		Transport: row.Transport, StartedAt: row.StartedAt, EndedAt: row.EndedAt,
		LastHeartbeat: row.LastHeartbeat, BytesOut: row.BytesOut,
		FramesDropped: row.FramesDropped, EndReason: row.EndReason,
	}
}

// ReapOverdueLiveSessions 结束超过单次时长上限的会话（26 号 M3：30 分钟），返回回收条数。
func (r *SessionRepo) ReapOverdueLiveSessions(ctx context.Context, startedBefore, at time.Time) (int64, error) {
	res := conn(ctx, r.db).Model(&model.LiveBridgeSession{}).
		Where("ended_at IS NULL").
		Where("started_at < ?", startedBefore).
		Updates(map[string]any{"ended_at": at, "end_reason": domain.LiveEndMaxDur})
	if res.Error != nil {
		return 0, mapErr(res.Error)
	}
	return res.RowsAffected, nil
}
