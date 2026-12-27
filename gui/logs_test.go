package main

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"strings"
	"testing"
)

func TestSanitizeLogText(t *testing.T) {
	raw := `Signed in Alice Smith (alice.smith@icloud.com) password=SuperSecret123 token="abc.def.ghi" path=C:\Users\Anira\Downloads\app.ipa udid=00008130-001A2B3C4D5E6F78`
	got := sanitizeLogText(raw, "Alice Smith")

	forbidden := []string{
		"Alice Smith",
		"alice.smith@icloud.com",
		"SuperSecret123",
		"abc.def.ghi",
		`C:\Users\Anira`,
		"00008130-001A2B3C4D5E6F78",
	}
	for _, secret := range forbidden {
		if strings.Contains(got, secret) {
			t.Errorf("expected %q to be redacted in %q", secret, got)
		}
	}

	if !strings.Contains(got, "al***@icloud.com") {
		t.Errorf("expected masked email in %q", got)
	}
	if !strings.Contains(got, `C:\Users\[USER]`) {
		t.Errorf("expected masked Windows user path in %q", got)
	}
}

func TestCountryFromStorefront(t *testing.T) {
	if got := countryFromStorefront("143465-19,29"); got != "CN" {
		t.Fatalf("expected CN, got %q", got)
	}
	if got := countryFromStorefront("143441-1,29"); got != "US" {
		t.Fatalf("expected US, got %q", got)
	}
	if got := countryFromStorefront("143462-9,29"); got != "JP" {
		t.Fatalf("expected JP, got %q", got)
	}
}

func TestSanitizeDisplayFileName(t *testing.T) {
	if got := sanitizeDisplayFileName("微信: Mac / 测试?"); got != "微信- Mac - 测试-" {
		t.Fatalf("unexpected sanitized filename: %q", got)
	}
}

func TestExtractMacOSExternalVersionID(t *testing.T) {
	html := `<html><script id="serialized-server-data">{"purchaseConfiguration":{"appPlatforms":["mac"],"bundleId":"com.tencent.xinWeChat","buyParams":"salableAdamId=836500024&appExtVrsId=837146358"}}</script></html>`
	got, err := extractMacOSExternalVersionID([]byte(html), 836500024, "com.tencent.xinWeChat")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != "837146358" {
		t.Fatalf("expected 837146358, got %q", got)
	}
}

func TestTrimTransparentIcon(t *testing.T) {
	// 1. Padded macOS PNG (100x100 with 10px transparent margin + faint shadow + 80x80 solid icon)
	padded := image.NewNRGBA(image.Rect(0, 0, 100, 100))
	for y := 8; y < 94; y++ {
		for x := 8; x < 92; x++ {
			padded.SetNRGBA(x, y, color.NRGBA{R: 0, G: 0, B: 0, A: 40}) // soft shadow
		}
	}
	for y := 10; y < 90; y++ {
		for x := 10; x < 90; x++ {
			padded.SetNRGBA(x, y, color.NRGBA{R: 0, G: 122, B: 255, A: 255}) // solid body
		}
	}
	var paddedBuf bytes.Buffer
	_ = png.Encode(&paddedBuf, padded)

	trimmedBytes, ct := trimTransparentIcon(paddedBuf.Bytes(), "image/png")
	if ct != "image/png" {
		t.Fatalf("expected image/png, got %q", ct)
	}
	trimmedImg, _, err := image.Decode(bytes.NewReader(trimmedBytes))
	if err != nil {
		t.Fatalf("failed to decode trimmed png: %v", err)
	}
	if trimmedImg.Bounds().Dx() != 80 || trimmedImg.Bounds().Dy() != 80 {
		t.Fatalf("expected 80x80 trimmed icon, got %dx%d", trimmedImg.Bounds().Dx(), trimmedImg.Bounds().Dy())
	}

	// 2. Full-bleed opaque PNG (100x100) must remain 100% untouched
	full := image.NewNRGBA(image.Rect(0, 0, 100, 100))
	for y := 0; y < 100; y++ {
		for x := 0; x < 100; x++ {
			full.SetNRGBA(x, y, color.NRGBA{R: 255, G: 45, B: 85, A: 255})
		}
	}
	var fullBuf bytes.Buffer
	_ = png.Encode(&fullBuf, full)

	untouchedBytes, _ := trimTransparentIcon(fullBuf.Bytes(), "image/png")
	untouchedImg, _, err := image.Decode(bytes.NewReader(untouchedBytes))
	if err != nil {
		t.Fatalf("failed to decode untouched png: %v", err)
	}
	if untouchedImg.Bounds().Dx() != 100 || untouchedImg.Bounds().Dy() != 100 {
		t.Fatalf("expected full-bleed icon to remain 100x100, got %dx%d", untouchedImg.Bounds().Dx(), untouchedImg.Bounds().Dy())
	}
}
