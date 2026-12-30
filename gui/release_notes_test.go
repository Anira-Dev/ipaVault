package main

import (
	"archive/zip"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/majd/ipatool/v2/pkg/appstore"
	"howett.net/plist"
)

func TestParseReleaseNotesFromAppStoreHTML(t *testing.T) {
	sample := `<!doctype html><html><head><script type="application/json" id="serialized-server-data">{"data":[{"items":[{"$kind":"TitledParagraph","text":"近期更新：\n- 群聊支持投票PK","style":"overview","primarySubtitle":"版本 9.5.5","secondarySubtitle":"Wed Dec 30 2026 03:04:48 GMT+0000 (Coordinated Universal Time)"},{"$kind":"TitledParagraph","text":"近期更新：\n- 群聊支持投票PK","style":"detail","primarySubtitle":"9.5.5","secondarySubtitle":"Wed Dec 30 2026 03:04:48 GMT+0000 (Coordinated Universal Time)"},{"$kind":"TitledParagraph","text":"Bug fixes and stability improvements.","style":"detail","primarySubtitle":"Version 9.5.0","secondarySubtitle":"Fri Dec 18 2026 03:11:13 GMT+0000 (Coordinated Universal Time)"}]}]}</script></head></html>`

	notes := parseReleaseNotesFromAppStoreHTML(sample)
	if len(notes) != 2 {
		t.Fatalf("got %d versions, want 2: %#v", len(notes), notes)
	}

	n955, ok := notes["9.5.5"]
	if !ok {
		t.Fatalf("missing 9.5.5 in %#v", notes)
	}
	if n955.ReleaseDate != "2026-12-30T03:04:48Z" {
		t.Fatalf("9.5.5 releaseDate = %q", n955.ReleaseDate)
	}
	if n955.Notes != "近期更新：\n- 群聊支持投票PK" {
		t.Fatalf("9.5.5 notes = %q", n955.Notes)
	}

	n950, ok := notes["9.5.0"]
	if !ok {
		t.Fatalf("missing 9.5.0 in %#v", notes)
	}
	if n950.ReleaseDate != "2026-12-18T03:11:13Z" {
		t.Fatalf("9.5.0 releaseDate = %q", n950.ReleaseDate)
	}
	if n950.Notes != "Bug fixes and stability improvements." {
		t.Fatalf("9.5.0 notes = %q", n950.Notes)
	}
}

func TestPrepareInstallMetadataOverrideRepairsLegacyAndBlocksUpdates(t *testing.T) {
	legacyMeta := map[string]any{
		"itemId":                            uint64(444934666),
		"softwareVersionBundleId":           "com.tencent.mqq",
		"softwareVersionExternalIdentifier": uint64(898025351),
		"apple-id":                          "user@example.com",
		"userName":                          "user@example.com",
	}
	raw, err := plist.Marshal(legacyMeta, plist.BinaryFormat)
	if err != nil {
		t.Fatal(err)
	}

	acc := &appstore.Account{
		Email:               "user@example.com",
		Name:                "Test User",
		DirectoryServicesID: "987654321",
		AltDSID:             "001234-alt-dsid",
		StoreFront:          "143465-19,29",
	}

	override, repaired, blocked, err := prepareInstallMetadataOverride(raw, true, acc)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !repaired || !blocked {
		t.Fatalf("repaired=%v blocked=%v, want both true", repaired, blocked)
	}

	var decoded map[string]any
	if _, err := plist.Unmarshal(override, &decoded); err != nil {
		t.Fatalf("failed to decode override plist: %v", err)
	}
	if decoded["softwareVersionExternalIdentifier"] != blockedStoreVersionID {
		t.Fatalf("versionID = %#v, want %d", decoded["softwareVersionExternalIdentifier"], blockedStoreVersionID)
	}
	dlInfo, ok := decoded["com.apple.iTunesStore.downloadInfo"].(map[string]any)
	if !ok {
		t.Fatalf("missing com.apple.iTunesStore.downloadInfo after repair")
	}
	accInfo, ok := dlInfo["accountInfo"].(map[string]any)
	if !ok || accInfo["AltDSID"] != "001234-alt-dsid" {
		t.Fatalf("expected AltDSID in accountInfo, got %#v", accInfo)
	}
	if decoded["DSPersonID"] != uint64(987654321) {
		t.Fatalf("DSPersonID = %#v, want 987654321", decoded["DSPersonID"])
	}
}

func TestBlockUpdatesInIPAPreservesPurchaseMetadata(t *testing.T) {
	dir := t.TempDir()
	srcPath := filepath.Join(dir, "sample.ipa")

	f, err := os.Create(srcPath)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	wInfo, err := zw.Create("Payload/Demo.app/Info.plist")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.WriteString(wInfo, `<?xml version="1.0" encoding="UTF-8"?><plist version="1.0"><dict><key>CFBundleIdentifier</key><string>com.example.demo</string></dict></plist>`)

	meta := appstore.EnrichPurchaseMetadata(map[string]any{
		"itemId":                            uint64(444934666),
		"softwareVersionBundleId":           "com.example.demo",
		"softwareVersionExternalIdentifier": uint64(898025351),
	}, appstore.Account{
		Email:               "user@example.com",
		DirectoryServicesID: "123456",
		AltDSID:             "001234-alt-dsid",
	})
	metaBytes, err := plist.Marshal(meta, plist.BinaryFormat)
	if err != nil {
		t.Fatal(err)
	}
	wMeta, err := zw.Create("iTunesMetadata.plist")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = wMeta.Write(metaBytes)
	_ = zw.Close()
	_ = f.Close()

	patchedPath, err := blockUpdatesInIPA(srcPath)
	if err != nil {
		t.Fatalf("blockUpdatesInIPA failed: %v", err)
	}
	defer os.Remove(patchedPath)

	bundleID, rawMeta, err := inspectIPAForInstall(patchedPath)
	if err != nil {
		t.Fatalf("inspectIPAForInstall failed: %v", err)
	}
	if bundleID != "com.example.demo" {
		t.Fatalf("bundleID = %q, want com.example.demo", bundleID)
	}
	if len(rawMeta) == 0 {
		t.Fatal("iTunesMetadata.plist was deleted instead of preserved")
	}

	var decoded map[string]any
	if _, err := plist.Unmarshal(rawMeta, &decoded); err != nil {
		t.Fatalf("unmarshal patched metadata failed: %v", err)
	}
	if decoded["softwareVersionExternalIdentifier"] != blockedStoreVersionID {
		t.Fatalf("externalVersionID = %#v, want %d", decoded["softwareVersionExternalIdentifier"], blockedStoreVersionID)
	}
	if _, ok := decoded["com.apple.iTunesStore.downloadInfo"].(map[string]any); !ok {
		t.Fatal("com.apple.iTunesStore.downloadInfo lost during blockUpdatesInIPA")
	}
}
