package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

// storefrontToCountry maps common Apple StoreFront prefix codes (e.g. "143465-19,29")
// to ISO country codes used by apps.apple.com product URLs.
var storefrontPrefixToCountry = map[string]string{
	"143441": "us",
	"143465": "cn",
	"143463": "hk",
	"143470": "tw",
	"143515": "mo",
	"143462": "jp",
	"143444": "gb",
	"143455": "ca",
	"143460": "au",
	"143464": "sg",
	"143466": "kr",
	"143443": "de",
	"143442": "fr",
	"143450": "it",
	"143454": "es",
	"143452": "nl",
	"143456": "se",
	"143459": "ch",
	"143469": "ru",
	"143503": "br",
	"143468": "mx",
	"143467": "in",
	"143475": "th",
	"143471": "vn",
	"143473": "my",
	"143476": "id",
	"143474": "ph",
	"143461": "nz",
	"143480": "tr",
	"143479": "sa",
	"143481": "ae",
	"143491": "il",
	"143478": "pl",
}

func resolveLatestMacOSExternalVersionID(
	ctx context.Context,
	storefront string,
	appID int64,
	bundleID string,
) (string, error) {
	if appID <= 0 {
		return "", errors.New("numeric app ID is required to resolve macOS version")
	}

	countries := candidateStorefrontCountries(storefront)
	client := &http.Client{Timeout: 12 * time.Second}

	var lastErr error
	for _, country := range countries {
		pageURL := fmt.Sprintf("https://apps.apple.com/%s/app/id%d?platform=mac", country, appID)
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, pageURL, nil)
		if err != nil {
			lastErr = err
			continue
		}
		req.Header.Set("User-Agent", "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.0 Safari/605.1.15")
		req.Header.Set("Accept", "text/html,application/xhtml+xml")

		resp, err := client.Do(req)
		if err != nil {
			lastErr = err
			continue
		}
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024))
		resp.Body.Close()
		if readErr != nil {
			lastErr = readErr
			continue
		}
		if resp.StatusCode != http.StatusOK {
			lastErr = fmt.Errorf("apps.apple.com/%s returned HTTP %d", country, resp.StatusCode)
			continue
		}

		extID, parseErr := extractMacOSExternalVersionID(body, appID, bundleID)
		if parseErr == nil && extID != "" {
			return extID, nil
		}
		lastErr = parseErr
	}

	if lastErr != nil {
		return "", lastErr
	}
	return "", errors.New("macOS external version ID not found")
}

func candidateStorefrontCountries(storefront string) []string {
	var out []string
	prefix := strings.SplitN(strings.TrimSpace(storefront), "-", 2)[0]
	if cc, ok := storefrontPrefixToCountry[prefix]; ok {
		out = append(out, cc)
	}
	for _, fallback := range []string{"cn", "us"} {
		if !slices.Contains(out, fallback) {
			out = append(out, fallback)
		}
	}
	return out
}

func extractMacOSExternalVersionID(body []byte, appID int64, bundleID string) (string, error) {
	marker := []byte(`id="serialized-server-data"`)
	idx := bytes.Index(body, marker)
	if idx == -1 {
		idx = bytes.Index(body, []byte(`id='serialized-server-data'`))
	}
	if idx == -1 {
		return "", errors.New("serialized-server-data not found in Mac product page")
	}

	gt := bytes.IndexByte(body[idx:], '>')
	if gt == -1 {
		return "", errors.New("malformed serialized-server-data script tag")
	}
	start := idx + gt + 1
	end := bytes.Index(body[start:], []byte("</script>"))
	if end == -1 {
		return "", errors.New("unclosed serialized-server-data script tag")
	}

	var parsed any
	if err := json.Unmarshal(bytes.TrimSpace(body[start:start+end]), &parsed); err != nil {
		return "", fmt.Errorf("failed to decode serialized-server-data: %w", err)
	}

	targetID := strconv.FormatInt(appID, 10)
	var found string
	var walk func(v any)
	walk = func(v any) {
		if found != "" {
			return
		}
		switch node := v.(type) {
		case []any:
			for _, child := range node {
				walk(child)
			}
		case map[string]any:
			if cfg, ok := node["purchaseConfiguration"].(map[string]any); ok {
				platforms, _ := cfg["appPlatforms"].([]any)
				cfgBundle, _ := cfg["bundleId"].(string)
				buyParams, _ := cfg["buyParams"].(string)

				if slices.Contains(platforms, any("mac")) {
					if q, err := url.ParseQuery(buyParams); err == nil {
						if q.Get("salableAdamId") == targetID && (bundleID == "" || cfgBundle == "" || cfgBundle == bundleID) {
							if ext := q.Get("appExtVrsId"); ext != "" {
								found = ext
								return
							}
						}
					}
				}
			}
			for _, child := range node {
				walk(child)
			}
		}
	}

	walk(parsed)
	if found == "" {
		return "", errors.New("macOS purchaseConfiguration did not contain appExtVrsId")
	}
	return found, nil
}
