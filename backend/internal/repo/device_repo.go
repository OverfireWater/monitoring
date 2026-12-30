package repo

import (
	"context"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"monitoring/backend/internal/domain"
	"monitoring/backend/internal/model"
)

// DeviceRepo 设备仓储（只做数据访问，不含业务判断，见 21 号 M2）。
type DeviceRepo struct{ db *gorm.DB }

// NewDeviceRepo 构造设备仓储。
func NewDeviceRepo(db *gorm.DB) *DeviceRepo { return &DeviceRepo{db: db} }

// List 分页列设备：固定 2 条 SQL（count + page），与返回行数无关（19 号 M4/V3）。
func (r *DeviceRepo) List(ctx context.Context, q domain.DeviceListQuery) ([]domain.Device, int64, error) {
	base := conn(ctx, r.db).Model(&model.Device{})
	if q.ClientID != 0 {
		base = base.Where("id IN (?)", conn(ctx, r.db).Model(&model.ClientDeviceAccess{}).
			Select("device_id").Where("client_device_id = ?", q.ClientID))
	}
	if q.Alias != "" {
		base = base.Where("alias LIKE ? ESCAPE '!'", "%"+escapeLike(q.Alias)+"%")
	}
	if q.Status != nil {
		base = base.Where("status = ?", *q.Status)
	}
	if len(q.IDs) > 0 {
		base = base.Where("id IN ?", q.IDs)
	}
	if q.CreatedFrom != nil {
		base = base.Where("created_at >= ?", *q.CreatedFrom)
	}
	if q.CreatedTo != nil {
		base = base.Where("created_at < ?", *q.CreatedTo)
	}
	var total int64
	if err := base.Session(&gorm.Session{}).Count(&total).Error; err != nil {
		return nil, 0, mapErr(err)
	}
	var rows []model.Device
	// 列表不读密文列（pwd_enc/last_ip）：领域层不需要，避免敏感数据进进程内存
	err := base.Session(&gorm.Session{}).
		Omit("pwd_enc", "last_ip").
		Order(normalizeOrder(q.Order)).
		Limit(normalizeLimit(q.Limit)).
		Offset(normalizeOffset(q.Offset)).
		Find(&rows).Error
	if err != nil {
		return nil, 0, mapErr(err)
	}
	devices := make([]domain.Device, 0, len(rows))
	for _, row := range rows {
		devices = append(devices, toDevice(row))
	}
	return devices, total, nil
}

// Get 按主键取设备；不存在返回 domain.ErrNotFound。
func (r *DeviceRepo) Get(ctx context.Context, id uint64) (domain.Device, error) {
	var row model.Device
	if err := conn(ctx, r.db).Where("id = ?", id).Take(&row).Error; err != nil {
		return domain.Device{}, mapErr(err)
	}
	return toDevice(row), nil
}

// HasEnabledCapability 判断「该客户端名下是否有启用且具备指定位的设备」。
// 用一条 COUNT（带 LIMIT 1 的 EXISTS 语义），不拉全量再遍历——设备数超过分页上限时也不会误判（review-12b S2）。
func (r *DeviceRepo) HasEnabledCapability(ctx context.Context, clientID uint64, bit uint32) (bool, error) {
	var id uint64
	err := conn(ctx, r.db).Model(&model.Device{}).
		Where("status = ?", domain.DeviceStatusEnabled).
		Where("capabilities & ? <> 0", bit).
		Where("id IN (?)", conn(ctx, r.db).Model(&model.ClientDeviceAccess{}).
			Select("device_id").Where("client_device_id = ?", clientID)).
		Limit(1).Pluck("id", &id).Error
	if err != nil {
		return false, mapErr(err)
	}
	return id != 0, nil
}

// GetForClient 取「已授权给该客户端」的设备；未授权与不存在同样返回 ErrNotFound（不泄露存在性）。
func (r *DeviceRepo) GetForClient(ctx context.Context, clientID, id uint64) (domain.Device, error) {
	var row model.Device
	err := conn(ctx, r.db).Model(&model.Device{}).
		Where("id = ?", id).
		Where("id IN (?)", conn(ctx, r.db).Model(&model.ClientDeviceAccess{}).
			Select("device_id").Where("client_device_id = ?", clientID)).
		Take(&row).Error
	if err != nil {
		return domain.Device{}, mapErr(err)
	}
	return toDevice(row), nil
}

// GetPwdEnc 读取「已授权给该客户端」的设备密文凭据（pwd_enc）。
// 只有凭据下发服务会调用本方法；其余读取路径（List/Get/GetForClient）都不取 pwd_enc，
// 避免密文进入领域对象/响应。授权过滤与 GetForClient 相同，未授权与不存在都返回 ErrNotFound。
// pwd_enc 为 NULL/零长时返回空切片与 nil（是否已配置由服务层判定）。
func (r *DeviceRepo) GetPwdEnc(ctx context.Context, clientID, id uint64) ([]byte, error) {
	var row model.Device
	err := conn(ctx, r.db).Model(&model.Device{}).
		Select("pwd_enc").
		Where("id = ?", id).
		Where("id IN (?)", conn(ctx, r.db).Model(&model.ClientDeviceAccess{}).
			Select("device_id").Where("client_device_id = ?", clientID)).
		Take(&row).Error
	if err != nil {
		return nil, mapErr(err)
	}
	if len(row.PwdEnc) == 0 {
		return []byte{}, nil
	}
	return row.PwdEnc, nil
}

// SetPwdEnc 写入设备取流凭据密文：只改 pwd_enc 一列（cmd/device-pwd 与 cmd/device-add 使用）。
// 用 UpdateColumn 而不是 Update：跳过 GORM 对 updated_at 的自动回写，严格只动 pwd_enc。
func (r *DeviceRepo) SetPwdEnc(ctx context.Context, id uint64, enc []byte) error {
	res := conn(ctx, r.db).Model(&model.Device{}).Where("id = ?", id).UpdateColumn("pwd_enc", enc)
	if res.Error != nil {
		return mapErr(res.Error)
	}
	if res.RowsAffected == 0 {
		return domain.ErrNotFound
	}
	return nil
}

// GrantAllDevices 授予客户端访问当前全部设备的权限（放行时的默认策略，见迁移注释）。
func (r *DeviceRepo) GrantAllDevices(ctx context.Context, clientID, adminID uint64) error {
	var ids []uint64
	if err := conn(ctx, r.db).Model(&model.Device{}).Pluck("id", &ids).Error; err != nil {
		return mapErr(err)
	}
	rows := make([]model.ClientDeviceAccess, 0, len(ids))
	for _, id := range ids {
		rows = append(rows, model.ClientDeviceAccess{
			ClientDeviceID: clientID, DeviceID: id, GrantedBy: &adminID, GrantedAt: time.Now(),
		})
	}
	if len(rows) == 0 {
		return nil
	}
	return conn(ctx, r.db).Clauses(clause.OnConflict{DoNothing: true}).Create(&rows).Error
}

// GrantDevice 授予客户端单台设备访问权（幂等：已授权时忽略、不报错，D4）。
func (r *DeviceRepo) GrantDevice(
	ctx context.Context, clientID, deviceID, adminID uint64, at time.Time,
) error {
	row := model.ClientDeviceAccess{
		ClientDeviceID: clientID, DeviceID: deviceID, GrantedBy: &adminID, GrantedAt: at,
	}
	return mapErr(conn(ctx, r.db).Clauses(clause.OnConflict{DoNothing: true}).Create(&row).Error)
}

// RevokeDevice 撤销客户端单台设备授权（幂等：未授权时删除 0 行也返回 nil，D4）。
func (r *DeviceRepo) RevokeDevice(ctx context.Context, clientID, deviceID uint64) error {
	return mapErr(conn(ctx, r.db).
		Where("client_device_id = ?", clientID).
		Where("device_id = ?", deviceID).
		Delete(&model.ClientDeviceAccess{}).Error)
}

// Update 更新设备可改字段；不存在返回 domain.ErrNotFound。
func (r *DeviceRepo) Update(ctx context.Context, id uint64, u domain.DeviceUpdate) error {
	updates := map[string]any{}
	if u.Alias != nil {
		updates["alias"] = *u.Alias
	}
	if u.Status != nil {
		updates["status"] = *u.Status
	}
	if u.PTZEnabled != nil {
		updates["ptz_enabled"] = boolToInt8(*u.PTZEnabled)
	}
	if u.LiveBridge != nil {
		updates["live_bridge_enabled"] = boolToInt8(*u.LiveBridge)
	}
	if u.Capabilities != nil {
		updates["capabilities"] = *u.Capabilities
	}
	if u.ChannelCount != nil {
		updates["channel_count"] = *u.ChannelCount
	}
	if len(updates) == 0 {
		return nil
	}
	res := conn(ctx, r.db).Model(&model.Device{}).Where("id = ?", id).Updates(updates)
	if res.Error != nil {
		return mapErr(res.Error)
	}
	if res.RowsAffected == 0 {
		return domain.ErrNotFound
	}
	return nil
}

// CountByStatus 按状态统计设备数（概览用）。
func (r *DeviceRepo) CountByStatus(ctx context.Context) (map[int8]int64, error) {
	type row struct {
		Status int8
		C      int64
	}
	var rows []row
	if err := conn(ctx, r.db).Model(&model.Device{}).
		Select("status, COUNT(*) AS c").Group("status").Find(&rows).Error; err != nil {
		return nil, mapErr(err)
	}
	out := map[int8]int64{}
	for _, item := range rows {
		out[item.Status] = item.C
	}
	return out, nil
}

// Create 新增设备并返回主键；同一事务内自动授予所有已放行客户端访问权。
func (r *DeviceRepo) Create(ctx context.Context, d domain.Device) (uint64, error) {
	row := model.Device{
		Brand:             d.Brand,
		UID:               d.UID,
		Serial:            d.Serial,
		Alias:             d.Alias,
		DevType:           d.DevType,
		ConnectMode:       d.ConnectMode,
		Capabilities:      d.Capabilities,
		ChannelCount:      d.ChannelCount,
		PTZEnabled:        toPtr(boolToInt8(d.PTZEnabled)),
		LiveBridgeEnabled: toPtr(boolToInt8(d.LiveBridge)),
		Status:            toPtr(d.Status),
	}
	err := conn(ctx, r.db).Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&row).Error; err != nil {
			return err
		}
		var clientIDs []uint64
		if err := tx.Model(&model.ClientDevice{}).
			Where("status = ?", domain.ClientStatusApproved).
			Pluck("id", &clientIDs).Error; err != nil {
			return err
		}
		if len(clientIDs) == 0 {
			return nil
		}
		rows := make([]model.ClientDeviceAccess, 0, len(clientIDs))
		for _, clientID := range clientIDs {
			rows = append(rows, model.ClientDeviceAccess{
				ClientDeviceID: clientID, DeviceID: row.ID, GrantedAt: time.Now(),
			})
		}
		return tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&rows).Error
	})
	if err != nil {
		return 0, mapErr(err)
	}
	return row.ID, nil
}

func toDevice(row model.Device) domain.Device {
	return domain.Device{
		ID:           row.ID,
		Brand:        row.Brand,
		UID:          row.UID,
		Serial:       row.Serial,
		Alias:        row.Alias,
		DevType:      row.DevType,
		ConnectMode:  row.ConnectMode,
		Capabilities: row.Capabilities,
		ChannelCount: row.ChannelCount,
		PTZEnabled:   fromPtr(row.PTZEnabled) == 1,
		LiveBridge:   fromPtr(row.LiveBridgeEnabled) == 1,
		Status:       fromPtr(row.Status),
		LastSeenAt:   row.LastSeenAt,
		CreatedAt:    row.CreatedAt,
	}
}

func toPtr(v int8) *int8 { return &v }

func fromPtr(v *int8) int8 {
	if v == nil {
		return 0
	}
	return *v
}

func boolToInt8(v bool) int8 {
	if v {
		return 1
	}
	return 0
}
