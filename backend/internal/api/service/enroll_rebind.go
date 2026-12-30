package service

import (
	"context"
	"encoding/json"
	"regexp"
	"strconv"
	"strings"

	"monitoring/backend/internal/domain"
)

var (
	// rebindCodePattern 换绑申请码：6 位数字（14 号 M7）。
	rebindCodePattern = regexp.MustCompile(`^[0-9]{6}$`)
)

// RebindInput 换绑申请（禁用/待审核页的 6 位一次性码）。
type RebindInput struct {
	FPHash      string
	InstallHash string
	Code        string
}

// RequestRebind 记录换绑申请：不改变准入状态，只写审计供管理员定位记录（14 号 M7）。
func (s *EnrollService) RequestRebind(ctx context.Context, in RebindInput) error {
	if !fpPattern.MatchString(in.FPHash) || !rebindCodePattern.MatchString(in.Code) {
		return domain.ErrValidation
	}
	if in.InstallHash != "" && !fpPattern.MatchString(in.InstallHash) {
		return domain.ErrValidation
	}
	client, err := s.resolveClient(ctx, in.FPHash, in.InstallHash)
	if err != nil {
		if err == domain.ErrNotFound {
			return domain.ErrForbidden
		}
		return err
	}
	s.writeAudit(ctx, client.ID, "client.rebind.request", map[string]string{
		"code": in.Code, "status": strconv.Itoa(int(client.Status)),
	})
	return nil
}

// writeAudit 写一条客户端侧审计（detail 只放非敏感字段，指纹不落 detail）。
func (s *EnrollService) writeAudit(ctx context.Context, clientID uint64, action string, detail map[string]string) {
	if s.audit == nil {
		return
	}
	payload := ""
	if len(detail) > 0 {
		if raw, err := json.Marshal(detail); err == nil {
			payload = string(raw)
		}
	}
	_ = s.audit.Write(ctx, domain.AuditLog{
		ActorType: domain.ActorClient, ActorID: clientID, Action: action,
		TargetType: "client", TargetID: strconv.FormatUint(clientID, 10),
		Result: domain.AuditOK, Detail: payload, CreatedAt: s.now(),
	})
}

func validateEnrollInput(in EnrollInput) error {
	if !fpPattern.MatchString(in.FPHash) {
		return domain.ErrValidation
	}
	if in.InstallHash != "" && !fpPattern.MatchString(in.InstallHash) {
		return domain.ErrValidation
	}
	checks := []struct {
		v   string
		max int
	}{
		{in.Model, 64}, {in.OSVersion, 32}, {in.AppVersion, 32}, {in.MACMasked, 32},
	}
	for _, c := range checks {
		if len([]rune(strings.TrimSpace(c.v))) > c.max {
			return domain.ErrValidation
		}
	}
	return nil
}
