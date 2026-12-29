-- +goose Up
-- 13 号 M8 #4：客户端只能访问被授权的设备（放行默认授予当时已存在的全部设备，14/15 号可按设备细化）。
CREATE TABLE IF NOT EXISTS client_device_access (
  id               BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
  client_device_id BIGINT UNSIGNED NOT NULL,
  device_id        BIGINT UNSIGNED NOT NULL,
  granted_by       BIGINT UNSIGNED NULL,
  granted_at       DATETIME     NOT NULL DEFAULT CURRENT_TIMESTAMP,
  PRIMARY KEY (id),
  UNIQUE KEY uk_client_device_access (client_device_id, device_id),
  KEY idx_client_device_access_device (device_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci COMMENT='客户端可访问设备授权';

-- +goose Down
DROP TABLE IF EXISTS client_device_access;
