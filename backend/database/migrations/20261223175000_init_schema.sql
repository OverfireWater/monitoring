-- +goose Up
-- 迁移：初始化 schema（MySQL 5.7 兼容；时间戳命名，goose 管理版本）
CREATE TABLE IF NOT EXISTS admins (
  id              BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
  username        VARCHAR(64)  NOT NULL,
  display_name    VARCHAR(64)  NOT NULL DEFAULT '',
  pwd_hash        VARCHAR(255) NOT NULL COMMENT 'bcrypt cost=12 或 argon2id 哈希',
  totp_secret_enc VARBINARY(255) NULL,
  status          TINYINT      NOT NULL DEFAULT 1,
  failed_attempts INT UNSIGNED NOT NULL DEFAULT 0,
  locked_until    DATETIME     NULL,
  last_login_at   DATETIME     NULL,
  last_login_ip   VARBINARY(16) NULL,
  created_at      DATETIME     NOT NULL DEFAULT CURRENT_TIMESTAMP,
  updated_at      DATETIME     NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
  PRIMARY KEY (id),
  UNIQUE KEY uk_admins_username (username)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci COMMENT='管理员（仅超管）';

CREATE TABLE IF NOT EXISTS admin_sessions (
  id           BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
  admin_id     BIGINT UNSIGNED NOT NULL,
  token_hash   CHAR(64)      NOT NULL,
  ip           VARBINARY(16) NULL,
  user_agent   VARCHAR(255)  NOT NULL DEFAULT '',
  issued_at    DATETIME      NOT NULL DEFAULT CURRENT_TIMESTAMP,
  expires_at   DATETIME      NOT NULL,
  last_seen_at DATETIME      NOT NULL DEFAULT CURRENT_TIMESTAMP,
  revoked_at   DATETIME      NULL,
  PRIMARY KEY (id),
  UNIQUE KEY uk_admin_sessions_token (token_hash),
  KEY idx_admin_sessions_admin (admin_id, expires_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci COMMENT='管理员会话';

CREATE TABLE IF NOT EXISTS brand_accounts (
  id            BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
  brand         VARCHAR(32)   NOT NULL,
  account_enc   VARBINARY(255) NOT NULL,
  pwd_enc       VARBINARY(255) NOT NULL,
  key_version   VARCHAR(16)   NOT NULL DEFAULT 'v1',
  status        TINYINT       NOT NULL DEFAULT 1,
  remark        VARCHAR(255)  NOT NULL DEFAULT '',
  created_at    DATETIME      NOT NULL DEFAULT CURRENT_TIMESTAMP,
  updated_at    DATETIME      NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
  PRIMARY KEY (id),
  UNIQUE KEY uk_brand_accounts_brand (brand)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci COMMENT='品牌账号（密文）';

CREATE TABLE IF NOT EXISTS brand_sessions (
  id                BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
  brand_account_id  BIGINT UNSIGNED NOT NULL,
  token_enc         VARBINARY(512) NOT NULL,
  key_version       VARCHAR(16)   NOT NULL DEFAULT 'v1',
  status            TINYINT       NOT NULL DEFAULT 1,
  last_verified_at  DATETIME      NULL,
  expires_at        DATETIME      NULL,
  created_at        DATETIME      NOT NULL DEFAULT CURRENT_TIMESTAMP,
  updated_at        DATETIME      NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
  PRIMARY KEY (id),
  KEY idx_brand_sessions_account (brand_account_id, status)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci COMMENT='品牌会话托管';

CREATE TABLE IF NOT EXISTS devices (
  id                  BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
  brand               VARCHAR(32)  NOT NULL,
  uid                 VARCHAR(128) NOT NULL,
  serial              VARCHAR(64)  NOT NULL DEFAULT '',
  alias               VARCHAR(64)  NOT NULL DEFAULT '',
  dev_type            VARCHAR(16)  NOT NULL DEFAULT '',
  connect_mode        VARCHAR(8)   NOT NULL DEFAULT '',
  capabilities        INT UNSIGNED NOT NULL DEFAULT 0,
  ptz_enabled         TINYINT      NOT NULL DEFAULT 1,
  live_bridge_enabled TINYINT      NOT NULL DEFAULT 1,
  status              TINYINT      NOT NULL DEFAULT 1,
  pwd_enc             VARBINARY(255) NULL,
  last_seen_at        DATETIME     NULL,
  last_ip             VARBINARY(16) NULL,
  created_at          DATETIME     NOT NULL DEFAULT CURRENT_TIMESTAMP,
  updated_at          DATETIME     NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
  PRIMARY KEY (id),
  UNIQUE KEY uk_devices_brand_uid (brand, uid),
  KEY idx_devices_status (status)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci COMMENT='设备（含别名与能力位）';

CREATE TABLE IF NOT EXISTS client_devices (
  id              BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
  fp_hash         CHAR(64)     NOT NULL,
  model           VARCHAR(64)  NOT NULL DEFAULT '',
  os_version      VARCHAR(32)  NOT NULL DEFAULT '',
  app_version     VARCHAR(32)  NOT NULL DEFAULT '',
  mac_masked      VARCHAR(32)  NOT NULL DEFAULT '',
  first_ip        VARBINARY(16) NULL,
  last_ip         VARBINARY(16) NULL,
  status          TINYINT      NOT NULL DEFAULT 0,
  disabled_reason VARCHAR(255) NOT NULL DEFAULT '',
  note            VARCHAR(255) NOT NULL DEFAULT '',
  approved_by     BIGINT UNSIGNED NULL,
  approved_at     DATETIME     NULL,
  last_seen_at    DATETIME     NULL,
  created_at      DATETIME     NOT NULL DEFAULT CURRENT_TIMESTAMP,
  updated_at      DATETIME     NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
  PRIMARY KEY (id),
  UNIQUE KEY uk_client_devices_fp (fp_hash),
  KEY idx_client_devices_status (status)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci COMMENT='客户端设备与准入状态';

CREATE TABLE IF NOT EXISTS client_sessions (
  id               BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
  client_device_id BIGINT UNSIGNED NOT NULL,
  token_hash       CHAR(64)      NOT NULL,
  ip               VARBINARY(16) NULL,
  issued_at        DATETIME      NOT NULL DEFAULT CURRENT_TIMESTAMP,
  expires_at       DATETIME      NOT NULL,
  last_seen_at     DATETIME      NOT NULL DEFAULT CURRENT_TIMESTAMP,
  revoked_at       DATETIME      NULL,
  PRIMARY KEY (id),
  UNIQUE KEY uk_client_sessions_token (token_hash),
  KEY idx_client_sessions_device (client_device_id, expires_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci COMMENT='客户端短期票据';

CREATE TABLE IF NOT EXISTS audit_logs (
  id          BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
  actor_type  TINYINT      NOT NULL,
  actor_id    BIGINT UNSIGNED NOT NULL DEFAULT 0,
  action      VARCHAR(64)  NOT NULL,
  target_type VARCHAR(32)  NOT NULL DEFAULT '',
  target_id   VARCHAR(64)  NOT NULL DEFAULT '',
  result      TINYINT      NOT NULL DEFAULT 1,
  detail      TEXT         NULL,
  ip          VARBINARY(16) NULL,
  created_at  DATETIME     NOT NULL DEFAULT CURRENT_TIMESTAMP,
  PRIMARY KEY (id),
  KEY idx_audit_created (created_at),
  KEY idx_audit_action (action, created_at),
  KEY idx_audit_target (target_type, target_id, created_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci COMMENT='审计日志（保留 180 天）';

CREATE TABLE IF NOT EXISTS app_releases (
  id             BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
  version        VARCHAR(32)  NOT NULL,
  channel        VARCHAR(16)  NOT NULL DEFAULT 'prod',
  native_version VARCHAR(32)  NOT NULL DEFAULT '',
  web_version    VARCHAR(32)  NOT NULL DEFAULT '',
  min_native     VARCHAR(32)  NOT NULL DEFAULT '',
  mandatory      TINYINT      NOT NULL DEFAULT 0,
  notes          TEXT         NULL,
  file_url       VARCHAR(255) NOT NULL DEFAULT '',
  sha256         CHAR(64)     NOT NULL DEFAULT '',
  published_by   BIGINT UNSIGNED NULL,
  published_at   DATETIME     NULL,
  created_at     DATETIME     NOT NULL DEFAULT CURRENT_TIMESTAMP,
  PRIMARY KEY (id),
  UNIQUE KEY uk_releases_version_channel (version, channel)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci COMMENT='发布单与版本';

CREATE TABLE IF NOT EXISTS settings (
  skey       VARCHAR(64) NOT NULL,
  svalue     TEXT        NULL,
  updated_at DATETIME    NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
  updated_by BIGINT UNSIGNED NULL,
  PRIMARY KEY (skey)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci COMMENT='键值设置';

CREATE TABLE IF NOT EXISTS live_bridge_sessions (
  id               BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
  client_device_id BIGINT UNSIGNED NOT NULL,
  device_id        BIGINT UNSIGNED NOT NULL,
  transport        VARCHAR(16)  NOT NULL DEFAULT 'webrtc',
  started_at       DATETIME     NOT NULL DEFAULT CURRENT_TIMESTAMP,
  ended_at         DATETIME     NULL,
  bytes_out        BIGINT UNSIGNED NOT NULL DEFAULT 0,
  frames_dropped   BIGINT UNSIGNED NOT NULL DEFAULT 0,
  end_reason       VARCHAR(16)  NOT NULL DEFAULT '',
  ip               VARBINARY(16) NULL,
  PRIMARY KEY (id),
  KEY idx_live_bridge_device (device_id, started_at),
  KEY idx_live_bridge_client (client_device_id, started_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci COMMENT='实时桥接会话';

-- 种子：单个超管（占位哈希，部署时替换）；已存在则不覆盖（保证迁移可重复执行）
INSERT INTO admins (username, display_name, pwd_hash, status)
VALUES ('admin', '超级管理员', '<DEPLOY_TIME_BCRYPT_HASH>', 1)
ON DUPLICATE KEY UPDATE display_name = display_name;

-- 种子：默认设置；已存在则不覆盖管理员改过的值
INSERT IGNORE INTO settings (skey, svalue) VALUES
  ('client.enroll.mode', 'review'),
  ('client.ticket.ttl_seconds', '900'),
  ('admin.login.rate_limit', '10/600'),
  ('audit.retention_days', '180');

-- +goose Down
DROP TABLE IF EXISTS live_bridge_sessions;
DROP TABLE IF EXISTS settings;
DROP TABLE IF EXISTS app_releases;
DROP TABLE IF EXISTS audit_logs;
DROP TABLE IF EXISTS client_sessions;
DROP TABLE IF EXISTS client_devices;
DROP TABLE IF EXISTS devices;
DROP TABLE IF EXISTS brand_sessions;
DROP TABLE IF EXISTS brand_accounts;
DROP TABLE IF EXISTS admin_sessions;
DROP TABLE IF EXISTS admins;
