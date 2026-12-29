package service_test

import (
	"context"
	"errors"
	"testing"

	"monitoring/backend/internal/api/service"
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

func (f *fakeReader) GetForClient(_ context.Context, clientID, id uint64) (domain.Device, error) {
	f.calls++
	if f.err != nil {
		return domain.Device{}, f.err
	}
	return domain.Device{ID: id}, nil
}

func TestListPassesThrough(t *testing.T) {
	reader := &fakeReader{items: []domain.Device{{ID: 1}}}
	svc := service.NewDeviceService(reader)
	items, total, err := svc.List(context.Background(), domain.DeviceListQuery{ClientID: 1, Limit: 20})
	if err != nil || total != 1 || len(items) != 1 || reader.calls != 1 {
		t.Fatalf("items=%v total=%d err=%v calls=%d", items, total, err, reader.calls)
	}
}

func TestListNegativeOffsetIsValidation(t *testing.T) {
	reader := &fakeReader{}
	svc := service.NewDeviceService(reader)
	q := domain.DeviceListQuery{ClientID: 1, Offset: -1}
	if _, _, err := svc.List(context.Background(), q); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("err=%v，应 ErrValidation", err)
	}
	if reader.calls != 0 {
		t.Fatalf("参数非法时不应访问仓储，实际调用 %d 次", reader.calls)
	}
}

func TestGetZeroIDIsValidation(t *testing.T) {
	svc := service.NewDeviceService(&fakeReader{})
	if _, err := svc.Get(context.Background(), 1, 0); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("err=%v，应 ErrValidation", err)
	}
}

func TestGetForbiddenPropagates(t *testing.T) {
	svc := service.NewDeviceService(&fakeReader{err: domain.ErrForbidden})
	if _, err := svc.Get(context.Background(), 1, 3); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("err=%v，应 ErrForbidden", err)
	}
}

func TestListRequiresClient(t *testing.T) {
	svc := service.NewDeviceService(&fakeReader{})
	q := domain.DeviceListQuery{Limit: 20}
	if _, _, err := svc.List(context.Background(), q); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("缺少客户端上下文应 ErrForbidden，err=%v", err)
	}
}

func TestGetRequiresClient(t *testing.T) {
	svc := service.NewDeviceService(&fakeReader{})
	if _, err := svc.Get(context.Background(), 0, 5); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("缺少客户端上下文应 ErrForbidden，err=%v", err)
	}
}

func (f *fakeReader) HasEnabledCapability(_ context.Context, _ uint64, _ uint32) (bool, error) {
	return false, nil
}
