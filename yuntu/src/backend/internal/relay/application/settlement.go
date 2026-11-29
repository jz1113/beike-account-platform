package application

import (
	"context"
	"time"

	"beike.local/cloud/src/backend/internal/relay/domain"
)

type SettlementRepository interface {
	Settle(context.Context, domain.ResolvedRoute, domain.Settlement) error
}

type SettlementService struct {
	repository SettlementRepository
	timeout    time.Duration
}

func NewSettlementService(repository SettlementRepository, timeout time.Duration) *SettlementService {
	return &SettlementService{repository: repository, timeout: timeout}
}

// Complete preserves request correlation while giving settlement its own bounded
// lifetime. A disconnected caller must not leave an accepted call unaccounted.
// The repository owns the atomic, idempotent settlement transaction. No upstream
// submit is retried, and failures remain available to the caller for observation.
func (s *SettlementService) Complete(ctx context.Context, route domain.ResolvedRoute, result domain.Settlement) error {
	if route.Mode != "platform" || route.ReservationID == "" {
		return nil
	}
	settlement, cancel := context.WithTimeout(context.WithoutCancel(ctx), s.timeout)
	defer cancel()
	return s.repository.Settle(settlement, route, result)
}
