package main

import (
	"archive/zip"
	"bytes"
	"compress/flate"
	"encoding/binary"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/majd/ipatool/v2/pkg/appstore"
	"howett.net/plist"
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

func TestFormatStorefrontPrice(t *testing.T) {
	if got := formatStorefrontPrice(98, "", "CN"); got != "¥98.00" {
		t.Fatalf("expected ¥98.00, got %q", got)
	}
	if got := formatStorefrontPrice(14.99, "USD", "US"); got != "$14.99" {
		t.Fatalf("expected $14.99, got %q", got)
	}
	if got := formatStorefrontPrice(1500, "", "JP"); got != "¥1500" {
		t.Fatalf("expected ¥1500, got %q", got)
	}
	if got := formatStorefrontPrice(0, "CNY", "CN"); got != "" {
		t.Fatalf("expected empty for free app, got %q", got)
	}
}

func TestItunesCacheStorefrontIsolation(t *testing.T) {
	cache := newItunesCache()
	cache.items[itunesCacheKey{country: "us", id: 1016278016}] = itunesItem{
		TrackID:        1016278016,
		FormattedPrice: "$14.99",
		Currency:       "USD",
		Price:          14.99,
	}
	cache.items[itunesCacheKey{country: "cn", id: 1016278016}] = itunesItem{
		TrackID:        1016278016,
		FormattedPrice: "¥98.00",
		Currency:       "CNY",
		Price:          98,
	}

	usApps := cache.enrich(t.Context(), []AppInfoDTO{{ID: 1016278016, Price: 14.99}}, "US")
	if usApps[0].FormattedPrice != "$14.99" {
		t.Fatalf("expected US price $14.99, got %q", usApps[0].FormattedPrice)
	}

	cnApps := cache.enrich(t.Context(), []AppInfoDTO{{ID: 1016278016, Price: 98}}, "CN")
	if cnApps[0].FormattedPrice != "¥98.00" {
		t.Fatalf("expected CN price ¥98.00, got %q", cnApps[0].FormattedPrice)
	}
}

func TestPackageMetadataFormattersAndInspectIPA(t *testing.T) {
	if got := formatDTSDK("iphoneos27.2", "24B8118"); got != "iOS 27.2 (24B8118)" {
		t.Fatalf("unexpected SDK format: %q", got)
	}
	if got := formatDTXcode("2720", "27B52"); got != "Xcode 27.2 (27B52)" {
		t.Fatalf("unexpected Xcode format: %q", got)
	}
	if got := formatDTXcode("1621", "16C5032a"); got != "Xcode 16.2.1 (16C5032a)" {
		t.Fatalf("unexpected Xcode patch format: %q", got)
	}

	tmpDir := t.TempDir()
	ipaPath := filepath.Join(tmpDir, "Sample.ipa")
	f, err := os.Create(ipaPath)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)

	metaBytes, _ := plist.Marshal(map[string]any{
		"itemName":                          "彩云天气Pro",
		"softwareVersionBundleId":           "net.colorfulclouds.app.pro",
		"bundleShortVersionString":          "7.65.0",
		"softwareVersionExternalIdentifier": int64(896464267),
		"itemId":                            int64(1016278016),
		"appleId":                           "ecdemo@icloud.com",
	}, plist.XMLFormat)
	w1, _ := zw.Create("iTunesMetadata.plist")
	_, _ = w1.Write(metaBytes)

	infoBytes, _ := plist.Marshal(map[string]any{
		"CFBundleIdentifier":         "net.colorfulclouds.app.pro",
		"CFBundleShortVersionString": "7.65.0",
		"CFBundleVersion":            "10",
		"MinimumOSVersion":           "15.0",
		"UIDeviceFamily":             []int{1, 2},
		"DTSDKName":                  "iphoneos27.2",
		"DTSDKBuild":                 "24B8118",
		"DTXcode":                    "2720",
		"DTXcodeBuild":               "27B52",
	}, plist.XMLFormat)
	w2, _ := zw.Create("Payload/Weather.app/Info.plist")
	_, _ = w2.Write(infoBytes)

	w3, _ := zw.Create("Payload/Weather.app/SC_Info/Weather.sinf")
	_, _ = w3.Write([]byte("sinf"))

	// Embed a real AppIcon60x60@2x.png inside Payload/Weather.app/
	iconImg := image.NewNRGBA(image.Rect(0, 0, 16, 16))
	iconImg.SetNRGBA(0, 0, color.NRGBA{R: 10, G: 132, B: 255, A: 255})
	var iconBuf bytes.Buffer
	_ = png.Encode(&iconBuf, iconImg)
	w4, _ := zw.Create("Payload/Weather.app/AppIcon60x60@2x.png")
	_, _ = w4.Write(iconBuf.Bytes())

	_ = zw.Close()
	_ = f.Close()

	detail, err := inspectPackageFile(ipaPath)
	if err != nil {
		t.Fatalf("inspectPackageFile failed: %v", err)
	}
	if !strings.HasPrefix(detail.ArtworkURL, "data:image/png;base64,") {
		t.Fatalf("expected embedded AppIcon60x60@2x.png data URI, got %q", detail.ArtworkURL)
	}
	if detail.AppName != "彩云天气Pro" || detail.BuildNumber != "10" || detail.ExternalVersionID != "896464267" {
		t.Fatalf("unexpected detail: %+v", detail)
	}
	if detail.AppleIDMasked != "ec***@icloud.com" {
		t.Fatalf("expected masked apple id, got %q", detail.AppleIDMasked)
	}
	if detail.SDKName != "iOS 27.2 (24B8118)" || detail.XcodeVersion != "Xcode 27.2 (27B52)" {
		t.Fatalf("unexpected build info: sdk=%q xcode=%q", detail.SDKName, detail.XcodeVersion)
	}
	if !detail.HasFairPlaySinf || !detail.HasStoreMetadata || len(detail.SupportedDevices) != 2 {
		t.Fatalf("unexpected flags/devices: sinf=%v meta=%v devices=%v", detail.HasFairPlaySinf, detail.HasStoreMetadata, detail.SupportedDevices)
	}
}

func TestIsPathWithinDir(t *testing.T) {
	base := filepath.Join(t.TempDir(), "Downloads")
	if !isPathWithinDir(base, filepath.Join(base, "WeChat.ipa")) {
		t.Fatalf("expected child file to be inside base dir")
	}
	if isPathWithinDir(base, base+"Backup"+string(filepath.Separator)+"WeChat.ipa") {
		t.Fatalf("expected sibling-prefix directory to be rejected")
	}
	if isPathWithinDir(base, filepath.Join(base, "..", "secret.ipa")) {
		t.Fatalf("expected parent traversal to be rejected")
	}
}

func TestNormalizeAppleCgBIPNG(t *testing.T) {
	// Build a minimal 2x1 Apple CgBI RGBA PNG (BGRA premultiplied + raw deflate):
	// Pixel 0: straight RGBA (255, 100, 20, 255) -> BGRA (20, 100, 255, 255)
	// Pixel 1: straight RGBA (0, 200, 100, 128)  -> premultiplied BGRA (50, 100, 0, 128)
	rawScanline := []byte{
		0, // filter: None
		20, 100, 255, 255,
		50, 100, 0, 128,
	}
	var flated bytes.Buffer
	fw, _ := flate.NewWriter(&flated, flate.DefaultCompression)
	_, _ = fw.Write(rawScanline)
	_ = fw.Close()

	var cgbi bytes.Buffer
	cgbi.Write([]byte{0x89, 'P', 'N', 'G', 0x0D, 0x0A, 0x1A, 0x0A})
	writeChunk := func(kind string, payload []byte) {
		var lenBuf [4]byte
		binary.BigEndian.PutUint32(lenBuf[:], uint32(len(payload)))
		cgbi.Write(lenBuf[:])
		cgbi.WriteString(kind)
		cgbi.Write(payload)
		cgbi.Write([]byte{0, 0, 0, 0})
	}
	writeChunk("CgBI", []byte{0x50, 0x00, 0x20, 0x06})
	ihdr := make([]byte, 13)
	binary.BigEndian.PutUint32(ihdr[0:4], 2)
	binary.BigEndian.PutUint32(ihdr[4:8], 1)
	ihdr[8] = 8 // 8-bit
	ihdr[9] = 6 // RGBA
	writeChunk("IHDR", ihdr)
	writeChunk("IDAT", flated.Bytes())
	writeChunk("IEND", nil)

	stdBytes, err := appstore.NormalizeApplePNG(cgbi.Bytes())
	if err != nil {
		t.Fatalf("NormalizeApplePNG failed: %v", err)
	}
	decoded, err := png.Decode(bytes.NewReader(stdBytes))
	if err != nil {
		t.Fatalf("standard png.Decode failed: %v", err)
	}

	c0 := color.NRGBAModel.Convert(decoded.At(0, 0)).(color.NRGBA)
	if c0.R != 255 || c0.G != 100 || c0.B != 20 || c0.A != 255 {
		t.Fatalf("unexpected pixel 0: %+v", c0)
	}
	c1 := color.NRGBAModel.Convert(decoded.At(1, 0)).(color.NRGBA)
	if c1.A != 128 || c1.G < 195 || c1.G > 205 || c1.B < 95 || c1.B > 105 {
		t.Fatalf("unexpected pixel 1 (un-premultiplied): %+v", c1)
	}

	// Also verify Apple iDOT multi-stream CgBI PNG (2 independent raw-deflate IDAT chunks for top & bottom rows)
	rowTop := []byte{0, 10, 20, 250, 255}    // BGRA -> RGBA(250, 20, 10, 255)
	rowBot := []byte{0, 200, 150, 30, 255}   // BGRA -> RGBA(30, 150, 200, 255)
	var fTop, fBot bytes.Buffer
	wTop, _ := flate.NewWriter(&fTop, flate.DefaultCompression)
	_, _ = wTop.Write(rowTop)
	_ = wTop.Close()
	wBot, _ := flate.NewWriter(&fBot, flate.DefaultCompression)
	_, _ = wBot.Write(rowBot)
	_ = wBot.Close()

	var idotCgbi bytes.Buffer
	idotCgbi.Write([]byte{0x89, 'P', 'N', 'G', 0x0D, 0x0A, 0x1A, 0x0A})
	writeChunk2 := func(kind string, payload []byte) {
		var lenBuf [4]byte
		binary.BigEndian.PutUint32(lenBuf[:], uint32(len(payload)))
		idotCgbi.Write(lenBuf[:])
		idotCgbi.WriteString(kind)
		idotCgbi.Write(payload)
		idotCgbi.Write([]byte{0, 0, 0, 0})
	}
	writeChunk2("CgBI", []byte{0x50, 0x00, 0x20, 0x06})
	ihdr2 := make([]byte, 13)
	binary.BigEndian.PutUint32(ihdr2[0:4], 1)
	binary.BigEndian.PutUint32(ihdr2[4:8], 2)
	ihdr2[8] = 8
	ihdr2[9] = 6
	writeChunk2("IHDR", ihdr2)
	writeChunk2("iDOT", make([]byte, 28))
	writeChunk2("IDAT", fTop.Bytes())
	writeChunk2("IDAT", fBot.Bytes())
	writeChunk2("IEND", nil)

	std2, err := appstore.NormalizeApplePNG(idotCgbi.Bytes())
	if err != nil {
		t.Fatalf("NormalizeApplePNG (iDOT multi-stream) failed: %v", err)
	}
	dec2, err := png.Decode(bytes.NewReader(std2))
	if err != nil {
		t.Fatalf("standard png.Decode (iDOT) failed: %v", err)
	}
	topPx := color.NRGBAModel.Convert(dec2.At(0, 0)).(color.NRGBA)
	botPx := color.NRGBAModel.Convert(dec2.At(0, 1)).(color.NRGBA)
	if topPx.R != 250 || topPx.G != 20 || topPx.B != 10 || botPx.R != 30 || botPx.G != 150 || botPx.B != 200 {
		t.Fatalf("unexpected iDOT decoded pixels: top=%+v bot=%+v", topPx, botPx)
	}
}

func TestParseThirdPartyVersionResponse(t *testing.T) {
	// 1. Timbrd format: top-level array, oldest-first
	timbrd := `[{"bundle_version":"1.0","external_identifier":100,"size":null,"created_at":"2020-01-01 00:00:00"},{"bundle_version":"2.0","external_identifier":200,"size":1048576,"created_at":"2026-01-01 00:00:00"}]`
	ids, meta, err := parseThirdPartyVersionResponse([]byte(timbrd))
	if err != nil || len(ids) != 2 || ids[0] != "100" || ids[1] != "200" {
		t.Fatalf("unexpected Timbrd parse: ids=%v err=%v", ids, err)
	}
	if meta["200"].DisplayVersion != "2.0" || meta["200"].SizeBytes != 1048576 {
		t.Fatalf("unexpected Timbrd meta: %+v", meta["200"])
	}

	// 2. Bilin / iosdump format: wrapped {data: [...]}, newest-first -> normalized to oldest-first
	bilin := `{"code":200,"data":[{"bundle_version":"8.0.81","external_identifier":896092910,"size":1035009024,"created_at":"2026-12-04 01:40:57"},{"bundle_version":"8.0.80","external_identifier":893607403,"size":998750208,"created_at":"2026-10-24 01:40:03"}]}`
	ids2, meta2, err := parseThirdPartyVersionResponse([]byte(bilin))
	if err != nil || len(ids2) != 2 || ids2[0] != "893607403" || ids2[1] != "896092910" {
		t.Fatalf("expected oldest-first normalization for Bilin: ids=%v err=%v", ids2, err)
	}
	if meta2["896092910"].DisplayVersion != "8.0.81" || meta2["896092910"].SizeBytes != 1035009024 {
		t.Fatalf("unexpected Bilin meta: %+v", meta2["896092910"])
	}
}

func TestBackupExportExcludesAccountDataAndRestores(t *testing.T) {
	cfg := AppSettings{
		DownloadDir:              `D:\Downloads\Apps`,
		DefaultPlatform:          "macos",
		AutoPurchase:             false,
		DemoMode:                 false,
		Language:                 "zh-CN",
		IncludeAccountInFilename: true,
		AutoLoadVersionMetadata:  true,
		MaxConcurrentDownloads:   4,
		PrivacyMode:              true,
		VersionSources: []VersionSourceConfig{
			{ID: "apple", Name: "Apple App Store", Type: "apple", Enabled: true},
			{ID: "custom-1", Name: "Mirror", Type: "custom", URLTemplate: "https://secretuser:secretpass@mirror.example.com/history/{id}", Enabled: true},
		},
	}
	bms := []VersionBookmarkDTO{
		{
			ID:                "bm-1",
			AppID:             414478124,
			BundleID:          "com.tencent.xin",
			AppName:           "微信",
			Platform:          "iphone",
			ExternalVersionID: "893607403",
			DisplayVersion:    "8.0.80",
			SizeBytes:         998750208,
			Tag:               "养老版, 纯净图标",
		},
	}

	payload := buildBackupPayload(cfg, bms)
	if payload.ContainsAccountData {
		t.Fatalf("expected ContainsAccountData=false")
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("marshal failed: %v", err)
	}
	text := string(raw)

	// Verify no account credentials or URL userinfo leaked
	for _, forbidden := range []string{"secretuser", "secretpass", "profiles", "passwordToken", "keychainPassphrase", "storeFront"} {
		if strings.Contains(text, forbidden) {
			t.Fatalf("exported backup must not contain %q; got %s", forbidden, text)
		}
	}
	if !strings.Contains(text, "https://mirror.example.com/history/{id}") {
		t.Fatalf("expected sanitized custom URL to preserve {id} placeholder, got %s", text)
	}

	// Restore into default settings
	restored, restoredBms, err := parseBackupPayload(raw, defaultSettings())
	if err != nil {
		t.Fatalf("parseBackupPayload failed: %v", err)
	}
	if restored.DefaultPlatform != "macos" || restored.MaxConcurrentDownloads != 4 || !restored.PrivacyMode || restored.Language != "zh-CN" {
		t.Fatalf("unexpected restored settings: %+v", restored)
	}
	if len(restoredBms) != 1 || restoredBms[0].BundleID != "com.tencent.xin" || restoredBms[0].Tag != "养老版, 纯净图标" || restoredBms[0].SizeBytes != 998750208 {
		t.Fatalf("unexpected restored bookmarks: %+v", restoredBms)
	}
}

func TestDefaultDownloadsDir(t *testing.T) {
	dir := defaultDownloadsDir()
	if strings.TrimSpace(dir) == "" {
		t.Fatalf("expected non-empty defaultDownloadsDir")
	}
	if strings.HasSuffix(strings.ToLower(dir), "ipatool") {
		t.Fatalf("expected system Downloads folder directly without ipatool suffix, got %q", dir)
	}
	if !filepath.IsAbs(dir) {
		t.Fatalf("expected absolute system Downloads path, got %q", dir)
	}
	t.Logf("detected system Downloads dir: %s", dir)
}

func TestMigrateLegacyConfigFiles(t *testing.T) {
	tmp := t.TempDir()
	oldDir := filepath.Join(tmp, "ipatool-gui")
	newDir := filepath.Join(tmp, "ipaVault")
	if err := os.MkdirAll(oldDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(newDir, 0o755); err != nil {
		t.Fatal(err)
	}

	_ = os.WriteFile(filepath.Join(oldDir, "settings.json"), []byte(`{"language":"zh-CN"}`), 0o600)
	_ = os.WriteFile(filepath.Join(oldDir, "bookmarks.json"), []byte(`[{"id":"old"}]`), 0o600)
	_ = os.WriteFile(filepath.Join(oldDir, "profiles.json"), []byte(`{"activeId":"default"}`), 0o600)
	_ = os.WriteFile(filepath.Join(oldDir, "ipatool-gui.log"), []byte("legacy log\n"), 0o600)

	// Pre-populate settings.json in newDir to ensure migration NEVER overwrites existing files.
	_ = os.WriteFile(filepath.Join(newDir, "settings.json"), []byte(`{"language":"en"}`), 0o600)

	migrateLegacyConfigFiles(oldDir, newDir)

	gotSettings, err := os.ReadFile(filepath.Join(newDir, "settings.json"))
	if err != nil || string(gotSettings) != `{"language":"en"}` {
		t.Fatalf("expected existing settings.json to be preserved, got %q err=%v", string(gotSettings), err)
	}
	gotBookmarks, err := os.ReadFile(filepath.Join(newDir, "bookmarks.json"))
	if err != nil || string(gotBookmarks) != `[{"id":"old"}]` {
		t.Fatalf("expected bookmarks.json to migrate, got %q err=%v", string(gotBookmarks), err)
	}
	gotProfiles, err := os.ReadFile(filepath.Join(newDir, "profiles.json"))
	if err != nil || string(gotProfiles) != `{"activeId":"default"}` {
		t.Fatalf("expected profiles.json to migrate, got %q err=%v", string(gotProfiles), err)
	}
	gotLog, err := os.ReadFile(filepath.Join(newDir, "ipavault.log"))
	if err != nil || string(gotLog) != "legacy log\n" {
		t.Fatalf("expected ipatool-gui.log to migrate to ipavault.log, got %q err=%v", string(gotLog), err)
	}
}

func TestValidateProxyURLAndAgzyParsing(t *testing.T) {
	if u, err := validateProxyURL(""); err != nil || u != nil {
		t.Fatalf("empty proxy should be allowed: u=%v err=%v", u, err)
	}
	for _, valid := range []string{"http://127.0.0.1:7890", "https://proxy.local:8443", "socks5://127.0.0.1:1080", "socks5h://127.0.0.1:1080"} {
		if u, err := validateProxyURL(valid); err != nil || u == nil {
			t.Fatalf("expected valid proxy %q, got err=%v", valid, err)
		}
	}
	for _, bad := range []string{"ftp://127.0.0.1:21", "127.0.0.1:7890", "http://"} {
		if _, err := validateProxyURL(bad); err == nil {
			t.Fatalf("expected invalid proxy %q to fail", bad)
		}
	}

	// Agzy-style response fields (versionId, bundleShortVersionString, createTime, fileSizeBytes)
	agzy := `{"code":200,"data":[{"versionId":"896092910","bundleShortVersionString":"8.0.81","createTime":"2026-12-04 01:40:57","fileSizeBytes":1035009024},{"versionId":"893607403","bundleShortVersionString":"8.0.80","createTime":"2026-10-24 01:40:03","fileSizeBytes":998750208}]}`
	ids, meta, err := parseThirdPartyVersionResponse([]byte(agzy))
	if err != nil || len(ids) != 2 || ids[0] != "893607403" || ids[1] != "896092910" {
		t.Fatalf("unexpected Agzy parse: ids=%v err=%v", ids, err)
	}
	if meta["896092910"].DisplayVersion != "8.0.81" || meta["896092910"].SizeBytes != 1035009024 {
		t.Fatalf("unexpected Agzy meta: %+v", meta["896092910"])
	}

	if normalizeProxyMode("", "") != ProxyModeDirect {
		t.Fatalf("expected empty mode+url to default to direct")
	}
	if normalizeProxyMode("", "http://127.0.0.1:7890") != ProxyModeCustom {
		t.Fatalf("expected legacy url without mode to normalize to custom")
	}
	if normalizeProxyMode("system", "") != ProxyModeSystem {
		t.Fatalf("expected system mode")
	}

	// Verify legacy 4-source settings automatically receive newly added built-in Agzy source.
	legacy4 := []VersionSourceConfig{
		{ID: "apple", Name: "Apple App Store", Type: "apple", Enabled: true},
		{ID: "bilin", Name: "Bilin", Type: "custom", URLTemplate: "https://apis.bilin.eu.org/history/{id}", Enabled: true},
		{ID: "timbrd", Name: "Timbrd", Type: "custom", URLTemplate: "https://api.timbrd.com/apple/app-version/index.php?id={id}", Enabled: true},
		{ID: "iosdump", Name: "iosdump", Type: "custom", URLTemplate: "https://iosdump.apdoilaan.work/history/{appId}", Enabled: true},
	}
	seeded := seedMissingBuiltInSources(legacy4, "agzy")
	if len(seeded) != 5 || seeded[4].ID != "agzy" {
		t.Fatalf("expected Agzy to be seeded into legacy 4 sources, got %+v", seeded)
	}
}

func TestCompareSemVerAndSelectReleaseAsset(t *testing.T) {
	if compareSemVer("gui-v1.1.0", "1.0.8") <= 0 {
		t.Fatalf("expected 1.1.0 > 1.0.8")
	}
	if compareSemVer("v1.10.0", "1.2.9") <= 0 {
		t.Fatalf("expected 1.10.0 > 1.2.9")
	}
	if compareSemVer("gui-v1.1.0", "1.1.0") != 0 {
		t.Fatalf("expected gui-v1.1.0 == 1.1.0")
	}
	if compareSemVer("1.0.7", "1.1.0") >= 0 {
		t.Fatalf("expected 1.0.7 < 1.1.0")
	}

	assets := []githubReleaseAsset{
		{Name: "ipaVault-windows-amd64.zip", BrowserDownloadURL: "https://github.com/Anira-Dev/ipaVault/releases/download/gui-v1.1.0/ipaVault-windows-amd64.zip"},
		{Name: "ipaVault-setup-windows-amd64.exe", BrowserDownloadURL: "https://github.com/Anira-Dev/ipaVault/releases/download/gui-v1.1.0/ipaVault-setup-windows-amd64.exe"},
		{Name: "ipaVault-macos-arm64.dmg", BrowserDownloadURL: "https://github.com/Anira-Dev/ipaVault/releases/download/gui-v1.1.0/ipaVault-macos-arm64.dmg"},
		{Name: "ipaVault-linux-amd64.tar.gz", BrowserDownloadURL: "https://github.com/Anira-Dev/ipaVault/releases/download/gui-v1.1.0/ipaVault-linux-amd64.tar.gz"},
	}

	a1, auto1 := selectReleaseAsset(assets, "windows", "amd64", true)
	if !auto1 || a1.Name != "ipaVault-setup-windows-amd64.exe" {
		t.Fatalf("expected NSIS setup exe when installed, got %+v auto=%v", a1, auto1)
	}
	a2, auto2 := selectReleaseAsset(assets, "windows", "amd64", false)
	if !auto2 || a2.Name != "ipaVault-windows-amd64.zip" {
		t.Fatalf("expected portable zip when not installed, got %+v auto=%v", a2, auto2)
	}
	a3, auto3 := selectReleaseAsset(assets, "darwin", "arm64", false)
	if auto3 || a3.Name != "ipaVault-macos-arm64.dmg" {
		t.Fatalf("expected macOS arm64 dmg, got %+v auto=%v", a3, auto3)
	}

	if !isAllowedUpdateURL("https://github.com/Anira-Dev/ipaVault/releases/download/gui-v1.1.0/ipaVault-windows-amd64.zip") {
		t.Fatalf("expected official GitHub release URL to be allowed")
	}
	if isAllowedUpdateURL("https://evil.example.com/ipaVault-windows-amd64.zip") {
		t.Fatalf("expected untrusted host to be rejected")
	}
	if isAllowedUpdateURL("https://github.com/OtherUser/ipaVault/releases/download/v1.0/a.exe") {
		t.Fatalf("expected other repo URL to be rejected")
	}

	// Verify GitHub updater prefers system proxy even when App Store is in Direct mode.
	sysURL, _ := url.Parse("http://127.0.0.1:7890")
	req, _ := http.NewRequest(http.MethodGet, "https://api.github.com/repos/Anira-Dev/ipaVault/releases/latest", nil)
	proxyFn := resolveUpdaterProxyFunc(ProxyModeDirect, "", func() *url.URL { return sysURL })
	gotProxy, err := proxyFn(req)
	if err != nil || gotProxy == nil || gotProxy.Host != "127.0.0.1:7890" {
		t.Fatalf("expected updater to prefer system proxy in direct mode, got %v err=%v", gotProxy, err)
	}
	customFn := resolveUpdaterProxyFunc(ProxyModeCustom, "socks5://127.0.0.1:1080", func() *url.URL { return sysURL })
	gotCustom, err := customFn(req)
	if err != nil || gotCustom == nil || gotCustom.String() != "socks5://127.0.0.1:1080" {
		t.Fatalf("expected updater to honor custom proxy when set, got %v err=%v", gotCustom, err)
	}
}

func TestVersionMetaCacheAndTransportTuning(t *testing.T) {
	tuneDefaultHTTPTransport()
	if tr, ok := http.DefaultTransport.(*http.Transport); ok {
		if tr.MaxIdleConnsPerHost < 16 || tr.MaxIdleConns < 64 {
			t.Fatalf("expected tuned Keep-Alive pool, got MaxIdleConns=%d MaxIdleConnsPerHost=%d", tr.MaxIdleConns, tr.MaxIdleConnsPerHost)
		}
	}

	app := &App{verMetaCache: make(map[string]VersionMetadataDTO)}
	sample := VersionMetadataDTO{
		ExternalVersionID: "896578730",
		DisplayVersion:    "4.3.54",
		SizeBytes:         255852544,
		FromApple:         true,
	}
	app.putCachedVersionMeta(576337924, "youdao.trans", "iphone", "896578730", sample)

	got, ok := app.getCachedVersionMeta(576337924, "youdao.trans", "iphone", "896578730")
	if !ok || got.DisplayVersion != "4.3.54" || !got.FromApple {
		t.Fatalf("expected cached version metadata hit, got %+v ok=%v", got, ok)
	}
	if _, ok := app.getCachedVersionMeta(576337924, "youdao.trans", "macos", "896578730"); ok {
		t.Fatalf("cache keys should isolate platforms")
	}
}

func TestItunesSearchCacheAndPurchasesHash(t *testing.T) {
	c := newItunesCache()
	sample := []AppInfoDTO{{ID: 414478124, BundleID: "com.tencent.xin", Name: "微信"}}
	c.putCachedSearch("cn|iphone|24|微信", sample)

	got, ok := c.getCachedSearch("cn|iphone|24|微信")
	if !ok || len(got) != 1 || got[0].ID != 414478124 {
		t.Fatalf("expected search cache hit, got %+v ok=%v", got, ok)
	}
	if _, ok := c.getCachedSearch("us|iphone|24|微信"); ok {
		t.Fatalf("search cache should isolate storefronts")
	}

	h := hashAccountKey("Alice@iCloud.com")
	if h == "" || strings.Contains(strings.ToLower(h), "alice") || strings.Contains(strings.ToLower(h), "icloud") {
		t.Fatalf("account disk cache key must be hashed, got %q", h)
	}
	if h != hashAccountKey("  alice@icloud.com ") {
		t.Fatalf("account hash should be case-insensitive")
	}
}

func TestLegacyBackupCompatibilityAndLocalPkgCache(t *testing.T) {
	// 1. Legacy schemaVersion=1 backup (missing autoCheckUpdates and Agzy) should keep autoCheckUpdates=true and seed Agzy.
	legacyJSON := `{"schemaVersion":1,"app":"ipatool-gui","containsAccountData":false,"settings":{"defaultPlatform":"iphone","language":"zh-CN","privacyMode":true,"maxConcurrentDownloads":3,"versionSources":[{"id":"apple","name":"Apple App Store","type":"apple","enabled":true},{"id":"bilin","name":"Bilin","type":"custom","urlTemplate":"https://apis.bilin.eu.org/history/{id}","enabled":true}]},"bookmarks":[]}`
	restored, _, err := parseBackupPayload([]byte(legacyJSON), defaultSettings())
	if err != nil {
		t.Fatalf("parseBackupPayload legacy failed: %v", err)
	}
	if !restored.AutoCheckUpdates {
		t.Fatalf("expected legacy backup without autoCheckUpdates field to preserve true")
	}
	hasAgzy := false
	for _, s := range restored.VersionSources {
		if s.ID == "agzy" {
			hasAgzy = true
			break
		}
	}
	if !hasAgzy {
		t.Fatalf("expected legacy schemaVersion=1 backup to auto-seed Agzy source, got %+v", restored.VersionSources)
	}

	// 2. Local package scan cache hit & parallel scan
	dir := t.TempDir()
	ipaPath := filepath.Join(dir, "Demo_1.0.ipa")
	f, err := os.Create(ipaPath)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	metaBytes, _ := plist.Marshal(map[string]any{
		"itemName":                 "DemoApp",
		"softwareVersionBundleId":  "com.example.demo",
		"bundleShortVersionString": "1.0.0",
		"itemId":                   int64(123456),
	}, plist.XMLFormat)
	w, _ := zw.Create("iTunesMetadata.plist")
	_, _ = w.Write(metaBytes)
	_ = zw.Close()
	_ = f.Close()

	app := &App{
		settings:      AppSettings{DownloadDir: dir},
		localPkgCache: make(map[string]cachedLocalPackage),
	}
	list1, err := app.ListLocalPackages()
	if err != nil || len(list1) != 1 || list1[0].AppName != "DemoApp" || !list1[0].HasStoreMetadata {
		t.Fatalf("unexpected initial ListLocalPackages: %+v err=%v", list1, err)
	}
	// Second scan should hit cache and return identical result
	list2, err := app.ListLocalPackages()
	if err != nil || len(list2) != 1 || list2[0].AppName != "DemoApp" {
		t.Fatalf("unexpected cached ListLocalPackages: %+v err=%v", list2, err)
	}

	// 3. Swapped short-version / build-number heuristic (e.g. JD 171305 vs 16.2.72)
	if got := appstore.PreferReadableVersion("171305", "16.2.72"); got != "16.2.72" {
		t.Fatalf("expected JD swapped build version 16.2.72, got %q", got)
	}
	if got := appstore.PreferReadableVersion("8.0.81", "8.0.81.32"); got != "8.0.81" {
		t.Fatalf("normal dotted short version should stay untouched, got %q", got)
	}
	if got := appstore.PreferReadableVersion("10.70.20", "983412"); got != "10.70.20" {
		t.Fatalf("normal short version with numeric build should stay untouched, got %q", got)
	}
	if got := appstore.PreferReadableVersion("2", "200"); got != "2" {
		t.Fatalf("bare integer build should not override bare short version, got %q", got)
	}
}

func TestWailsV3ServicePkgPathAndDroppedFiles(t *testing.T) {
	// In compiled `package main` binaries, reflect.TypeOf(App{}).PkgPath() is "main",
	// so Wails v3 registers every exported method under "main.App.<MethodName>".
	// (Under `go test`, the Go toolchain imports the package under its module path.)
	appType := reflect.TypeOf(&App{})
	if appType.Elem().Name() != "App" {
		t.Fatalf("expected struct name 'App', got %q", appType.Elem().Name())
	}
	pkgPath := appType.Elem().PkgPath()
	if pkgPath != "main" && pkgPath != "github.com/Anira-Dev/ipaVault/gui" {
		t.Fatalf("unexpected App PkgPath %q", pkgPath)
	}

	// Verify every bound method referenced by gui/frontend/src/bridge.ts exists on *App.
	requiredMethods := []string{
		"GetSystemInfo", "SetUILocale",
		"WindowMinimise", "WindowToggleMaximise", "WindowIsMaximised", "WindowClose",
		"ShowMainWindow", "HideToTray", "QuitApp",
		"GetSettings", "UpdateSettings", "SetKeychainPassphrase",
		"PickDownloadFolder", "OpenDownloadsFolder", "RevealFile",
		"GetAccountInfo", "Login", "Revoke",
		"ListAccountProfiles", "SwitchAccountProfile", "AddAccountProfile",
		"UpdateAccountProfileLabel", "DeleteAccountProfile",
		"LookupApp", "Search", "ListPurchases", "SearchPurchases",
		"ListVersions", "ListVersionsFromSource", "CheckVersionSource", "TestProxy",
		"GetVersionMetadata", "ResolveVersionMetadataBatch", "CancelVersionMetadataResolution",
		"Purchase", "ListDownloads", "StartDownload", "StartBatchDownloads",
		"CancelDownload", "ClearFinishedDownloads",
		"ListLocalPackages", "InspectLocalPackage", "StripLocalPackageMetadata", "DeleteLocalPackage",
		"ListConnectedDevices", "PickLocalIPA", "ListInstalls", "StartInstall", "ClearFinishedInstalls",
		"ListBookmarks", "SaveBookmark", "DeleteBookmark", "ExportBookmarks", "ImportBookmarks", "HydrateBookmarkSizes",
		"ExportBackup", "ImportBackup",
		"ListLogs", "ClearLogs", "ExportLogs", "RevealLogFile",
		"ConsumePendingFiles", "GetIPAFileAssociation", "SetIPAFileAssociation",
		"GetAppVersion", "CheckForUpdates", "ApplyUpdate", "OpenExternalURL",
	}
	for _, m := range requiredMethods {
		if _, ok := appType.MethodByName(m); !ok {
			t.Fatalf("bound method %q referenced by bridge.ts does not exist on *App", m)
		}
	}

	tmp := t.TempDir()
	ipaFile := filepath.Join(tmp, "WeChat_8.0.80.ipa")
	pkgFile := filepath.Join(tmp, "WeChat_4.0.3.pkg")
	txtFile := filepath.Join(tmp, "readme.txt")
	subDir := filepath.Join(tmp, "folder.ipa")
	_ = os.WriteFile(ipaFile, []byte("zip"), 0o644)
	_ = os.WriteFile(pkgFile, []byte("xar"), 0o644)
	_ = os.WriteFile(txtFile, []byte("hi"), 0o644)
	_ = os.MkdirAll(subDir, 0o755)

	// 1. Mixed drop with directory + unsupported + .ipa + .pkg
	res := classifyDroppedFiles([]string{subDir, txtFile, ipaFile, pkgFile, filepath.Join(tmp, "missing.ipa")})
	if res.IPAPath != ipaFile || res.IPAName != "WeChat_8.0.80.ipa" {
		t.Fatalf("expected first valid .ipa, got %+v", res)
	}
	if res.PKGPath != pkgFile || res.PKGName != "WeChat_4.0.3.pkg" {
		t.Fatalf("expected first valid .pkg, got %+v", res)
	}
	if res.UnsupportedCount != 3 || res.TotalFiles != 5 {
		t.Fatalf("expected 3 unsupported of 5 total, got %+v", res)
	}

	// 2. Unsupported-only drop
	res2 := classifyDroppedFiles([]string{txtFile})
	if res2.IPAPath != "" || res2.PKGPath != "" || res2.UnsupportedCount != 1 {
		t.Fatalf("expected unsupported-only result, got %+v", res2)
	}

	// 3. CloseToTray backup round-trip and default-off preservation
	cfg := defaultSettings()
	if cfg.CloseToTray {
		t.Fatalf("expected CloseToTray default false")
	}
	cfg.CloseToTray = true
	payload := buildBackupPayload(cfg, nil)
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	restored, _, err := parseBackupPayload(raw, defaultSettings())
	if err != nil {
		t.Fatal(err)
	}
	if !restored.CloseToTray {
		t.Fatalf("expected restored CloseToTray=true")
	}
	legacyNoTray := `{"schemaVersion":2,"app":"ipaVault","settings":{"defaultPlatform":"iphone","language":"zh-CN"}}`
	restoredLegacy, _, err := parseBackupPayload([]byte(legacyNoTray), defaultSettings())
	if err != nil {
		t.Fatal(err)
	}
	if restoredLegacy.CloseToTray {
		t.Fatalf("expected backup without closeToTray field to preserve current default false")
	}

	// 4. StripLocalPackageMetadata removes iTunesMetadata.plist in-place while preserving signature
	cfgTmp := t.TempDir()
	t.Setenv("APPDATA", cfgTmp)
	t.Setenv("XDG_CONFIG_HOME", cfgTmp)
	stripIPA := filepath.Join(tmp, "UpdateTest.ipa")
	sf, err := os.Create(stripIPA)
	if err != nil {
		t.Fatal(err)
	}
	szw := zip.NewWriter(sf)
	mBytes, _ := plist.Marshal(map[string]any{
		"itemName":                 "UniClipboard",
		"softwareVersionBundleId":  "app.uniclipboard.UniClipboard",
		"bundleShortVersionString": "3.8.0",
		"itemId":                   int64(6770294629),
	}, plist.XMLFormat)
	mw, _ := szw.Create("iTunesMetadata.plist")
	_, _ = mw.Write(mBytes)
	iw, _ := szw.Create("Payload/UniClipboard.app/Info.plist")
	iBytes, _ := plist.Marshal(map[string]any{
		"CFBundleIdentifier":         "app.uniclipboard.UniClipboard",
		"CFBundleShortVersionString": "3.8.0",
		"CFBundleVersion":            "264",
	}, plist.XMLFormat)
	_, _ = iw.Write(iBytes)
	sw, _ := szw.Create("Payload/UniClipboard.app/SC_Info/UniClipboard.sinf")
	_, _ = sw.Write([]byte("sinf-bytes"))
	_ = szw.Close()
	_ = sf.Close()

	app := &App{
		settings:      AppSettings{DownloadDir: tmp},
		localPkgCache: make(map[string]cachedLocalPackage),
		pkgMeta:       make(map[string]savedPackageMeta),
	}
	updatedDetail, err := app.StripLocalPackageMetadata(stripIPA)
	if err != nil {
		t.Fatalf("StripLocalPackageMetadata failed: %v", err)
	}
	if !updatedDetail.HasStoreMetadata {
		t.Fatalf("expected HasStoreMetadata=true to be preserved after blocking updates")
	}
	if updatedDetail.ExternalVersionID != "2000000000" {
		t.Fatalf("expected ExternalVersionID=2000000000 after blocking updates, got %q", updatedDetail.ExternalVersionID)
	}
	if !updatedDetail.HasFairPlaySinf {
		t.Fatalf("expected FairPlay SINF signature to remain intact")
	}
	if updatedDetail.AppID != 6770294629 {
		t.Fatalf("expected AppID 6770294629 to be preserved via package-meta cache, got %d", updatedDetail.AppID)
	}

	// 5. Cold-start file association queue: queued before frontendReady, consumed once
	app.handleOpenedFiles([]string{ipaFile})
	pending := app.ConsumePendingFiles()
	if pending == nil || pending.Source != "open" || pending.IPAPath != ipaFile {
		t.Fatalf("expected queued cold-start .ipa open event, got %+v", pending)
	}
	if second := app.ConsumePendingFiles(); second != nil {
		t.Fatalf("expected pending open event to be cleared after consumption, got %+v", second)
	}
}

func TestExtractPortableUpdateFromZipWithBundledSidecar(t *testing.T) {
	tmp := t.TempDir()
	zipPath := filepath.Join(tmp, "ipaVault-windows-amd64.zip")

	zf, err := os.Create(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(zf)
	wExe, err := zw.Create("ipaVault.exe")
	if err != nil {
		t.Fatal(err)
	}
	fakeExe := make([]byte, 1024*1024+16)
	fakeExe[0], fakeExe[1] = 'M', 'Z'
	if _, err := wExe.Write(fakeExe); err != nil {
		t.Fatal(err)
	}
	wSide, err := zw.Create("libunicorn.dll.gz")
	if err != nil {
		t.Fatal(err)
	}
	fakeSidecar := bytes.Repeat([]byte("unicorn-gz"), 200)
	if _, err := wSide.Write(fakeSidecar); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := zf.Close(); err != nil {
		t.Fatal(err)
	}

	destExe := filepath.Join(tmp, "out.exe")
	destSide := filepath.Join(tmp, "libunicorn.dll.gz.new")
	hasSidecar, err := extractPortableUpdateFromZip(zipPath, destExe, "libunicorn.dll.gz", destSide)
	if err != nil {
		t.Fatalf("extractPortableUpdateFromZip failed: %v", err)
	}
	if !hasSidecar {
		t.Fatalf("expected hasSidecar=true")
	}
	gotSide, err := os.ReadFile(destSide)
	if err != nil || !bytes.Equal(gotSide, fakeSidecar) {
		t.Fatalf("extracted sidecar mismatch: err=%v len=%d", err, len(gotSide))
	}
}

func TestFormatInstallProxyError(t *testing.T) {
	err := formatInstallProxyError(
		"ApplicationVerificationFailed",
		"Failed to verify code signature of .../Payload/QQ.app : 0xe8008029 (The code signature version is no longer supported.)",
	)
	if !strings.Contains(err.Error(), "DER 代码签名") || !strings.Contains(err.Error(), "0xe8008029") {
		t.Fatalf("expected friendly iOS 15+ DER signature hint, got: %v", err)
	}

	lowOS := formatInstallProxyError("DeviceOSVersionTooLow", "requires iOS 17.0")
	if !strings.Contains(lowOS.Error(), "最低系统版本") {
		t.Fatalf("expected friendly OS version hint, got: %v", lowOS)
	}

	arch := formatInstallProxyError("IncorrectArchitecture", "32-bit binary")
	if !strings.Contains(arch.Error(), "32 位") {
		t.Fatalf("expected friendly 32-bit hint, got: %v", arch)
	}

	generic := formatInstallProxyError("APIInternalError", "something else")
	if generic.Error() != "APIInternalError: something else" {
		t.Fatalf("unexpected generic error formatting: %v", generic)
	}
}
