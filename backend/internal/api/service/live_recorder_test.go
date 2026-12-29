package service_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"monitoring/backend/internal/api/service"
	"monitoring/backend/internal/domain"
)

type fakeLedger struct {
	created   int
	ended     []string
	usage     [][2]uint64
	lastIP    []byte
	endErr    error
	createID  uint64
	endClient []uint64
}

func (f *fakeLedger) CreateLiveSession(_ context.Context, s domain.LiveSession, ip []byte) (uint64, error) {
	f.created++
	f.lastIP = ip
	return f.createID, nil
}

func (f *fakeLedger) UpdateLiveUsage(_ context.Context, _ uint64, bytesOut, dropped uint64) error {
	f.usage = append(f.usage, [2]uint64{bytesOut, dropped})
	return nil
}

func (f *fakeLedger) EndLiveSession(_ context.Context, clientDeviceID, _ uint64, _ time.Time, reason string) error {
	if f.endErr != nil {
		return f.endErr
	}
	f.ended = append(f.ended, reason)
	f.endClient = append(f.endClient, clientDeviceID)
	return nil
}

// 一次媒体会话应在台账里留下「创建 + 流量 + 结束原因」。
func TestLiveSessionRecorderLifecycle(t *testing.T) {
	ledger := &fakeLedger{createID: 7}
	r := service.NewLiveSessionRecorder(ledger, testLogger())

	id := r.Started(11, 22, "mjpeg", "127.0.0.1", false)
	if id != 7 || ledger.created != 1 {
		t.Fatalf("应创建一条会话: id=%d created=%d", id, ledger.created)
	}
	if len(ledger.lastIP) == 0 {
		t.Fatal("未把来源 IP 传给账本")
	}
	r.Finished(id, "client", 1024, 3)
	if len(ledger.usage) != 1 || ledger.usage[0] != [2]uint64{1024, 3} {
		t.Fatalf("流量/丢帧未写入: %v", ledger.usage)
	}
	if len(ledger.ended) != 1 || ledger.ended[0] != "client" {
		t.Fatalf("结束原因未写入: %v", ledger.ended)
	}
	if len(ledger.endClient) != 1 || ledger.endClient[0] != 22 {
		t.Fatalf("结束时应带上订阅方 client_device_id: %v", ledger.endClient)
	}
	r.Finished(id, "client", 0, 0) // 重复收尾不应再写
	if len(ledger.ended) != 1 {
		t.Fatalf("重复收尾写多了: %v", ledger.ended)
	}
}

// 创建失败（返回 0）时收尾必须是空操作，不能写出一条 id=0 的脏数据。
func TestLiveSessionRecorderIgnoresZeroID(t *testing.T) {
	ledger := &fakeLedger{}
	r := service.NewLiveSessionRecorder(ledger, testLogger())
	r.Finished(0, "client", 1, 1)
	if len(ledger.ended) != 0 || len(ledger.usage) != 0 {
		t.Fatal("id=0 不应写库")
	}
}

var _ = errors.New
