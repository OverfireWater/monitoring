package domain

import (
	"crypto/sha256"
	"encoding/hex"
	"time"
)

// HashToken 票据/会话令牌的哈希方式：SHA-256 十六进制，库里只存哈希，原文只在客户端。
// 空串返回空串（调用方先校验非空，避免空令牌哈希命中脏数据）。
func HashToken(token string) string {
	if token == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// AdminSession 管理员会话（13 号 M4：12 小时滑动、7 天上限）。
type AdminSession struct {
	ID         uint64
	AdminID    uint64
	IssuedAt   time.Time
	ExpiresAt  time.Time
	LastSeenAt time.Time
	RevokedAt  *time.Time
}
