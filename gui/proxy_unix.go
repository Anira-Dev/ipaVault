//go:build !windows

package main

import "net/url"

func readSystemProxyURL() *url.URL {
	captureOriginalProxyEnv()
	for _, key := range []string{"HTTPS_PROXY", "https_proxy", "HTTP_PROXY", "http_proxy", "ALL_PROXY", "all_proxy"} {
		if origEnvSet[key] {
			if u, err := validateProxyURL(origEnvProxy[key]); err == nil && u != nil {
				return u
			}
		}
	}
	return nil
}
