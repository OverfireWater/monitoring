package main

import (
	"strings"
	"testing"

	"monitoring/backend/internal/domain"
)

// 参数合法：UID 去空白、默认启用、能力位与通道数正确落进领域模型。
func TestBuildDeviceOK(t *testing.T) {
	d, err := buildDevice(addOptions{
		uid: "  did-test  ", alias: "门口", brand: "cloudbirds", serial: "sn-1",
		devType: "29", connectMode: "1", capabilities: 255, channelCount: 2,
		ptzEnabled: true, liveBridge: true,
	})
	if err != nil {
		t.Fatalf("应通过: %v", err)
	}
	if d.UID != "did-test" || d.Brand != "cloudbirds" || d.Alias != "门口" {
		t.Fatalf("字段不符: %+v", d)
	}
	if d.Capabilities != 255 || d.ChannelCount != 2 {
		t.Fatalf("能力位/通道数不符: %+v", d)
	}
	if d.Status != domain.DeviceStatusEnabled || !d.PTZEnabled || !d.LiveBridge {
		t.Fatalf("默认应为启用 + 云台开 + 桥接开: %+v", d)
	}
}

// 非法参数被拒绝：空 UID、通道数越界、能力位超过 uint32。
func TestBuildDeviceRejects(t *testing.T) {
	cases := []struct {
		name string
		o    addOptions
		want string
	}{
		{"空 uid", addOptions{uid: "   ", channelCount: 1}, "-uid 必填"},
		{"通道数 0", addOptions{uid: "did-test", channelCount: 0}, "-channel-count"},
		{"通道数 256", addOptions{uid: "did-test", channelCount: 256}, "-channel-count"},
		{"能力位超 32 位", addOptions{uid: "did-test", channelCount: 1, capabilities: 1 << 32}, "-capabilities"},
	}
	for _, c := range cases {
		if _, err := buildDevice(c.o); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Fatalf("%s：错误应含 %q，实际 %v", c.name, c.want, err)
		}
	}
}
