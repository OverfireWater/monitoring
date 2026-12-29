package main

import (
	"testing"

	"monitoring/backend/internal/httpapi"
)

// assertExtra 必须抓出「Chain 有标签、Extra 无对应中间件」这类缺陷（review-26 N16）。
func TestAssertExtra(t *testing.T) {
	cases := []struct {
		name  string
		chain []string
		extra []string
		want  int
	}{
		{"标签与 Extra 一致", []string{httpapi.MwDeviceTicket}, []string{".../httpapi.DeviceTicket.func1"}, 0},
		{"标签有票但 Extra 无", []string{httpapi.MwDeviceTicket}, []string{".../httpapi.RateLimit.func1"}, 1},
		{"没有需要校验的标签", []string{"分组"}, nil, 0},
		{"RateLimit 标签", []string{httpapi.MwRateLimit}, []string{".../httpapi.RateLimitKey.func1"}, 0},
	}
	for _, c := range cases {
		if got := assertExtra("api", "GET /x", c.chain, c.extra); got != c.want {
			t.Fatalf("%s：assertExtra=%d，期望 %d", c.name, got, c.want)
		}
	}
}
