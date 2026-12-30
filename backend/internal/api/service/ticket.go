package service

import (
	"context"
	"strconv"
	"time"

	"monitoring/backend/internal/crypto"
	"monitoring/backend/internal/domain"
)

// TicketResult 票据结果。
type TicketResult struct {
	Token     string
	ExpiresIn int
	Status    int8
}

// Ticket 用身份换票据：只有 approved 才能取到；已放行状态长期有效。
func (s *EnrollService) Ticket(ctx context.Context, fpHash, installHash, ip string) (TicketResult, error) {
	if !fpPattern.MatchString(fpHash) {
		return TicketResult{}, domain.ErrValidation
	}
	if installHash != "" && !fpPattern.MatchString(installHash) {
		return TicketResult{}, domain.ErrValidation
	}
	client, err := s.resolveClient(ctx, fpHash, installHash)
	if err != nil {
		if err == domain.ErrNotFound {
			return TicketResult{}, domain.ErrForbidden
		}
		return TicketResult{}, err
	}
	if client.Status != domain.ClientStatusApproved {
		return TicketResult{Status: client.Status}, domain.ErrForbidden
	}
	now := s.now()
	return s.issueTicket(ctx, client, ip, now)
}

// issueTicket 签发短期票据并写审计（票据原文只返回客户端，库里只存哈希）。
func (s *EnrollService) issueTicket(
	ctx context.Context, c domain.ClientDevice, ip string, now time.Time,
) (TicketResult, error) {
	token, err := crypto.NewToken()
	if err != nil {
		return TicketResult{}, err
	}
	ttl := time.Duration(domain.DefaultTicketTTLSeconds) * time.Second
	if s.cfg != nil {
		v, err := s.cfg.TicketTTL(ctx)
		if err != nil {
			return TicketResult{}, err
		}
		ttl = v
	}
	if err := s.store.CreateSession(ctx, c.ID, domain.HashToken(token), ipBytes(ip), now.Add(ttl)); err != nil {
		return TicketResult{}, err
	}
	s.writeAudit(ctx, c.ID, "client.ticket.issue", map[string]string{
		"expiresIn": strconv.Itoa(int(ttl.Seconds())),
	})
	return TicketResult{Token: token, ExpiresIn: int(ttl.Seconds()), Status: c.Status}, nil
}
