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

const (
	ProxyModeDirect = "direct"
	ProxyModeSystem = "system"
	ProxyModeCustom = "custom"
)

var (
	proxyMu        sync.RWMutex
	proxyInitOnce  sync.Once
	proxyHookOnce  sync.Once
	origEnvProxy   map[string]string
	origEnvSet     map[string]bool
	activeProxyFn  func(*http.Request) (*url.URL, error)
)

var proxyEnvKeys = []string{"HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY", "http_proxy", "https_proxy", "all_proxy"}

func captureOriginalProxyEnv() {
	proxyInitOnce.Do(func() {
		origEnvProxy = make(map[string]string, len(proxyEnvKeys))
		origEnvSet = make(map[string]bool, len(proxyEnvKeys))
		for _, key := range proxyEnvKeys {
			if val, ok := os.LookupEnv(key); ok {
				origEnvProxy[key] = val
				origEnvSet[key] = true
			}
		}
	})
}

// dynamicDefaultProxy is installed once on http.DefaultTransport.Proxy so switching
// proxy modes at runtime never mutates Transport.Proxy concurrently with in-flight requests.
func dynamicDefaultProxy(req *http.Request) (*url.URL, error) {
	proxyMu.RLock()
	fn := activeProxyFn
	proxyMu.RUnlock()
	if fn == nil {
		return nil, nil
	}
	return fn(req)
}

func installDynamicProxyHook() {
	proxyHookOnce.Do(func() {
		if tr, ok := http.DefaultTransport.(*http.Transport); ok {
			tr.Proxy = dynamicDefaultProxy
		}
	})
}

func normalizeProxyMode(mode, rawURL string) string {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case ProxyModeDirect:
		return ProxyModeDirect
	case ProxyModeSystem:
		return ProxyModeSystem
	case ProxyModeCustom:
		return ProxyModeCustom
	default:
		if strings.TrimSpace(rawURL) != "" {
			return ProxyModeCustom
		}
		return ProxyModeDirect
	}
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

// applyProxySetting configures process-wide networking for Direct, System Proxy, or Custom Proxy mode.
// Thread-safe: swaps activeProxyFn under proxyMu without mutating http.DefaultTransport.Proxy concurrently.
func applyProxySetting(mode string, raw string) error {
	captureOriginalProxyEnv()
	installDynamicProxyHook()
	m := normalizeProxyMode(mode, raw)

	var customURL *url.URL
	if m == ProxyModeCustom {
		u, err := validateProxyURL(raw)
		if err != nil {
			return err
		}
		customURL = u
	}

	proxyMu.Lock()
	switch m {
	case ProxyModeDirect:
		for _, key := range proxyEnvKeys {
			_ = os.Unsetenv(key)
		}
		activeProxyFn = nil

	case ProxyModeSystem:
		if sysURL := readSystemProxyURL(); sysURL != nil {
			proxyStr := sysURL.String()
			for _, key := range proxyEnvKeys {
				_ = os.Setenv(key, proxyStr)
			}
			activeProxyFn = http.ProxyURL(sysURL)
		} else {
			for _, key := range proxyEnvKeys {
				if origEnvSet[key] {
					_ = os.Setenv(key, origEnvProxy[key])
				} else {
					_ = os.Unsetenv(key)
				}
			}
			activeProxyFn = http.ProxyFromEnvironment
		}

	case ProxyModeCustom:
		if customURL == nil {
			for _, key := range proxyEnvKeys {
				_ = os.Unsetenv(key)
			}
			activeProxyFn = nil
		} else {
			proxyStr := customURL.String()
			for _, key := range proxyEnvKeys {
				_ = os.Setenv(key, proxyStr)
			}
			activeProxyFn = http.ProxyURL(customURL)
		}
	}
	proxyMu.Unlock()

	if tr, ok := http.DefaultTransport.(*http.Transport); ok {
		tr.CloseIdleConnections()
	}
	return nil
}

// TestProxy checks connectivity to Apple's iTunes lookup endpoint using the chosen proxy mode and optional URL.
func (a *App) TestProxy(proxyMode string, proxyURL string) (string, error) {
	captureOriginalProxyEnv()
	m := normalizeProxyMode(proxyMode, proxyURL)

	baseTr, ok := http.DefaultTransport.(*http.Transport)
	var tr *http.Transport
	if ok {
		tr = baseTr.Clone()
	} else {
		tr = &http.Transport{}
	}

	var usedHost string
	switch m {
	case ProxyModeDirect:
		tr.Proxy = nil
	case ProxyModeSystem:
		if sysURL := readSystemProxyURL(); sysURL != nil {
			tr.Proxy = http.ProxyURL(sysURL)
			usedHost = sysURL.Host
		} else {
			tr.Proxy = http.ProxyFromEnvironment
		}
	case ProxyModeCustom:
		u, err := validateProxyURL(proxyURL)
		if err != nil {
			return "", err
		}
		if u == nil {
			return "", errors.New("enter a proxy URL first (e.g. http://127.0.0.1:7890)")
		}
		tr.Proxy = http.ProxyURL(u)
		usedHost = u.Host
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
	if usedHost != "" {
		return fmt.Sprintf("%d ms · %s", ms, usedHost), nil
	}
	return fmt.Sprintf("%d ms", ms), nil
}
