// Package crypto 口令哈希、随机令牌与设备凭据加解密（13 号 M4/M8，25 日 4 号 M2）。
package crypto

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"

	"golang.org/x/crypto/bcrypt"
)

// EncKeySize AES-256 密钥长度：APP_ENC_KEY 解码后必须正好这么多字节。
const EncKeySize = 32

// GCM 参数与 crypto/cipher 的默认值一致；写出来便于校验密文最短长度（12+16）。
const (
	GCMNonceSize = 12
	GCMTagSize   = 16
)

// HashPassword 用 bcrypt(cost=12) 生成口令哈希。
func HashPassword(plain string) (string, error) {
	hash, err := bcrypt.GenerateFromPassword([]byte(plain), 12)
	if err != nil {
		return "", err
	}
	return string(hash), nil
}

// CheckPassword 校验口令与哈希是否匹配。
func CheckPassword(hash, plain string) bool {
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(plain)) == nil
}

// NewToken 生成 32 字节随机令牌（base64url，无填充）。
func NewToken() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

// ParseKey 解析 APP_ENC_KEY：标准 base64（允许无填充），解码后必须正好 32 字节。
// 错误文案只说明原因，不包含密钥内容。
func ParseKey(s string) ([]byte, error) {
	raw := strings.TrimSpace(s)
	if raw == "" {
		return nil, errors.New("APP_ENC_KEY 未配置")
	}
	key, err := base64.StdEncoding.DecodeString(raw)
	if err != nil {
		// 标准编码要求填充；无填充的输入按 RawStdEncoding 再解一次
		key, err = base64.RawStdEncoding.DecodeString(strings.TrimRight(raw, "="))
	}
	if err != nil {
		return nil, errors.New("APP_ENC_KEY 不是合法的 base64")
	}
	if len(key) != EncKeySize {
		return nil, fmt.Errorf("APP_ENC_KEY 解码后必须为 %d 字节，实际 %d 字节", EncKeySize, len(key))
	}
	return key, nil
}

// EncryptGCM 用 AES-256-GCM 加密：12 字节随机 nonce，输出 nonce || 密文 || tag。
func EncryptGCM(key []byte, plain string) ([]byte, error) {
	gcm, err := newGCM(key)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, fmt.Errorf("生成 nonce 失败: %w", err)
	}
	return gcm.Seal(nonce, nonce, []byte(plain), nil), nil
}

// DecryptGCM 解密 EncryptGCM 的输出；长度不足（12+16）或认证失败返回错误。
func DecryptGCM(key []byte, blob []byte) (string, error) {
	gcm, err := newGCM(key)
	if err != nil {
		return "", err
	}
	nonceSize := gcm.NonceSize()
	if len(blob) < nonceSize+gcm.Overhead() {
		return "", fmt.Errorf("密文长度不足：至少 %d 字节，实际 %d 字节",
			nonceSize+gcm.Overhead(), len(blob))
	}
	plain, err := gcm.Open(nil, blob[:nonceSize], blob[nonceSize:], nil)
	if err != nil {
		return "", errors.New("解密失败：密钥不匹配或密文已损坏")
	}
	return string(plain), nil
}

// newGCM 校验密钥长度并构造 AES-256-GCM。
func newGCM(key []byte) (cipher.AEAD, error) {
	if len(key) != EncKeySize {
		return nil, fmt.Errorf("加密密钥必须为 %d 字节，实际 %d 字节", EncKeySize, len(key))
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}
