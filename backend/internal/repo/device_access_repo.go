package repo

import (
	"context"
	"time"

	"gorm.io/gorm/clause"

	"monitoring/backend/internal/model"
)

// 客户端 ↔ 设备授权（client_device_access）的写入路径：放行授予全部、单台授权/撤销、解绑清空。
// 读取路径（Join 列表、客户端可见性过滤）在 client_repo.go / device_repo.go。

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

// RevokeAllDevices 清空客户端全部设备授权（解绑时调用，幂等：没有授权也返回 nil）。
func (r *DeviceRepo) RevokeAllDevices(ctx context.Context, clientID uint64) error {
	return mapErr(conn(ctx, r.db).
		Where("client_device_id = ?", clientID).
		Delete(&model.ClientDeviceAccess{}).Error)
}
