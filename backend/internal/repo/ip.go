package repo

import "net"

// ipBytes 把 IP 字符串转成入库字节（4 字节 IPv4 / 16 字节 IPv6，与 VARBINARY(16) 对应）。
func ipBytes(s string) []byte {
	ip := net.ParseIP(s)
	if ip == nil {
		return nil
	}
	if v4 := ip.To4(); v4 != nil {
		return v4
	}
	return ip.To16()
}

// ipString 把入库字节还原成 IP 字符串。
func ipString(b []byte) string {
	if len(b) == 0 {
		return ""
	}
	return net.IP(b).String()
}
