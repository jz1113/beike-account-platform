package application

import (
	"context"
	"errors"
	"testing"
	"time"

	requestcontext "beike.local/cloud/src/backend/internal/common/context"
	"beike.local/cloud/src/backend/internal/relay/domain"
)

type settlementStub func(context.Context, domain.ResolvedRoute, domain.Settlement) error

func (f settlementStub) Settle(ctx context.Context, route domain.ResolvedRoute, result domain.Settlement) error {
	return f(ctx, route, result)
}

func TestSettlementSurvivesDisconnectAndRetainsCorrelation(t *testing.T) {
	ctx, cancel := context.WithCancel(requestcontext.WithRequestID(context.Background(), "original-call"))
	cancel()
	want := errors.New("database unavailable")
	calls := 0
	service := NewSettlementService(settlementStub(func(ctx context.Context, route domain.ResolvedRoute, result domain.Settlement) error {
		calls++
		if ctx.Err() != nil || requestcontext.RequestID(ctx) != "original-call" || route.ReservationID != "receipt" || !result.Success {
			t.Fatalf("settlement lost identity or lifetime: %+v %v", route, ctx.Err())
		}
		if _, ok := ctx.Deadline(); !ok {
			t.Fatal("unbounded settlement")
		}
		return want
	}), time.Second)
	err := service.Complete(ctx, domain.ResolvedRoute{Mode: "platform", ReservationID: "receipt"}, domain.Settlement{Success: true})
	if !errors.Is(err, want) || calls != 1 {
		t.Fatalf("failure swallowed or retried: calls=%d err=%v", calls, err)
	}
}

func TestSettlementDeadlineAndBYOKIsolation(t *testing.T) {
	calls := 0
	service := NewSettlementService(settlementStub(func(ctx context.Context, _ domain.ResolvedRoute, _ domain.Settlement) error {
		calls++
		<-ctx.Done()
		return ctx.Err()
	}), time.Millisecond)
	if err := service.Complete(context.Background(), domain.ResolvedRoute{Mode: "byok"}, domain.Settlement{}); err != nil || calls != 0 {
		t.Fatal("BYOK reached platform accounting")
	}
	err := service.Complete(context.Background(), domain.ResolvedRoute{Mode: "platform", ReservationID: "receipt"}, domain.Settlement{})
	if !errors.Is(err, context.DeadlineExceeded) || calls != 1 {
		t.Fatalf("deadline not enforced: %v", err)
	}
}
