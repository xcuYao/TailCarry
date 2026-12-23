package updater

import (
	"net/http"
	"net/url"
	"strings"
)

type systemProxy struct {
	httpHost   string
	httpPort   string
	httpsHost  string
	httpsPort  string
	socksHost  string
	socksPort  string
	exceptions []string
}

// resolveProxy returns the proxy URL for req, or nil for direct connection.
func (p systemProxy) resolveProxy(req *http.Request) (*url.URL, error) {
	if req == nil || req.URL == nil {
		return nil, nil
	}
	host := strings.ToLower(req.URL.Hostname())
	if host == "" || host == "localhost" || host == "127.0.0.1" || host == "::1" {
		return nil, nil
	}
	for _, ex := range p.exceptions {
		if matchesProxyException(host, ex) {
			return nil, nil
		}
	}

	scheme := strings.ToLower(req.URL.Scheme)
	if scheme == "https" && p.httpsHost != "" && p.httpsPort != "" {
		return url.Parse("http://" + p.httpsHost + ":" + p.httpsPort)
	}
	if scheme == "http" && p.httpHost != "" && p.httpPort != "" {
		return url.Parse("http://" + p.httpHost + ":" + p.httpPort)
	}
	if p.socksHost != "" && p.socksPort != "" {
		return url.Parse("socks5://" + p.socksHost + ":" + p.socksPort)
	}
	return nil, nil
}

// parseScutilProxy parses the text output of macOS `scutil --proxy`.
func parseScutilProxy(out string) systemProxy {
	var (
		p            systemProxy
		httpEnable   bool
		httpsEnable  bool
		socksEnable  bool
		inExceptions bool
	)
	for _, raw := range strings.Split(out, "\n") {
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		if inExceptions {
			if line == "}" {
				inExceptions = false
				continue
			}
			if _, val, ok := strings.Cut(line, ":"); ok {
				if v := strings.TrimSpace(val); v != "" {
					p.exceptions = append(p.exceptions, strings.ToLower(v))
				}
			}
			continue
		}
		k, v, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		k = strings.TrimSpace(k)
		v = strings.TrimSpace(v)
		switch k {
		case "ExceptionsList":
			if strings.Contains(v, "<array>") {
				inExceptions = true
			}
		case "HTTPEnable":
			httpEnable = v == "1"
		case "HTTPProxy":
			p.httpHost = v
		case "HTTPPort":
			p.httpPort = v
		case "HTTPSEnable":
			httpsEnable = v == "1"
		case "HTTPSProxy":
			p.httpsHost = v
		case "HTTPSPort":
			p.httpsPort = v
		case "SOCKSEnable":
			socksEnable = v == "1"
		case "SOCKSProxy":
			p.socksHost = v
		case "SOCKSPort":
			p.socksPort = v
		}
	}
	if !httpEnable {
		p.httpHost, p.httpPort = "", ""
	}
	if !httpsEnable {
		p.httpsHost, p.httpsPort = "", ""
	}
	if !socksEnable {
		p.socksHost, p.socksPort = "", ""
	}
	return p
}

func matchesProxyException(host, pattern string) bool {
	pattern = strings.ToLower(strings.TrimSpace(pattern))
	if pattern == "" {
		return false
	}
	if pattern == host {
		return true
	}
	if strings.HasPrefix(pattern, "*.") {
		suffix := pattern[1:] // ".example.com"
		return strings.HasSuffix(host, suffix) || host == pattern[2:]
	}
	if strings.HasPrefix(pattern, "*") {
		return strings.HasSuffix(host, pattern[1:])
	}
	if strings.HasSuffix(pattern, "*") {
		return strings.HasPrefix(host, pattern[:len(pattern)-1])
	}
	return false
}

func updaterProxyFunc(req *http.Request) (*url.URL, error) {
	if u, err := http.ProxyFromEnvironment(req); err != nil || u != nil {
		return u, err
	}
	return readSystemProxy().resolveProxy(req)
}

func newHTTPClient(followRedirects bool) *http.Client {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.Proxy = updaterProxyFunc
	cli := &http.Client{Transport: tr}
	if !followRedirects {
		cli.CheckRedirect = func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		}
	}
	return cli
}
