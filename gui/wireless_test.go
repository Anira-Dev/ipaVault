package main

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"crypto/sha512"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/danielpaulus/go-ios/ios"
	"github.com/danielpaulus/go-ios/ios/opack"
	"github.com/miekg/dns"
	"github.com/tadglines/go-pkgs/crypto/srp"
	"golang.org/x/crypto/chacha20poly1305"
	"golang.org/x/crypto/ed25519"
	"golang.org/x/crypto/hkdf"
	"howett.net/plist"
)

func withTempWirelessPairingsDir(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), wirelessPairingDirName)
	prev := wirelessPairingsDirFn
	wirelessPairingsDirFn = func() string { return dir }
	t.Cleanup(func() { wirelessPairingsDirFn = prev })
	return dir
}

func TestComputeWirelessAuthTag(t *testing.T) {
	// Official vector from jkcoxson/idevice remote_pairing/peer_device.rs
	altIRK, err := base64.StdEncoding.DecodeString("Mgp6ZGPzXM2ku9br46vsiw==")
	if err != nil {
		t.Fatalf("decode altIRK: %v", err)
	}
	gotBytes, ok := computeWirelessAuthTag(altIRK, "2BE6E510-0325-4365-923E-B14C6F57DB3A")
	if !ok {
		t.Fatalf("computeWirelessAuthTag returned ok=false")
	}
	got := base64.StdEncoding.EncodeToString(gotBytes[:])
	const want = "kXjlTr2l"
	if got != want {
		t.Fatalf("computeWirelessAuthTag = %q, want %q", got, want)
	}
}

func TestDecodeOPACK_RealIPadBackReference(t *testing.T) {
	// Real iPad pair record payload from jkcoxson/idevice opack.rs where
	// `name` is encoded as a back-reference (0xAB) to `model` ("iPad16,3").
	raw := []byte{
		0xe9, 0x46, 0x61, 0x6c, 0x74, 0x49, 0x52, 0x4b, 0x80, 0xeb, 0x52, 0x31, 0xc5, 0x45,
		0x75, 0xca, 0x46, 0x9f, 0xd2, 0x3c, 0xa5, 0x9e, 0x2f, 0x08, 0x0e, 0x52, 0x72, 0x65,
		0x6d, 0x6f, 0x74, 0x65, 0x70, 0x61, 0x69, 0x72, 0x69, 0x6e, 0x67, 0x5f, 0x65, 0x63,
		0x69, 0x64, 0x33, 0x1c, 0x00, 0x85, 0x3e, 0x36, 0x11, 0x12, 0x00, 0x46, 0x62, 0x74,
		0x41, 0x64, 0x64, 0x72, 0x51, 0x33, 0x34, 0x3a, 0x32, 0x62, 0x3a, 0x36, 0x65, 0x3a,
		0x32, 0x32, 0x3a, 0x36, 0x36, 0x3a, 0x38, 0x61, 0x5b, 0x72, 0x65, 0x6d, 0x6f, 0x74,
		0x65, 0x70, 0x61, 0x69, 0x72, 0x69, 0x6e, 0x67, 0x5f, 0x73, 0x65, 0x72, 0x69, 0x61,
		0x6c, 0x5f, 0x6e, 0x75, 0x6d, 0x62, 0x65, 0x72, 0x4a, 0x52, 0x32, 0x43, 0x51, 0x48,
		0x51, 0x33, 0x36, 0x59, 0x36, 0x49, 0x61, 0x63, 0x63, 0x6f, 0x75, 0x6e, 0x74, 0x49,
		0x44, 0x61, 0x24, 0x39, 0x39, 0x30, 0x31, 0x46, 0x35, 0x34, 0x42, 0x2d, 0x44, 0x33,
		0x36, 0x30, 0x2d, 0x34, 0x45, 0x44, 0x38, 0x2d, 0x42, 0x34, 0x44, 0x39, 0x2d, 0x38,
		0x30, 0x43, 0x35, 0x35, 0x35, 0x35, 0x31, 0x35, 0x35, 0x33, 0x37, 0x45, 0x6d, 0x6f,
		0x64, 0x65, 0x6c, 0x48, 0x69, 0x50, 0x61, 0x64, 0x31, 0x36, 0x2c, 0x33, 0x52, 0x72,
		0x65, 0x6d, 0x6f, 0x74, 0x65, 0x70, 0x61, 0x69, 0x72, 0x69, 0x6e, 0x67, 0x5f, 0x75,
		0x64, 0x69, 0x64, 0x59, 0x30, 0x30, 0x30, 0x30, 0x38, 0x31, 0x33, 0x32, 0x2d, 0x30,
		0x30, 0x31, 0x32, 0x31, 0x31, 0x33, 0x36, 0x33, 0x45, 0x38, 0x35, 0x30, 0x30, 0x31,
		0x43, 0x44, 0x6e, 0x61, 0x6d, 0x65, 0xab, 0x5b, 0x6c, 0x61, 0x73, 0x74, 0x53, 0x65,
		0x65, 0x6e, 0x57, 0x69, 0x72, 0x65, 0x50, 0x72, 0x6f, 0x74, 0x6f, 0x63, 0x6f, 0x6c,
		0x56, 0x65, 0x72, 0x73, 0x69, 0x6f, 0x6e, 0x22,
	}

	var tlv wirelessTLVBuffer
	tlv.writeData(tlvInfo, raw)

	info, err := parseWirelessPeerInfoFromTLV(tlv.bytes())
	if err != nil {
		t.Fatalf("parseWirelessPeerInfoFromTLV failed: %v", err)
	}
	if info.Model != "iPad16,3" {
		t.Fatalf("Model = %q, want iPad16,3", info.Model)
	}
	if info.Name != "iPad16,3" {
		t.Fatalf("Name = %q, want iPad16,3 (via OPACK back-ref 0xAB)", info.Name)
	}
	if info.UDID != "00008132-001211363E85001C" {
		t.Fatalf("UDID = %q, want 00008132-001211363E85001C", info.UDID)
	}
	if len(info.AltIRK) != 16 {
		t.Fatalf("len(AltIRK) = %d, want 16", len(info.AltIRK))
	}

	// Verify repeated scalar interning: ["x", "x", "y", ref(1)] -> ["x", "x", "y", "y"]
	arrVal, err := decodeOPACK([]byte{0xd4, 0x41, 0x78, 0x41, 0x78, 0x41, 0x79, 0xa1})
	if err != nil {
		t.Fatalf("decodeOPACK repeated scalars failed: %v", err)
	}
	arr, ok := arrVal.([]any)
	if !ok || len(arr) != 4 || arr[3] != "y" {
		t.Fatalf("unexpected decoded array: %#v", arrVal)
	}

	// Out-of-range back-reference must fail cleanly
	if _, err := decodeOPACK([]byte{0xd2, 0x41, 0x61, 0xa4}); err == nil {
		t.Fatalf("expected error for out-of-range OPACK back-reference")
	}
}

func TestTLV8ChunkingAndCoalescing(t *testing.T) {
	payload := make([]byte, 600)
	for i := range payload {
		payload[i] = byte(i % 251)
	}
	var buf wirelessTLVBuffer
	buf.writeByte(tlvState, pairStateM3)
	buf.writeData(tlvPublicKey, payload)
	buf.writeData(tlvProof, []byte("proof-bytes"))

	gotPub, err := readTLVCoalesced(buf.bytes(), tlvPublicKey)
	if err != nil {
		t.Fatalf("readTLVCoalesced(tlvPublicKey) failed: %v", err)
	}
	if !bytes.Equal(gotPub, payload) {
		t.Fatalf("coalesced payload mismatch: got %d bytes, want %d", len(gotPub), len(payload))
	}
	gotProof, err := readTLVCoalesced(buf.bytes(), tlvProof)
	if err != nil || string(gotProof) != "proof-bytes" {
		t.Fatalf("readTLVCoalesced(tlvProof) = %q, %v", gotProof, err)
	}
}

func TestWirelessPairingPersistenceAndRedaction(t *testing.T) {
	dir := withTempWirelessPairingsDir(t)

	// Path traversal & invalid UDIDs must be rejected
	for _, bad := range []string{"", "short", "../escape", `a\b`, "a/b", "00008132-001211363E85001C/../x"} {
		if _, err := wirelessPairingFilePath(bad); err == nil {
			t.Fatalf("expected invalid UDID %q to be rejected", bad)
		}
	}

	hostID, pub, priv, err := generateWirelessHostIdentity("TestHost")
	if err != nil {
		t.Fatalf("generateWirelessHostIdentity: %v", err)
	}
	rec := wirelessPairingRecord{
		UDID:        "00008132-001211363E85001C",
		Name:        "Anira iPhone",
		Model:       "iPhone17,2",
		DeviceClass: "iPhone",
		OSVersion:   "27.3.1",
		HostID:      hostID,
		HostName:    "TestHost",
		PrivateKey:  base64.StdEncoding.EncodeToString(priv.Seed()),
		PublicKey:   base64.StdEncoding.EncodeToString(pub),
		AltIRK:      "Mgp6ZGPzXM2ku9br46vsiw==",
		PairedAt:    time.Now().Format(time.RFC3339),
	}
	if err := saveWirelessPairing(rec); err != nil {
		t.Fatalf("saveWirelessPairing: %v", err)
	}

	target := filepath.Join(dir, rec.UDID+".json")
	info, err := os.Stat(target)
	if err != nil {
		t.Fatalf("stat pairing file: %v", err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Fatalf("pairing file perm = %o, want 0600", info.Mode().Perm())
	}

	loaded, err := loadWirelessPairing(rec.UDID)
	if err != nil {
		t.Fatalf("loadWirelessPairing: %v", err)
	}
	if loaded.UDID != rec.UDID || loaded.PrivateKey != rec.PrivateKey || loaded.AltIRK != rec.AltIRK {
		t.Fatalf("loaded record mismatch: %+v", loaded)
	}
	if !hasWirelessPairing(rec.UDID) {
		t.Fatalf("hasWirelessPairing returned false")
	}

	all := loadAllWirelessPairings()
	if len(all) != 1 || all[0].UDID != rec.UDID {
		t.Fatalf("loadAllWirelessPairings = %+v, want 1 record", all)
	}

	// Verify log sanitization masks PIN, keys, PSK, altIrk, and UDIDs
	rawLog := "wireless pair udid=00008132-001211363E85001C pin=482910 privateKey=SUPERSECRET sharedSecret=ABC123 altIrk=Mgp6ZGPzXM2ku9br46vsiw== psk=9999"
	redacted := sanitizeLogText(rawLog)
	for _, secret := range []string{"00008132-001211363E85001C", "482910", "SUPERSECRET", "ABC123", "Mgp6ZGPzXM2ku9br46vsiw==", "9999"} {
		if strings.Contains(redacted, secret) {
			t.Fatalf("sanitizeLogText leaked %q in %q", secret, redacted)
		}
	}

	if err := deleteWirelessPairingFile(rec.UDID); err != nil {
		t.Fatalf("deleteWirelessPairingFile: %v", err)
	}
	if hasWirelessPairing(rec.UDID) {
		t.Fatalf("pairing file still exists after delete")
	}

	// Verify reset clears all records
	_ = saveWirelessPairing(rec)
	if err := resetAllWirelessPairingFiles(); err != nil {
		t.Fatalf("resetAllWirelessPairingFiles: %v", err)
	}
	if got := loadAllWirelessPairings(); len(got) != 0 {
		t.Fatalf("expected 0 pairings after reset, got %d", len(got))
	}
}

func TestBackupExcludesWirelessPairings(t *testing.T) {
	withTempWirelessPairingsDir(t)

	rec := wirelessPairingRecord{
		UDID:       "00008132-001211363E85001C",
		Name:       "Private Phone",
		HostID:     "HOST-SECRET-UUID-9999",
		PrivateKey: "SECRET_ED25519_SEED_BASE64_VALUE",
		PublicKey:  "SECRET_ED25519_PUB_BASE64_VALUE",
		AltIRK:     "SECRET_ALT_IRK_VALUE",
		PairedAt:   time.Now().Format(time.RFC3339),
	}
	if err := saveWirelessPairing(rec); err != nil {
		t.Fatalf("saveWirelessPairing: %v", err)
	}

	payload := buildBackupPayload(defaultSettings(), nil)
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("marshal backup: %v", err)
	}
	body := string(raw)
	for _, forbidden := range []string{
		"wireless-pairings",
		"wirelessPairings",
		rec.UDID,
		rec.HostID,
		rec.PrivateKey,
		rec.PublicKey,
		rec.AltIRK,
	} {
		if strings.Contains(body, forbidden) {
			t.Fatalf("backup export must NEVER contain %q; got: %s", forbidden, body)
		}
	}
}

func TestMergeConnectedDevices_USBPriorityAndFallback(t *testing.T) {
	withTempWirelessPairingsDir(t)

	altIRK := "Mgp6ZGPzXM2ku9br46vsiw=="
	const (
		udidBoth     = "00008132-001211363E85001C"
		udidWiFiOnly = "00008120-000A112233445566"
		udidOffline  = "00008110-000B998877665544"
	)

	pairings := []wirelessPairingRecord{
		{UDID: udidBoth, Name: "iPhone USB+WiFi", Model: "iPhone17,2", OSVersion: "27.3.1", AltIRK: altIRK},
		{UDID: udidWiFiOnly, Name: "iPad WiFi Only", Model: "iPad16,3", OSVersion: "27.3.1", LastServiceID: "SVC-IPAD-ONLINE"},
		{UDID: udidOffline, Name: "iPhone Offline", Model: "iPhone16,1", OSVersion: "27.2"},
	}
	for _, r := range pairings {
		if err := saveWirelessPairing(r); err != nil {
			t.Fatalf("save pairing: %v", err)
		}
	}

	discovered := []wirelessEndpoint{
		{
			ID:        "2BE6E510-0325-4365-923E-B14C6F57DB3A",
			ServiceID: "2BE6E510-0325-4365-923E-B14C6F57DB3A",
			AuthTag:   "kXjlTr2l", // Matches udidBoth via SipHash-2-4(altIRK, serviceID)
			Name:      "Rotated iPhone",
			IPv4:      []string{"192.168.1.50"},
			Port:      49152,
		},
		{
			ID:        "SVC-IPAD-ONLINE",
			ServiceID: "SVC-IPAD-ONLINE",
			Name:      "iPad WiFi Only",
			IPv4:      []string{"192.168.1.51"},
			Port:      49153,
		},
		{
			ID:        "UNPAIRED-PHONE-SVC",
			ServiceID: "UNPAIRED-PHONE-SVC",
			Name:      "New iPhone 17",
			OSVersion: "27.3.1",
			IPv4:      []string{"192.168.1.52"},
			Port:      49154,
		},
	}

	state := newWirelessDiscoveryState()
	usbDevices := []AppleDeviceDTO{
		{
			UDID:           udidBoth,
			Name:           "iPhone USB+WiFi",
			Model:          "iPhone17,2",
			DeviceClass:    "iPhone",
			OSVersion:      "27.3.1",
			ConnectionType: "USB",
		},
	}

	merged := mergeConnectedDevices(usbDevices, discovered, pairings, state)
	if len(merged) != 3 {
		t.Fatalf("expected 3 merged devices (USB deduped + WiFi online + WiFi offline), got %d: %+v", len(merged), merged)
	}
	if merged[0].UDID != udidBoth || merged[0].ConnectionType != "USB" || !merged[0].Online || !merged[0].Paired {
		t.Fatalf("expected USB priority for duplicate UDID, got %+v", merged[0])
	}
	if merged[1].UDID != udidWiFiOnly || merged[1].ConnectionType != "Wireless" || !merged[1].Online || !merged[1].Paired {
		t.Fatalf("expected online wireless device second, got %+v", merged[1])
	}
	if merged[2].UDID != udidOffline || merged[2].ConnectionType != "Wireless" || merged[2].Online || !merged[2].Paired {
		t.Fatalf("expected offline paired wireless device third, got %+v", merged[2])
	}

	// Verify ScanWirelessDevices candidate DTO does NOT expose IP/port and properly tags paired/online
	candidates := buildWirelessCandidates(discovered, pairings, state)
	rawCand, _ := json.Marshal(candidates)
	if strings.Contains(string(rawCand), "192.168.1.") || strings.Contains(string(rawCand), "49152") {
		t.Fatalf("WirelessCandidateDTO leaked LAN IP/port: %s", rawCand)
	}
	if len(candidates) != 4 {
		t.Fatalf("expected 4 candidates (3 online + 1 offline paired), got %d", len(candidates))
	}

	// Verify ListConnectedDevices succeeds even when usbmuxd fails (Windows without Apple Devices)
	prevListUSB := listUSBDevicesFn
	listUSBDevicesFn = func() ([]AppleDeviceDTO, error) {
		return nil, errors.New("usbmuxd not running")
	}
	t.Cleanup(func() { listUSBDevicesFn = prevListUSB })

	app := NewApp()
	app.wirelessDiscovery.scanFn = func(ctx context.Context) ([]wirelessEndpoint, error) {
		return discovered, nil
	}
	list, err := app.ListConnectedDevices()
	if err != nil {
		t.Fatalf("ListConnectedDevices should NOT fail when usbmuxd is down but wireless works: %v", err)
	}
	if len(list) != 3 {
		t.Fatalf("expected 3 paired wireless devices when usbmuxd unavailable, got %d", len(list))
	}
	for _, d := range list {
		if d.ConnectionType != "Wireless" {
			t.Fatalf("unexpected ConnectionType %q when usbmuxd unavailable", d.ConnectionType)
		}
	}
}

// ---------- Wire Protocol Mock Helpers ----------

func writeMockRPFrame(t *testing.T, conn net.Conn, env map[string]any) {
	t.Helper()
	body, err := json.Marshal(env)
	if err != nil {
		t.Fatalf("marshal mock RP frame: %v", err)
	}
	frame := make([]byte, len(rpPairingMagic)+2+len(body))
	copy(frame, rpPairingMagic)
	binary.BigEndian.PutUint16(frame[len(rpPairingMagic):len(rpPairingMagic)+2], uint16(len(body)))
	copy(frame[len(rpPairingMagic)+2:], body)
	if _, err := conn.Write(frame); err != nil {
		t.Fatalf("write mock RP frame: %v", err)
	}
}

func readMockRPFrame(t *testing.T, conn net.Conn) map[string]any {
	t.Helper()
	magic := make([]byte, len(rpPairingMagic))
	if _, err := io.ReadFull(conn, magic); err != nil {
		t.Fatalf("read mock RP magic: %v", err)
	}
	if string(magic) != rpPairingMagic {
		t.Fatalf("bad magic: %q", magic)
	}
	var lenBuf [2]byte
	if _, err := io.ReadFull(conn, lenBuf[:]); err != nil {
		t.Fatalf("read mock RP len: %v", err)
	}
	body := make([]byte, binary.BigEndian.Uint16(lenBuf[:]))
	if _, err := io.ReadFull(conn, body); err != nil {
		t.Fatalf("read mock RP body: %v", err)
	}
	var env map[string]any
	if err := json.Unmarshal(body, &env); err != nil {
		t.Fatalf("unmarshal mock RP body: %v", err)
	}
	return env
}

func TestRPPairing_PairVerifyAndCreateListener(t *testing.T) {
	hostID, hostPub, hostPriv, err := generateWirelessHostIdentity("UnitTestPC")
	if err != nil {
		t.Fatalf("generateWirelessHostIdentity: %v", err)
	}

	cConn, sConn := net.Pipe()
	defer cConn.Close()
	defer sConn.Close()

	serverErrCh := make(chan error, 1)
	go func() {
		defer close(serverErrCh)
		// 1. Handshake
		req := readMockRPFrame(t, sConn)
		if _, ok := nestedMap(req, "message", "plain", "_0", "request", "_0", "handshake", "_0"); !ok {
			serverErrCh <- errors.New("missing handshake request")
			return
		}
		writeMockRPFrame(t, sConn, map[string]any{
			"message": map[string]any{
				"plain": map[string]any{
					"_0": map[string]any{
						"response": map[string]any{
							"_1": map[string]any{
								"handshake": map[string]any{"_0": map[string]any{"wireProtocolVersion": 19}},
							},
						},
					},
				},
			},
		})

		// 2. Pair-Verify M1 -> M2
		m1Env := readMockRPFrame(t, sConn)
		m1PD, _ := nestedMap(m1Env, "message", "plain", "_0", "event", "_0", "pairingData", "_0")
		m1Raw, _ := base64.StdEncoding.DecodeString(m1PD["data"].(string))
		clientXPubBytes, err := readTLVCoalesced(m1Raw, tlvPublicKey)
		if err != nil || len(clientXPubBytes) != 32 {
			serverErrCh <- errors.New("missing client X25519 pubkey in M1")
			return
		}
		clientXPub, _ := ecdh.X25519().NewPublicKey(clientXPubBytes)
		devXPriv, _ := ecdh.X25519().GenerateKey(rand.Reader)
		sharedSecret, _ := devXPriv.ECDH(clientXPub)

		var m2 wirelessTLVBuffer
		m2.writeByte(tlvState, 0x02)
		m2.writeData(tlvPublicKey, devXPriv.PublicKey().Bytes())
		writeMockRPFrame(t, sConn, map[string]any{
			"message": map[string]any{
				"plain": map[string]any{
					"_0": map[string]any{
						"event": map[string]any{
							"_0": map[string]any{
								"pairingData": map[string]any{
									"_0": map[string]any{"data": base64.StdEncoding.EncodeToString(m2.bytes())},
								},
							},
						},
					},
				},
			},
		})

		// 3. Pair-Verify M3 -> verify Ed25519 signature -> M4
		m3Env := readMockRPFrame(t, sConn)
		m3PD, _ := nestedMap(m3Env, "message", "plain", "_0", "event", "_0", "pairingData", "_0")
		m3Raw, _ := base64.StdEncoding.DecodeString(m3PD["data"].(string))
		encM3, _ := readTLVCoalesced(m3Raw, tlvEncryptedData)

		pvKey := make([]byte, 32)
		_, _ = io.ReadFull(hkdf.New(sha512.New, sharedSecret, []byte("Pair-Verify-Encrypt-Salt"), []byte("Pair-Verify-Encrypt-Info")), pvKey)
		pvCipher, _ := chacha20poly1305.New(pvKey)
		nonce := make([]byte, 12)
		copy(nonce[4:], "PV-Msg03")
		plainM3, err := pvCipher.Open(nil, nonce, encM3, nil)
		if err != nil {
			serverErrCh <- err
			return
		}
		gotID, _ := readTLVCoalesced(plainM3, tlvIdentifier)
		gotSig, _ := readTLVCoalesced(plainM3, tlvSignature)
		var signBuf bytes.Buffer
		signBuf.Write(clientXPubBytes)
		signBuf.Write(gotID)
		signBuf.Write(devXPriv.PublicKey().Bytes())
		if string(gotID) != hostID || !ed25519.Verify(hostPub, signBuf.Bytes(), gotSig) {
			serverErrCh <- errors.New("M3 Ed25519 signature verification failed")
			return
		}

		var m4 wirelessTLVBuffer
		m4.writeByte(tlvState, 0x04)
		writeMockRPFrame(t, sConn, map[string]any{
			"message": map[string]any{
				"plain": map[string]any{
					"_0": map[string]any{
						"event": map[string]any{
							"_0": map[string]any{
								"pairingData": map[string]any{
									"_0": map[string]any{"data": base64.StdEncoding.EncodeToString(m4.bytes())},
								},
							},
						},
					},
				},
			},
		})

		// 4. Encrypted createListener RPC
		encEnv := readMockRPFrame(t, sConn)
		encB64 := encEnv["message"].(map[string]any)["streamEncrypted"].(map[string]any)["_0"].(string)
		encReq, _ := base64.StdEncoding.DecodeString(encB64)

		cKey := make([]byte, 32)
		sKey := make([]byte, 32)
		_, _ = io.ReadFull(hkdf.New(sha512.New, sharedSecret, nil, []byte("ClientEncrypt-main")), cKey)
		_, _ = io.ReadFull(hkdf.New(sha512.New, sharedSecret, nil, []byte("ServerEncrypt-main")), sKey)
		cc, _ := chacha20poly1305.New(cKey)
		sc, _ := chacha20poly1305.New(sKey)

		var seqNonce [12]byte
		plainReq, err := cc.Open(nil, seqNonce[:], encReq, nil)
		if err != nil {
			serverErrCh <- err
			return
		}
		if !strings.Contains(string(plainReq), `"createListener"`) {
			serverErrCh <- errors.New("expected createListener RPC")
			return
		}

		respPlain, _ := json.Marshal(map[string]any{
			"response": map[string]any{
				"_1": map[string]any{
					"createListener": map[string]any{"port": 54321},
				},
			},
		})
		encResp := sc.Seal(nil, seqNonce[:], respPlain, nil)
		writeMockRPFrame(t, sConn, map[string]any{
			"message": map[string]any{
				"streamEncrypted": map[string]any{
					"_0": base64.StdEncoding.EncodeToString(encResp),
				},
			},
		})
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	client := newRPPairingClient(cConn, "UnitTestPC")
	if _, err := client.handshake(ctx); err != nil {
		t.Fatalf("handshake failed: %v", err)
	}
	if err := client.pairVerify(ctx, hostID, hostPriv); err != nil {
		t.Fatalf("pairVerify failed: %v", err)
	}
	port, err := client.createTCPListener(ctx)
	if err != nil {
		t.Fatalf("createTCPListener failed: %v", err)
	}
	if port != 54321 {
		t.Fatalf("createTCPListener port = %d, want 54321", port)
	}
	if sErr := <-serverErrCh; sErr != nil {
		t.Fatalf("mock server error: %v", sErr)
	}
}

func TestRPPairing_PairSetup_TrustAndPIN(t *testing.T) {
	runCase := func(t *testing.T, trustMode bool, expectedPIN string) {
		t.Helper()
		hostID, hostPub, hostPriv, err := generateWirelessHostIdentity("UnitTestPC")
		if err != nil {
			t.Fatalf("generateWirelessHostIdentity: %v", err)
		}

		cConn, sConn := net.Pipe()
		defer cConn.Close()
		defer sConn.Close()

		serverErrCh := make(chan error, 1)
		go func() {
			defer close(serverErrCh)
			// Read M1
			_ = readMockRPFrame(t, sConn)

			s, err := srp.NewSRP("rfc5054.3072", sha512.New, func(sSalt, password []byte) []byte {
				h2 := sha512.New()
				h2.Write([]byte("Pair-Setup:" + string(password)))
				h1 := sha512.New()
				h1.Write(sSalt)
				h1.Write(h2.Sum(nil))
				return h1.Sum(nil)
			})
			if err != nil {
				serverErrCh <- err
				return
			}
			salt, verifier, err := s.ComputeVerifier([]byte(expectedPIN))
			if err != nil {
				serverErrCh <- err
				return
			}
			srvSess := s.NewServerSession([]byte("Pair-Setup"), salt, verifier)

			if trustMode {
				writeMockRPFrame(t, sConn, map[string]any{
					"message": map[string]any{
						"plain": map[string]any{
							"_0": map[string]any{
								"event": map[string]any{
									"_0": map[string]any{"awaitingUserConsent": map[string]any{}},
								},
							},
						},
					},
				})
			}

			var m2 wirelessTLVBuffer
			m2.writeByte(tlvState, 0x02)
			m2.writeData(tlvSalt, salt)
			m2.writeData(tlvPublicKey, srvSess.GetB())
			writeMockRPFrame(t, sConn, map[string]any{
				"message": map[string]any{
					"plain": map[string]any{
						"_0": map[string]any{
							"event": map[string]any{
								"_0": map[string]any{
									"pairingData": map[string]any{
										"_0": map[string]any{"data": base64.StdEncoding.EncodeToString(m2.bytes())},
									},
								},
							},
						},
					},
				},
			})

			// Read M3
			m3Env := readMockRPFrame(t, sConn)
			m3PD, _ := nestedMap(m3Env, "message", "plain", "_0", "event", "_0", "pairingData", "_0")
			m3Raw, _ := base64.StdEncoding.DecodeString(m3PD["data"].(string))
			clientPub, _ := readTLVCoalesced(m3Raw, tlvPublicKey)
			clientProof, _ := readTLVCoalesced(m3Raw, tlvProof)

			sessKey, err := srvSess.ComputeKey(clientPub)
			if err != nil {
				serverErrCh <- err
				return
			}
			if !srvSess.VerifyClientAuthenticator(clientProof) {
				serverErrCh <- errors.New("client SRP proof mismatch")
				return
			}
			srvProof := srvSess.ComputeAuthenticator(clientProof)

			var m4 wirelessTLVBuffer
			m4.writeByte(tlvState, 0x04)
			m4.writeData(tlvProof, srvProof)
			writeMockRPFrame(t, sConn, map[string]any{
				"message": map[string]any{
					"plain": map[string]any{
						"_0": map[string]any{
							"event": map[string]any{
								"_0": map[string]any{
									"pairingData": map[string]any{
										"_0": map[string]any{"data": base64.StdEncoding.EncodeToString(m4.bytes())},
									},
								},
							},
						},
					},
				},
			})

			// Read M5 and decrypt
			m5Env := readMockRPFrame(t, sConn)
			m5PD, _ := nestedMap(m5Env, "message", "plain", "_0", "event", "_0", "pairingData", "_0")
			m5Raw, _ := base64.StdEncoding.DecodeString(m5PD["data"].(string))
			encM5, _ := readTLVCoalesced(m5Raw, tlvEncryptedData)

			setupKey := make([]byte, 32)
			_, _ = io.ReadFull(hkdf.New(sha512.New, sessKey, []byte("Pair-Setup-Encrypt-Salt"), []byte("Pair-Setup-Encrypt-Info")), setupKey)
			setupCipher, _ := chacha20poly1305.New(setupKey)
			nonce := make([]byte, 12)
			copy(nonce[4:], "PS-Msg05")
			if _, err := setupCipher.Open(nil, nonce, encM5, nil); err != nil {
				serverErrCh <- err
				return
			}

			// Send M6 with OPACK PeerInfo
			peerOPACK, _ := opack.Encode(map[string]any{
				"accountID":          "APPLE-PEER-ACC",
				"altIRK":             []byte{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16},
				"model":              "iPhone17,2",
				"name":               "Anira iOS 27",
				"remotepairing_udid": "00008132-001211363E85001C",
			})
			var plainM6 wirelessTLVBuffer
			plainM6.writeData(tlvInfo, peerOPACK)
			copy(nonce[4:], "PS-Msg06")
			encM6 := setupCipher.Seal(nil, nonce, plainM6.bytes(), nil)

			var m6 wirelessTLVBuffer
			m6.writeByte(tlvState, 0x06)
			m6.writeData(tlvEncryptedData, encM6)
			writeMockRPFrame(t, sConn, map[string]any{
				"message": map[string]any{
					"plain": map[string]any{
						"_0": map[string]any{
							"event": map[string]any{
								"_0": map[string]any{
									"pairingData": map[string]any{
										"_0": map[string]any{"data": base64.StdEncoding.EncodeToString(m6.bytes())},
									},
								},
							},
						},
					},
				},
			})
		}()

		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		var trustFired, pinFired, verifyingFired bool
		client := newRPPairingClient(cConn, "UnitTestPC")
		info, err := client.pairSetup(
			ctx,
			hostID,
			hostPub,
			hostPriv,
			func() { trustFired = true },
			func(ctx context.Context) (string, error) {
				pinFired = true
				return expectedPIN, nil
			},
			func() { verifyingFired = true },
		)
		if err != nil {
			t.Fatalf("pairSetup failed: %v", err)
		}
		if sErr := <-serverErrCh; sErr != nil {
			t.Fatalf("mock server error: %v", sErr)
		}
		if trustMode && (!trustFired || pinFired) {
			t.Fatalf("trustMode callbacks wrong: trustFired=%v pinFired=%v", trustFired, pinFired)
		}
		if !trustMode && (trustFired || !pinFired) {
			t.Fatalf("pinMode callbacks wrong: trustFired=%v pinFired=%v", trustFired, pinFired)
		}
		if !verifyingFired {
			t.Fatalf("expected onVerifying callback to fire")
		}
		if info.UDID != "00008132-001211363E85001C" || info.Name != "Anira iOS 27" || len(info.AltIRK) != 16 {
			t.Fatalf("unexpected peer info: %+v", info)
		}
	}

	t.Run("AwaitingTrust", func(t *testing.T) { runCase(t, true, "000000") })
	t.Run("AwaitingPIN", func(t *testing.T) { runCase(t, false, "482910") })
}

func TestCDTunnelHandshakeAndIPv6Framing(t *testing.T) {
	cConn, sConn := net.Pipe()
	defer cConn.Close()
	defer sConn.Close()

	go func() {
		hdr := make([]byte, len(cdTunnelMagic)+2)
		_, _ = io.ReadFull(sConn, hdr)
		n := binary.BigEndian.Uint16(hdr[len(cdTunnelMagic):])
		body := make([]byte, n)
		_, _ = io.ReadFull(sConn, body)

		respBody, _ := json.Marshal(map[string]any{
			"serverAddress": "fd12:3456:789a::1",
			"serverRSDPort": 58783,
			"clientParameters": map[string]any{
				"address": "fd12:3456:789a::2",
				"netmask": "ffff:ffff:ffff:ffff::",
				"mtu":     16000,
			},
		})
		out := make([]byte, len(cdTunnelMagic)+2+len(respBody))
		copy(out, cdTunnelMagic)
		binary.BigEndian.PutUint16(out[len(cdTunnelMagic):], uint16(len(respBody)))
		copy(out[len(cdTunnelMagic)+2:], respBody)
		_, _ = sConn.Write(out)
	}()

	params, err := exchangeWirelessCDTunnelParameters(cConn)
	if err != nil {
		t.Fatalf("exchangeWirelessCDTunnelParameters failed: %v", err)
	}
	if params.ServerAddress != "fd12:3456:789a::1" || params.ServerRSDPort != 58783 || params.ClientParameters.Mtu != 16000 {
		t.Fatalf("unexpected CDTunnel params: %+v", params)
	}

	// Verify wirelessFramedIPv6Conn splits two coalesced IPv6 packets cleanly
	pkt1 := make([]byte, 40+5)
	pkt1[0] = 0x60
	binary.BigEndian.PutUint16(pkt1[4:6], 5)
	copy(pkt1[40:], "hello")

	pkt2 := make([]byte, 40+3)
	pkt2[0] = 0x60
	binary.BigEndian.PutUint16(pkt2[4:6], 3)
	copy(pkt2[40:], "bye")

	rawPipeC, rawPipeS := net.Pipe()
	defer rawPipeC.Close()
	defer rawPipeS.Close()

	go func() {
		combined := append(append([]byte(nil), pkt1...), pkt2...)
		_, _ = rawPipeS.Write(combined)
	}()

	framed := newWirelessFramedIPv6Conn(rawPipeC)
	buf := make([]byte, 128)
	n1, err := framed.Read(buf)
	if err != nil || n1 != len(pkt1) || string(buf[40:n1]) != "hello" {
		t.Fatalf("first packet mismatch: n=%d err=%v payload=%q", n1, err, buf[40:n1])
	}
	n2, err := framed.Read(buf)
	if err != nil || n2 != len(pkt2) || string(buf[40:n2]) != "bye" {
		t.Fatalf("second packet mismatch: n=%d err=%v payload=%q", n2, err, buf[40:n2])
	}
}

func TestShimAwareRsdProvider(t *testing.T) {
	p := shimAwareRsdProvider{
		resp: ios.RsdHandshakeResponse{
			Services: map[string]ios.RsdServiceEntry{
				"com.apple.afc.shim.remote":                       {Port: 50001},
				"com.apple.mobile.installation_proxy.shim.remote": {Port: 50002},
			},
		},
	}
	if got := p.GetPort("com.apple.afc"); got != 50001 {
		t.Fatalf("GetPort(afc) = %d, want 50001", got)
	}
	if got := p.GetPort("com.apple.mobile.installation_proxy"); got != 50002 {
		t.Fatalf("GetPort(installation_proxy) = %d, want 50002", got)
	}
	if got := p.GetPort("com.apple.nonexistent"); got != 0 {
		t.Fatalf("GetPort(nonexistent) = %d, want 0", got)
	}
}

type mockDeviceSession struct {
	transport      string
	installed      bool
	placeholder    bool
	lookupBundleID string
	uploadedPath   string
	upgradeCalled  bool
	overrideBytes  []byte
	cleanupCalled  bool
	closed         bool
}

func (m *mockDeviceSession) Transport() string { return m.transport }

func (m *mockDeviceSession) LookupApp(bundleID string) (bool, bool, error) {
	m.lookupBundleID = bundleID
	return m.installed, m.placeholder, nil
}

func (m *mockDeviceSession) UploadIPA(localPath string, remoteName string, onProgress func(readBytes, totalBytes int64)) (string, func(), error) {
	m.uploadedPath = localPath
	if onProgress != nil {
		onProgress(100, 100)
	}
	return "PublicStaging/" + remoteName, func() { m.cleanupCalled = true }, nil
}

func (m *mockDeviceSession) InstallOrUpgrade(remoteRelPath string, bundleID string, upgrade bool, metadataOverride []byte, onProgress func(percent int, status string)) error {
	m.upgradeCalled = upgrade
	m.overrideBytes = append([]byte(nil), metadataOverride...)
	if onProgress != nil {
		onProgress(50, "InstallingApplication")
		onProgress(100, "Complete")
	}
	return nil
}

func (m *mockDeviceSession) Close() error {
	m.closed = true
	return nil
}

func createMinimalTestIPA(t *testing.T, bundleID string) string {
	t.Helper()
	ipaPath := filepath.Join(t.TempDir(), "sample.ipa")
	f, err := os.Create(ipaPath)
	if err != nil {
		t.Fatalf("create ipa: %v", err)
	}
	zw := zip.NewWriter(f)

	infoBytes, _ := plist.Marshal(map[string]any{
		"CFBundleIdentifier":         bundleID,
		"CFBundleShortVersionString": "1.0.0",
	}, plist.BinaryFormat)
	w1, _ := zw.Create("Payload/Sample.app/Info.plist")
	_, _ = w1.Write(infoBytes)

	metaBytes, _ := plist.Marshal(map[string]any{
		"softwareVersionExternalIdentifier": uint64(800000001),
		"com.apple.iTunesStore.downloadInfo": map[string]any{
			"accountInfo": map[string]any{"AppleID": "user@example.com"},
		},
	}, plist.BinaryFormat)
	w2, _ := zw.Create("iTunesMetadata.plist")
	_, _ = w2.Write(metaBytes)

	_ = zw.Close()
	_ = f.Close()
	return ipaPath
}

func TestRunInstall_DeviceSessionDispatch(t *testing.T) {
	ipaPath := createMinimalTestIPA(t, "com.example.wirelessdemo")

	for _, transport := range []string{"USB", "Wireless"} {
		t.Run(transport, func(t *testing.T) {
			var mu sync.Mutex
			mockSess := &mockDeviceSession{
				transport:   transport,
				installed:   true,
				placeholder: true,
			}

			prevOpen := openDeviceSessionFn
			openDeviceSessionFn = func(a *App, ctx context.Context, udid string) (deviceSession, error) {
				mu.Lock()
				defer mu.Unlock()
				return mockSess, nil
			}
			t.Cleanup(func() { openDeviceSessionFn = prevOpen })

			app := NewApp()
			taskID := "task-" + strings.ToLower(transport)
			app.installs[taskID] = &InstallTaskDTO{
				ID:           taskID,
				UDID:         "00008132-001211363E85001C",
				DeviceName:   "Test iPhone",
				IPAPath:      ipaPath,
				AppName:      "Sample",
				BlockUpdates: true,
				Status:       "preparing",
			}

			app.runInstall(InstallRequestDTO{
				UDID:         "00008132-001211363E85001C",
				DeviceName:   "Test iPhone",
				IPAPath:      ipaPath,
				AppName:      "Sample",
				BlockUpdates: true,
			}, taskID)

			app.installsMu.RLock()
			finalTask := *app.installs[taskID]
			app.installsMu.RUnlock()

			if finalTask.Status != "completed" || finalTask.Progress != 100 {
				t.Fatalf("unexpected final task: %+v", finalTask)
			}
			if mockSess.lookupBundleID != "com.example.wirelessdemo" {
				t.Fatalf("LookupApp bundleID = %q", mockSess.lookupBundleID)
			}
			if !mockSess.upgradeCalled {
				t.Fatalf("expected Upgrade=true for placeholder app")
			}
			if !mockSess.cleanupCalled || !mockSess.closed {
				t.Fatalf("expected cleanupCalled=%v closed=%v", mockSess.cleanupCalled, mockSess.closed)
			}
			var decodedMeta map[string]any
			if _, err := plist.Unmarshal(mockSess.overrideBytes, &decodedMeta); err != nil {
				t.Fatalf("decode metadataOverride: %v", err)
			}
			if gotID, ok := decodedMeta["softwareVersionExternalIdentifier"].(uint64); !ok || gotID != blockedStoreVersionID {
				t.Fatalf("expected blockedStoreVersionID in metadataOverride, got %#v", decodedMeta["softwareVersionExternalIdentifier"])
			}
		})
	}
}

func TestPairableHostMDNSTXTRecordsAndPacket(t *testing.T) {
	altIRK, _ := base64.StdEncoding.DecodeString("Mgp6ZGPzXM2ku9br46vsiw==")
	hostID := "2BE6E510-0325-4365-923E-B14C6F57DB3A"
	txt := pairableHostMDNSTXTRecords("ipaVault-PC", hostID, altIRK)

	kv := parseMDNSTXTRecords(txt)
	if kv["name"] != "ipaVault-PC" || kv["identifier"] != hostID || kv["authtag"] != "kXjlTr2l" {
		t.Fatalf("unexpected pairable-host TXT records: %+v", kv)
	}
	if kv["model"] != pairableHostModel || kv["flags"] != "1" || kv["ver"] != "26" || kv["minver"] != "17" {
		t.Fatalf("unexpected protocol TXT fields: %+v", kv)
	}

	pkt, err := buildPairableHostAnnouncementPacket(hostID, "ipavault-pc.local.", 55123, net.IPv4(192, 168, 1, 10), txt, 120)
	if err != nil {
		t.Fatalf("buildPairableHostAnnouncementPacket: %v", err)
	}
	var msg dns.Msg
	if err := msg.Unpack(pkt); err != nil {
		t.Fatalf("unpack announcement packet: %v", err)
	}
	if !msg.Response || len(msg.Answer) != 1 || len(msg.Extra) != 3 {
		t.Fatalf("unexpected announcement DNS message: answer=%d extra=%d", len(msg.Answer), len(msg.Extra))
	}
}

func TestRPPairingResponder_PairSetup(t *testing.T) {
	hostID, hostPub, hostPriv, err := generateWirelessHostIdentity("ipaVault-UnitTest")
	if err != nil {
		t.Fatalf("generateWirelessHostIdentity: %v", err)
	}
	hostAltIRK := []byte{10, 20, 30, 40, 50, 60, 70, 80, 90, 100, 110, 120, 130, 140, 150, 160}
	const testPIN = "745856"

	devConn, hostConn := net.Pipe()
	defer devConn.Close()
	defer hostConn.Close()

	deviceErrCh := make(chan error, 1)
	go func() {
		defer close(deviceErrCh)
		// 1. iOS 27 device sends handshake request (originatedBy: "host")
		writeMockRPFrame(t, devConn, map[string]any{
			"message": map[string]any{
				"plain": map[string]any{
					"_0": map[string]any{
						"request": map[string]any{
							"_0": map[string]any{
								"handshake": map[string]any{
									"_0": map[string]any{
										"hostOptions":         map[string]any{"attemptPairVerify": false},
										"wireProtocolVersion": 26,
									},
								},
							},
						},
					},
				},
			},
			"originatedBy":   "host",
			"sequenceNumber": 0,
		})

		hsResp := readMockRPFrame(t, devConn)
		if hsResp["originatedBy"] != "device" {
			deviceErrCh <- errors.New("expected responder originatedBy=device")
			return
		}
		if opts, ok := nestedMap(hsResp, "message", "plain", "_0", "response", "_1", "handshake", "_0", "deviceOptions"); !ok || opts["allowsPairSetup"] != true {
			deviceErrCh <- errors.New("responder handshake missing allowsPairSetup=true")
			return
		}

		// 2. Device sends Pair-Setup M1
		var m1 wirelessTLVBuffer
		m1.writeByte(tlvMethod, 0x00)
		m1.writeByte(tlvState, pairStateM1)
		writeMockRPFrame(t, devConn, map[string]any{
			"message": map[string]any{
				"plain": map[string]any{
					"_0": map[string]any{
						"event": map[string]any{
							"_0": map[string]any{
								"pairingData": map[string]any{
									"_0": map[string]any{
										"data":            base64.StdEncoding.EncodeToString(m1.bytes()),
										"kind":            "setupManualPairing",
										"startNewSession": true,
									},
								},
							},
						},
					},
				},
			},
			"originatedBy":   "host",
			"sequenceNumber": 1,
		})

		// 3. Receive M2 (salt + B) from responder
		m2Env := readMockRPFrame(t, devConn)
		m2PD, _ := nestedMap(m2Env, "message", "plain", "_0", "event", "_0", "pairingData", "_0")
		m2Raw, _ := base64.StdEncoding.DecodeString(m2PD["data"].(string))
		salt, _ := readTLVCoalesced(m2Raw, tlvSalt)
		bPub, _ := readTLVCoalesced(m2Raw, tlvPublicKey)
		if len(salt) != 16 || len(bPub) != 384 {
			deviceErrCh <- errors.New("invalid SRP salt or B length in M2")
			return
		}

		aPub, clientProof, sessionKey, verifyServer, err := newWirelessSRPSession(salt, bPub, testPIN)
		if err != nil {
			deviceErrCh <- err
			return
		}

		// 4. Send M3 (A + proof)
		var m3 wirelessTLVBuffer
		m3.writeByte(tlvState, pairStateM3)
		m3.writeData(tlvPublicKey, aPub)
		m3.writeData(tlvProof, clientProof)
		writeMockRPFrame(t, devConn, map[string]any{
			"message": map[string]any{
				"plain": map[string]any{
					"_0": map[string]any{
						"event": map[string]any{
							"_0": map[string]any{
								"pairingData": map[string]any{
									"_0": map[string]any{"data": base64.StdEncoding.EncodeToString(m3.bytes())},
								},
							},
						},
					},
				},
			},
			"originatedBy":   "host",
			"sequenceNumber": 2,
		})

		// 5. Receive M4 (server proof) and verify
		m4Env := readMockRPFrame(t, devConn)
		m4PD, _ := nestedMap(m4Env, "message", "plain", "_0", "event", "_0", "pairingData", "_0")
		m4Raw, _ := base64.StdEncoding.DecodeString(m4PD["data"].(string))
		srvProof, _ := readTLVCoalesced(m4Raw, tlvProof)
		if !verifyServer(srvProof) {
			deviceErrCh <- errors.New("responder SRP server proof mismatch")
			return
		}

		// 6. Encrypt & send M5 (device OPACK PeerInfo)
		setupKey := make([]byte, 32)
		_, _ = io.ReadFull(hkdf.New(sha512.New, sessionKey, []byte("Pair-Setup-Encrypt-Salt"), []byte("Pair-Setup-Encrypt-Info")), setupKey)
		setupCipher, _ := chacha20poly1305.New(setupKey)

		devOPACK, _ := opack.Encode(map[string]any{
			"accountID":          "APPLE-IOS27-ACC",
			"altIRK":             []byte{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16},
			"model":              "iPhone18,2",
			"name":               "Anira iOS 27.3.1",
			"remotepairing_udid": "00008150-000551081E00201C",
		})
		var plainM5 wirelessTLVBuffer
		plainM5.writeData(tlvInfo, devOPACK)

		nonce := make([]byte, 12)
		copy(nonce[4:], "PS-Msg05")
		encM5 := setupCipher.Seal(nil, nonce, plainM5.bytes(), nil)

		var m5 wirelessTLVBuffer
		m5.writeByte(tlvState, pairStateM5)
		m5.writeData(tlvEncryptedData, encM5)
		writeMockRPFrame(t, devConn, map[string]any{
			"message": map[string]any{
				"plain": map[string]any{
					"_0": map[string]any{
						"event": map[string]any{
							"_0": map[string]any{
								"pairingData": map[string]any{
									"_0": map[string]any{"data": base64.StdEncoding.EncodeToString(m5.bytes())},
								},
							},
						},
					},
				},
			},
			"originatedBy":   "host",
			"sequenceNumber": 3,
		})

		// 7. Receive M6 and verify responder's Accessory Ed25519 signature
		m6Env := readMockRPFrame(t, devConn)
		m6PD, _ := nestedMap(m6Env, "message", "plain", "_0", "event", "_0", "pairingData", "_0")
		m6Raw, _ := base64.StdEncoding.DecodeString(m6PD["data"].(string))
		encM6, _ := readTLVCoalesced(m6Raw, tlvEncryptedData)

		copy(nonce[4:], "PS-Msg06")
		plainM6, err := setupCipher.Open(nil, nonce, encM6, nil)
		if err != nil {
			deviceErrCh <- err
			return
		}
		gotHostID, _ := readTLVCoalesced(plainM6, tlvIdentifier)
		gotHostPub, _ := readTLVCoalesced(plainM6, tlvPublicKey)
		gotHostSig, _ := readTLVCoalesced(plainM6, tlvSignature)

		accX := make([]byte, 32)
		_, _ = io.ReadFull(hkdf.New(sha512.New, sessionKey, []byte("Pair-Setup-Accessory-Sign-Salt"), []byte("Pair-Setup-Accessory-Sign-Info")), accX)
		var signBuf bytes.Buffer
		signBuf.Write(accX)
		signBuf.Write(gotHostID)
		signBuf.Write(gotHostPub)
		if string(gotHostID) != hostID || !bytes.Equal(gotHostPub, hostPub) || !ed25519.Verify(hostPub, signBuf.Bytes(), gotHostSig) {
			deviceErrCh <- errors.New("M6 accessory Ed25519 signature verification failed")
			return
		}
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	resp := newRPPairingResponder(hostConn, "ipaVault-UnitTest", hostAltIRK)
	resp.testPIN = testPIN

	if err := resp.handshake(ctx); err != nil {
		t.Fatalf("responder handshake failed: %v", err)
	}
	var shownPIN string
	var verifyingCalled bool
	info, err := resp.acceptPairSetup(
		ctx,
		hostID,
		hostPub,
		hostPriv,
		func(pin string) { shownPIN = pin },
		func() { verifyingCalled = true },
	)
	if err != nil {
		t.Fatalf("responder acceptPairSetup failed: %v", err)
	}
	if dErr := <-deviceErrCh; dErr != nil {
		t.Fatalf("mock iOS 27 device error: %v", dErr)
	}
	if shownPIN != testPIN || !verifyingCalled {
		t.Fatalf("unexpected callbacks: shownPIN=%q verifyingCalled=%v", shownPIN, verifyingCalled)
	}
	if info.UDID != "00008150-000551081E00201C" || info.Name != "Anira iOS 27.3.1" || info.Model != "iPhone18,2" {
		t.Fatalf("unexpected paired peer info: %+v", info)
	}
}

func TestParseWirelessRSDHandshake_ExtractsOSVersionAndModel(t *testing.T) {
	msg := map[string]any{
		"MessageType": "Handshake",
		"Properties": map[string]any{
			"UniqueDeviceID":                    "00008150-000551081E00201C",
			"OSVersion":                         "27.3.1",
			"HumanReadableProductVersionString": "27.3.1",
			"ProductType":                       "iPhone18,2",
			"DeviceClass":                       "iPhone",
		},
		"Services": map[string]any{
			"com.apple.afc.shim.remote":                       map[string]any{"Port": "58403"},
			"com.apple.mobile.installation_proxy.shim.remote": map[string]any{"Port": "58408"},
		},
	}

	resp, info, err := parseWirelessRSDHandshake(msg)
	if err != nil {
		t.Fatalf("parseWirelessRSDHandshake failed: %v", err)
	}
	if resp.Udid != "00008150-000551081E00201C" || info.OSVersion != "27.3.1" || info.Model != "iPhone18,2" || info.DeviceClass != "iPhone" {
		t.Fatalf("unexpected parsed RSD metadata: resp=%+v info=%+v", resp, info)
	}
	if resp.GetPort("com.apple.afc.shim.remote") != 58403 || resp.GetPort("com.apple.mobile.installation_proxy.shim.remote") != 58408 {
		t.Fatalf("unexpected parsed RSD services: %+v", resp.Services)
	}

	// Fallback to HumanReadableProductVersionString when OSVersion is absent
	msgFallback := map[string]any{
		"MessageType": "Handshake",
		"Properties": map[string]any{
			"UniqueDeviceID":                    "00008132-001211363E85001C",
			"HumanReadableProductVersionString": "27.4",
			"ProductType":                       "iPad16,3",
		},
		"Services": map[string]any{},
	}
	_, infoFallback, err := parseWirelessRSDHandshake(msgFallback)
	if err != nil {
		t.Fatalf("fallback parse failed: %v", err)
	}
	if infoFallback.OSVersion != "27.4" || infoFallback.Model != "iPad16,3" || infoFallback.DeviceClass != "iPad" {
		t.Fatalf("unexpected fallback metadata: %+v", infoFallback)
	}
}

func TestProbeWirelessDeviceMetadata_LogsFailure(t *testing.T) {
	withTempWirelessPairingsDir(t)

	app := NewApp()
	ok := app.probeWirelessDeviceMetadata(context.Background(), "00008150-000551081E00201C")
	if ok {
		t.Fatalf("expected probe to fail when no pairing record exists")
	}
	logs := app.ListLogs()
	foundWarn := false
	for _, entry := range logs {
		if entry.Level == "warn" && entry.Category == "install" && strings.Contains(entry.Message, "metadata probe failed") {
			foundWarn = true
			if strings.Contains(entry.Detail, "00008150-000551081E00201C") {
				t.Fatalf("expected UDID in probe failure log to be redacted, got: %q", entry.Detail)
			}
			break
		}
	}
	if !foundWarn {
		t.Fatalf("expected warn log on probeWirelessDeviceMetadata failure, got logs: %+v", logs)
	}
}

func TestEncodeDNSTXTRecord(t *testing.T) {
	wire, err := encodeDNSTXTRecord([]string{"name=ipaVault", "ver=26"})
	if err != nil {
		t.Fatalf("encodeDNSTXTRecord failed: %v", err)
	}
	want := append([]byte{13}, []byte("name=ipaVault")...)
	want = append(want, 6)
	want = append(want, []byte("ver=26")...)
	if !bytes.Equal(wire, want) {
		t.Fatalf("TXT wire mismatch: got %x, want %x", wire, want)
	}

	emptyWire, err := encodeDNSTXTRecord(nil)
	if err != nil || !bytes.Equal(emptyWire, []byte{0}) {
		t.Fatalf("expected single 0x00 byte for empty TXT, got %x (err=%v)", emptyWire, err)
	}

	if _, err := encodeDNSTXTRecord([]string{strings.Repeat("a", 256)}); err == nil {
		t.Fatal("expected error for TXT entry > 255 bytes")
	}
}

func TestFilterPreferredWirelessInterfaces(t *testing.T) {
	all := []wirelessInterfaceInfo{
		{iface: net.Interface{Name: "utun0"}, ipv4s: []string{"10.0.0.1"}},
		{iface: net.Interface{Name: "awdl0"}, ipv4s: []string{"169.254.1.2"}},
		{iface: net.Interface{Name: "bridge0"}, ipv4s: []string{"192.168.64.1"}},
		{iface: net.Interface{Name: "vmnet8"}, ipv4s: []string{"172.16.1.1"}},
		{iface: net.Interface{Name: "vEthernet (WSL)"}, ipv4s: []string{"172.25.0.1"}},
		{iface: net.Interface{Name: "en0"}, ipv4s: []string{"192.168.1.42"}},
	}
	got := filterPreferredWirelessInterfaces(all)
	if len(got) != 1 || got[0].iface.Name != "en0" {
		t.Fatalf("expected only physical interface en0, got %+v", got)
	}

	// Fallback when only virtual interfaces are present
	onlyVirtual := all[:2]
	fallback := filterPreferredWirelessInterfaces(onlyVirtual)
	if len(fallback) != 2 {
		t.Fatalf("expected fallback to keep all %d virtual interfaces, got %d", len(onlyVirtual), len(fallback))
	}
}

func TestStartPairableHostAdvertiser_PropagatesFailure(t *testing.T) {
	orig := pairableHostAdvertiserStarter
	t.Cleanup(func() { pairableHostAdvertiserStarter = orig })

	pairableHostAdvertiserStarter = func(
		_ context.Context,
		_, _ string,
		_ int,
		_ []wirelessInterfaceInfo,
		_ []string,
	) (*pairableHostAdvertiser, error) {
		return nil, errors.New("simulated bonjour register failure")
	}

	_, err := startPairableHostAdvertiser(context.Background(), "ipaVault-Test", "HOST-UUID", make([]byte, 16), 54321)
	if err == nil || !strings.Contains(err.Error(), "simulated bonjour register failure") {
		t.Fatalf("expected advertiser error to propagate, got: %v", err)
	}
}
