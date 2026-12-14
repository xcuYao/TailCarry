package tsclient

import (
	"testing"
)

func TestParseNetcheck(t *testing.T) {
	sample := `2026/12/11 08:43:19 tshttpproxy: using proxy "http://127.0.0.1:7890"

Report:
	* Time: 2026-12-11T00:43:23.946413Z
	* UDP: true
	* IPv4: yes, 198.51.100.10:48252
	* IPv6: no, but OS has support
	* MappingVariesByDestIP: true
	* PortMapping:
	* CaptivePortal: false
	* Nearest DERP: custom-cn
	* DERP latency:
		- tok: 74ms    (Tokyo)
		-  cn: 24.8ms  (custom-cn)
		- sao:         (São Paulo)
`
	rep := ParseNetcheck(sample)
	if !rep.UDP || !rep.MappingVariesByDestIP || rep.NearestDERP != "custom-cn" {
		t.Fatalf("unexpected header fields: %+v", rep)
	}
	if rep.IPv4 != "yes, 198.51.100.10:48252" {
		t.Fatalf("unexpected IPv4: %q", rep.IPv4)
	}
	if len(rep.Regions) != 3 {
		t.Fatalf("got %d regions, want 3", len(rep.Regions))
	}
	// Must be sorted by latency ascending, unreachable last.
	if rep.Regions[0].Code != "cn" || rep.Regions[0].Name != "custom-cn" {
		t.Fatalf("expected fastest region 'cn', got %+v", rep.Regions[0])
	}
	if rep.Regions[1].Code != "tok" || rep.Regions[2].Code != "sao" || rep.Regions[2].Latency != 0 {
		t.Fatalf("unexpected order: %+v", rep.Regions)
	}
}

func TestParseServeStatus(t *testing.T) {
	empty, err := ParseServeStatus([]byte("{}\n"))
	if err != nil || len(empty) != 0 {
		t.Fatalf("empty serve status: (%+v, %v)", empty, err)
	}

	raw := `{
		"TCP": {
			"8080": { "HTTP": true },
			"443": { "HTTPS": true }
		},
		"Web": {
			"my-mac.tail0000.ts.net:8080": {
				"Handlers": {
					"/": { "Proxy": "http://127.0.0.1:3000" }
				}
			},
			"my-mac.tail0000.ts.net:443": {
				"Handlers": {
					"/files": { "Path": "/tmp/share" }
				}
			}
		},
		"AllowFunnel": {
			"my-mac.tail0000.ts.net:443": true
		}
	}`
	entries, err := ParseServeStatus([]byte(raw))
	if err != nil || len(entries) != 2 {
		t.Fatalf("ParseServeStatus = (%+v, %v)", entries, err)
	}
	if entries[0].URL != "http://my-mac.tail0000.ts.net:8080/" || entries[0].Target != "http://127.0.0.1:3000" || entries[0].Funnel {
		t.Fatalf("unexpected entry[0]: %+v", entries[0])
	}
	if entries[1].URL != "https://my-mac.tail0000.ts.net/files" || entries[1].Target != "/tmp/share" || !entries[1].Funnel {
		t.Fatalf("unexpected entry[1]: %+v", entries[1])
	}
}

func TestParseExitNodes(t *testing.T) {
	raw := `{
		"Peer": {
			"k1": {"ID":"1","HostName":"nas","DNSName":"nas.tail0000.ts.net.","OS":"linux","TailscaleIPs":["100.64.0.10"],"Online":true,"ExitNodeOption":true,"ExitNode":false,"Location":{"Country":"Japan","City":"Tokyo"}},
			"k2": {"ID":"2","HostName":"vps","DNSName":"vps.tail0000.ts.net.","OS":"linux","TailscaleIPs":["100.64.0.20"],"Online":true,"ExitNodeOption":true,"ExitNode":true},
			"k3": {"ID":"3","HostName":"laptop","DNSName":"laptop.tail0000.ts.net.","OS":"macOS","TailscaleIPs":["100.64.0.30"],"Online":true,"ExitNodeOption":false,"ExitNode":false}
		}
	}`
	nodes, err := ParseExitNodes([]byte(raw))
	if err != nil || len(nodes) != 2 {
		t.Fatalf("ParseExitNodes = (%+v, %v)", nodes, err)
	}
	if !nodes[0].Active || nodes[0].Name != "vps" {
		t.Fatalf("active exit node must sort first: %+v", nodes[0])
	}
	if nodes[1].Name != "nas" || nodes[1].City != "Tokyo" {
		t.Fatalf("unexpected second exit node: %+v", nodes[1])
	}
}

func TestParseDNSStatusAndFakeIP(t *testing.T) {
	sample := `
=== 'Use Tailscale DNS' status ===
Tailscale DNS: enabled.

=== MagicDNS configuration ===
MagicDNS: enabled tailnet-wide (suffix = tail0000.ts.net)

Split DNS Routes:
  - ts.net. -> 199.247.155.53

Search Domains:
  - tail0000.ts.net

=== System DNS configuration ===
Nameservers:
  - 198.18.0.2
  - 192.168.0.1
`
	st := ParseDNSStatus(sample)
	if !st.Enabled || !st.MagicDNS || st.MagicDNSSuffix != "tail0000.ts.net" {
		t.Fatalf("unexpected dns status: %+v", st)
	}
	if len(st.SplitRoutes) != 1 || len(st.SystemNS) != 2 || !st.HasFakeIPNS {
		t.Fatalf("unexpected routes/ns/fakeip: %+v", st)
	}
	if !IsFakeIP("198.18.0.5") || IsFakeIP("100.64.0.1") {
		t.Fatalf("IsFakeIP check failed")
	}
}
