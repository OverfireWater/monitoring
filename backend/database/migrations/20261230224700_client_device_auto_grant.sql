-- +goose Up
-- 已放行客户端补齐全部现有设备授权；后续新增设备由 DeviceRepo.Create 自动授予。
INSERT IGNORE INTO client_device_access (client_device_id, device_id, granted_by, granted_at)
SELECT c.id, d.id, NULL, NOW()
FROM client_devices c
CROSS JOIN devices d
WHERE c.status = 1;

-- +goose Down
-- 不删除补齐的授权：无法区分自动授予与人工授予，回滚时保留现有访问关系。
SELECT 1;
