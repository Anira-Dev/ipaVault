//go:build !windows

package main

import "errors"

type FileAssociationStatusDTO struct {
	Supported  bool `json:"supported"`
	Associated bool `json:"associated"`
}

func (a *App) GetIPAFileAssociation() FileAssociationStatusDTO {
	// On macOS, .ipa association is declared declaratively in Info.plist (CFBundleDocumentTypes).
	return FileAssociationStatusDTO{Supported: false, Associated: false}
}

func (a *App) SetIPAFileAssociation(_ bool) (FileAssociationStatusDTO, error) {
	return FileAssociationStatusDTO{Supported: false, Associated: false}, errors.New("runtime file association toggle is supported on Windows only")
}
