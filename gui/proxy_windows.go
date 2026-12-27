//go:build windows

package main

import (
	"net/url"
	"strings"

	"golang.org/x/sys/windows/registry"
)

// readSystemProxyURL inspects Windows Internet Settings (WinINET) for an active
// system proxy (e.g. Clash / v2rayN / Windows Proxy settings).
func readSystemProxyURL() *url.URL {
	k, err := registry.OpenKey(
		registry.CURRENT_USER,
		`Software\Microsoft\Windows\CurrentVersion\Internet Settings`,
		registry.QUERY_VALUE,
	)
	if err != nil {
		return nil
	}
	defer k.Close()

	enabled, _, err := k.GetIntegerValue("ProxyEnable")
	if err != nil || enabled == 0 {
		return nil
	}
	server, _, err := k.GetStringValue("ProxyServer")
	if err != nil {
		return nil
	}
	return parseWindowsProxyServer(server)
}

// parseWindowsProxyServer parses both bare "127.0.0.1:7890" and per-protocol
// "http=127.0.0.1:7890;https=127.0.0.1:7890;socks=127.0.0.1:7891" values.
func parseWindowsProxyServer(raw string) *url.URL {
	s := strings.TrimSpace(raw)
	if s == "" {
		return nil
	}

	var candidate string
	if strings.Contains(s, "=") {
		byProto := make(map[string]string)
		for _, part := range strings.Split(s, ";") {
			kv := strings.SplitN(strings.TrimSpace(part), "=", 2)
			if len(kv) != 2 {
				continue
			}
			k := strings.ToLower(strings.TrimSpace(kv[0]))
			v := strings.TrimSpace(kv[1])
			if k != "" && v != "" {
				byProto[k] = v
			}
		}
		for _, proto := range []string{"https", "http", "socks"} {
			if v, ok := byProto[proto]; ok {
				if proto == "socks" && !strings.Contains(v, "://") {
					candidate = "socks5://" + v
				} else {
					candidate = v
				}
				break
			}
		}
	} else {
		candidate = s
	}

	if candidate == "" {
		return nil
	}
	if !strings.Contains(candidate, "://") {
		candidate = "http://" + candidate
	}
	u, err := validateProxyURL(candidate)
	if err != nil {
		return nil
	}
	return u
}
