package network

import "testing"

func TestCustomEndpointPolicy(t *testing.T) {
	for _, tc := range []struct {
		url                     string
		development, production bool
	}{
		{"http://169.254.169.254", false, false},
		{"https://METADATA.GOOGLE.INTERNAL.", false, false},
		{"http://[::ffff:169.254.169.254]", false, false},
		{"http://[fd00:ec2::254]", false, false},
		{"http://127.0.0.1:8000", true, false},
		{"http://10.1.2.3", true, false},
		{"http://[fd00::1]", true, false},
		{"http://[fe80::1%25en0]", true, false},
		{"https://gateway.example/v1", true, true},
	} {
		if got := CustomEndpointAllowed(tc.url, false); got != tc.development {
			t.Errorf("development %s allowed=%v", tc.url, got)
		}
		if got := CustomEndpointAllowed(tc.url, true); got != tc.production {
			t.Errorf("production %s allowed=%v", tc.url, got)
		}
	}
}
