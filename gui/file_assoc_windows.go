//go:build windows

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"golang.org/x/sys/windows/registry"
)

const (
	ipaExtRegKey      = `Software\Classes\.ipa`
	ipaOpenWithRegKey = `Software\Classes\.ipa\OpenWithProgids`
	ipaProgID         = `ipaVault.ipa`
	ipaProgIDRegKey   = `Software\Classes\ipaVault.ipa`
	shcneAssocChanged = 0x08000000
	shcnfIdlist       = 0x0000
)

var (
	modShell32Assoc    = syscall.NewLazyDLL("shell32.dll")
	procSHChangeNotify = modShell32Assoc.NewProc("SHChangeNotify")
)

type FileAssociationStatusDTO struct {
	Supported  bool `json:"supported"`
	Associated bool `json:"associated"`
}

func notifyShellAssocChanged() {
	_, _, _ = procSHChangeNotify.Call(shcneAssocChanged, shcnfIdlist, 0, 0)
}

func currentExePathClean() (string, error) {
	exePath, err := os.Executable()
	if err != nil {
		return "", err
	}
	if resolved, err := filepath.EvalSymlinks(exePath); err == nil && resolved != "" {
		exePath = resolved
	}
	return filepath.Clean(exePath), nil
}

func formatOpenCommand(exePath string) string {
	return fmt.Sprintf(`"%s" "%%1"`, exePath)
}

func isIPAFileAssociatedToExe(exePath string) bool {
	extKey, err := registry.OpenKey(registry.CURRENT_USER, ipaExtRegKey, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	progID, _, err := extKey.GetStringValue("")
	extKey.Close()
	if err != nil || !strings.EqualFold(strings.TrimSpace(progID), ipaProgID) {
		return false
	}

	cmdKey, err := registry.OpenKey(registry.CURRENT_USER, ipaProgIDRegKey+`\shell\open\command`, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	cmd, _, err := cmdKey.GetStringValue("")
	cmdKey.Close()
	if err != nil {
		return false
	}
	return strings.EqualFold(strings.TrimSpace(cmd), formatOpenCommand(exePath))
}

func (a *App) GetIPAFileAssociation() FileAssociationStatusDTO {
	exePath, err := currentExePathClean()
	if err != nil {
		return FileAssociationStatusDTO{Supported: true, Associated: false}
	}
	return FileAssociationStatusDTO{
		Supported:  true,
		Associated: isIPAFileAssociatedToExe(exePath),
	}
}

func (a *App) SetIPAFileAssociation(enabled bool) (FileAssociationStatusDTO, error) {
	exePath, err := currentExePathClean()
	if err != nil {
		return FileAssociationStatusDTO{Supported: true, Associated: false}, err
	}

	if enabled {
		kExt, _, err := registry.CreateKey(registry.CURRENT_USER, ipaExtRegKey, registry.SET_VALUE)
		if err != nil {
			return a.GetIPAFileAssociation(), err
		}
		err = kExt.SetStringValue("", ipaProgID)
		kExt.Close()
		if err != nil {
			return a.GetIPAFileAssociation(), err
		}

		if kOpenWith, _, owErr := registry.CreateKey(registry.CURRENT_USER, ipaOpenWithRegKey, registry.SET_VALUE); owErr == nil {
			_ = kOpenWith.SetStringValue(ipaProgID, "")
			kOpenWith.Close()
		}

		kProg, _, err := registry.CreateKey(registry.CURRENT_USER, ipaProgIDRegKey, registry.SET_VALUE)
		if err != nil {
			return a.GetIPAFileAssociation(), err
		}
		_ = kProg.SetStringValue("", "iOS App Package (.ipa)")
		kProg.Close()

		kIcon, _, err := registry.CreateKey(registry.CURRENT_USER, ipaProgIDRegKey+`\DefaultIcon`, registry.SET_VALUE)
		if err != nil {
			return a.GetIPAFileAssociation(), err
		}
		_ = kIcon.SetStringValue("", fmt.Sprintf(`"%s",0`, exePath))
		kIcon.Close()

		kCmd, _, err := registry.CreateKey(registry.CURRENT_USER, ipaProgIDRegKey+`\shell\open\command`, registry.SET_VALUE)
		if err != nil {
			return a.GetIPAFileAssociation(), err
		}
		err = kCmd.SetStringValue("", formatOpenCommand(exePath))
		kCmd.Close()
		if err != nil {
			return a.GetIPAFileAssociation(), err
		}

		notifyShellAssocChanged()
		a.addLog("success", "system", "Associated .ipa files with ipaVault", exePath)
		return FileAssociationStatusDTO{Supported: true, Associated: true}, nil
	}

	// Unregister cleanly without clobbering another application's .ipa association.
	if kExt, err := registry.OpenKey(registry.CURRENT_USER, ipaExtRegKey, registry.QUERY_VALUE|registry.SET_VALUE); err == nil {
		if cur, _, gErr := kExt.GetStringValue(""); gErr == nil && strings.EqualFold(strings.TrimSpace(cur), ipaProgID) {
			_ = kExt.DeleteValue("")
		}
		kExt.Close()
	}
	if kOpenWith, err := registry.OpenKey(registry.CURRENT_USER, ipaOpenWithRegKey, registry.SET_VALUE); err == nil {
		_ = kOpenWith.DeleteValue(ipaProgID)
		kOpenWith.Close()
	}
	_ = registry.DeleteKey(registry.CURRENT_USER, ipaProgIDRegKey+`\shell\open\command`)
	_ = registry.DeleteKey(registry.CURRENT_USER, ipaProgIDRegKey+`\shell\open`)
	_ = registry.DeleteKey(registry.CURRENT_USER, ipaProgIDRegKey+`\shell`)
	_ = registry.DeleteKey(registry.CURRENT_USER, ipaProgIDRegKey+`\DefaultIcon`)
	_ = registry.DeleteKey(registry.CURRENT_USER, ipaProgIDRegKey)

	notifyShellAssocChanged()
	a.addLog("info", "system", "Removed .ipa file association", "")
	return FileAssociationStatusDTO{Supported: true, Associated: false}, nil
}
