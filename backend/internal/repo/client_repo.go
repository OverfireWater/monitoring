package repo

import (
	"bytes"
	"context"
	"time"

	"gorm.io/gorm"

	"monitoring/backend/internal/domain"
	"monitoring/backend/internal/model"
)

// ClientRepo 客户端设备（准入）仓储。
type ClientRepo struct{ db *gorm.DB }

// NewClientRepo 构造客户端仓储。
func NewClientRepo(db *gorm.DB) *ClientRepo { return &ClientRepo{db: db} }

// GetByFP 按指纹哈希取客户端。
func (r *ClientRepo) GetByFP(ctx context.Context, fpHash string) (domain.ClientDevice, error) {
	var row model.ClientDevice
	if err := conn(ctx, r.db).Where("fp_hash = ?", fpHash).Take(&row).Error; err != nil {
		return domain.ClientDevice{}, mapErr(err)
	}
	return toClientDevice(row), nil
}

// GetByID 按主键取客户端。
func (r *ClientRepo) GetByID(ctx context.Context, id uint64) (domain.ClientDevice, error) {
	var row model.ClientDevice
	if err := conn(ctx, r.db).Where("id = ?", id).Take(&row).Error; err != nil {
		return domain.ClientDevice{}, mapErr(err)
	}
	return toClientDevice(row), nil
}

// Create 新增待审核客户端。
func (r *ClientRepo) Create(ctx context.Context, c domain.ClientDevice, firstIP []byte) (uint64, error) {
	row := model.ClientDevice{
		FPHash: c.FPHash, Model: c.Model, OSVersion: c.OSVersion, AppVersion: c.AppVersion,
		MACMasked: c.MACMasked, FirstIP: firstIP, LastIP: firstIP,
		Status: domain.ClientStatusPending, Note: c.Note,
	}
	// 设备行与首条出口 IP 记录同一事务（review-15e P8：避免「已注册但无 IP 记录」的中间态）
	err := conn(ctx, r.db).Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&row).Error; err != nil {
			return err
		}
		if len(firstIP) == 0 {
			return nil
		}
		return tx.Create(&model.ClientIPLog{
			ClientDeviceID: row.ID, IP: firstIP, SeenAt: time.Now(),
		}).Error
	})
	if err != nil {
		return 0, mapErr(err)
	}
	return row.ID, nil
}

// List 列客户端：可按状态过滤，固定 2 条 SQL。
func (r *ClientRepo) List(ctx context.Context, status *int8, limit, offset int) ([]domain.ClientDevice, int64, error) {
	base := conn(ctx, r.db).Model(&model.ClientDevice{})
	if status != nil {
		base = base.Where("status = ?", *status)
	}
	var total int64
	if err := base.Session(&gorm.Session{}).Count(&total).Error; err != nil {
		return nil, 0, mapErr(err)
	}
	var rows []model.ClientDevice
	err := base.Session(&gorm.Session{}).
		Omit("first_ip", "last_ip").
		Order("created_at DESC, id DESC").
		Limit(normalizeLimit(limit)).
		Offset(normalizeOffset(offset)).
		Find(&rows).Error
	if err != nil {
		return nil, 0, mapErr(err)
	}
	out := make([]domain.ClientDevice, 0, len(rows))
	for _, row := range rows {
		out = append(out, toClientDevice(row))
	}
	return out, total, nil
}

// SetStatus 条件更新准入状态（审核放行 / 禁用）：
// expect 非 nil 时要求当前状态等于 expect，否则返回 ErrConflict（并发下只有一个请求成功）。
func (r *ClientRepo) SetStatus(
	ctx context.Context, id uint64, expect *int8, status int8, reason string, adminID uint64, at time.Time,
) error {
	updates := map[string]any{"status": status, "disabled_reason": reason, "updated_at": at}
	if status == domain.ClientStatusApproved {
		updates["approved_by"] = adminID
		updates["approved_at"] = at
		// 放行即重建 IP 基线：等待审核期间攒的出口 IP 不应计入 24h 漂移（14 号 N-06），
		// 清空后「放行之后写入的每一行」都精确可数，无需再用 +1s 近似（review-14c P-02）。
		if err := conn(ctx, r.db).Where("client_device_id = ?", id).
			Delete(&model.ClientIPLog{}).Error; err != nil {
			return mapErr(err)
		}
	}
	db := conn(ctx, r.db).Model(&model.ClientDevice{}).Where("id = ?", id)
	if expect != nil {
		db = db.Where("status = ?", *expect)
	}
	res := db.Updates(updates)
	if res.Error != nil {
		return mapErr(res.Error)
	}
	if res.RowsAffected == 0 {
		if _, err := r.GetByID(ctx, id); err != nil {
			return err
		}
		return domain.ErrConflict
	}
	return nil
}

// ResetToPending 解绑重置：状态回 pending，清禁用原因与放行信息（15 号 M1 解绑）。
func (r *ClientRepo) ResetToPending(ctx context.Context, id uint64, at time.Time) error {
	res := conn(ctx, r.db).Model(&model.ClientDevice{}).Where("id = ?", id).Updates(map[string]any{
		"status": domain.ClientStatusPending, "disabled_reason": "",
		"approved_by": nil, "approved_at": nil, "ticket_chain_at": nil, "updated_at": at,
	})
	if res.Error != nil {
		return mapErr(res.Error)
	}
	if res.RowsAffected == 0 {
		return domain.ErrNotFound
	}
	return nil
}

// DemoteToPending 降级为待审核 + 吊销全部票据，两个 UPDATE 在同一事务内完成。
// 供 14 号 IP 漂移/续期链超限使用：任一步失败都回滚，避免「状态改了但票据没吊销」（review-14b 新问题 3）。
func (r *ClientRepo) DemoteToPending(ctx context.Context, id uint64, at time.Time) error {
	return conn(ctx, r.db).Transaction(func(tx *gorm.DB) error {
		res := tx.Model(&model.ClientDevice{}).Where("id = ?", id).Updates(map[string]any{
			"status": domain.ClientStatusPending, "disabled_reason": "",
			"approved_by": nil, "approved_at": nil, "ticket_chain_at": nil, "updated_at": at,
		})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			// 并发降级：另一请求已把状态改走，本次 0 行属正常幂等，不是 404（review-14c P-01）
			var n int64
			if err := tx.Model(&model.ClientDevice{}).Where("id = ?", id).Count(&n).Error; err != nil {
				return err
			}
			if n == 0 {
				return domain.ErrNotFound
			}
		}
		return tx.Model(&model.ClientSession{}).
			Where("client_device_id = ?", id).
			Where("revoked_at IS NULL").
			Updates(map[string]any{"revoked_at": at}).Error
	})
}

// RevokeSessions 吊销某客户端的全部未吊销票据（禁用时调用，同事务）。
func (r *ClientRepo) RevokeSessions(ctx context.Context, clientID uint64, at time.Time) error {
	return conn(ctx, r.db).Model(&model.ClientSession{}).
		Where("client_device_id = ?", clientID).
		Where("revoked_at IS NULL").
		Updates(map[string]any{"revoked_at": at}).Error
}

// RecordSeen 记录一次客户端访问：更新 last_ip/last_seen_at；IP 变化时写 client_ip_log 并返回 true。
func (r *ClientRepo) RecordSeen(ctx context.Context, id uint64, ip []byte, at time.Time) (bool, error) {
	if len(ip) == 0 {
		return false, nil
	}
	var row model.ClientDevice
	if err := conn(ctx, r.db).Select("id", "last_ip").Where("id = ?", id).Take(&row).Error; err != nil {
		return false, mapErr(err)
	}
	changed := !bytes.Equal(row.LastIP, ip)
	if err := conn(ctx, r.db).Model(&model.ClientDevice{}).Where("id = ?", id).Updates(map[string]any{
		"last_ip": ip, "last_seen_at": at,
	}).Error; err != nil {
		return false, mapErr(err)
	}
	if !changed {
		return false, nil
	}
	if err := conn(ctx, r.db).Create(&model.ClientIPLog{
		ClientDeviceID: id, IP: ip, SeenAt: at,
	}).Error; err != nil {
		return false, mapErr(err)
	}
	return true, nil
}

// CountDistinctIPsSince 统计 since 之后该客户端出现过的不同出口 IP 数量（14 号 D14-3）。
func (r *ClientRepo) CountDistinctIPsSince(ctx context.Context, id uint64, since time.Time) (int64, error) {
	var n int64
	if err := conn(ctx, r.db).Model(&model.ClientIPLog{}).
		Where("client_device_id = ?", id).
		Where("seen_at >= ?", since).
		Distinct("ip").Count(&n).Error; err != nil {
		return 0, mapErr(err)
	}
	return n, nil
}

// SetTicketChain 启动/重置票据续期链（首次签发时记录起点，14 号 M3）。
func (r *ClientRepo) SetTicketChain(ctx context.Context, id uint64, at time.Time) error {
	return conn(ctx, r.db).Model(&model.ClientDevice{}).Where("id = ?", id).
		Update("ticket_chain_at", at).Error
}

// CreateSession 为已放行客户端签发短期票据（只存哈希）。
func (r *ClientRepo) CreateSession(
	ctx context.Context, clientID uint64, tokenHash string, ip []byte, expiresAt time.Time,
) error {
	row := model.ClientSession{
		ClientDeviceID: clientID, TokenHash: tokenHash, IP: ip,
		IssuedAt: time.Now(), ExpiresAt: expiresAt, LastSeenAt: time.Now(),
	}
	return conn(ctx, r.db).Create(&row).Error
}

// PurgeIPLogBefore 删除早于 before 的客户端出口 IP 记录（14 号 P4：只增不减会无限增长）。
func (r *ClientRepo) PurgeIPLogBefore(ctx context.Context, before time.Time) (int64, error) {
	res := conn(ctx, r.db).Where("seen_at < ?", before).Delete(&model.ClientIPLog{})
	if res.Error != nil {
		return 0, mapErr(res.Error)
	}
	return res.RowsAffected, nil
}

// CountByStatus 按状态统计客户端数量。
func (r *ClientRepo) CountByStatus(ctx context.Context) (map[int8]int64, error) {
	type row struct {
		Status int8
		C      int64
	}
	var rows []row
	if err := conn(ctx, r.db).Model(&model.ClientDevice{}).
		Select("status, COUNT(*) AS c").Group("status").Find(&rows).Error; err != nil {
		return nil, mapErr(err)
	}
	out := map[int8]int64{}
	for _, item := range rows {
		out[item.Status] = item.C
	}
	return out, nil
}

// ListDeviceAccess 列出某客户端对全部设备的授权状态（未授权设备也返回，D4）。
func (r *ClientRepo) ListDeviceAccess(ctx context.Context, clientID uint64) ([]domain.DeviceAccess, error) {
	type row struct {
		DeviceID  uint64
		Alias     string
		Status    int8
		AccessID  *uint64
		GrantedAt *time.Time
	}
	var rows []row
	err := conn(ctx, r.db).Model(&model.Device{}).
		Select("devices.id AS device_id, devices.alias AS alias, devices.status AS status, client_device_access.id AS access_id, client_device_access.granted_at AS granted_at").
		Joins("LEFT JOIN client_device_access ON client_device_access.device_id = devices.id AND client_device_access.client_device_id = ?", clientID).
		Order("devices.id ASC").Find(&rows).Error
	if err != nil {
		return nil, mapErr(err)
	}
	out := make([]domain.DeviceAccess, 0, len(rows))
	for _, row := range rows {
		out = append(out, domain.DeviceAccess{
			DeviceID: row.DeviceID, Alias: row.Alias, Status: row.Status,
			Authorized: row.AccessID != nil, GrantedAt: row.GrantedAt,
		})
	}
	return out, nil
}

func toClientDevice(row model.ClientDevice) domain.ClientDevice {
	return domain.ClientDevice{
		ID: row.ID, FPHash: row.FPHash, Model: row.Model, OSVersion: row.OSVersion,
		AppVersion: row.AppVersion, MACMasked: row.MACMasked, Status: row.Status,
		DisabledReason: row.DisabledReason, Note: row.Note, ApprovedBy: row.ApprovedBy,
		ApprovedAt: row.ApprovedAt, TicketChainAt: row.TicketChainAt,
		LastSeenAt: row.LastSeenAt, CreatedAt: row.CreatedAt,
	}
}
