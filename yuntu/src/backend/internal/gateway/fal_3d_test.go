package gateway

import "testing"

func TestFalQueueDoesNotAcceptForeignPollOrigins(t *testing.T) {
	base := "https://configured.example/fal"
	if got := rewriteFalURL("https://other.example/fal/status", base, true); got != "" {
		t.Fatalf("accepted foreign status URL: %s", got)
	}
	if got := rewriteFalURL("https://configured.example/fal/status", base, true); got != base+"/status" {
		t.Fatalf("rejected configured queue URL: %s", got)
	}
}
