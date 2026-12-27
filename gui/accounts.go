package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/byteness/keyring"
	"github.com/google/uuid"
	cookiejar "github.com/juju/persistent-cookiejar"
	"github.com/majd/ipatool/v2/pkg/appstore"
	"github.com/majd/ipatool/v2/pkg/keychain"
	"github.com/majd/ipatool/v2/pkg/util/machine"
	"github.com/majd/ipatool/v2/pkg/util/operatingsystem"
)

const defaultProfileID = "default"

type AccountProfileDTO struct {
	ID         string `json:"id"`
	Label      string `json:"label"`
	Email      string `json:"email"`
	Name       string `json:"name"`
	StoreFront string `json:"storeFront,omitempty"`
	Country    string `json:"country,omitempty"`
	Active     bool   `json:"active"`
}

type AddProfileLoginDTO struct {
	ProfileID          string `json:"profileId,omitempty"`
	Label              string `json:"label,omitempty"`
	Email              string `json:"email"`
	Password           string `json:"password"`
	AuthCode           string `json:"authCode,omitempty"`
	KeychainPassphrase string `json:"keychainPassphrase,omitempty"`
}

type profileStoreFile struct {
	ActiveID string              `json:"activeId"`
	Profiles []AccountProfileDTO `json:"profiles"`
}

func profilesFilePath() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		home, _ := os.UserHomeDir()
		dir = filepath.Join(home, ".ipatool")
	} else {
		dir = filepath.Join(dir, "ipatool-gui")
	}
	return filepath.Join(dir, "profiles.json")
}

func loadProfilesFromDisk() profileStoreFile {
	data, err := os.ReadFile(profilesFilePath())
	if err != nil {
		return profileStoreFile{ActiveID: defaultProfileID}
	}
	var ps profileStoreFile
	if err := json.Unmarshal(data, &ps); err != nil {
		return profileStoreFile{ActiveID: defaultProfileID}
	}
	if ps.ActiveID == "" {
		ps.ActiveID = defaultProfileID
	}
	return ps
}

func saveProfilesToDisk(ps profileStoreFile) error {
	path := profilesFilePath()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(ps, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o600)
}

func countryFromStorefront(storefront string) string {
	prefix := strings.SplitN(strings.TrimSpace(storefront), "-", 2)[0]
	if cc, ok := storefrontPrefixToCountry[prefix]; ok {
		return strings.ToUpper(cc)
	}
	return ""
}

func (a *App) buildStoreForProfile(profileID string) (appstore.AppStore, error) {
	osSvc := operatingsystem.New()
	mach := machine.New(machine.Args{OS: osSvc})

	var stateDir string
	var serviceName string
	if profileID == "" || profileID == defaultProfileID {
		stateDir = filepath.Join(mach.HomeDirectory(), ".ipatool")
		serviceName = keychainServiceName
	} else {
		stateDir = filepath.Join(mach.HomeDirectory(), ".ipatool", "profiles", sanitizeFileName(profileID))
		serviceName = keychainServiceName + "-" + sanitizeFileName(profileID)
	}

	if err := os.MkdirAll(stateDir, 0o700); err != nil {
		return nil, fmt.Errorf("failed to create state directory: %w", err)
	}

	jar, err := cookiejar.New(&cookiejar.Options{
		Filename: filepath.Join(stateDir, cookieJarFileName),
	})
	if err != nil {
		return nil, fmt.Errorf("failed to initialize cookie jar: %w", err)
	}

	ring, err := keyring.Open(keyring.Config{
		AllowedBackends: []keyring.BackendType{
			keyring.KeychainBackend,
			keyring.WinCredBackend,
			keyring.SecretServiceBackend,
			keyring.FileBackend,
		},
		ServiceName:              serviceName,
		KeychainTrustApplication: true,
		FileDir:                  stateDir,
		FilePasswordFunc: func(_ string) (string, error) {
			a.mu.Lock()
			pass := a.keychainPassphrase
			a.mu.Unlock()
			if pass == "" {
				return "", errors.New("keychain passphrase is required in Settings")
			}
			return pass, nil
		},
	})
	if err != nil {
		return nil, fmt.Errorf("failed to open keyring: %w", err)
	}

	kc := keychain.New(keychain.Args{
		Keyring: ring,
		Label:   serviceName,
	})

	return appstore.NewAppStore(appstore.Args{
		CookieJar:       jar,
		OperatingSystem: osSvc,
		Keychain:        kc,
		Machine:         mach,
	}), nil
}

func (a *App) upsertActiveProfileMetadata(profileID string, label string, acc appstore.Account) {
	a.profilesMu.Lock()
	defer a.profilesMu.Unlock()

	if profileID == "" {
		profileID = a.activeProfileID
	}
	if profileID == "" {
		profileID = defaultProfileID
	}

	cc := countryFromStorefront(acc.StoreFront)
	found := false
	for i := range a.profiles {
		if a.profiles[i].ID == profileID {
			a.profiles[i].Email = acc.Email
			a.profiles[i].Name = acc.Name
			a.profiles[i].StoreFront = acc.StoreFront
			a.profiles[i].Country = cc
			if strings.TrimSpace(label) != "" {
				a.profiles[i].Label = strings.TrimSpace(label)
			}
			found = true
			break
		}
	}
	if !found {
		lbl := strings.TrimSpace(label)
		if lbl == "" && cc != "" {
			lbl = cc
		}
		a.profiles = append(a.profiles, AccountProfileDTO{
			ID:         profileID,
			Label:      lbl,
			Email:      acc.Email,
			Name:       acc.Name,
			StoreFront: acc.StoreFront,
			Country:    cc,
		})
	}
	a.activeProfileID = profileID
	_ = saveProfilesToDisk(profileStoreFile{
		ActiveID: a.activeProfileID,
		Profiles: a.profiles,
	})
}

func (a *App) ListAccountProfiles() []AccountProfileDTO {
	// Ensure current active store account is synced into profiles list
	if store, err := a.ensureStore(); err == nil {
		if out, iErr := store.AccountInfo(); iErr == nil && out.Account.Email != "" {
			a.profilesMu.RLock()
			activeID := a.activeProfileID
			a.profilesMu.RUnlock()
			a.upsertActiveProfileMetadata(activeID, "", out.Account)
		}
	}

	a.profilesMu.RLock()
	defer a.profilesMu.RUnlock()

	out := make([]AccountProfileDTO, len(a.profiles))
	for i, p := range a.profiles {
		p.Active = p.ID == a.activeProfileID
		out[i] = p
	}
	return out
}

func (a *App) SwitchAccountProfile(profileID string) (*AccountDTO, error) {
	if strings.TrimSpace(profileID) == "" {
		return nil, errors.New("profile ID is required")
	}

	store, err := a.buildStoreForProfile(profileID)
	if err != nil {
		return nil, err
	}

	a.mu.Lock()
	a.store = store
	a.mu.Unlock()
	a.invalidatePurchasesCache()

	a.profilesMu.Lock()
	a.activeProfileID = profileID
	_ = saveProfilesToDisk(profileStoreFile{
		ActiveID: a.activeProfileID,
		Profiles: a.profiles,
	})
	a.profilesMu.Unlock()

	out, err := store.AccountInfo()
	if err != nil {
		a.addLog("warn", "auth", "Switched profile (re-login required)", profileID)
		return nil, nil
	}

	a.upsertActiveProfileMetadata(profileID, "", out.Account)
	a.addLog("success", "auth", "Switched Apple Account", fmt.Sprintf("%s (%s)", out.Account.Name, out.Account.Email))

	return &AccountDTO{
		Name:       out.Account.Name,
		Email:      out.Account.Email,
		Country:    countryFromStorefront(out.Account.StoreFront),
		ProfileID:  profileID,
		StoreFront: out.Account.StoreFront,
	}, nil
}

func (a *App) AddAccountProfile(req AddProfileLoginDTO) LoginResponseDTO {
	email := strings.TrimSpace(req.Email)
	if req.KeychainPassphrase != "" {
		a.SetKeychainPassphrase(req.KeychainPassphrase)
	}

	profileID := strings.TrimSpace(req.ProfileID)
	if profileID == "" {
		// Reuse an existing profile with the same email if already saved; otherwise allocate a new profile ID.
		a.profilesMu.RLock()
		for _, p := range a.profiles {
			if strings.EqualFold(p.Email, email) {
				profileID = p.ID
				break
			}
		}
		hasAny := len(a.profiles) > 0
		a.profilesMu.RUnlock()

		if profileID == "" {
			if !hasAny {
				profileID = defaultProfileID
			} else {
				profileID = "acct-" + uuid.NewString()[:8]
			}
		}
	}

	store, err := a.buildStoreForProfile(profileID)
	if err != nil {
		a.addLog("error", "auth", "Failed to initialize account profile", err.Error())
		return LoginResponseDTO{Success: false, Error: err.Error(), ProfileID: profileID}
	}

	if strings.TrimSpace(req.AuthCode) != "" {
		a.addLog("info", "auth", "Submitting two-factor verification code", email)
	} else {
		a.addLog("info", "auth", "Signing in to App Store", email)
	}

	out, err := store.Login(appstore.LoginInput{
		Email:    email,
		Password: req.Password,
		AuthCode: strings.TrimSpace(req.AuthCode),
	})
	if err != nil {
		if errors.Is(err, appstore.ErrAuthCodeRequired) {
			a.addLog("warn", "auth", "Two-factor verification code required", email)
			return LoginResponseDTO{Success: false, Requires2FA: true, ProfileID: profileID}
		}
		a.addLog("error", "auth", "Sign-in failed", fmt.Sprintf("%s — %v", email, err))
		return LoginResponseDTO{Success: false, Error: err.Error(), ProfileID: profileID}
	}

	a.mu.Lock()
	a.store = store
	a.mu.Unlock()
	a.invalidatePurchasesCache()

	a.upsertActiveProfileMetadata(profileID, req.Label, out.Account)
	a.addLog("success", "auth", "Signed in to App Store", fmt.Sprintf("%s (%s)", out.Account.Name, out.Account.Email))

	return LoginResponseDTO{
		Success:   true,
		ProfileID: profileID,
		Account: &AccountDTO{
			Name:       out.Account.Name,
			Email:      out.Account.Email,
			Country:    countryFromStorefront(out.Account.StoreFront),
			ProfileID:  profileID,
			StoreFront: out.Account.StoreFront,
		},
	}
}

func (a *App) UpdateAccountProfileLabel(profileID string, label string) ([]AccountProfileDTO, error) {
	a.profilesMu.Lock()
	for i := range a.profiles {
		if a.profiles[i].ID == profileID {
			a.profiles[i].Label = strings.TrimSpace(label)
			break
		}
	}
	err := saveProfilesToDisk(profileStoreFile{
		ActiveID: a.activeProfileID,
		Profiles: a.profiles,
	})
	a.profilesMu.Unlock()
	if err != nil {
		return nil, err
	}
	return a.ListAccountProfiles(), nil
}

func (a *App) DeleteAccountProfile(profileID string) ([]AccountProfileDTO, error) {
	if store, err := a.buildStoreForProfile(profileID); err == nil {
		_ = store.Revoke()
	}

	if profileID != defaultProfileID {
		osSvc := operatingsystem.New()
		mach := machine.New(machine.Args{OS: osSvc})
		profileDir := filepath.Join(mach.HomeDirectory(), ".ipatool", "profiles", sanitizeFileName(profileID))
		_ = os.RemoveAll(profileDir)
	}

	a.profilesMu.Lock()
	next := make([]AccountProfileDTO, 0, len(a.profiles))
	for _, p := range a.profiles {
		if p.ID != profileID {
			next = append(next, p)
		}
	}
	a.profiles = next
	wasActive := a.activeProfileID == profileID
	if wasActive {
		if len(next) > 0 {
			a.activeProfileID = next[0].ID
		} else {
			a.activeProfileID = defaultProfileID
		}
	}
	newActive := a.activeProfileID
	err := saveProfilesToDisk(profileStoreFile{
		ActiveID: a.activeProfileID,
		Profiles: a.profiles,
	})
	a.profilesMu.Unlock()

	if wasActive {
		a.mu.Lock()
		a.store = nil
		a.mu.Unlock()
		a.invalidatePurchasesCache()
		if len(next) > 0 {
			_, _ = a.SwitchAccountProfile(newActive)
		}
	}

	a.addLog("info", "auth", "Removed Apple Account profile", profileID)
	if err != nil {
		return nil, err
	}
	return a.ListAccountProfiles(), nil
}
