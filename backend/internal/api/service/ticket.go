package service

import (
	"context"
	"strconv"
	"time"

	"monitoring/backend/internal/crypto"
	"monitoring/backend/internal/domain"
)

// TicketTTL 默认票据有效期（13 号 D13-4：15 分钟；可被 15 号设置项覆盖）。
const TicketTTL = 15 * time.Minute

// TicketResult 票据结果；NeedsReenroll 表示续期链已超 7 天，须重新注册。
type TicketResult struct {
	Token         string
	ExpiresIn     int
	Status        int8
	NeedsReenroll bool
}

// Ticket 用指纹换短期票据：只有 approved 才能取到；续期链上限 7 天（14 号 M3）。
func (s *EnrollService) Ticket(ctx context.Context, fpHash, ip string) (TicketResult, error) {
	if !fpPattern.MatchString(fpHash) {
		return TicketResult{}, domain.ErrValidation
	}
	client, err := s.store.GetByFP(ctx, fpHash)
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
	if client.TicketChainAt != nil && now.Sub(*client.TicketChainAt) >= domain.TicketChainMaxTTL {
		return TicketResult{Status: client.Status, NeedsReenroll: true}, nil
	}
	if client.TicketChainAt == nil {
		if err := s.store.SetTicketChain(ctx, client.ID, now); err != nil {
			return TicketResult{}, err
		}
	}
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
	ttl := TicketTTL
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
