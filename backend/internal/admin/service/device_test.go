package service_test

import (
	"context"
	"errors"
	"testing"

	adminservice "monitoring/backend/internal/admin/service"
	"monitoring/backend/internal/domain"
)

type fakeReader struct {
	calls int
	items []domain.Device
	err   error
}

func (f *fakeReader) List(_ context.Context, _ domain.DeviceListQuery) ([]domain.Device, int64, error) {
	f.calls++
	return f.items, int64(len(f.items)), f.err
}

func (f *fakeReader) Get(_ context.Context, id uint64) (domain.Device, error) {
	f.calls++
	if f.err != nil {
		return domain.Device{}, f.err
	}
	return domain.Device{ID: id}, nil
}

func TestListOK(t *testing.T) {
	reader := &fakeReader{items: []domain.Device{{ID: 1}}}
	svc := adminservice.NewDeviceService(reader, nil, nil, nil)
	items, total, err := svc.List(context.Background(), domain.DeviceListQuery{Limit: 20})
	if err != nil || total != 1 || len(items) != 1 || reader.calls != 1 {
		t.Fatalf("items=%v total=%d err=%v calls=%d", items, total, err, reader.calls)
	}
}

func TestListNegativeOffsetAndLimit(t *testing.T) {
	reader := &fakeReader{}
	svc := adminservice.NewDeviceService(reader, nil, nil, nil)
	for _, q := range []domain.DeviceListQuery{{Offset: -1}, {Limit: -1}} {
		if _, _, err := svc.List(context.Background(), q); !errors.Is(err, domain.ErrValidation) {
			t.Fatalf("q=%+v err=%v，应 ErrValidation", q, err)
		}
	}
	if reader.calls != 0 {
		t.Fatalf("参数非法时不应访问仓储，实际 %d 次", reader.calls)
	}
}

func TestGetZeroID(t *testing.T) {
	svc := adminservice.NewDeviceService(&fakeReader{}, nil, nil, nil)
	if _, err := svc.Get(context.Background(), 0); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("err=%v，应 ErrValidation", err)
	}
}

func TestGetOK(t *testing.T) {
	svc := adminservice.NewDeviceService(&fakeReader{}, nil, nil, nil)
	device, err := svc.Get(context.Background(), 5)
	if err != nil || device.ID != 5 {
		t.Fatalf("device=%+v err=%v", device, err)
	}
}

func TestGetPropagatesError(t *testing.T) {
	svc := adminservice.NewDeviceService(&fakeReader{err: domain.ErrNotFound}, nil, nil, nil)
	if _, err := svc.Get(context.Background(), 5); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("err=%v，应 ErrNotFound", err)
	}
}
