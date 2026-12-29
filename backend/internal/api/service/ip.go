package service

import "net"

// ipBytes 把 IP 字符串转成入库字节（4/16 字节），非法或空返回 nil。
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
