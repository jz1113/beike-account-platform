package relay

import (
	"strings"
	"testing"

	relaydomain "beike.local/cloud/src/backend/internal/relay/domain"
)

func TestSettlementJournalAndLogRedactBareAuthorizationValue(t *testing.T) {
	cfg, db, route := pendingTestReservation(t)
	const key = "fixture-secret-without-provider-prefix"
	route.APIKey = "Bearer " + key
	ctx := t.Context()
	if err := queueSettlement(ctx, db, route, relaydomain.Settlement{ErrorMessage: "provider denied " + key}); err != nil {
		t.Fatal(err)
	}
	var journal, message string
	if err := db.QueryRow(`SELECT details FROM RelaySettlementIntent WHERE reservationId=?`, route.ReservationID).Scan(&journal); err != nil {
		t.Fatal(err)
	}
	if err := ApplyQueuedSettlement(ctx, cfg, route.ReservationID); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT errorMessage FROM RelayLog WHERE keyId=?`, route.KeyID).Scan(&message); err != nil {
		t.Fatal(err)
	}
	for _, diagnostic := range []string{journal, message} {
		if strings.Contains(diagnostic, key) || !strings.Contains(diagnostic, "provider denied") {
			t.Fatal("accounting failure diagnostics must retain the reason without the credential")
		}
	}
}
