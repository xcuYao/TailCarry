package tsclient

import (
	"errors"
	"testing"
)

func TestParseHealth(t *testing.T) {
	tests := []struct {
		name         string
		out          string
		err          error
		wantKind     HealthKind
		wantAuthURL  string
		wantWarnings int
	}{
		{
			name:     "daemon stopped non-json error",
			out:      "",
			err:      errors.New("failed to connect to local tailscaled"),
			wantKind: HealthDaemonStopped,
		},
		{
			name:         "running healthy with update notice filtered",
			out:          `{"BackendState":"Running","HaveNodeKey":true,"Health":["An update from version 1.86.4 to 1.106.4 is available."],"Self":{"TailscaleIPs":["100.64.0.1"],"Expired":false}}`,
			wantKind:     HealthReady,
			wantWarnings: 0,
		},
		{
			name:         "running with real health warning",
			out:          `{"BackendState":"Running","HaveNodeKey":true,"Health":["Tailscale could not connect to the control server."],"Self":{"TailscaleIPs":["100.64.0.1"],"Expired":false}}`,
			wantKind:     HealthReady,
			wantWarnings: 1,
		},
		{
			name:        "needs login with auth url even on non-zero exit",
			out:         `{"BackendState":"NeedsLogin","AuthURL":"https://login.tailscale.com/a/abc123","HaveNodeKey":false}`,
			err:         errors.New("exit status 1"),
			wantKind:    HealthNeedsLogin,
			wantAuthURL: "https://login.tailscale.com/a/abc123",
		},
		{
			name:     "needs machine auth",
			out:      `{"BackendState":"NeedsMachineAuth","HaveNodeKey":true}`,
			wantKind: HealthNeedsMachineAuth,
		},
		{
			name:     "stopped",
			out:      `{"BackendState":"Stopped","HaveNodeKey":true}`,
			wantKind: HealthStopped,
		},
		{
			name:     "starting",
			out:      `{"BackendState":"Starting","HaveNodeKey":true}`,
			wantKind: HealthStarting,
		},
		{
			name:     "nostate without node key maps to needs login",
			out:      `{"BackendState":"NoState","HaveNodeKey":false}`,
			wantKind: HealthNeedsLogin,
		},
		{
			name:     "expired node key maps to account issue",
			out:      `{"BackendState":"Running","HaveNodeKey":true,"Self":{"TailscaleIPs":["100.64.0.1"],"Expired":true}}`,
			wantKind: HealthAccountIssue,
		},
		{
			name:     "running without ips maps to account issue",
			out:      `{"BackendState":"Running","HaveNodeKey":true,"Self":{"TailscaleIPs":[]}}`,
			wantKind: HealthAccountIssue,
		},
		{
			name:     "in use by other user",
			out:      `{"BackendState":"InUseOtherUser"}`,
			wantKind: HealthAccountIssue,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := ParseHealth([]byte(tc.out), tc.err)
			if got.Kind != tc.wantKind {
				t.Fatalf("Kind = %q, want %q (raw=%q)", got.Kind, tc.wantKind, got.RawError)
			}
			if tc.wantAuthURL != "" && got.AuthURL != tc.wantAuthURL {
				t.Fatalf("AuthURL = %q, want %q", got.AuthURL, tc.wantAuthURL)
			}
			if len(got.Warnings) != tc.wantWarnings {
				t.Fatalf("Warnings = %v (len %d), want len %d", got.Warnings, len(got.Warnings), tc.wantWarnings)
			}
		})
	}
}
