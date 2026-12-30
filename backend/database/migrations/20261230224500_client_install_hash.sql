-- +goose Up
-- 稳定安装身份：installId 的 SHA-256；旧记录保持 NULL，首次上报时绑定。
SET @col_exists := (
  SELECT COUNT(*) FROM information_schema.COLUMNS
  WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'client_devices' AND COLUMN_NAME = 'install_hash'
);
SET @ddl := IF(@col_exists = 0,
  'ALTER TABLE client_devices ADD COLUMN install_hash CHAR(64) NULL COMMENT ''安装 ID 哈希（稳定身份）''',
  'DO 0');
PREPARE stmt FROM @ddl;
EXECUTE stmt;
DEALLOCATE PREPARE stmt;

SET @idx_exists := (
  SELECT COUNT(*) FROM information_schema.STATISTICS
  WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'client_devices' AND INDEX_NAME = 'uk_client_devices_install'
);
SET @ddl := IF(@idx_exists = 0,
  'ALTER TABLE client_devices ADD UNIQUE KEY uk_client_devices_install (install_hash)',
  'DO 0');
PREPARE stmt FROM @ddl;
EXECUTE stmt;
DEALLOCATE PREPARE stmt;

-- +goose Down
SET @idx_exists := (
  SELECT COUNT(*) FROM information_schema.STATISTICS
  WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'client_devices' AND INDEX_NAME = 'uk_client_devices_install'
);
SET @ddl := IF(@idx_exists > 0,
  'ALTER TABLE client_devices DROP INDEX uk_client_devices_install',
  'DO 0');
PREPARE stmt FROM @ddl;
EXECUTE stmt;
DEALLOCATE PREPARE stmt;

SET @col_exists := (
  SELECT COUNT(*) FROM information_schema.COLUMNS
  WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'client_devices' AND COLUMN_NAME = 'install_hash'
);
SET @ddl := IF(@col_exists > 0,
  'ALTER TABLE client_devices DROP COLUMN install_hash',
  'DO 0');
PREPARE stmt FROM @ddl;
EXECUTE stmt;
DEALLOCATE PREPARE stmt;
