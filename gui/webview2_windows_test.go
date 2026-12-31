//go:build windows

package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestHasEmbeddedWebView2DLL(t *testing.T) {
	tmp := t.TempDir()
	if hasEmbeddedWebView2DLL(tmp) {
		t.Fatalf("expected false for empty folder")
	}

	arch := "x64"
	switch runtime.GOARCH {
	case "arm64":
		arch = "arm64"
	case "386":
		arch = "x86"
	}

	dllDir := filepath.Join(tmp, "EBWebView", arch)
	if err := os.MkdirAll(dllDir, 0o755); err != nil {
		t.Fatalf("mkdir failed: %v", err)
	}
	dllPath := filepath.Join(dllDir, "EmbeddedBrowserWebView.dll")
	if err := os.WriteFile(dllPath, []byte("stub"), 0o644); err != nil {
		t.Fatalf("write stub dll failed: %v", err)
	}

	if !hasEmbeddedWebView2DLL(tmp) {
		t.Fatalf("expected true when EmbeddedBrowserWebView.dll exists at %s", dllPath)
	}
}

func TestWebView2PromptContent(t *testing.T) {
	zhTitle, zhBody, zhURL := webview2PromptContent(true)
	if !strings.Contains(zhTitle, "WebView2") || !strings.Contains(zhBody, "微软") {
		t.Fatalf("unexpected zh prompt: title=%q body=%q", zhTitle, zhBody)
	}
	if !strings.HasPrefix(zhURL, "https://developer.microsoft.com/") {
		t.Fatalf("unexpected zh URL: %q", zhURL)
	}

	enTitle, enBody, enURL := webview2PromptContent(false)
	if !strings.Contains(enTitle, "WebView2") || !strings.Contains(enBody, "Microsoft") {
		t.Fatalf("unexpected en prompt: title=%q body=%q", enTitle, enBody)
	}
	if !strings.HasPrefix(enURL, "https://developer.microsoft.com/") {
		t.Fatalf("unexpected en URL: %q", enURL)
	}
}

func TestHasWebView2RuntimeOnDevHost(t *testing.T) {
	// Verify detection does not panic and respects env override.
	tmp := t.TempDir()
	arch := "x64"
	if runtime.GOARCH == "arm64" {
		arch = "arm64"
	} else if runtime.GOARCH == "386" {
		arch = "x86"
	}
	dllDir := filepath.Join(tmp, "EBWebView", arch)
	if err := os.MkdirAll(dllDir, 0o755); err != nil {
		t.Fatalf("mkdir failed: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dllDir, "EmbeddedBrowserWebView.dll"), []byte("stub"), 0o644); err != nil {
		t.Fatalf("write failed: %v", err)
	}
	t.Setenv("WEBVIEW2_BROWSER_EXECUTABLE_FOLDER", tmp)
	if !hasWebView2Runtime() {
		t.Fatalf("expected hasWebView2Runtime() to return true with valid WEBVIEW2_BROWSER_EXECUTABLE_FOLDER")
	}
}
