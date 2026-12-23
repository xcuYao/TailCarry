package updater

import (
	"net/http"
	"testing"
)

func TestParseScutilProxy(t *testing.T) {
	sample := `<dictionary> {
  ExceptionsList : <array> {
    0 : localhost
    1 : *.local
    2 : 127.*
    3 : 100.*
    4 : *.ts.net
    5 : *zhihu.com
  }
  HTTPEnable : 1
  HTTPPort : 7890
  HTTPProxy : 127.0.0.1
  HTTPSEnable : 1
  HTTPSPort : 7890
  HTTPSProxy : 127.0.0.1
  SOCKSEnable : 1
  SOCKSPort : 7891
  SOCKSProxy : 127.0.0.1
}`
	sp := parseScutilProxy(sample)

	reqGH, _ := http.NewRequest(http.MethodGet, "https://github.com/xcuYao/tailcarry/releases/latest", nil)
	u, err := sp.resolveProxy(reqGH)
	if err != nil || u == nil || u.String() != "http://127.0.0.1:7890" {
		t.Fatalf("github proxy = (%v, %v), want http://127.0.0.1:7890", u, err)
	}

	// Exceptions must bypass proxy
	for _, raw := range []string{
		"http://127.0.0.1:7799/api/v1/hello",
		"https://my-mac.tail123.ts.net/",
		"https://www.zhihu.com/",
		"http://100.64.0.1:7799/",
	} {
		req, _ := http.NewRequest(http.MethodGet, raw, nil)
		got, err := sp.resolveProxy(req)
		if err != nil || got != nil {
			t.Fatalf("exception %s should bypass proxy, got (%v, %v)", raw, got, err)
		}
	}

	// Fallback to SOCKS5 when HTTPS proxy is disabled
	socksOnly := `<dictionary> {
  HTTPSEnable : 0
  HTTPSPort : 7890
  HTTPSProxy : 127.0.0.1
  SOCKSEnable : 1
  SOCKSPort : 7891
  SOCKSProxy : 127.0.0.1
}`
	sp2 := parseScutilProxy(socksOnly)
	u2, err := sp2.resolveProxy(reqGH)
	if err != nil || u2 == nil || u2.String() != "socks5://127.0.0.1:7891" {
		t.Fatalf("socks fallback = (%v, %v), want socks5://127.0.0.1:7891", u2, err)
	}
}
