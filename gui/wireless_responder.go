package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha512"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"strings"
	"sync"
	"time"

	"github.com/danielpaulus/go-ios/ios/opack"
	"github.com/miekg/dns"
	"github.com/tadglines/go-pkgs/crypto/srp"
	"golang.org/x/crypto/chacha20poly1305"
	"golang.org/x/crypto/ed25519"
	"golang.org/x/crypto/hkdf"
)

const (
	pairableHostServiceType      = "_remotepairing-pairable-host._tcp"
	pairableHostModel            = "Mac17,7"
	pairableHostWireProtocolVer  = 26
	pairableHostMinProtocolVer   = 17
	pairableHostAnnounceInterval = 2 * time.Second
)

type pairableHostAdvertiser struct {
	backend string
	summary string
	warn    string
	errCh   <-chan error
	infoCh  <-chan string
	closeFn func()
}

// formatDarwinDNSServiceError translates Apple Bonjour / mDNSResponder error
// codes into actionable bilingual guidance, highlighting macOS 15+ Local Network
// Privacy denials (-65570 PolicyDenied / -65555 NoAuth).
func formatDarwinDNSServiceError(code int) error {
	switch code {
	case -65570, -65555:
		return fmt.Errorf(
			"macOS 本地网络权限被系统拦截 (Bonjour error %d)。请前往「系统设置 → 隐私与安全性 → 本地网络」开启 ipaVault；若更新版本后开关已开启但仍不显示设备，请先关闭再重新开启（或选中移除后重启 ipaVault 重新授权）",
			code,
		)
	case -65563:
		return fmt.Errorf("macOS 系统 mDNSResponder 服务未运行 (Bonjour error %d)", code)
	default:
		return fmt.Errorf(
			"macOS Bonjour 广播注册失败 (DNSServiceRegister error %d)，请检查「系统设置 → 隐私与安全性 → 本地网络」是否已允许 ipaVault",
			code,
		)
	}
}

func (a *pairableHostAdvertiser) Close() {
	if a == nil || a.closeFn == nil {
		return
	}
	a.closeFn()
}

type wirelessInterfaceInfo struct {
	iface net.Interface
	ipv4s []string
}

var pairableHostAdvertiserStarter = startPlatformPairableHostAdvertiser

func encodeDNSTXTRecord(entries []string) ([]byte, error) {
	if len(entries) == 0 {
		return []byte{0}, nil
	}
	var buf bytes.Buffer
	for _, entry := range entries {
		if len(entry) > 255 {
			return nil, fmt.Errorf("DNS TXT entry exceeds 255 bytes (%d)", len(entry))
		}
		buf.WriteByte(byte(len(entry)))
		buf.WriteString(entry)
	}
	return buf.Bytes(), nil
}

func isVirtualWirelessInterfaceName(name string) bool {
	lower := strings.ToLower(strings.TrimSpace(name))
	if lower == "" {
		return true
	}
	prefixes := []string{
		"utun", "awdl", "llw", "bridge", "vmnet", "veth", "docker", "br-",
		"tailscale", "wg", "tun", "tap", "vboxnet", "anpi", "ap", "lo",
		"vethernet", "wsl", "virbr", "zt", "nordlynx", "meta", "mihomo", "clash",
	}
	for _, p := range prefixes {
		if strings.HasPrefix(lower, p) {
			return true
		}
	}
	return strings.Contains(lower, "virtual") ||
		strings.Contains(lower, "hyper-v") ||
		strings.Contains(lower, "vmware") ||
		strings.Contains(lower, "virtualbox") ||
		strings.Contains(lower, "loopback") ||
		strings.Contains(lower, "tailscale") ||
		strings.Contains(lower, "wintun") ||
		strings.Contains(lower, "wireguard")
}

func filterPreferredWirelessInterfaces(all []wirelessInterfaceInfo) []wirelessInterfaceInfo {
	if len(all) == 0 {
		return nil
	}
	preferred := make([]wirelessInterfaceInfo, 0, len(all))
	for _, item := range all {
		if !isVirtualWirelessInterfaceName(item.iface.Name) {
			preferred = append(preferred, item)
		}
	}
	if len(preferred) > 0 {
		return preferred
	}
	return all
}

func pairableHostMDNSTXTRecords(displayName, hostID string, hostAltIRK []byte) []string {
	authTagBytes, _ := computeWirelessAuthTag(hostAltIRK, hostID)
	authTag := base64.StdEncoding.EncodeToString(authTagBytes[:])
	return []string{
		"name=" + displayName,
		"identifier=" + hostID,
		"authTag=" + authTag,
		"model=" + pairableHostModel,
		"flags=1",
		fmt.Sprintf("ver=%d", pairableHostWireProtocolVer),
		fmt.Sprintf("minVer=%d", pairableHostMinProtocolVer),
	}
}

func listActiveWirelessIPv4Interfaces() ([]wirelessInterfaceInfo, []string) {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil, nil
	}
	var all []wirelessInterfaceInfo
	for _, ifi := range ifaces {
		if (ifi.Flags&net.FlagUp) == 0 || (ifi.Flags&net.FlagMulticast) == 0 || (ifi.Flags&net.FlagLoopback) != 0 {
			continue
		}
		addrs, err := ifi.Addrs()
		if err != nil {
			continue
		}
		var ifIPs []string
		seenLocal := make(map[string]bool)
		for _, addr := range addrs {
			ipNet, ok := addr.(*net.IPNet)
			if !ok || ipNet.IP == nil {
				continue
			}
			v4 := ipNet.IP.To4()
			if v4 == nil || v4.IsLoopback() || v4.IsLinkLocalUnicast() {
				continue
			}
			s := v4.String()
			if !seenLocal[s] {
				seenLocal[s] = true
				ifIPs = append(ifIPs, s)
			}
		}
		if len(ifIPs) > 0 {
			all = append(all, wirelessInterfaceInfo{
				iface: ifi,
				ipv4s: ifIPs,
			})
		}
	}

	selected := filterPreferredWirelessInterfaces(all)
	var (
		ips    []string
		seenIP = make(map[string]bool)
	)
	for _, item := range selected {
		for _, ip := range item.ipv4s {
			if !seenIP[ip] {
				seenIP[ip] = true
				ips = append(ips, ip)
			}
		}
	}
	return selected, ips
}

func sanitizeMDNSHostLabel(raw string) string {
	var b strings.Builder
	for _, r := range raw {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' {
			b.WriteRune(r)
		}
	}
	out := strings.Trim(b.String(), "-")
	if out == "" {
		return "ipavault-host"
	}
	if len(out) > 40 {
		out = out[:40]
	}
	return out
}

// startPairableHostAdvertiser publishes _remotepairing-pairable-host._tcp using
// the native macOS Bonjour daemon (DNSServiceRegister) on Darwin and
// zeroconf.RegisterProxy + outbound RFC 6762 announcements on Windows/Linux.
func startPairableHostAdvertiser(ctx context.Context, displayName, hostID string, hostAltIRK []byte, port int) (*pairableHostAdvertiser, error) {
	ifaces, ips := listActiveWirelessIPv4Interfaces()
	if len(ips) == 0 {
		return nil, errors.New("未检测到可用的局域网 IPv4 网卡，请确认电脑已连接 Wi-Fi 或局域网")
	}

	txt := pairableHostMDNSTXTRecords(displayName, hostID, hostAltIRK)
	hostFQDN := sanitizeMDNSHostLabel(wirelessHostDisplayName()) + ".local."

	return pairableHostAdvertiserStarter(ctx, hostID, hostFQDN, port, ifaces, txt)
}

func buildPairableHostAnnouncementPacket(hostID, hostFQDN string, port int, localIP net.IP, txt []string, ttl uint32) ([]byte, error) {
	svcFQDN := pairableHostServiceType + "." + remotePairingDomain
	instFQDN := hostID + "." + svcFQDN

	msg := new(dns.Msg)
	msg.Response = true
	msg.Authoritative = true

	msg.Answer = []dns.RR{
		&dns.PTR{
			Hdr: dns.RR_Header{Name: svcFQDN, Rrtype: dns.TypePTR, Class: dns.ClassINET, Ttl: ttl},
			Ptr: instFQDN,
		},
	}
	msg.Extra = []dns.RR{
		&dns.SRV{
			Hdr:      dns.RR_Header{Name: instFQDN, Rrtype: dns.TypeSRV, Class: dns.ClassINET | (1 << 15), Ttl: ttl},
			Priority: 0,
			Weight:   0,
			Port:     uint16(port),
			Target:   hostFQDN,
		},
		&dns.TXT{
			Hdr: dns.RR_Header{Name: instFQDN, Rrtype: dns.TypeTXT, Class: dns.ClassINET | (1 << 15), Ttl: ttl},
			Txt: txt,
		},
		&dns.A{
			Hdr: dns.RR_Header{Name: hostFQDN, Rrtype: dns.TypeA, Class: dns.ClassINET | (1 << 15), Ttl: ttl},
			A:   localIP.To4(),
		},
	}
	return msg.Pack()
}

func sendPairableHostAnnouncementBurst(hostID, hostFQDN string, port int, ips []string, txt []string, ttl uint32) int {
	mdnsDst := &net.UDPAddr{IP: net.IPv4(224, 0, 0, 251), Port: 5353}
	sent := 0
	for _, ipStr := range ips {
		lip := net.ParseIP(ipStr).To4()
		if lip == nil {
			continue
		}
		pkt, err := buildPairableHostAnnouncementPacket(hostID, hostFQDN, port, lip, txt, ttl)
		if err != nil {
			continue
		}
		// Prefer source port 5353 per RFC 6762 §11 so Apple's mDNSResponder
		// accepts multicast announcements; fall back to ephemeral port if 5353
		// is unavailable on the host OS.
		conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: lip, Port: 5353})
		if err != nil {
			conn, err = net.ListenUDP("udp4", &net.UDPAddr{IP: lip, Port: 0})
			if err != nil {
				continue
			}
		}
		if _, err := conn.WriteToUDP(pkt, mdnsDst); err == nil {
			sent++
		}
		_ = conn.Close()
	}
	return sent
}

func runUnsolicitedPairableHostAnnouncements(ctx context.Context, hostID, hostFQDN string, port int, ips []string, txt []string) {
	ticker := time.NewTicker(pairableHostAnnounceInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			// Send TTL=0 goodbye packet so iOS removes the stale entry cleanly.
			sendPairableHostAnnouncementBurst(hostID, hostFQDN, port, ips, txt, 0)
			return
		case <-ticker.C:
			sendPairableHostAnnouncementBurst(hostID, hostFQDN, port, ips, txt, 120)
		}
	}
}

// ---------- RPPairing Responder (iOS 27+ Device-Initiated Pairing) ----------

type rpPairingResponder struct {
	conn        net.Conn
	displayName string
	hostAltIRK  []byte
	seq         int
	testPIN     string // optional fixed 6-digit PIN for tests only; empty in production
}

func newRPPairingResponder(conn net.Conn, displayName string, hostAltIRK []byte) *rpPairingResponder {
	if strings.TrimSpace(displayName) == "" {
		displayName = defaultPairableHostDisplayName()
	}
	return &rpPairingResponder{
		conn:        conn,
		displayName: displayName,
		hostAltIRK:  append([]byte(nil), hostAltIRK...),
	}
}

func defaultPairableHostDisplayName() string {
	host := strings.TrimSpace(wirelessHostDisplayName())
	// Strip macOS Bonjour ".local" suffix so hostnames read cleanly (e.g. ipaVault-MacBook-Pro).
	lower := strings.ToLower(host)
	if strings.HasSuffix(lower, ".local.") {
		host = host[:len(host)-len(".local.")]
	} else if strings.HasSuffix(lower, ".local") {
		host = host[:len(host)-len(".local")]
	}
	if strings.HasPrefix(strings.ToLower(host), "ipavault") {
		return host
	}
	return "ipaVault-" + sanitizeMDNSHostLabel(host)
}

func (r *rpPairingResponder) sendPlain(payload map[string]any) error {
	env := map[string]any{
		"message": map[string]any{
			"plain": map[string]any{
				"_0": payload,
			},
		},
		"originatedBy":   "device",
		"sequenceNumber": r.seq,
	}
	r.seq++
	body, err := json.Marshal(env)
	if err != nil {
		return err
	}
	if len(body) > wirelessMaxFrameBytes {
		return fmt.Errorf("RPPairing responder frame too large (%d bytes)", len(body))
	}
	frame := make([]byte, len(rpPairingMagic)+2+len(body))
	copy(frame, rpPairingMagic)
	binary.BigEndian.PutUint16(frame[len(rpPairingMagic):len(rpPairingMagic)+2], uint16(len(body)))
	copy(frame[len(rpPairingMagic)+2:], body)
	_, err = r.conn.Write(frame)
	return err
}

func (r *rpPairingResponder) readPlain(ctx context.Context) (map[string]any, error) {
	if deadline, ok := ctx.Deadline(); ok {
		_ = r.conn.SetReadDeadline(deadline)
	} else {
		_ = r.conn.SetReadDeadline(time.Now().Add(90 * time.Second))
	}
	defer func() { _ = r.conn.SetReadDeadline(time.Time{}) }()

	magic := make([]byte, len(rpPairingMagic))
	if _, err := io.ReadFull(r.conn, magic); err != nil {
		return nil, err
	}
	if string(magic) != rpPairingMagic {
		return nil, fmt.Errorf("unexpected RPPairing magic header %q", string(magic))
	}
	var lenBuf [2]byte
	if _, err := io.ReadFull(r.conn, lenBuf[:]); err != nil {
		return nil, err
	}
	body := make([]byte, int(binary.BigEndian.Uint16(lenBuf[:])))
	if _, err := io.ReadFull(r.conn, body); err != nil {
		return nil, err
	}
	var env map[string]any
	if err := json.Unmarshal(body, &env); err != nil {
		return nil, fmt.Errorf("decode RPPairing responder JSON: %w", err)
	}
	if plain, ok := nestedMap(env, "message", "plain", "_0"); ok {
		return plain, nil
	}
	return env, nil
}

func (r *rpPairingResponder) sendPairingTLV(tlvBytes []byte) error {
	return r.sendPlain(map[string]any{
		"event": map[string]any{
			"_0": map[string]any{
				"pairingData": map[string]any{
					"_0": map[string]any{
						"data":            base64.StdEncoding.EncodeToString(tlvBytes),
						"startNewSession": false,
						"kind":            "setupManualPairing",
					},
				},
			},
		},
	})
}

func (r *rpPairingResponder) recvPairingTLV(ctx context.Context) ([]byte, error) {
	msg, err := r.readPlain(ctx)
	if err != nil {
		return nil, err
	}
	ev, ok := nestedMap(msg, "event", "_0")
	if !ok {
		return nil, errors.New("missing event._0 in device pairing message")
	}
	if rej, ok := ev["pairingRejectedWithError"]; ok {
		return nil, fmt.Errorf("pairing cancelled or rejected by device: %s", extractRejectionReason(rej))
	}
	return extractPairingDataBytes(ev)
}

func (r *rpPairingResponder) readHandshakeRequest(ctx context.Context) error {
	req, err := r.readPlain(ctx)
	if err != nil {
		return fmt.Errorf("read device handshake: %w", err)
	}
	hs, ok := nestedMap(req, "request", "_0", "handshake", "_0")
	if !ok {
		return errors.New("missing request._0.handshake._0 from device")
	}
	if opts, ok := nestedMap(hs, "hostOptions"); ok {
		if apv, ok := opts["attemptPairVerify"].(bool); ok && apv {
			return errors.New("device requested pair-verify instead of device-initiated pair-setup")
		}
	}
	return nil
}

func (r *rpPairingResponder) sendHandshakeResponse() error {
	return r.sendPlain(map[string]any{
		"response": map[string]any{
			"forRequestIdentifier": 0,
			"_1": map[string]any{
				"handshake": map[string]any{
					"_0": map[string]any{
						"wireProtocolVersion":                 pairableHostWireProtocolVer,
						"minimumSupportedWireProtocolVersion": 8,
						"deviceOptions": map[string]any{
							"allowsPairSetup":                 true,
							"allowsPinlessPairing":            false,
							"allowsIncomingTunnelConnections": false,
							"allowsUpgradeOfLockdownPairings": false,
							"allowsSharingSensitiveInfo":      false,
						},
						"peerDeviceInfo": map[string]any{
							"udid":                           "",
							"deviceKVSIncludesSensitiveInfo": false,
							"identifier":                     "",
							"name":                           r.displayName,
							"model":                          pairableHostModel,
						},
					},
				},
			},
		},
	})
}

func (r *rpPairingResponder) handshake(ctx context.Context) error {
	if err := r.readHandshakeRequest(ctx); err != nil {
		return err
	}
	return r.sendHandshakeResponse()
}

func remoteAddrFamily(addr net.Addr) string {
	if addr == nil {
		return "unknown"
	}
	if ta, ok := addr.(*net.TCPAddr); ok && ta.IP != nil {
		if ta.IP.To4() != nil {
			return "ipv4"
		}
		if ta.IP.IsLinkLocalUnicast() {
			return "ipv6-ll"
		}
		return "ipv6"
	}
	return addr.Network()
}

// acceptFirstWirelessHandshake concurrently handles inbound TCP connections so
// iOS Happy Eyeballs multi-path connects (e.g. IPv6/AWDL + IPv4 on macOS) cannot
// stall or abort pairing when a losing socket sits idle or closes with EOF.
func acceptFirstWirelessHandshake(
	ctx context.Context,
	listener net.Listener,
	displayName string,
	hostAltIRK []byte,
	logFn func(level, msg, detail string),
) (net.Conn, *rpPairingResponder, error) {
	type handshakeWinner struct {
		conn      net.Conn
		responder *rpPairingResponder
	}

	raceCtx, cancelRace := context.WithCancel(ctx)
	defer cancelRace()

	winCh := make(chan handshakeWinner, 1)
	acceptErrCh := make(chan error, 1)

	var (
		mu      sync.Mutex
		pending = make(map[net.Conn]struct{})
		won     bool
	)

	closeLosersLocked := func(keep net.Conn) {
		for c := range pending {
			if c != keep {
				_ = c.Close()
				delete(pending, c)
			}
		}
	}

	go func() {
		for {
			c, err := listener.Accept()
			if err != nil {
				select {
				case acceptErrCh <- err:
				default:
				}
				return
			}

			mu.Lock()
			if won {
				mu.Unlock()
				_ = c.Close()
				return
			}
			pending[c] = struct{}{}
			mu.Unlock()

			family := remoteAddrFamily(c.RemoteAddr())
			if logFn != nil {
				logFn("info", "Accepted inbound wireless pairing TCP connection", fmt.Sprintf("family=%s", family))
			}

			go func(conn net.Conn, fam string) {
				resp := newRPPairingResponder(conn, displayName, hostAltIRK)
				if err := resp.readHandshakeRequest(raceCtx); err != nil {
					mu.Lock()
					isWon := won
					delete(pending, conn)
					mu.Unlock()
					_ = conn.Close()
					if !isWon && raceCtx.Err() == nil && logFn != nil {
						logFn("info", "Ignored pre-handshake wireless connection", fmt.Sprintf("family=%s err=%v", fam, err))
					}
					return
				}

				mu.Lock()
				if won {
					delete(pending, conn)
					mu.Unlock()
					_ = conn.Close()
					return
				}
				won = true
				closeLosersLocked(conn)
				delete(pending, conn)
				mu.Unlock()

				if err := resp.sendHandshakeResponse(); err != nil {
					_ = conn.Close()
					select {
					case acceptErrCh <- fmt.Errorf("send RPPairing handshake response: %w", err):
					default:
					}
					return
				}

				select {
				case winCh <- handshakeWinner{conn: conn, responder: resp}:
				default:
					_ = conn.Close()
				}
			}(c, family)
		}
	}()

	select {
	case w := <-winCh:
		cancelRace()
		return w.conn, w.responder, nil
	case err := <-acceptErrCh:
		cancelRace()
		mu.Lock()
		closeLosersLocked(nil)
		mu.Unlock()
		return nil, nil, err
	case <-ctx.Done():
		cancelRace()
		mu.Lock()
		closeLosersLocked(nil)
		mu.Unlock()
		return nil, nil, ctx.Err()
	}
}

func generateRandom6DigitPIN() (string, error) {
	n, err := rand.Int(rand.Reader, big.NewInt(1_000_000))
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%06d", n.Int64()), nil
}

// acceptPairSetup executes the responder/accessory side of Apple SRP-3072
// Pair-Setup (M1–M6) used by iOS 27+ device-initiated wireless pairing.
func (r *rpPairingResponder) acceptPairSetup(
	ctx context.Context,
	hostID string,
	pub ed25519.PublicKey,
	priv ed25519.PrivateKey,
	onDisplayPIN func(pin string),
	onVerifying func(),
) (wirelessPeerDeviceInfo, error) {
	// M1 from device
	m1Bytes, err := r.recvPairingTLV(ctx)
	if err != nil {
		return wirelessPeerDeviceInfo{}, fmt.Errorf("read pair-setup M1: %w", err)
	}
	state1, err := readTLVCoalesced(m1Bytes, tlvState)
	if err != nil || len(state1) == 0 || state1[0] != pairStateM1 {
		return wirelessPeerDeviceInfo{}, errors.New("unexpected pair-setup M1 state from device")
	}

	pin := r.testPIN
	if pin == "" {
		pin, err = generateRandom6DigitPIN()
		if err != nil {
			return wirelessPeerDeviceInfo{}, fmt.Errorf("generate pairing PIN: %w", err)
		}
	}

	srpCtx, err := srp.NewSRP("rfc5054.3072", sha512.New, applePairSetupSRPKeyDerivation)
	if err != nil {
		return wirelessPeerDeviceInfo{}, fmt.Errorf("initialize SRP-3072 server: %w", err)
	}
	srpCtx.SaltLength = 16

	salt, verifier, err := srpCtx.ComputeVerifier([]byte(pin))
	if err != nil {
		return wirelessPeerDeviceInfo{}, fmt.Errorf("compute SRP verifier: %w", err)
	}

	// Ensure server public ephemeral B is full 384 bytes (RFC 5054 3072-bit group).
	var srvSess *srp.ServerSession
	var bPub []byte
	for attempt := 0; attempt < 32; attempt++ {
		cand := srpCtx.NewServerSession([]byte("Pair-Setup"), salt, verifier)
		b := cand.GetB()
		if len(b) == 384 {
			srvSess = cand
			bPub = b
			break
		}
	}
	if srvSess == nil {
		srvSess = srpCtx.NewServerSession([]byte("Pair-Setup"), salt, verifier)
		rawB := srvSess.GetB()
		bPub = make([]byte, 384)
		copy(bPub[384-len(rawB):], rawB)
	}

	if onDisplayPIN != nil {
		onDisplayPIN(pin)
	}

	// M2 to device (salt + B)
	var m2 wirelessTLVBuffer
	m2.writeByte(tlvState, 0x02)
	m2.writeData(tlvSalt, salt)
	m2.writeData(tlvPublicKey, bPub)
	if err := r.sendPairingTLV(m2.bytes()); err != nil {
		return wirelessPeerDeviceInfo{}, fmt.Errorf("send pair-setup M2: %w", err)
	}

	// M3 from device (A + client proof)
	m3Bytes, err := r.recvPairingTLV(ctx)
	if err != nil {
		return wirelessPeerDeviceInfo{}, fmt.Errorf("waiting for PIN entry on iOS device: %w", err)
	}
	if errData, _ := readTLVCoalesced(m3Bytes, tlvError); len(errData) > 0 {
		return wirelessPeerDeviceInfo{}, errors.New(wirelessTLVErrorText(errData[0]))
	}
	state3, err := readTLVCoalesced(m3Bytes, tlvState)
	if err != nil || len(state3) == 0 || state3[0] != pairStateM3 {
		return wirelessPeerDeviceInfo{}, errors.New("unexpected pair-setup M3 state from device")
	}

	if onVerifying != nil {
		onVerifying()
	}

	aPub, err := readTLVCoalesced(m3Bytes, tlvPublicKey)
	if err != nil || len(aPub) == 0 {
		return wirelessPeerDeviceInfo{}, errors.New("missing SRP public key in M3")
	}
	clientProof, err := readTLVCoalesced(m3Bytes, tlvProof)
	if err != nil || len(clientProof) == 0 {
		return wirelessPeerDeviceInfo{}, errors.New("missing SRP proof in M3")
	}

	sessionKey, err := srvSess.ComputeKey(aPub)
	if err != nil || !srvSess.VerifyClientAuthenticator(clientProof) {
		var m4Err wirelessTLVBuffer
		m4Err.writeByte(tlvState, 0x04)
		m4Err.writeByte(tlvError, 0x02) // kTLVError_Authentication
		_ = r.sendPairingTLV(m4Err.bytes())
		return wirelessPeerDeviceInfo{}, errors.New("手机输入的 PIN 码校验失败，请重试 (PIN verification failed)")
	}

	// M4 to device (server proof)
	serverProof := srvSess.ComputeAuthenticator(clientProof)
	var m4 wirelessTLVBuffer
	m4.writeByte(tlvState, 0x04)
	m4.writeData(tlvProof, serverProof)
	if err := r.sendPairingTLV(m4.bytes()); err != nil {
		return wirelessPeerDeviceInfo{}, fmt.Errorf("send pair-setup M4: %w", err)
	}

	setupKey := make([]byte, 32)
	if _, err := io.ReadFull(hkdf.New(sha512.New, sessionKey, []byte("Pair-Setup-Encrypt-Salt"), []byte("Pair-Setup-Encrypt-Info")), setupKey); err != nil {
		return wirelessPeerDeviceInfo{}, err
	}
	setupCipher, err := chacha20poly1305.New(setupKey)
	if err != nil {
		return wirelessPeerDeviceInfo{}, err
	}

	// M5 from device (encrypted peer identity)
	m5Bytes, err := r.recvPairingTLV(ctx)
	if err != nil {
		return wirelessPeerDeviceInfo{}, fmt.Errorf("read pair-setup M5: %w", err)
	}
	if errData, _ := readTLVCoalesced(m5Bytes, tlvError); len(errData) > 0 {
		return wirelessPeerDeviceInfo{}, errors.New(wirelessTLVErrorText(errData[0]))
	}
	encM5, err := readTLVCoalesced(m5Bytes, tlvEncryptedData)
	if err != nil || len(encM5) == 0 {
		return wirelessPeerDeviceInfo{}, errors.New("missing encrypted device identity in M5")
	}

	nonce := make([]byte, 12)
	copy(nonce[4:], "PS-Msg05")
	plainM5, err := setupCipher.Open(nil, nonce, encM5, nil)
	if err != nil {
		return wirelessPeerDeviceInfo{}, fmt.Errorf("decrypt pair-setup M5: %w", err)
	}

	peerInfo, err := parseWirelessPeerInfoFromTLV(plainM5)
	if err != nil {
		return wirelessPeerDeviceInfo{}, fmt.Errorf("parse peer device identity from M5: %w", err)
	}

	// M6 to device (our accessory identity signed with Accessory-Sign-Salt/Info)
	accessoryX := make([]byte, 32)
	if _, err := io.ReadFull(hkdf.New(sha512.New, sessionKey, []byte("Pair-Setup-Accessory-Sign-Salt"), []byte("Pair-Setup-Accessory-Sign-Info")), accessoryX); err != nil {
		return wirelessPeerDeviceInfo{}, err
	}
	var signBuf bytes.Buffer
	signBuf.Write(accessoryX)
	signBuf.WriteString(hostID)
	signBuf.Write(pub)
	sig := ed25519.Sign(priv, signBuf.Bytes())

	hostInfoOPACK, err := opack.Encode(map[string]any{
		"altIRK":                      r.hostAltIRK,
		"btAddr":                      "11:22:33:44:55:66",
		"mac":                         []byte{0x11, 0x22, 0x33, 0x44, 0x55, 0x66},
		"remotepairing_serial_number": "IPAVAULT0001",
		"accountID":                   hostID,
		"remotepairing_udid":          "",
		"model":                       pairableHostModel,
		"name":                        r.displayName,
	})
	if err != nil {
		return wirelessPeerDeviceInfo{}, fmt.Errorf("encode host accessory OPACK info: %w", err)
	}

	var plainM6 wirelessTLVBuffer
	plainM6.writeData(tlvIdentifier, []byte(hostID))
	plainM6.writeData(tlvPublicKey, pub)
	plainM6.writeData(tlvSignature, sig)
	plainM6.writeData(tlvInfo, hostInfoOPACK)

	copy(nonce[4:], "PS-Msg06")
	encM6 := setupCipher.Seal(nil, nonce, plainM6.bytes(), nil)

	var m6 wirelessTLVBuffer
	m6.writeData(tlvEncryptedData, encM6)
	m6.writeByte(tlvState, 0x06)
	if err := r.sendPairingTLV(m6.bytes()); err != nil {
		return wirelessPeerDeviceInfo{}, fmt.Errorf("send pair-setup M6: %w", err)
	}

	return peerInfo, nil
}

func (a *App) runWirelessPairableHostSession(ctx context.Context, sess *wirelessPairSession, targetEP *wirelessEndpoint) {
	defer func() {
		sess.cancel()
		a.wirelessPairing.mu.Lock()
		delete(a.wirelessPairing.sessions, sess.id)
		a.wirelessPairing.mu.Unlock()
	}()
	a.runWirelessPairableHostBody(ctx, sess, targetEP)
}

func (a *App) runWirelessPairableHostBody(ctx context.Context, sess *wirelessPairSession, targetEP *wirelessEndpoint) {
	fail := func(err error) {
		sess.mu.Lock()
		wasCancelled := sess.cancelled
		sess.mu.Unlock()
		if wasCancelled || errors.Is(err, context.Canceled) {
			a.emitWirelessPairEvent(WirelessPairEventDTO{
				SessionID: sess.id,
				DeviceID:  sess.deviceID,
				State:     "cancelled",
				Message:   "Wireless pairing cancelled",
			})
			return
		}
		cleanErr := sanitizeLogText(err.Error())
		a.addLog("error", "install", "iOS 27+ wireless pairable-host pairing failed", cleanErr)
		a.emitWirelessPairEvent(WirelessPairEventDTO{
			SessionID: sess.id,
			DeviceID:  sess.deviceID,
			State:     "failed",
			Error:     cleanErr,
		})
	}

	// Prefer dual-stack TCP so macOS Bonjour IPv6/IPv4 clients can both connect;
	// fall back to tcp4 if IPv6 is disabled on the host.
	listener, err := net.Listen("tcp", ":0")
	if err != nil {
		listener, err = net.Listen("tcp4", ":0")
		if err != nil {
			fail(fmt.Errorf("启动无线配对监听失败 (listen failed): %w", err))
			return
		}
	}
	defer listener.Close()

	// Unblock Accept immediately if session is cancelled or times out.
	stopAccept := make(chan struct{})
	defer close(stopAccept)
	go func() {
		select {
		case <-ctx.Done():
			_ = listener.Close()
		case <-stopAccept:
		}
	}()

	port := listener.Addr().(*net.TCPAddr).Port
	displayName := defaultPairableHostDisplayName()
	hostID, pub, priv, err := generateWirelessHostIdentity(displayName)
	if err != nil {
		fail(err)
		return
	}
	hostAltIRK := make([]byte, 16)
	if _, err := io.ReadFull(rand.Reader, hostAltIRK); err != nil {
		fail(err)
		return
	}

	adv, err := startPairableHostAdvertiser(ctx, displayName, hostID, hostAltIRK, port)
	if err != nil {
		fail(err)
		return
	}
	defer adv.Close()

	if adv.summary != "" {
		a.addLog("info", "install", "Advertising iOS 27+ wireless pairable host", adv.summary)
	}
	if adv.warn != "" {
		a.addLog("warn", "install", "Wireless pairable-host advertiser notice", adv.warn)
	}

	var advAsyncErr error
	var advErrMu sync.Mutex
	if adv.errCh != nil || adv.infoCh != nil {
		go func() {
			for {
				select {
				case aErr, ok := <-adv.errCh:
					if !ok || aErr == nil {
						return
					}
					advErrMu.Lock()
					advAsyncErr = aErr
					advErrMu.Unlock()
					_ = listener.Close()
					return
				case info, ok := <-adv.infoCh:
					if !ok {
						adv.infoCh = nil
						continue
					}
					if info != "" {
						a.addLog("info", "install", "Wireless pairable-host status updated", info)
					}
				case <-stopAccept:
					return
				case <-ctx.Done():
					return
				}
			}
		}()
	}

	a.emitWirelessPairEvent(WirelessPairEventDTO{
		SessionID: sess.id,
		DeviceID:  sess.deviceID,
		State:     "advertising",
		HostName:  displayName,
		Message:   fmt.Sprintf("请在 iPhone 打开「设置 → 隐私与安全性 → 开发者模式 → 其他设备」并点击 %s", displayName),
	})

	conn, responder, err := acceptFirstWirelessHandshake(
		ctx,
		listener,
		displayName,
		hostAltIRK,
		func(level, msg, detail string) {
			a.addLog(level, "install", msg, detail)
		},
	)
	if err != nil {
		advErrMu.Lock()
		asyncErr := advAsyncErr
		advErrMu.Unlock()
		if asyncErr != nil {
			fail(asyncErr)
			return
		}
		fail(fmt.Errorf("等待 iOS 设备发起配对连接超时或已取消 (accept/handshake failed): %w", err))
		return
	}
	defer conn.Close()
	a.addLog("info", "install", "Completed iOS 27+ wireless pairing handshake", fmt.Sprintf("family=%s", remoteAddrFamily(conn.RemoteAddr())))
	// Keep mDNS advertisement alive until pairing finishes (defer adv.Close());
	// sending an early TTL=0 goodbye packet right after Accept() causes iOS 27
	// to immediately abort with "The connection was interrupted."

	stopConn := make(chan struct{})
	defer close(stopConn)
	go func() {
		select {
		case <-ctx.Done():
			_ = conn.Close()
		case <-stopConn:
		}
	}()

	peerInfo, err := responder.acceptPairSetup(
		ctx,
		hostID,
		pub,
		priv,
		func(pin string) {
			a.addLog("info", "install", "Received Pair-Setup M1; generated 6-digit PIN and sent M2", displayName)
			a.emitWirelessPairEvent(WirelessPairEventDTO{
				SessionID: sess.id,
				DeviceID:  sess.deviceID,
				State:     "display_pin",
				Pin:       pin,
				HostName:  displayName,
				Message:   "请在 iPhone 上输入电脑显示的 6 位配对码",
			})
		},
		func() {
			a.addLog("info", "install", "Received Pair-Setup M3; verifying 6-digit PIN", displayName)
			a.emitWirelessPairEvent(WirelessPairEventDTO{
				SessionID: sess.id,
				DeviceID:  sess.deviceID,
				State:     "verifying",
				HostName:  displayName,
				Message:   "正在校验配对凭据…",
			})
		},
	)
	if err != nil {
		fail(err)
		return
	}

	var fallbackUDID, fallbackName, fallbackModel, fallbackOS, fallbackSvc, fallbackHost string
	var fallbackPort int
	if targetEP != nil {
		fallbackUDID = targetEP.UDID
		fallbackName = targetEP.Name
		fallbackModel = targetEP.Model
		fallbackOS = targetEP.OSVersion
		fallbackSvc = targetEP.ServiceID
		fallbackPort = targetEP.Port
		if len(targetEP.IPv4) > 0 {
			fallbackHost = targetEP.IPv4[0]
		}
	}
	if fallbackHost == "" {
		if ra, ok := conn.RemoteAddr().(*net.TCPAddr); ok && ra.IP != nil {
			fallbackHost = ra.IP.String()
		}
	}

	udid := firstNonEmpty(peerInfo.UDID, fallbackUDID)
	if !isSafeWirelessUDID(udid) {
		fail(errors.New("device did not report a valid UDID in pairing record"))
		return
	}

	now := time.Now().Format(time.RFC3339)
	model := firstNonEmpty(peerInfo.Model, fallbackModel)
	rec := wirelessPairingRecord{
		UDID:            udid,
		Name:            firstNonEmpty(peerInfo.Name, fallbackName, udid),
		Model:           model,
		DeviceClass:     inferDeviceClassFromModel(model),
		OSVersion:       fallbackOS,
		HostID:          hostID,
		HostName:        displayName,
		HostAltIRK:      base64.StdEncoding.EncodeToString(hostAltIRK),
		PrivateKey:      base64.StdEncoding.EncodeToString(priv.Seed()),
		PublicKey:       base64.StdEncoding.EncodeToString(pub),
		AltIRK:          base64.StdEncoding.EncodeToString(peerInfo.AltIRK),
		AccountID:       peerInfo.AccountID,
		LastServiceID:   fallbackSvc,
		LastHost:        fallbackHost,
		LastPort:        fallbackPort,
		PairedAt:        now,
		LastConnectedAt: now,
	}
	if err := saveWirelessPairing(rec); err != nil {
		fail(err)
		return
	}

	if targetEP != nil {
		a.wirelessDiscovery.bindUDID(targetEP.ID, udid)
	}
	// Best-effort RSD metadata probe right after pairing (while device is unlocked)
	// so OSVersion and ProductType are populated before the frontend refreshes devices.
	if rec.OSVersion == "" || rec.Model == "" {
		select {
		case <-time.After(1200 * time.Millisecond):
			_ = a.probeWirelessDeviceMetadata(ctx, udid)
		case <-ctx.Done():
		}
	}
	a.addLog("success", "install", "iOS 27+ wireless device paired via pairable-host", rec.Name)
	a.emitWirelessPairEvent(WirelessPairEventDTO{
		SessionID: sess.id,
		DeviceID:  sess.deviceID,
		State:     "paired",
		HostName:  displayName,
		Message:   "无线配对已完成",
		UDID:      udid,
	})
}
