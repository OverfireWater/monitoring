-- 本文件由 `go run ./cmd/schema-export` 从真实库导出，只读快照，禁止手改（19 号 M6）。
-- 结构变更走 goose 迁移：database/migrations/<YYYYMMDDHHMMSS>_<名称>.sql
-- 导出方式：逐表 SHOW CREATE TABLE，去掉 AUTO_INCREMENT=N（避免快照随行数变化）。

CREATE TABLE `admin_sessions` (
  `id` bigint(20) unsigned NOT NULL AUTO_INCREMENT,
  `admin_id` bigint(20) unsigned NOT NULL,
  `token_hash` char(64) COLLATE utf8mb4_unicode_ci NOT NULL,
  `ip` varbinary(16) DEFAULT NULL,
  `user_agent` varchar(255) COLLATE utf8mb4_unicode_ci NOT NULL DEFAULT '',
  `issued_at` datetime NOT NULL DEFAULT CURRENT_TIMESTAMP,
  `expires_at` datetime NOT NULL,
  `last_seen_at` datetime NOT NULL DEFAULT CURRENT_TIMESTAMP,
  `revoked_at` datetime DEFAULT NULL,
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_admin_sessions_token` (`token_hash`),
  KEY `idx_admin_sessions_admin` (`admin_id`,`expires_at`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci COMMENT='管理员会话';

CREATE TABLE `admins` (
  `id` bigint(20) unsigned NOT NULL AUTO_INCREMENT,
  `username` varchar(64) COLLATE utf8mb4_unicode_ci NOT NULL,
  `display_name` varchar(64) COLLATE utf8mb4_unicode_ci NOT NULL DEFAULT '',
  `pwd_hash` varchar(255) COLLATE utf8mb4_unicode_ci NOT NULL COMMENT 'bcrypt cost=12 或 argon2id 哈希',
  `totp_secret_enc` varbinary(255) DEFAULT NULL,
  `status` tinyint(4) NOT NULL DEFAULT '1',
  `failed_attempts` int(10) unsigned NOT NULL DEFAULT '0',
  `locked_until` datetime DEFAULT NULL,
  `last_login_at` datetime DEFAULT NULL,
  `last_login_ip` varbinary(16) DEFAULT NULL,
  `created_at` datetime NOT NULL DEFAULT CURRENT_TIMESTAMP,
  `updated_at` datetime NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_admins_username` (`username`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci COMMENT='管理员（仅超管）';

CREATE TABLE `audit_logs` (
  `id` bigint(20) unsigned NOT NULL AUTO_INCREMENT,
  `actor_type` tinyint(4) NOT NULL,
  `actor_id` bigint(20) unsigned NOT NULL DEFAULT '0',
  `action` varchar(64) COLLATE utf8mb4_unicode_ci NOT NULL,
  `target_type` varchar(32) COLLATE utf8mb4_unicode_ci NOT NULL DEFAULT '',
  `target_id` varchar(64) COLLATE utf8mb4_unicode_ci NOT NULL DEFAULT '',
  `result` tinyint(4) NOT NULL DEFAULT '1',
  `detail` text COLLATE utf8mb4_unicode_ci,
  `ip` varbinary(16) DEFAULT NULL,
  `created_at` datetime NOT NULL DEFAULT CURRENT_TIMESTAMP,
  PRIMARY KEY (`id`),
  KEY `idx_audit_created` (`created_at`),
  KEY `idx_audit_action` (`action`,`created_at`),
  KEY `idx_audit_target` (`target_type`,`target_id`,`created_at`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci COMMENT='审计日志（保留 180 天）';

CREATE TABLE `brand_accounts` (
  `id` bigint(20) unsigned NOT NULL AUTO_INCREMENT,
  `brand` varchar(32) COLLATE utf8mb4_unicode_ci NOT NULL,
  `account_enc` varbinary(255) NOT NULL,
  `pwd_enc` varbinary(255) NOT NULL,
  `key_version` varchar(16) COLLATE utf8mb4_unicode_ci NOT NULL DEFAULT 'v1',
  `status` tinyint(4) NOT NULL DEFAULT '1',
  `remark` varchar(255) COLLATE utf8mb4_unicode_ci NOT NULL DEFAULT '',
  `created_at` datetime NOT NULL DEFAULT CURRENT_TIMESTAMP,
  `updated_at` datetime NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_brand_accounts_brand` (`brand`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci COMMENT='品牌账号（密文）';

CREATE TABLE `brand_sessions` (
  `id` bigint(20) unsigned NOT NULL AUTO_INCREMENT,
  `brand_account_id` bigint(20) unsigned NOT NULL,
  `token_enc` varbinary(512) NOT NULL,
  `key_version` varchar(16) COLLATE utf8mb4_unicode_ci NOT NULL DEFAULT 'v1',
  `status` tinyint(4) NOT NULL DEFAULT '1',
  `last_verified_at` datetime DEFAULT NULL,
  `expires_at` datetime DEFAULT NULL,
  `created_at` datetime NOT NULL DEFAULT CURRENT_TIMESTAMP,
  `updated_at` datetime NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
  PRIMARY KEY (`id`),
  KEY `idx_brand_sessions_account` (`brand_account_id`,`status`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci COMMENT='品牌会话托管';

CREATE TABLE `client_device_access` (
  `id` bigint(20) unsigned NOT NULL AUTO_INCREMENT,
  `client_device_id` bigint(20) unsigned NOT NULL,
  `device_id` bigint(20) unsigned NOT NULL,
  `granted_by` bigint(20) unsigned DEFAULT NULL,
  `granted_at` datetime NOT NULL DEFAULT CURRENT_TIMESTAMP,
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_client_device_access` (`client_device_id`,`device_id`),
  KEY `idx_client_device_access_device` (`device_id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci COMMENT='客户端可访问设备授权';

CREATE TABLE `client_devices` (
  `id` bigint(20) unsigned NOT NULL AUTO_INCREMENT,
  `fp_hash` char(64) COLLATE utf8mb4_unicode_ci NOT NULL,
  `model` varchar(64) COLLATE utf8mb4_unicode_ci NOT NULL DEFAULT '',
  `os_version` varchar(32) COLLATE utf8mb4_unicode_ci NOT NULL DEFAULT '',
  `app_version` varchar(32) COLLATE utf8mb4_unicode_ci NOT NULL DEFAULT '',
  `mac_masked` varchar(32) COLLATE utf8mb4_unicode_ci NOT NULL DEFAULT '',
  `first_ip` varbinary(16) DEFAULT NULL,
  `last_ip` varbinary(16) DEFAULT NULL,
  `status` tinyint(4) NOT NULL DEFAULT '0',
  `disabled_reason` varchar(255) COLLATE utf8mb4_unicode_ci NOT NULL DEFAULT '',
  `note` varchar(255) COLLATE utf8mb4_unicode_ci NOT NULL DEFAULT '',
  `approved_by` bigint(20) unsigned DEFAULT NULL,
  `approved_at` datetime DEFAULT NULL,
  `last_seen_at` datetime DEFAULT NULL,
  `created_at` datetime NOT NULL DEFAULT CURRENT_TIMESTAMP,
  `updated_at` datetime NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
  `ticket_chain_at` datetime DEFAULT NULL COMMENT '票据续期链起点（7 天绝对上限）',
  `install_hash` char(64) COLLATE utf8mb4_unicode_ci DEFAULT NULL COMMENT '安装 ID 哈希（稳定身份）',
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_client_devices_fp` (`fp_hash`),
  UNIQUE KEY `uk_client_devices_install` (`install_hash`),
  KEY `idx_client_devices_status` (`status`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci COMMENT='客户端设备与准入状态';

CREATE TABLE `client_ip_log` (
  `id` bigint(20) unsigned NOT NULL AUTO_INCREMENT,
  `client_device_id` bigint(20) unsigned NOT NULL,
  `ip` varbinary(16) NOT NULL,
  `seen_at` datetime NOT NULL DEFAULT CURRENT_TIMESTAMP,
  PRIMARY KEY (`id`),
  KEY `idx_client_ip_log_client` (`client_device_id`,`seen_at`),
  KEY `idx_client_ip_log_seen` (`seen_at`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci COMMENT='客户端出口 IP 变化记录（14 号 D14-3）';

CREATE TABLE `client_sessions` (
  `id` bigint(20) unsigned NOT NULL AUTO_INCREMENT,
  `client_device_id` bigint(20) unsigned NOT NULL,
  `token_hash` char(64) COLLATE utf8mb4_unicode_ci NOT NULL,
  `ip` varbinary(16) DEFAULT NULL,
  `issued_at` datetime NOT NULL DEFAULT CURRENT_TIMESTAMP,
  `expires_at` datetime NOT NULL,
  `last_seen_at` datetime NOT NULL DEFAULT CURRENT_TIMESTAMP,
  `revoked_at` datetime DEFAULT NULL,
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_client_sessions_token` (`token_hash`),
  KEY `idx_client_sessions_device` (`client_device_id`,`expires_at`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci COMMENT='客户端短期票据';

CREATE TABLE `devices` (
  `id` bigint(20) unsigned NOT NULL AUTO_INCREMENT,
  `brand` varchar(32) COLLATE utf8mb4_unicode_ci NOT NULL,
  `uid` varchar(128) COLLATE utf8mb4_unicode_ci NOT NULL,
  `serial` varchar(64) COLLATE utf8mb4_unicode_ci NOT NULL DEFAULT '',
  `alias` varchar(64) COLLATE utf8mb4_unicode_ci NOT NULL DEFAULT '',
  `dev_type` varchar(16) COLLATE utf8mb4_unicode_ci NOT NULL DEFAULT '',
  `connect_mode` varchar(8) COLLATE utf8mb4_unicode_ci NOT NULL DEFAULT '',
  `capabilities` int(10) unsigned NOT NULL DEFAULT '0' COMMENT '能力位（权威定义见 domain/capability.go）：1 回放 2 告警 4 云台 8 对讲 16 云存储 32 SD 64 实时',
  `ptz_enabled` tinyint(4) NOT NULL DEFAULT '1',
  `live_bridge_enabled` tinyint(4) NOT NULL DEFAULT '1',
  `status` tinyint(4) NOT NULL DEFAULT '1',
  `pwd_enc` varbinary(255) DEFAULT NULL,
  `last_seen_at` datetime DEFAULT NULL,
  `last_ip` varbinary(16) DEFAULT NULL,
  `created_at` datetime NOT NULL DEFAULT CURRENT_TIMESTAMP,
  `updated_at` datetime NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
  `channel_count` tinyint(3) unsigned NOT NULL DEFAULT '1' COMMENT '通道数（NVR 多路）',
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_devices_brand_uid` (`brand`,`uid`),
  KEY `idx_devices_status` (`status`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci COMMENT='设备（含别名与能力位）';

CREATE TABLE `live_bridge_sessions` (
  `id` bigint(20) unsigned NOT NULL AUTO_INCREMENT,
  `client_device_id` bigint(20) unsigned NOT NULL,
  `device_id` bigint(20) unsigned NOT NULL,
  `transport` varchar(16) COLLATE utf8mb4_unicode_ci NOT NULL DEFAULT 'webrtc',
  `started_at` datetime NOT NULL DEFAULT CURRENT_TIMESTAMP,
  `ended_at` datetime DEFAULT NULL,
  `bytes_out` bigint(20) unsigned NOT NULL DEFAULT '0',
  `frames_dropped` bigint(20) unsigned NOT NULL DEFAULT '0',
  `end_reason` varchar(16) COLLATE utf8mb4_unicode_ci NOT NULL DEFAULT '',
  `ip` varbinary(16) DEFAULT NULL,
  `last_heartbeat_at` datetime DEFAULT NULL COMMENT '最后一次心跳（无心跳 90 秒回收）',
  PRIMARY KEY (`id`),
  KEY `idx_live_bridge_device` (`device_id`,`started_at`),
  KEY `idx_live_bridge_client` (`client_device_id`,`started_at`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci COMMENT='实时桥接会话';

CREATE TABLE `settings` (
  `skey` varchar(64) COLLATE utf8mb4_unicode_ci NOT NULL,
  `svalue` text COLLATE utf8mb4_unicode_ci,
  `updated_at` datetime NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
  `updated_by` bigint(20) unsigned DEFAULT NULL,
  PRIMARY KEY (`skey`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci COMMENT='键值设置';

