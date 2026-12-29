package httpapi

import (
	"net"
	"strings"
)

// ValidForwardedFor 校验 X-Forwarded-For 里的每一项都是合法 IP。
// 非法值会被 gin 忽略并回落到对端地址，使「不同出口 IP」被塌缩成同一个地址、
// 从而绕过 IP 漂移计数与按 IP 的限流桶（review-14c P-05），所以显式拒绝。
// 空头视为合法（直连场景没有转发头）。
func ValidForwardedFor(raw string) bool {
	if strings.TrimSpace(raw) == "" {
		return true
	}
	for _, part := range strings.Split(raw, ",") {
		if net.ParseIP(strings.TrimSpace(part)) == nil {
			return false
		}
	}
	return true
}

// MaskIP 把 IP 转成日志用的掩码形态（14 号 M8 / R8：日志不落完整 IP）。
// IPv4 → a.b.*.*；IPv6 → 前两组 + ::/32；解析失败返回 "invalid"（不回显原始串）。
func MaskIP(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "-"
	}
	ip := net.ParseIP(raw)
	if ip == nil {
		return "invalid"
	}
	if v4 := ip.To4(); v4 != nil {
		return itoa(v4[0]) + "." + itoa(v4[1]) + ".*.*"
	}
	v6 := ip.To16()
	return hexPair(v6[0], v6[1]) + ":" + hexPair(v6[2], v6[3]) + "::/32"
}

func itoa(b byte) string {
	if b >= 100 {
		return string([]byte{b/100 + '0', b/10%10 + '0', b%10 + '0'})
	}
	if b >= 10 {
		return string([]byte{b/10 + '0', b%10 + '0'})
	}
	return string([]byte{b + '0'})
}

func hexPair(a, b byte) string {
	const hex = "0123456789abcdef"
	return string([]byte{hex[a>>4], hex[a&0x0f], hex[b>>4], hex[b&0x0f]})
}
