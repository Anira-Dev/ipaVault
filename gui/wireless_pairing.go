package main

import (
	"bytes"
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"crypto/sha512"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/danielpaulus/go-ios/ios/opack"
	"github.com/google/uuid"
	"github.com/tadglines/go-pkgs/crypto/srp"
	"golang.org/x/crypto/chacha20poly1305"
	"golang.org/x/crypto/ed25519"
	"golang.org/x/crypto/hkdf"
)

const (
	rpPairingMagic          = "RPPairing"
	rpWireProtocolVersion   = 19
	wirelessPairSessionTTL  = 3 * time.Minute
	wirelessMaxFrameBytes   = 65535
	wirelessPairingDirName  = "wireless-pairings"
	wirelessEventPairState  = "wireless:pairing-state"
	wirelessDefaultHostName = "ipaVault"
)

// WirelessPairEventDTO is emitted via Wails event "wireless:pairing-state"
// throughout an asynchronous wireless pairing lifecycle.
type WirelessPairEventDTO struct {
	SessionID string `json:"sessionId"`
	DeviceID  string `json:"deviceId"`
	State     string `json:"state"` // "connecting" | "advertising" | "awaiting_pin" | "display_pin" | "awaiting_trust" | "verifying" | "paired" | "failed" | "cancelled"
	Message   string `json:"message,omitempty"`
	Error     string `json:"error,omitempty"`
	UDID      string `json:"udid,omitempty"`
	Pin       string `json:"pin,omitempty"`
	HostName  string `json:"hostName,omitempty"`
}

// wirelessPairingRecord is persisted with 0600 permissions under
// <appConfigDir>/wireless-pairings/<udid>.json and is strictly excluded from
// configuration backups in gui/backup.go.
type wirelessPairingRecord struct {
	UDID            string `json:"udid"`
	Name            string `json:"name"`
	Model           string `json:"model,omitempty"`
	DeviceClass     string `json:"deviceClass,omitempty"`
	OSVersion       string `json:"osVersion,omitempty"`
	HostID          string `json:"hostId"`
	HostName        string `json:"hostName,omitempty"`
	HostAltIRK      string `json:"hostAltIrk,omitempty"`
	PrivateKey      string `json:"privateKey"` // base64(32-byte Ed25519 seed)
	PublicKey       string `json:"publicKey"`  // base64(32-byte Ed25519 public key)
	AltIRK          string `json:"altIrk,omitempty"`
	AccountID       string `json:"accountId,omitempty"`
	LastServiceID   string `json:"lastServiceId,omitempty"`
	LastHost        string `json:"lastHost,omitempty"`
	LastPort        int    `json:"lastPort,omitempty"`
	PairedAt        string `json:"pairedAt"`
	LastConnectedAt string `json:"lastConnectedAt,omitempty"`
}

func (r *wirelessPairingRecord) ed25519PrivateKey() (ed25519.PrivateKey, error) {
	seed, err := base64.StdEncoding.DecodeString(strings.TrimSpace(r.PrivateKey))
	if err != nil || len(seed) != ed25519.SeedSize {
		return nil, errors.New("corrupted wireless pairing private key")
	}
	return ed25519.NewKeyFromSeed(seed), nil
}

func (r *wirelessPairingRecord) ed25519PublicKey() (ed25519.PublicKey, error) {
	pub, err := base64.StdEncoding.DecodeString(strings.TrimSpace(r.PublicKey))
	if err != nil || len(pub) != ed25519.PublicKeySize {
		return nil, errors.New("corrupted wireless pairing public key")
	}
	return ed25519.PublicKey(pub), nil
}

func (r *wirelessPairingRecord) altIRKBytes() ([]byte, error) {
	if strings.TrimSpace(r.AltIRK) == "" {
		return nil, nil
	}
	return base64.StdEncoding.DecodeString(strings.TrimSpace(r.AltIRK))
}

func generateWirelessHostIdentity(hostName string) (hostID string, pub ed25519.PublicKey, priv ed25519.PrivateKey, err error) {
	pub, priv, err = ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return "", nil, nil, err
	}
	if strings.TrimSpace(hostName) == "" {
		hostName = wirelessHostDisplayName()
	}
	hostID = strings.ToUpper(uuid.NewString())
	return hostID, pub, priv, nil
}

func wirelessHostDisplayName() string {
	if h, err := os.Hostname(); err == nil && strings.TrimSpace(h) != "" {
		return strings.TrimSpace(h)
	}
	return wirelessDefaultHostName
}

// ---------- Persistence (0600, strict UDID path validation) ----------

var wirelessPairingsDirFn = func() string {
	return filepath.Join(appConfigDir(), wirelessPairingDirName)
}

func wirelessPairingsDir() string {
	return wirelessPairingsDirFn()
}

func isSafeWirelessUDID(udid string) bool {
	u := strings.TrimSpace(udid)
	if len(u) < 8 || len(u) > 64 {
		return false
	}
	for i := 0; i < len(u); i++ {
		c := u[i]
		ok := (c >= '0' && c <= '9') || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c == '-' || c == '_'
		if !ok {
			return false
		}
	}
	return true
}

func wirelessPairingFilePath(udid string) (string, error) {
	u := strings.TrimSpace(udid)
	if !isSafeWirelessUDID(u) {
		return "", errors.New("invalid wireless device UDID")
	}
	dir := wirelessPairingsDir()
	target := filepath.Join(dir, u+".json")
	if !isPathWithinDir(dir, target) {
		return "", errors.New("invalid wireless pairing path")
	}
	return target, nil
}

func saveWirelessPairing(rec wirelessPairingRecord) error {
	target, err := wirelessPairingFilePath(rec.UDID)
	if err != nil {
		return err
	}
	dir := filepath.Dir(target)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create wireless-pairings directory: %w", err)
	}
	raw, err := json.MarshalIndent(rec, "", "  ")
	if err != nil {
		return fmt.Errorf("encode wireless pairing record: %w", err)
	}
	tmp, err := os.CreateTemp(dir, ".pair-*.tmp")
	if err != nil {
		return fmt.Errorf("create temporary pairing file: %w", err)
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)

	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("set pairing file permissions: %w", err)
	}
	if _, err := tmp.Write(raw); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write pairing file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close pairing file: %w", err)
	}
	if err := os.Rename(tmpPath, target); err != nil {
		_ = os.Remove(target)
		if err2 := os.Rename(tmpPath, target); err2 != nil {
			return fmt.Errorf("install pairing file: %w", err2)
		}
	}
	_ = os.Chmod(target, 0o600)
	return nil
}

func hasWirelessPairing(udid string) bool {
	target, err := wirelessPairingFilePath(udid)
	if err != nil {
		return false
	}
	info, err := os.Stat(target)
	return err == nil && !info.IsDir()
}

func loadWirelessPairing(udid string) (wirelessPairingRecord, error) {
	target, err := wirelessPairingFilePath(udid)
	if err != nil {
		return wirelessPairingRecord{}, err
	}
	raw, err := os.ReadFile(target)
	if err != nil {
		return wirelessPairingRecord{}, err
	}
	var rec wirelessPairingRecord
	if err := json.Unmarshal(raw, &rec); err != nil {
		return wirelessPairingRecord{}, fmt.Errorf("parse wireless pairing record: %w", err)
	}
	if rec.UDID == "" {
		rec.UDID = strings.TrimSpace(udid)
	}
	return rec, nil
}

func loadAllWirelessPairings() []wirelessPairingRecord {
	entries, err := os.ReadDir(wirelessPairingsDir())
	if err != nil {
		return nil
	}
	out := make([]wirelessPairingRecord, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(strings.ToLower(entry.Name()), ".json") {
			continue
		}
		udid := strings.TrimSuffix(entry.Name(), filepath.Ext(entry.Name()))
		if !isSafeWirelessUDID(udid) {
			continue
		}
		if rec, err := loadWirelessPairing(udid); err == nil && rec.UDID != "" {
			out = append(out, rec)
		}
	}
	return out
}

func deleteWirelessPairingFile(udid string) error {
	target, err := wirelessPairingFilePath(udid)
	if err != nil {
		return err
	}
	if err := os.Remove(target); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func resetAllWirelessPairingFiles() error {
	dir := wirelessPairingsDir()
	entries, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(strings.ToLower(entry.Name()), ".json") {
			continue
		}
		p := filepath.Join(dir, entry.Name())
		if isPathWithinDir(dir, p) {
			_ = os.Remove(p)
		}
	}
	return nil
}

// ---------- TLV8 & OPACK Helpers ----------

const (
	tlvMethod        byte = 0x00
	tlvIdentifier    byte = 0x01
	tlvSalt          byte = 0x02
	tlvPublicKey     byte = 0x03
	tlvProof         byte = 0x04
	tlvEncryptedData byte = 0x05
	tlvState         byte = 0x06
	tlvError         byte = 0x07
	tlvSignature     byte = 0x0A
	tlvInfo          byte = 0x11

	pairStateM1 byte = 0x01
	pairStateM3 byte = 0x03
	pairStateM5 byte = 0x05
)

type wirelessTLVBuffer struct {
	buf bytes.Buffer
}

func (b *wirelessTLVBuffer) writeData(tag byte, data []byte) {
	if len(data) == 0 {
		b.buf.WriteByte(tag)
		b.buf.WriteByte(0)
		return
	}
	for len(data) > 0 {
		n := len(data)
		if n > math.MaxUint8 {
			n = math.MaxUint8
		}
		b.buf.WriteByte(tag)
		b.buf.WriteByte(byte(n))
		b.buf.Write(data[:n])
		data = data[n:]
	}
}

func (b *wirelessTLVBuffer) writeByte(tag, val byte) {
	b.buf.WriteByte(tag)
	b.buf.WriteByte(1)
	b.buf.WriteByte(val)
}

func (b *wirelessTLVBuffer) bytes() []byte {
	return b.buf.Bytes()
}

func readTLVCoalesced(raw []byte, wantTag byte) ([]byte, error) {
	var out bytes.Buffer
	i := 0
	for i < len(raw) {
		if i+2 > len(raw) {
			return nil, errors.New("truncated TLV8 header")
		}
		tag := raw[i]
		n := int(raw[i+1])
		i += 2
		if i+n > len(raw) {
			return nil, fmt.Errorf("truncated TLV8 payload for tag 0x%02x", tag)
		}
		if tag == wantTag {
			out.Write(raw[i : i+n])
		}
		i += n
	}
	return out.Bytes(), nil
}

func wirelessTLVErrorText(code byte) string {
	switch code {
	case 0x01:
		return "unknown pairing error"
	case 0x02:
		return "authentication failed (wrong PIN or invalid signature)"
	case 0x03:
		return "device requested backoff before retrying pairing"
	case 0x04:
		return "pairing record not recognized by device"
	case 0x05:
		return "device reached maximum paired hosts"
	case 0x06:
		return "maximum pairing attempts reached on device"
	default:
		return fmt.Sprintf("device pairing error code 0x%02x", code)
	}
}

// decodeOPACK decodes Apple's compact OPACK binary format (including scalar
// back-references 0xA0..0xC4 emitted by real iOS/iPadOS devices).
func decodeOPACK(data []byte) (any, error) {
	offset := 0
	var objects []any
	val, err := decodeOPACKValue(data, &offset, &objects)
	if err != nil {
		return nil, err
	}
	if offset != len(data) {
		return nil, fmt.Errorf("unexpected %d trailing bytes in OPACK payload", len(data)-offset)
	}
	return val, nil
}

func opackRemember(objects *[]any, v any) any {
	for _, existing := range *objects {
		if opackScalarEqual(existing, v) {
			return v
		}
	}
	*objects = append(*objects, v)
	return v
}

func opackScalarEqual(a, b any) bool {
	switch av := a.(type) {
	case string:
		bv, ok := b.(string)
		return ok && av == bv
	case []byte:
		bv, ok := b.([]byte)
		return ok && bytes.Equal(av, bv)
	case uint64:
		bv, ok := b.(uint64)
		return ok && av == bv
	case float64:
		bv, ok := b.(float64)
		return ok && av == bv
	case bool:
		bv, ok := b.(bool)
		return ok && av == bv
	default:
		return false
	}
}

func decodeOPACKValue(data []byte, offset *int, objects *[]any) (any, error) {
	if *offset >= len(data) {
		return nil, errors.New("unexpected EOF in OPACK stream")
	}
	tag := data[*offset]
	*offset++

	readExact := func(n int) ([]byte, error) {
		if *offset+n > len(data) {
			return nil, fmt.Errorf("unexpected EOF reading %d OPACK bytes", n)
		}
		b := data[*offset : *offset+n]
		*offset += n
		return b, nil
	}
	readLen := func(inlineBase, u8Tag, u16Tag, u32Tag, u64Tag byte) (int, error) {
		switch {
		case tag >= inlineBase && tag < u8Tag:
			return int(tag - inlineBase), nil
		case tag == u8Tag:
			b, err := readExact(1)
			if err != nil {
				return 0, err
			}
			return int(b[0]), nil
		case tag == u16Tag:
			b, err := readExact(2)
			if err != nil {
				return 0, err
			}
			return int(binary.LittleEndian.Uint16(b)), nil
		case tag == u32Tag:
			b, err := readExact(4)
			if err != nil {
				return 0, err
			}
			return int(binary.LittleEndian.Uint32(b)), nil
		case tag == u64Tag:
			b, err := readExact(8)
			if err != nil {
				return 0, err
			}
			u := binary.LittleEndian.Uint64(b)
			if u > uint64(len(data)) {
				return 0, errors.New("OPACK length exceeds payload")
			}
			return int(u), nil
		default:
			return 0, fmt.Errorf("unsupported OPACK length tag 0x%02x", tag)
		}
	}

	switch {
	case tag == 0x01:
		return true, nil
	case tag == 0x02:
		return false, nil
	case tag == 0x04:
		return nil, nil
	case tag >= 0x08 && tag <= 0x2F:
		return uint64(tag - 0x08), nil
	case tag == 0x30:
		b, err := readExact(1)
		if err != nil {
			return nil, err
		}
		return opackRemember(objects, uint64(b[0])), nil
	case tag == 0x31:
		b, err := readExact(2)
		if err != nil {
			return nil, err
		}
		return opackRemember(objects, uint64(binary.LittleEndian.Uint16(b))), nil
	case tag == 0x32:
		b, err := readExact(4)
		if err != nil {
			return nil, err
		}
		return opackRemember(objects, uint64(binary.LittleEndian.Uint32(b))), nil
	case tag == 0x33:
		b, err := readExact(8)
		if err != nil {
			return nil, err
		}
		return opackRemember(objects, binary.LittleEndian.Uint64(b)), nil
	case tag == 0x35:
		b, err := readExact(4)
		if err != nil {
			return nil, err
		}
		return opackRemember(objects, float64(math.Float32frombits(binary.BigEndian.Uint32(b)))), nil
	case tag == 0x36:
		b, err := readExact(8)
		if err != nil {
			return nil, err
		}
		return opackRemember(objects, math.Float64frombits(binary.BigEndian.Uint64(b))), nil
	case tag >= 0x40 && tag <= 0x64:
		n, err := readLen(0x40, 0x61, 0x62, 0x63, 0x64)
		if err != nil {
			return nil, err
		}
		b, err := readExact(n)
		if err != nil {
			return nil, err
		}
		return opackRemember(objects, string(b)), nil
	case tag >= 0x70 && tag <= 0x94:
		n, err := readLen(0x70, 0x91, 0x92, 0x93, 0x94)
		if err != nil {
			return nil, err
		}
		b, err := readExact(n)
		if err != nil {
			return nil, err
		}
		cp := append([]byte(nil), b...)
		return opackRemember(objects, cp), nil
	case tag >= 0xA0 && tag <= 0xC0:
		idx := int(tag - 0xA0)
		if idx >= len(*objects) {
			return nil, fmt.Errorf("OPACK back-reference %d out of range (%d objects)", idx, len(*objects))
		}
		return (*objects)[idx], nil
	case tag >= 0xC1 && tag <= 0xC4:
		var idx uint64
		switch tag {
		case 0xC1:
			b, err := readExact(1)
			if err != nil {
				return nil, err
			}
			idx = uint64(b[0])
		case 0xC2:
			b, err := readExact(2)
			if err != nil {
				return nil, err
			}
			idx = uint64(binary.LittleEndian.Uint16(b))
		case 0xC3:
			b, err := readExact(4)
			if err != nil {
				return nil, err
			}
			idx = uint64(binary.LittleEndian.Uint32(b))
		case 0xC4:
			b, err := readExact(8)
			if err != nil {
				return nil, err
			}
			idx = binary.LittleEndian.Uint64(b)
		}
		if idx >= uint64(len(*objects)) {
			return nil, fmt.Errorf("OPACK back-reference %d out of range (%d objects)", idx, len(*objects))
		}
		return (*objects)[idx], nil
	case tag >= 0xD0 && tag <= 0xDF:
		arr := make([]any, 0)
		if tag == 0xDF {
			for *offset < len(data) && data[*offset] != 0x03 {
				v, err := decodeOPACKValue(data, offset, objects)
				if err != nil {
					return nil, err
				}
				arr = append(arr, v)
			}
			if *offset >= len(data) || data[*offset] != 0x03 {
				return nil, errors.New("unterminated OPACK array")
			}
			*offset++
		} else {
			count := int(tag - 0xD0)
			for i := 0; i < count; i++ {
				v, err := decodeOPACKValue(data, offset, objects)
				if err != nil {
					return nil, err
				}
				arr = append(arr, v)
			}
		}
		return arr, nil
	case tag >= 0xE0 && tag <= 0xEF:
		dict := make(map[string]any)
		readEntry := func() error {
			kRaw, err := decodeOPACKValue(data, offset, objects)
			if err != nil {
				return err
			}
			k, ok := kRaw.(string)
			if !ok {
				return fmt.Errorf("OPACK dictionary key is %T, want string", kRaw)
			}
			v, err := decodeOPACKValue(data, offset, objects)
			if err != nil {
				return err
			}
			dict[k] = v
			return nil
		}
		if tag == 0xEF {
			for *offset < len(data) && data[*offset] != 0x03 {
				if err := readEntry(); err != nil {
					return nil, err
				}
			}
			if *offset >= len(data) || data[*offset] != 0x03 {
				return nil, errors.New("unterminated OPACK dictionary")
			}
			*offset++
		} else {
			count := int(tag - 0xE0)
			for i := 0; i < count; i++ {
				if err := readEntry(); err != nil {
					return nil, err
				}
			}
		}
		return dict, nil
	default:
		return nil, fmt.Errorf("unsupported OPACK tag 0x%02x", tag)
	}
}

type wirelessPeerDeviceInfo struct {
	AccountID string
	AltIRK    []byte
	Model     string
	Name      string
	UDID      string
}

func parseWirelessPeerInfoFromTLV(tlvBytes []byte) (wirelessPeerDeviceInfo, error) {
	if errData, err := readTLVCoalesced(tlvBytes, tlvError); err == nil && len(errData) > 0 {
		return wirelessPeerDeviceInfo{}, errors.New(wirelessTLVErrorText(errData[0]))
	}
	infoBytes, err := readTLVCoalesced(tlvBytes, tlvInfo)
	if err != nil || len(infoBytes) == 0 {
		return wirelessPeerDeviceInfo{}, errors.New("missing peer device info in pairing response")
	}
	decoded, err := decodeOPACK(infoBytes)
	if err != nil {
		return wirelessPeerDeviceInfo{}, fmt.Errorf("decode peer device OPACK info: %w", err)
	}
	dict, ok := decoded.(map[string]any)
	if !ok {
		return wirelessPeerDeviceInfo{}, errors.New("peer device OPACK info is not a dictionary")
	}
	strField := func(k string) string {
		s, _ := dict[k].(string)
		return strings.TrimSpace(s)
	}
	altIRK, _ := dict["altIRK"].([]byte)
	return wirelessPeerDeviceInfo{
		AccountID: strField("accountID"),
		AltIRK:    altIRK,
		Model:     strField("model"),
		Name:      strField("name"),
		UDID:      strField("remotepairing_udid"),
	}, nil
}

// ---------- RPPairing Wire Client (_remotepairing._tcp) ----------

var errWirelessPairVerifyFailed = errors.New("wireless pair-verify failed")

type rpPairingClient struct {
	conn         net.Conn
	sendingHost  string
	seq          int
	encSeq       uint64
	sharedSecret []byte
	clientCipher interface {
		Seal(dst, nonce, plaintext, additionalData []byte) []byte
	}
	serverCipher interface {
		Open(dst, nonce, ciphertext, additionalData []byte) ([]byte, error)
	}
}

func newRPPairingClient(conn net.Conn, sendingHost string) *rpPairingClient {
	if strings.TrimSpace(sendingHost) == "" {
		sendingHost = wirelessHostDisplayName()
	}
	return &rpPairingClient{
		conn:        conn,
		sendingHost: sendingHost,
	}
}

func (c *rpPairingClient) Close() error {
	if c.conn != nil {
		return c.conn.Close()
	}
	return nil
}

func (c *rpPairingClient) writeFrame(envelope map[string]any) error {
	payload, err := json.Marshal(envelope)
	if err != nil {
		return err
	}
	if len(payload) > wirelessMaxFrameBytes {
		return fmt.Errorf("RPPairing frame too large (%d bytes)", len(payload))
	}
	frame := make([]byte, len(rpPairingMagic)+2+len(payload))
	copy(frame, rpPairingMagic)
	binary.BigEndian.PutUint16(frame[len(rpPairingMagic):len(rpPairingMagic)+2], uint16(len(payload)))
	copy(frame[len(rpPairingMagic)+2:], payload)
	_, err = c.conn.Write(frame)
	return err
}

func (c *rpPairingClient) sendPlain(payload map[string]any) error {
	env := map[string]any{
		"message": map[string]any{
			"plain": map[string]any{
				"_0": payload,
			},
		},
		"originatedBy":   "host",
		"sequenceNumber": c.seq,
	}
	c.seq++
	return c.writeFrame(env)
}

func (c *rpPairingClient) sendEncrypted(ciphertext []byte) error {
	env := map[string]any{
		"message": map[string]any{
			"streamEncrypted": map[string]any{
				"_0": base64.StdEncoding.EncodeToString(ciphertext),
			},
		},
		"originatedBy":   "host",
		"sequenceNumber": c.seq,
	}
	c.seq++
	return c.writeFrame(env)
}

func (c *rpPairingClient) readEnvelope(ctx context.Context) (map[string]any, error) {
	if deadline, ok := ctx.Deadline(); ok {
		_ = c.conn.SetReadDeadline(deadline)
	} else {
		_ = c.conn.SetReadDeadline(time.Now().Add(90 * time.Second))
	}
	defer func() { _ = c.conn.SetReadDeadline(time.Time{}) }()

	magic := make([]byte, len(rpPairingMagic))
	if _, err := io.ReadFull(c.conn, magic); err != nil {
		return nil, err
	}
	if string(magic) != rpPairingMagic {
		return nil, fmt.Errorf("unexpected RPPairing magic header %q", string(magic))
	}
	var lenBuf [2]byte
	if _, err := io.ReadFull(c.conn, lenBuf[:]); err != nil {
		return nil, err
	}
	pktLen := int(binary.BigEndian.Uint16(lenBuf[:]))
	body := make([]byte, pktLen)
	if _, err := io.ReadFull(c.conn, body); err != nil {
		return nil, err
	}
	var parsed map[string]any
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, fmt.Errorf("decode RPPairing JSON: %w", err)
	}
	return parsed, nil
}

func (c *rpPairingClient) readPlain(ctx context.Context) (map[string]any, error) {
	env, err := c.readEnvelope(ctx)
	if err != nil {
		return nil, err
	}
	if plain, ok := nestedMap(env, "message", "plain", "_0"); ok {
		return plain, nil
	}
	return env, nil
}

func (c *rpPairingClient) sendPairingData(data []byte, kind string, startNew bool, includeHost bool) error {
	inner := map[string]any{
		"data":            base64.StdEncoding.EncodeToString(data),
		"kind":            kind,
		"startNewSession": startNew,
	}
	if includeHost {
		inner["sendingHost"] = c.sendingHost
	}
	return c.sendPlain(map[string]any{
		"event": map[string]any{
			"_0": map[string]any{
				"pairingData": map[string]any{
					"_0": inner,
				},
			},
		},
	})
}

func (c *rpPairingClient) readPairingEvent(ctx context.Context) (eventBody map[string]any, err error) {
	msg, err := c.readPlain(ctx)
	if err != nil {
		return nil, err
	}
	ev, ok := nestedMap(msg, "event", "_0")
	if !ok {
		return nil, errors.New("missing event._0 in RPPairing response")
	}
	if rej, ok := ev["pairingRejectedWithError"]; ok {
		return nil, fmt.Errorf("pairing rejected by device: %s", extractRejectionReason(rej))
	}
	return ev, nil
}

func extractPairingDataBytes(ev map[string]any) ([]byte, error) {
	pd, ok := nestedMap(ev, "pairingData", "_0")
	if !ok {
		return nil, errors.New("missing pairingData._0 in event")
	}
	b64, ok := pd["data"].(string)
	if !ok || b64 == "" {
		return nil, errors.New("missing base64 pairingData payload")
	}
	return base64.StdEncoding.DecodeString(b64)
}

func extractRejectionReason(raw any) string {
	if m, ok := raw.(map[string]any); ok {
		if ui, ok := nestedMap(m, "wrappedError", "userInfo"); ok {
			if desc, ok := ui["NSLocalizedDescription"].(string); ok && strings.TrimSpace(desc) != "" {
				return strings.TrimSpace(desc)
			}
		}
	}
	return "user declined or pairing not permitted"
}

func nestedMap(m map[string]any, keys ...string) (map[string]any, bool) {
	cur := m
	for _, k := range keys {
		if cur == nil {
			return nil, false
		}
		next, ok := cur[k].(map[string]any)
		if !ok {
			return nil, false
		}
		cur = next
	}
	return cur, true
}

func (c *rpPairingClient) deriveMainCiphers(secret []byte) error {
	clientKey := make([]byte, 32)
	if _, err := io.ReadFull(hkdf.New(sha512.New, secret, nil, []byte("ClientEncrypt-main")), clientKey); err != nil {
		return err
	}
	serverKey := make([]byte, 32)
	if _, err := io.ReadFull(hkdf.New(sha512.New, secret, nil, []byte("ServerEncrypt-main")), serverKey); err != nil {
		return err
	}
	cc, err := chacha20poly1305.New(clientKey)
	if err != nil {
		return err
	}
	sc, err := chacha20poly1305.New(serverKey)
	if err != nil {
		return err
	}
	c.clientCipher = cc
	c.serverCipher = sc
	c.encSeq = 0
	return nil
}

func (c *rpPairingClient) handshake(ctx context.Context) (allowsPairSetup bool, err error) {
	if err := c.sendPlain(map[string]any{
		"request": map[string]any{
			"_0": map[string]any{
				"handshake": map[string]any{
					"_0": map[string]any{
						"hostOptions": map[string]any{
							"attemptPairVerify": true,
						},
						"wireProtocolVersion": rpWireProtocolVersion,
					},
				},
			},
		},
	}); err != nil {
		return false, fmt.Errorf("send RPPairing handshake: %w", err)
	}
	resp, err := c.readPlain(ctx)
	if err != nil {
		return false, fmt.Errorf("read RPPairing handshake response: %w", err)
	}
	hs, ok := nestedMap(resp, "response", "_1", "handshake", "_0")
	if !ok {
		return false, errors.New("unexpected RPPairing handshake response")
	}
	allowsPairSetup = true
	if opts, ok := nestedMap(hs, "deviceOptions"); ok {
		if v, exists := opts["allowsPairSetup"].(bool); exists {
			allowsPairSetup = v
		}
	}
	return allowsPairSetup, nil
}

func (c *rpPairingClient) pairVerify(ctx context.Context, hostID string, priv ed25519.PrivateKey) error {
	ephemeralKey, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		return err
	}
	var m1 wirelessTLVBuffer
	m1.writeByte(tlvState, pairStateM1)
	m1.writeData(tlvPublicKey, ephemeralKey.PublicKey().Bytes())

	if err := c.sendPairingData(m1.bytes(), "verifyManualPairing", true, false); err != nil {
		return fmt.Errorf("send pair-verify M1: %w", err)
	}

	ev, err := c.readPairingEvent(ctx)
	if err != nil {
		return fmt.Errorf("read pair-verify M2: %w", err)
	}
	m2Bytes, err := extractPairingDataBytes(ev)
	if err != nil {
		return err
	}
	if errData, _ := readTLVCoalesced(m2Bytes, tlvError); len(errData) > 0 {
		_ = c.sendPairVerifyFailed()
		return fmt.Errorf("%w: %s", errWirelessPairVerifyFailed, wirelessTLVErrorText(errData[0]))
	}
	devPubBytes, err := readTLVCoalesced(m2Bytes, tlvPublicKey)
	if err != nil || len(devPubBytes) != 32 {
		_ = c.sendPairVerifyFailed()
		return fmt.Errorf("%w: missing device X25519 public key", errWirelessPairVerifyFailed)
	}
	devPub, err := ecdh.X25519().NewPublicKey(devPubBytes)
	if err != nil {
		return err
	}

	sharedSecret, err := ephemeralKey.ECDH(devPub)
	if err != nil {
		return err
	}
	c.sharedSecret = append([]byte(nil), sharedSecret...)

	pvKey := make([]byte, 32)
	if _, err := io.ReadFull(hkdf.New(sha512.New, sharedSecret, []byte("Pair-Verify-Encrypt-Salt"), []byte("Pair-Verify-Encrypt-Info")), pvKey); err != nil {
		return err
	}
	pvCipher, err := chacha20poly1305.New(pvKey)
	if err != nil {
		return err
	}

	var signBuf bytes.Buffer
	signBuf.Write(ephemeralKey.PublicKey().Bytes())
	signBuf.WriteString(hostID)
	signBuf.Write(devPubBytes)
	sig := ed25519.Sign(priv, signBuf.Bytes())

	var inner wirelessTLVBuffer
	inner.writeData(tlvIdentifier, []byte(hostID))
	inner.writeData(tlvSignature, sig)

	nonce := make([]byte, 12)
	copy(nonce[4:], "PV-Msg03")
	encrypted := pvCipher.Seal(nil, nonce, inner.bytes(), nil)

	var m3 wirelessTLVBuffer
	m3.writeByte(tlvState, pairStateM3)
	m3.writeData(tlvEncryptedData, encrypted)

	if err := c.sendPairingData(m3.bytes(), "verifyManualPairing", false, false); err != nil {
		return fmt.Errorf("send pair-verify M3: %w", err)
	}

	ev4, err := c.readPairingEvent(ctx)
	if err != nil {
		return fmt.Errorf("read pair-verify M4: %w", err)
	}
	m4Bytes, err := extractPairingDataBytes(ev4)
	if err != nil {
		return err
	}
	if errData, _ := readTLVCoalesced(m4Bytes, tlvError); len(errData) > 0 {
		_ = c.sendPairVerifyFailed()
		return fmt.Errorf("%w: %s", errWirelessPairVerifyFailed, wirelessTLVErrorText(errData[0]))
	}

	return c.deriveMainCiphers(sharedSecret)
}

func (c *rpPairingClient) sendPairVerifyFailed() error {
	return c.sendPlain(map[string]any{
		"event": map[string]any{
			"_0": map[string]any{
				"pairVerifyFailed": map[string]any{},
			},
		},
	})
}

// applePairSetupSRPKeyDerivation implements the exact SRP-3072 (RFC 5054) private
// key derivation mandated by Apple's HAP / CoreDevice RemotePairing Pair-Setup
// protocol: x = SHA-512(salt || SHA-512("Pair-Setup:" || setupCode)).
// This derives an ephemeral per-session pairing verifier and is not used for password storage.
func applePairSetupSRPKeyDerivation(salt, setupCode []byte) []byte {
	inner := sha512.New()
	inner.Write([]byte("Pair-Setup:"))
	inner.Write(setupCode)
	outer := sha512.New()
	outer.Write(salt)
	outer.Write(inner.Sum(nil))
	return outer.Sum(nil)
}

func newWirelessSRPSession(salt, serverPublicKey []byte, pin string) (clientPub, clientProof, sessionKey []byte, verifyServer func([]byte) bool, err error) {
	trimmed := strings.TrimSpace(pin)
	if len(trimmed) < 6 {
		return nil, nil, nil, nil, errors.New("PIN must be 6 digits")
	}
	s, err := srp.NewSRP("rfc5054.3072", sha512.New, applePairSetupSRPKeyDerivation)
	if err != nil {
		return nil, nil, nil, nil, fmt.Errorf("initialize SRP-3072: %w", err)
	}
	sess := s.NewClientSession([]byte("Pair-Setup"), []byte(trimmed[:6]))
	key, err := sess.ComputeKey(salt, serverPublicKey)
	if err != nil {
		return nil, nil, nil, nil, fmt.Errorf("compute SRP session key: %w", err)
	}
	return sess.GetA(), sess.ComputeAuthenticator(), key, sess.VerifyServerAuthenticator, nil
}

func (c *rpPairingClient) pairSetup(
	ctx context.Context,
	hostID string,
	pub ed25519.PublicKey,
	priv ed25519.PrivateKey,
	onAwaitingTrust func(),
	onNeedPIN func(ctx context.Context) (string, error),
	onVerifying func(),
) (wirelessPeerDeviceInfo, error) {
	var m1 wirelessTLVBuffer
	m1.writeByte(tlvMethod, 0x00)
	m1.writeByte(tlvState, pairStateM1)

	if err := c.sendPairingData(m1.bytes(), "setupManualPairing", true, true); err != nil {
		return wirelessPeerDeviceInfo{}, fmt.Errorf("send pair-setup M1: %w", err)
	}

	ev, err := c.readPairingEvent(ctx)
	if err != nil {
		return wirelessPeerDeviceInfo{}, fmt.Errorf("read pair-setup response: %w", err)
	}

	var (
		pin     string
		m2Bytes []byte
	)
	if _, waitingTrust := ev["awaitingUserConsent"]; waitingTrust {
		if onAwaitingTrust != nil {
			onAwaitingTrust()
		}
		pin = "000000"
		ev2, err := c.readPairingEvent(ctx)
		if err != nil {
			return wirelessPeerDeviceInfo{}, fmt.Errorf("waiting for Trust confirmation on device: %w", err)
		}
		m2Bytes, err = extractPairingDataBytes(ev2)
		if err != nil {
			return wirelessPeerDeviceInfo{}, err
		}
	} else {
		m2Bytes, err = extractPairingDataBytes(ev)
		if err != nil {
			return wirelessPeerDeviceInfo{}, err
		}
	}

	if errData, _ := readTLVCoalesced(m2Bytes, tlvError); len(errData) > 0 {
		return wirelessPeerDeviceInfo{}, errors.New(wirelessTLVErrorText(errData[0]))
	}
	salt, err := readTLVCoalesced(m2Bytes, tlvSalt)
	if err != nil || len(salt) == 0 {
		return wirelessPeerDeviceInfo{}, errors.New("missing SRP salt from device")
	}
	serverPub, err := readTLVCoalesced(m2Bytes, tlvPublicKey)
	if err != nil || len(serverPub) == 0 {
		return wirelessPeerDeviceInfo{}, errors.New("missing SRP public key from device")
	}

	if pin == "" {
		if onNeedPIN == nil {
			return wirelessPeerDeviceInfo{}, errors.New("device requires a 6-digit pairing PIN")
		}
		userPIN, pinErr := onNeedPIN(ctx)
		if pinErr != nil {
			return wirelessPeerDeviceInfo{}, pinErr
		}
		pin = userPIN
	}
	if onVerifying != nil {
		onVerifying()
	}

	clientPub, clientProof, sessionKey, verifyServer, err := newWirelessSRPSession(salt, serverPub, pin)
	if err != nil {
		return wirelessPeerDeviceInfo{}, err
	}

	var m3 wirelessTLVBuffer
	m3.writeByte(tlvState, pairStateM3)
	m3.writeData(tlvPublicKey, clientPub)
	m3.writeData(tlvProof, clientProof)

	if err := c.sendPairingData(m3.bytes(), "setupManualPairing", false, true); err != nil {
		return wirelessPeerDeviceInfo{}, fmt.Errorf("send pair-setup M3: %w", err)
	}

	ev4, err := c.readPairingEvent(ctx)
	if err != nil {
		return wirelessPeerDeviceInfo{}, fmt.Errorf("read pair-setup M4: %w", err)
	}
	m4Bytes, err := extractPairingDataBytes(ev4)
	if err != nil {
		return wirelessPeerDeviceInfo{}, err
	}
	if errData, _ := readTLVCoalesced(m4Bytes, tlvError); len(errData) > 0 {
		return wirelessPeerDeviceInfo{}, errors.New(wirelessTLVErrorText(errData[0]))
	}
	serverProof, err := readTLVCoalesced(m4Bytes, tlvProof)
	if err != nil || len(serverProof) == 0 || !verifyServer(serverProof) {
		return wirelessPeerDeviceInfo{}, errors.New("PIN verification failed (SRP proof mismatch)")
	}

	c.sharedSecret = append([]byte(nil), sessionKey...)
	if err := c.deriveMainCiphers(sessionKey); err != nil {
		return wirelessPeerDeviceInfo{}, err
	}

	setupKey := make([]byte, 32)
	if _, err := io.ReadFull(hkdf.New(sha512.New, sessionKey, []byte("Pair-Setup-Encrypt-Salt"), []byte("Pair-Setup-Encrypt-Info")), setupKey); err != nil {
		return wirelessPeerDeviceInfo{}, err
	}
	setupCipher, err := chacha20poly1305.New(setupKey)
	if err != nil {
		return wirelessPeerDeviceInfo{}, err
	}

	signMaterial := make([]byte, 32)
	if _, err := io.ReadFull(hkdf.New(sha512.New, sessionKey, []byte("Pair-Setup-Controller-Sign-Salt"), []byte("Pair-Setup-Controller-Sign-Info")), signMaterial); err != nil {
		return wirelessPeerDeviceInfo{}, err
	}
	var signBuf bytes.Buffer
	signBuf.Write(signMaterial)
	signBuf.WriteString(hostID)
	signBuf.Write(pub)
	sig := ed25519.Sign(priv, signBuf.Bytes())

	altIRK := make([]byte, 16)
	_, _ = rand.Read(altIRK)
	deviceInfoOPACK, err := opack.Encode(map[string]any{
		"accountID":                   hostID,
		"altIRK":                      altIRK,
		"btAddr":                      "11:22:33:44:55:66",
		"mac":                         []byte{0x11, 0x22, 0x33, 0x44, 0x55, 0x66},
		"model":                       "Mac15,3",
		"name":                        c.sendingHost,
		"remotepairing_serial_number": "IPAVAULT0001",
	})
	if err != nil {
		return wirelessPeerDeviceInfo{}, fmt.Errorf("encode host OPACK info: %w", err)
	}

	var plainM5 wirelessTLVBuffer
	plainM5.writeData(tlvIdentifier, []byte(hostID))
	plainM5.writeData(tlvPublicKey, pub)
	plainM5.writeData(tlvSignature, sig)
	plainM5.writeData(tlvInfo, deviceInfoOPACK)

	nonce := make([]byte, 12)
	copy(nonce[4:], "PS-Msg05")
	encM5 := setupCipher.Seal(nil, nonce, plainM5.bytes(), nil)

	var m5 wirelessTLVBuffer
	m5.writeByte(tlvState, pairStateM5)
	m5.writeData(tlvEncryptedData, encM5)

	if err := c.sendPairingData(m5.bytes(), "setupManualPairing", false, true); err != nil {
		return wirelessPeerDeviceInfo{}, fmt.Errorf("send pair-setup M5: %w", err)
	}

	ev6, err := c.readPairingEvent(ctx)
	if err != nil {
		return wirelessPeerDeviceInfo{}, fmt.Errorf("read pair-setup M6: %w", err)
	}
	m6Bytes, err := extractPairingDataBytes(ev6)
	if err != nil {
		return wirelessPeerDeviceInfo{}, err
	}
	if errData, _ := readTLVCoalesced(m6Bytes, tlvError); len(errData) > 0 {
		return wirelessPeerDeviceInfo{}, errors.New(wirelessTLVErrorText(errData[0]))
	}
	encM6, err := readTLVCoalesced(m6Bytes, tlvEncryptedData)
	if err != nil || len(encM6) == 0 {
		return wirelessPeerDeviceInfo{}, errors.New("missing encrypted peer device record in M6")
	}
	copy(nonce[4:], "PS-Msg06")
	plainM6, err := setupCipher.Open(nil, nonce, encM6, nil)
	if err != nil {
		return wirelessPeerDeviceInfo{}, fmt.Errorf("decrypt peer device record: %w", err)
	}

	return parseWirelessPeerInfoFromTLV(plainM6)
}

func (c *rpPairingClient) sendEncryptedRequest(ctx context.Context, payload map[string]any) (map[string]any, error) {
	if c.clientCipher == nil || c.serverCipher == nil {
		return nil, errors.New("RPPairing session cipher not initialized")
	}
	plain, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	var nonce [12]byte
	binary.LittleEndian.PutUint64(nonce[:8], c.encSeq)
	ciphertext := c.clientCipher.Seal(nil, nonce[:], plain, nil)

	if err := c.sendEncrypted(ciphertext); err != nil {
		return nil, err
	}

	env, err := c.readEnvelope(ctx)
	if err != nil {
		return nil, err
	}
	encMap, ok := nestedMap(env, "message", "streamEncrypted")
	if !ok {
		return nil, errors.New("missing streamEncrypted in encrypted response")
	}
	b64, ok := encMap["_0"].(string)
	if !ok || b64 == "" {
		return nil, errors.New("empty streamEncrypted payload")
	}
	encBytes, err := base64.StdEncoding.DecodeString(b64)
	if err != nil {
		return nil, err
	}
	decrypted, err := c.serverCipher.Open(nil, nonce[:], encBytes, nil)
	if err != nil {
		return nil, fmt.Errorf("decrypt RPPairing response: %w", err)
	}
	c.encSeq++

	var resp map[string]any
	if err := json.Unmarshal(decrypted, &resp); err != nil {
		return nil, err
	}
	resInner, ok := nestedMap(resp, "response", "_1")
	if !ok {
		return nil, errors.New("missing response._1 in encrypted response")
	}
	return resInner, nil
}

func (c *rpPairingClient) createTCPListener(ctx context.Context) (uint16, error) {
	if len(c.sharedSecret) == 0 {
		return 0, errors.New("missing shared secret for TLS-PSK tunnel listener")
	}
	res, err := c.sendEncryptedRequest(ctx, map[string]any{
		"request": map[string]any{
			"_0": map[string]any{
				"createListener": map[string]any{
					"key":                   base64.StdEncoding.EncodeToString(c.sharedSecret),
					"transportProtocolType": "tcp",
				},
			},
		},
	})
	if err != nil {
		return 0, fmt.Errorf("createListener RPC failed: %w", err)
	}
	cl, ok := nestedMap(res, "createListener")
	if !ok {
		return 0, errors.New("missing createListener block in response")
	}
	portFloat, ok := cl["port"].(float64)
	if !ok || portFloat <= 0 || portFloat > 65535 {
		return 0, errors.New("invalid TCP tunnel port in createListener response")
	}
	return uint16(portFloat), nil
}

// ---------- Async Pairing Session Manager ----------

type wirelessPairSession struct {
	id         string
	deviceID   string
	cancel     context.CancelFunc
	pinCh      chan string
	mu         sync.Mutex
	awaitingPN bool
	cancelled  bool
}

type wirelessPairingManager struct {
	mu       sync.Mutex
	sessions map[string]*wirelessPairSession
}

func newWirelessPairingManager() *wirelessPairingManager {
	return &wirelessPairingManager{
		sessions: make(map[string]*wirelessPairSession),
	}
}

func (m *wirelessPairingManager) cancelAll() {
	if m == nil {
		return
	}
	m.mu.Lock()
	for id, s := range m.sessions {
		s.mu.Lock()
		s.cancelled = true
		s.mu.Unlock()
		s.cancel()
		delete(m.sessions, id)
	}
	m.mu.Unlock()
}

func (a *App) emitWirelessPairEvent(evt WirelessPairEventDTO) {
	evt.Message = sanitizeLogText(evt.Message)
	evt.Error = sanitizeLogText(evt.Error)
	a.emitEvent(wirelessEventPairState, evt)
}

// StartWirelessPairing starts an asynchronous iOS 27+ wireless pairing flow,
// emitting state transitions on Wails event "wireless:pairing-state".
//
// Pass a discovered _remotepairing._tcp deviceID, or "" / "pairable-host" to
// directly enter iOS 27+ device-initiated pairable-host responder mode. When a
// discovered device reports allowsPairSetup=false (standard on iOS 27+), the
// session automatically switches to pairable-host responder mode.
func (a *App) StartWirelessPairing(deviceID string) (string, error) {
	id := strings.TrimSpace(deviceID)
	directResponder := id == "" || strings.EqualFold(id, "pairable-host")

	var ep wirelessEndpoint
	if !directResponder {
		var ok bool
		ep, ok = a.wirelessDiscovery.lookupEndpoint(id)
		if !ok {
			parent := a.ctx
			if parent == nil {
				parent = context.Background()
			}
			_, _ = a.wirelessDiscovery.scan(parent, true)
			ep, ok = a.wirelessDiscovery.lookupEndpoint(id)
			if !ok {
				return "", errors.New("wireless device is no longer visible on Wi-Fi; scan again and make sure the screen is unlocked")
			}
		}
	} else if id == "" {
		id = "pairable-host"
	}

	parent := a.ctx
	if parent == nil {
		parent = context.Background()
	}
	sessCtx, cancel := context.WithTimeout(parent, wirelessPairSessionTTL)
	sessionID := uuid.NewString()
	sess := &wirelessPairSession{
		id:       sessionID,
		deviceID: id,
		cancel:   cancel,
		pinCh:    make(chan string, 1),
	}

	a.wirelessPairing.mu.Lock()
	a.wirelessPairing.sessions[sessionID] = sess
	a.wirelessPairing.mu.Unlock()

	if directResponder {
		a.addLog("info", "install", "Starting iOS 27+ pairable-host wireless pairing", id)
		go a.runWirelessPairableHostSession(sessCtx, sess, nil)
		return sessionID, nil
	}

	a.emitWirelessPairEvent(WirelessPairEventDTO{
		SessionID: sessionID,
		DeviceID:  id,
		State:     "connecting",
		Message:   "Connecting to wireless device…",
	})
	a.addLog("info", "install", "Starting wireless device pairing", ep.Name)

	go a.runWirelessPairingSession(sessCtx, sess, ep)
	return sessionID, nil
}

func (a *App) runWirelessPairingSession(ctx context.Context, sess *wirelessPairSession, ep wirelessEndpoint) {
	defer func() {
		sess.cancel()
		a.wirelessPairing.mu.Lock()
		delete(a.wirelessPairing.sessions, sess.id)
		a.wirelessPairing.mu.Unlock()
	}()

	isCancelled := func() bool {
		sess.mu.Lock()
		c := sess.cancelled
		sess.mu.Unlock()
		return c || errors.Is(ctx.Err(), context.Canceled)
	}

	fail := func(err error) {
		if isCancelled() {
			a.emitWirelessPairEvent(WirelessPairEventDTO{
				SessionID: sess.id,
				DeviceID:  sess.deviceID,
				State:     "cancelled",
				Message:   "Wireless pairing cancelled",
			})
			return
		}
		cleanErr := sanitizeLogText(err.Error())
		a.addLog("error", "install", "Wireless pairing failed", cleanErr)
		a.emitWirelessPairEvent(WirelessPairEventDTO{
			SessionID: sess.id,
			DeviceID:  sess.deviceID,
			State:     "failed",
			Error:     cleanErr,
		})
	}

	conn, dialedHost, err := dialWirelessEndpoint(ctx, ep, ep.Port, 8*time.Second)
	if err != nil {
		fail(err)
		return
	}
	defer conn.Close()

	// Cancel blocked socket reads immediately if the user cancels the session.
	stopWatch := make(chan struct{})
	defer close(stopWatch)
	go func() {
		select {
		case <-ctx.Done():
			_ = conn.Close()
		case <-stopWatch:
		}
	}()

	hostName := wirelessHostDisplayName()
	hostID, pub, priv, err := generateWirelessHostIdentity(hostName)
	if err != nil {
		fail(err)
		return
	}

	client := newRPPairingClient(conn, hostName)
	allowsPairSetup, err := client.handshake(ctx)
	if err != nil {
		fail(err)
		return
	}

	// iOS 27+ sets allowsPairSetup=false on _remotepairing._tcp and requires
	// device-initiated pairing via _remotepairing-pairable-host._tcp.
	if !allowsPairSetup {
		_ = conn.Close()
		a.addLog("info", "install", "Device requires iOS 27+ pairable-host pairing; switching to responder mode", ep.Name)
		a.runWirelessPairableHostBody(ctx, sess, &ep)
		return
	}

	// Apple's remoted expects a verifyManualPairing attempt (followed by
	// pairVerifyFailed when unpaired) after handshake(attemptPairVerify: true)
	// before accepting setupManualPairing.
	if err := client.pairVerify(ctx, hostID, priv); err != nil && !errors.Is(err, errWirelessPairVerifyFailed) {
		fail(err)
		return
	}

	peerInfo, err := client.pairSetup(
		ctx,
		hostID,
		pub,
		priv,
		func() {
			a.emitWirelessPairEvent(WirelessPairEventDTO{
				SessionID: sess.id,
				DeviceID:  sess.deviceID,
				State:     "awaiting_trust",
				Message:   "Please tap Trust on your Apple device and enter its passcode",
			})
		},
		func(pinCtx context.Context) (string, error) {
			sess.mu.Lock()
			sess.awaitingPN = true
			sess.mu.Unlock()
			a.emitWirelessPairEvent(WirelessPairEventDTO{
				SessionID: sess.id,
				DeviceID:  sess.deviceID,
				State:     "awaiting_pin",
				Message:   "Enter the 6-digit pairing PIN displayed on your Apple device",
			})
			select {
			case pin := <-sess.pinCh:
				sess.mu.Lock()
				sess.awaitingPN = false
				sess.mu.Unlock()
				return pin, nil
			case <-pinCtx.Done():
				return "", pinCtx.Err()
			}
		},
		func() {
			a.emitWirelessPairEvent(WirelessPairEventDTO{
				SessionID: sess.id,
				DeviceID:  sess.deviceID,
				State:     "verifying",
				Message:   "Verifying pairing credentials…",
			})
		},
	)
	if err != nil {
		fail(err)
		return
	}

	udid := firstNonEmpty(peerInfo.UDID, ep.UDID)
	if !isSafeWirelessUDID(udid) {
		fail(errors.New("device did not report a valid UDID in pairing record"))
		return
	}

	now := time.Now().Format(time.RFC3339)
	model := firstNonEmpty(peerInfo.Model, ep.Model)
	rec := wirelessPairingRecord{
		UDID:            udid,
		Name:            firstNonEmpty(peerInfo.Name, ep.Name, udid),
		Model:           model,
		DeviceClass:     inferDeviceClassFromModel(model),
		OSVersion:       ep.OSVersion,
		HostID:          hostID,
		HostName:        hostName,
		PrivateKey:      base64.StdEncoding.EncodeToString(priv.Seed()),
		PublicKey:       base64.StdEncoding.EncodeToString(pub),
		AltIRK:          base64.StdEncoding.EncodeToString(peerInfo.AltIRK),
		AccountID:       peerInfo.AccountID,
		LastServiceID:   ep.ServiceID,
		LastHost:        dialedHost,
		LastPort:        ep.Port,
		PairedAt:        now,
		LastConnectedAt: now,
	}
	if err := saveWirelessPairing(rec); err != nil {
		fail(err)
		return
	}

	a.wirelessDiscovery.bindUDID(sess.deviceID, udid)
	if rec.OSVersion == "" || rec.Model == "" {
		select {
		case <-time.After(1200 * time.Millisecond):
			_ = a.probeWirelessDeviceMetadata(ctx, udid)
		case <-ctx.Done():
		}
	}
	a.addLog("success", "install", "Wireless device paired", rec.Name)
	a.emitWirelessPairEvent(WirelessPairEventDTO{
		SessionID: sess.id,
		DeviceID:  sess.deviceID,
		State:     "paired",
		Message:   "Wireless pairing completed",
		UDID:      udid,
	})
}

// SubmitWirelessPairingPIN supplies the 6-digit PIN shown on the Apple device
// to an active pairing session waiting in state "awaiting_pin".
func (a *App) SubmitWirelessPairingPIN(sessionID string, pin string) error {
	sid := strings.TrimSpace(sessionID)
	cleaned := strings.ReplaceAll(strings.TrimSpace(pin), " ", "")
	cleaned = strings.ReplaceAll(cleaned, "-", "")
	if len(cleaned) != 6 {
		return errors.New("pairing PIN must be 6 digits")
	}
	for i := 0; i < 6; i++ {
		if cleaned[i] < '0' || cleaned[i] > '9' {
			return errors.New("pairing PIN must contain digits only")
		}
	}

	a.wirelessPairing.mu.Lock()
	sess, ok := a.wirelessPairing.sessions[sid]
	a.wirelessPairing.mu.Unlock()
	if !ok {
		return errors.New("pairing session not found or already finished")
	}

	sess.mu.Lock()
	waiting := sess.awaitingPN
	sess.mu.Unlock()
	if !waiting {
		return errors.New("pairing session is not waiting for a PIN")
	}

	select {
	case sess.pinCh <- cleaned:
		return nil
	default:
		return errors.New("PIN was already submitted for this session")
	}
}

// CancelWirelessPairing cancels an in-progress wireless pairing session.
func (a *App) CancelWirelessPairing(sessionID string) error {
	sid := strings.TrimSpace(sessionID)
	a.wirelessPairing.mu.Lock()
	sess, ok := a.wirelessPairing.sessions[sid]
	a.wirelessPairing.mu.Unlock()
	if !ok {
		return nil
	}
	sess.mu.Lock()
	sess.cancelled = true
	sess.mu.Unlock()
	sess.cancel()
	return nil
}

// RemoveWirelessPairing removes the persisted wireless pairing record for udid
// and tears down any active wireless tunnel for that device.
func (a *App) RemoveWirelessPairing(udid string) error {
	u := strings.TrimSpace(udid)
	if !isSafeWirelessUDID(u) {
		return errors.New("invalid wireless device UDID")
	}
	a.wirelessTunnels.closeUDID(u)
	if err := deleteWirelessPairingFile(u); err != nil {
		return err
	}
	a.addLog("info", "install", "Removed wireless pairing", u)
	return nil
}

// ResetWirelessPairings removes all persisted wireless pairing records and
// closes all active wireless tunnels.
func (a *App) ResetWirelessPairings() error {
	a.wirelessPairing.cancelAll()
	a.wirelessTunnels.closeAll()
	if err := resetAllWirelessPairingFiles(); err != nil {
		return err
	}
	a.addLog("info", "install", "Reset all wireless pairings", "")
	return nil
}
