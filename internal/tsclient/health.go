package tsclient

import (
	"context"
	"encoding/json"
	"strings"
)

// HealthKind categorizes the local Tailscale installation and account state.
type HealthKind string

const (
	HealthReady            HealthKind = "ready"
	HealthNotInstalled     HealthKind = "not_installed"
	HealthDaemonStopped    HealthKind = "daemon_stopped"
	HealthNeedsLogin       HealthKind = "needs_login"
	HealthNeedsMachineAuth HealthKind = "needs_machine_auth"
	HealthStopped          HealthKind = "stopped"
	HealthStarting         HealthKind = "starting"
	HealthAccountIssue     HealthKind = "account_issue"
)

// HealthStatus describes the diagnosed state of the local Tailscale client.
type HealthStatus struct {
	Kind         HealthKind
	BackendState string
	AuthURL      string   // Login URL provided by Tailscale when NeedsLogin
	Warnings     []string // Filtered non-update health warnings
	RawError     string   // Underlying error or detail summary
}

// Ready reports whether Tailscale is connected and usable.
func (h HealthStatus) Ready() bool {
	return h.Kind == HealthReady
}

// CheckHealth probes the local machine for Tailscale installation and status
// without requiring a pre-initialized CLI instance.
func CheckHealth(ctx context.Context) HealthStatus {
	cli, err := NewCLI()
	if err != nil {
		return HealthStatus{
			Kind:     HealthNotInstalled,
			RawError: err.Error(),
		}
	}
	return cli.Health(ctx)
}

// Health inspects `tailscale status --json` and returns a structured diagnosis.
func (c *CLI) Health(ctx context.Context) HealthStatus {
	out, err := c.runRaw(ctx, "status", "--json")
	return ParseHealth(out, err)
}

// ParseHealth classifies raw `tailscale status --json` output and any command error.
func ParseHealth(out []byte, runErr error) HealthStatus {
	var st statusJSON
	trimmed := strings.TrimSpace(string(out))
	parsed := trimmed != "" && json.Unmarshal([]byte(trimmed), &st) == nil && (st.BackendState != "" || st.Self != nil || len(st.Health) > 0)

	if !parsed {
		raw := ""
		if runErr != nil {
			raw = strings.TrimSpace(runErr.Error())
		} else if trimmed != "" {
			raw = trimmed
		}
		return HealthStatus{
			Kind:     HealthDaemonStopped,
			RawError: raw,
		}
	}

	warnings := filterHealthWarnings(st.Health)
	res := HealthStatus{
		BackendState: st.BackendState,
		AuthURL:      strings.TrimSpace(st.AuthURL),
		Warnings:     warnings,
	}

	switch st.BackendState {
	case "Running":
		if st.Self == nil || len(st.Self.TailscaleIPs) == 0 {
			res.Kind = HealthAccountIssue
			if len(warnings) > 0 {
				res.RawError = warnings[0]
			} else {
				res.RawError = "Tailscale is running without an assigned Tailscale IP"
			}
			return res
		}
		if st.Self.Expired {
			res.Kind = HealthAccountIssue
			if len(warnings) > 0 {
				res.RawError = warnings[0]
			} else {
				res.RawError = "Tailscale node key has expired"
			}
			return res
		}
		res.Kind = HealthReady
		return res

	case "NeedsLogin":
		res.Kind = HealthNeedsLogin
		if len(warnings) > 0 {
			res.RawError = warnings[0]
		}
		return res

	case "NeedsMachineAuth":
		res.Kind = HealthNeedsMachineAuth
		if len(warnings) > 0 {
			res.RawError = warnings[0]
		}
		return res

	case "Stopped":
		res.Kind = HealthStopped
		return res

	case "Starting":
		res.Kind = HealthStarting
		return res

	case "NoState":
		if !st.HaveNodeKey {
			res.Kind = HealthNeedsLogin
		} else {
			res.Kind = HealthStarting
		}
		return res

	case "InUseOtherUser":
		res.Kind = HealthAccountIssue
		res.RawError = "Tailscale is currently in use by another OS user"
		return res

	default:
		res.Kind = HealthAccountIssue
		if len(warnings) > 0 {
			res.RawError = warnings[0]
		} else if runErr != nil {
			res.RawError = strings.TrimSpace(runErr.Error())
		} else {
			res.RawError = "BackendState: " + st.BackendState
		}
		return res
	}
}

// filterHealthWarnings drops benign client-update reminders from Tailscale's
// Health array so normal users don't see false-positive warning banners.
func filterHealthWarnings(items []string) []string {
	var out []string
	for _, s := range items {
		s = strings.TrimSpace(s)
		if s == "" {
			continue
		}
		low := strings.ToLower(s)
		if strings.Contains(low, "an update from version") && strings.Contains(low, "is available") {
			continue
		}
		if strings.Contains(low, "security update") && strings.Contains(low, "is available") {
			continue
		}
		out = append(out, s)
	}
	return out
}
