package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"
)

var (
	proxyMu       sync.Mutex
	proxyInitOnce sync.Once
	origEnvProxy  map[string]string
	origEnvSet    map[string]bool
)

func captureOriginalProxyEnv() {
	proxyInitOnce.Do(func() {
		origEnvProxy = make(map[string]string, 6)
		origEnvSet = make(map[string]bool, 6)
		for _, key := range []string{"HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY", "http_proxy", "https_proxy", "all_proxy"} {
			if val, ok := os.LookupEnv(key); ok {
				origEnvProxy[key] = val
				origEnvSet[key] = true
			}
		}
	})
}

// validateProxyURL parses and validates an optional proxy URL (http, https, socks5, socks5h).
func validateProxyURL(raw string) (*url.URL, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, nil
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return nil, fmt.Errorf("invalid proxy URL: %w", err)
	}
	scheme := strings.ToLower(u.Scheme)
	switch scheme {
	case "http", "https", "socks5", "socks5h":
	default:
		return nil, fmt.Errorf("unsupported proxy scheme %q (use http://, https://, or socks5://)", u.Scheme)
	}
	if u.Host == "" {
		return nil, errors.New("proxy URL must include host:port")
	}
	return u, nil
}

// applyProxySetting configures process-wide HTTP/HTTPS/SOCKS5 proxying for both
// http.DefaultTransport and any clients consulting ProxyFromEnvironment (including pkg/appstore).
func applyProxySetting(raw string) error {
	captureOriginalProxyEnv()

	u, err := validateProxyURL(raw)
	if err != nil {
		return err
	}

	proxyMu.Lock()
	defer proxyMu.Unlock()

	if u == nil {
		for _, key := range []string{"HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY", "http_proxy", "https_proxy", "all_proxy"} {
			if origEnvSet[key] {
				_ = os.Setenv(key, origEnvProxy[key])
			} else {
				_ = os.Unsetenv(key)
			}
		}
		if tr, ok := http.DefaultTransport.(*http.Transport); ok {
			tr.Proxy = http.ProxyFromEnvironment
			tr.CloseIdleConnections()
		}
		return nil
	}

	proxyStr := u.String()
	for _, key := range []string{"HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY", "http_proxy", "https_proxy", "all_proxy"} {
		_ = os.Setenv(key, proxyStr)
	}
	if tr, ok := http.DefaultTransport.(*http.Transport); ok {
		tr.Proxy = http.ProxyURL(u)
		tr.CloseIdleConnections()
	}
	return nil
}

// TestProxy checks connectivity to Apple's iTunes lookup endpoint using the given proxy URL (or direct/system env if blank).
func (a *App) TestProxy(proxyURL string) (string, error) {
	u, err := validateProxyURL(proxyURL)
	if err != nil {
		return "", err
	}

	baseTr, ok := http.DefaultTransport.(*http.Transport)
	var tr *http.Transport
	if ok {
		tr = baseTr.Clone()
	} else {
		tr = &http.Transport{}
	}
	if u != nil {
		tr.Proxy = http.ProxyURL(u)
	} else {
		tr.Proxy = http.ProxyFromEnvironment
	}
	defer tr.CloseIdleConnections()

	client := &http.Client{
		Transport: tr,
		Timeout:   8 * time.Second,
	}

	parent := a.ctx
	if parent == nil {
		parent = context.Background()
	}
	reqCtx, cancel := context.WithTimeout(parent, 8*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, "https://itunes.apple.com/lookup?id=414478124", nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.0 Safari/605.1.15")

	start := time.Now()
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 400 {
		return "", fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	ms := time.Since(start).Milliseconds()
	return fmt.Sprintf("%d ms", ms), nil
}
