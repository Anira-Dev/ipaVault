package main

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"math/bits"
	"net"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/grandcat/zeroconf"
	"github.com/miekg/dns"
)

const (
	remotePairingServiceType = "_remotepairing._tcp"
	remotePairingDomain      = "local."
	wirelessScanTimeout      = 3 * time.Second
	wirelessCacheTTL         = 5 * time.Second
)

// WirelessCandidateDTO describes a LAN iOS/iPadOS/tvOS device discovered via
// _remotepairing._tcp or loaded from local wireless pairing records.
// Raw LAN IP addresses and ports stay strictly in backend memory.
type WirelessCandidateDTO struct {
	ID        string `json:"id"`
	UDID      string `json:"udid,omitempty"`
	Name      string `json:"name"`
	OSVersion string `json:"osVersion,omitempty"`
	Paired    bool   `json:"paired"`
	Online    bool   `json:"online"`
}

// wirelessEndpoint keeps raw LAN addressing strictly in backend memory, indexed
// by candidate DeviceID and matched UDID.
type wirelessEndpoint struct {
	ID        string
	ServiceID string
	AuthTag   string
	Name      string
	Model     string
	OSVersion string
	UDID      string
	HostName  string
	IPv4      []string
	IPv6      []string
	Port      int
	LastSeen  time.Time
}

// wirelessDiscoveryState caches recent mDNS discoveries and allows injecting a
// mock scanner in unit tests.
type wirelessDiscoveryState struct {
	mu          sync.RWMutex
	lastScanAt  time.Time
	byID        map[string]wirelessEndpoint
	byUDID      map[string]wirelessEndpoint
	lastEntries []wirelessEndpoint
	scanFn      func(ctx context.Context) ([]wirelessEndpoint, error)
}

func newWirelessDiscoveryState() *wirelessDiscoveryState {
	return &wirelessDiscoveryState{
		byID:   make(map[string]wirelessEndpoint),
		byUDID: make(map[string]wirelessEndpoint),
		scanFn: browseRemotePairingMDNS,
	}
}

func (s *wirelessDiscoveryState) scan(ctx context.Context, force bool) ([]wirelessEndpoint, error) {
	if s == nil {
		return nil, nil
	}
	if !force {
		s.mu.RLock()
		if !s.lastScanAt.IsZero() && time.Since(s.lastScanAt) < wirelessCacheTTL {
			cp := append([]wirelessEndpoint(nil), s.lastEntries...)
			s.mu.RUnlock()
			return cp, nil
		}
		s.mu.RUnlock()
	}

	scanFn := s.scanFn
	if scanFn == nil {
		scanFn = browseRemotePairingMDNS
	}
	if ctx == nil {
		ctx = context.Background()
	}
	scanCtx, cancel := context.WithTimeout(ctx, wirelessScanTimeout)
	defer cancel()

	entries, err := scanFn(scanCtx)
	if err != nil && len(entries) == 0 {
		return nil, err
	}

	now := time.Now()
	s.mu.Lock()
	s.lastScanAt = now
	s.lastEntries = append([]wirelessEndpoint(nil), entries...)
	for _, ep := range entries {
		ep.LastSeen = now
		if ep.ID != "" {
			s.byID[ep.ID] = ep
		}
		if ep.UDID != "" {
			s.byUDID[ep.UDID] = ep
		}
	}
	s.mu.Unlock()
	return entries, nil
}

func (s *wirelessDiscoveryState) lookupEndpoint(idOrUDID string) (wirelessEndpoint, bool) {
	if s == nil {
		return wirelessEndpoint{}, false
	}
	key := strings.TrimSpace(idOrUDID)
	if key == "" {
		return wirelessEndpoint{}, false
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	if ep, ok := s.byID[key]; ok {
		return ep, true
	}
	if ep, ok := s.byUDID[key]; ok {
		return ep, true
	}
	return wirelessEndpoint{}, false
}

func (s *wirelessDiscoveryState) bindUDID(deviceID, udid string) {
	if s == nil || deviceID == "" || udid == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if ep, ok := s.byID[deviceID]; ok {
		ep.UDID = udid
		s.byID[deviceID] = ep
		s.byUDID[udid] = ep
	}
}

func browseRemotePairingMDNS(ctx context.Context) ([]wirelessEndpoint, error) {
	var (
		mu      sync.Mutex
		merged  = make(map[string]wirelessEndpoint)
		ordered []string
		wg      sync.WaitGroup
		errMu   sync.Mutex
		errs    []error
	)

	addEndpoint := func(ep wirelessEndpoint) {
		if ep.ID == "" || ep.Port <= 0 {
			return
		}
		mu.Lock()
		if existing, ok := merged[ep.ID]; ok {
			merged[ep.ID] = mergeWirelessEndpoint(existing, ep)
		} else {
			merged[ep.ID] = ep
			ordered = append(ordered, ep.ID)
		}
		mu.Unlock()
	}

	// Strategy 1: Per-interface UDP mDNS QU (unicast-response) query.
	// On Windows Public Wi-Fi profiles, Windows Defender Firewall blocks inbound
	// multicast UDP 5353, causing standard zeroconf multicast listeners to return
	// 0 results. Setting the RFC 6762 QU bit (0x8000) from an ephemeral UDP port
	// elicits a unicast reply that traverses stateful host firewalls cleanly.
	wg.Add(1)
	go func() {
		defer wg.Done()
		eps, err := browseRemotePairingMDNSUnicast(ctx)
		if err != nil {
			errMu.Lock()
			errs = append(errs, err)
			errMu.Unlock()
		}
		for _, ep := range eps {
			addEndpoint(ep)
		}
	}()

	// Strategy 2: Standard multicast zeroconf browse (covers responders that
	// only send multicast replies or advertise over IPv6 link-local).
	wg.Add(1)
	go func() {
		defer wg.Done()
		resolver, err := zeroconf.NewResolver(zeroconf.SelectIPTraffic(zeroconf.IPv4AndIPv6))
		if err != nil {
			resolver, err = zeroconf.NewResolver(zeroconf.SelectIPTraffic(zeroconf.IPv4))
			if err != nil {
				errMu.Lock()
				errs = append(errs, fmt.Errorf("failed to initialize mDNS resolver: %w", err))
				errMu.Unlock()
				return
			}
		}

		entriesCh := make(chan *zeroconf.ServiceEntry, 32)
		done := make(chan struct{})
		go func() {
			defer close(done)
			for entry := range entriesCh {
				if entry == nil || entry.Port <= 0 {
					continue
				}
				addEndpoint(parseMDNSServiceEntry(entry))
			}
		}()

		browseErr := resolver.Browse(ctx, remotePairingServiceType, remotePairingDomain, entriesCh)
		if browseErr == nil {
			<-ctx.Done()
		} else {
			errMu.Lock()
			errs = append(errs, fmt.Errorf("mDNS browse for %s failed: %w", remotePairingServiceType, browseErr))
			errMu.Unlock()
		}
		<-done
	}()

	wg.Wait()

	mu.Lock()
	out := make([]wirelessEndpoint, 0, len(ordered))
	for _, id := range ordered {
		out = append(out, merged[id])
	}
	mu.Unlock()

	if len(out) == 0 && len(errs) > 0 {
		return nil, errs[0]
	}
	return out, nil
}

// browseRemotePairingMDNSUnicast sends RFC 6762 QU (unicast-response) PTR
// queries for _remotepairing._tcp.local. from each active non-loopback IPv4
// interface and parses PTR/SRV/TXT/A/AAAA records from replies.
func browseRemotePairingMDNSUnicast(ctx context.Context) ([]wirelessEndpoint, error) {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil, err
	}

	var localIPs []net.IP
	seenIP := make(map[string]bool)
	for _, ifi := range ifaces {
		if (ifi.Flags&net.FlagUp) == 0 || (ifi.Flags&net.FlagMulticast) == 0 || (ifi.Flags&net.FlagLoopback) != 0 {
			continue
		}
		addrs, err := ifi.Addrs()
		if err != nil {
			continue
		}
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
			if !seenIP[s] {
				seenIP[s] = true
				localIPs = append(localIPs, v4)
			}
		}
	}
	if len(localIPs) == 0 {
		return nil, nil
	}

	queryName := remotePairingServiceType + "." + remotePairingDomain
	qMsg := new(dns.Msg)
	qMsg.Question = []dns.Question{{
		Name:   queryName,
		Qtype:  dns.TypePTR,
		Qclass: dns.ClassINET | (1 << 15), // QU bit: request unicast reply
	}}
	queryPkt, err := qMsg.Pack()
	if err != nil {
		return nil, err
	}

	mdnsDst := &net.UDPAddr{IP: net.IPv4(224, 0, 0, 251), Port: 5353}
	deadline, hasDeadline := ctx.Deadline()
	if !hasDeadline {
		deadline = time.Now().Add(wirelessScanTimeout)
	}

	var (
		mu   sync.Mutex
		list []wirelessEndpoint
		wg   sync.WaitGroup
	)
	for _, lip := range localIPs {
		lip := lip
		wg.Add(1)
		go func() {
			defer wg.Done()
			conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: lip, Port: 0})
			if err != nil {
				return
			}
			defer conn.Close()
			_ = conn.SetReadDeadline(deadline)

			// Send initial query + one retry after 700ms to guard against UDP loss.
			_, _ = conn.WriteToUDP(queryPkt, mdnsDst)
			retryTimer := time.AfterFunc(700*time.Millisecond, func() {
				if ctx.Err() == nil {
					_, _ = conn.WriteToUDP(queryPkt, mdnsDst)
				}
			})
			defer retryTimer.Stop()

			go func() {
				<-ctx.Done()
				_ = conn.SetReadDeadline(time.Now())
			}()

			buf := make([]byte, 16384)
			for {
				n, src, rErr := conn.ReadFromUDP(buf)
				if rErr != nil {
					return
				}
				var resp dns.Msg
				if uErr := resp.Unpack(buf[:n]); uErr != nil {
					continue
				}
				eps := parseMDNSMessageEndpoints(&resp, src.IP)
				if len(eps) > 0 {
					mu.Lock()
					list = append(list, eps...)
					mu.Unlock()
				}
			}
		}()
	}
	wg.Wait()
	return list, nil
}

func parseMDNSMessageEndpoints(msg *dns.Msg, srcIP net.IP) []wirelessEndpoint {
	if msg == nil {
		return nil
	}
	allRRs := make([]dns.RR, 0, len(msg.Answer)+len(msg.Extra))
	allRRs = append(allRRs, msg.Answer...)
	allRRs = append(allRRs, msg.Extra...)

	svcSuffix := strings.ToLower("." + remotePairingServiceType + "." + remotePairingDomain)
	ptrs := make(map[string]bool)
	srvs := make(map[string]*dns.SRV)
	txts := make(map[string][]string)
	ipv4ByHost := make(map[string][]net.IP)
	ipv6ByHost := make(map[string][]net.IP)

	for _, rr := range allRRs {
		switch r := rr.(type) {
		case *dns.PTR:
			if strings.EqualFold(r.Hdr.Name, remotePairingServiceType+"."+remotePairingDomain) {
				ptrs[strings.ToLower(r.Ptr)] = true
			}
		case *dns.SRV:
			srvs[strings.ToLower(r.Hdr.Name)] = r
		case *dns.TXT:
			txts[strings.ToLower(r.Hdr.Name)] = append(txts[strings.ToLower(r.Hdr.Name)], r.Txt...)
		case *dns.A:
			h := strings.ToLower(r.Hdr.Name)
			if r.A != nil {
				ipv4ByHost[h] = append(ipv4ByHost[h], r.A)
			}
		case *dns.AAAA:
			h := strings.ToLower(r.Hdr.Name)
			if r.AAAA != nil {
				ipv6ByHost[h] = append(ipv6ByHost[h], r.AAAA)
			}
		}
	}

	// Also accept replies that carry SRV directly without PTR.
	for name := range srvs {
		if strings.HasSuffix(name, svcSuffix) {
			ptrs[name] = true
		}
	}

	var out []wirelessEndpoint
	for fqdnLower := range ptrs {
		srv, ok := srvs[fqdnLower]
		if !ok || srv.Port == 0 {
			continue
		}
		fullName := srv.Hdr.Name
		instance := fullName
		if idx := strings.Index(strings.ToLower(fullName), svcSuffix); idx > 0 {
			instance = fullName[:idx]
		}
		hostKey := strings.ToLower(srv.Target)
		v4s := append([]net.IP(nil), ipv4ByHost[hostKey]...)
		if len(v4s) == 0 && srcIP != nil && srcIP.To4() != nil {
			v4s = append(v4s, srcIP.To4())
		}
		v6s := append([]net.IP(nil), ipv6ByHost[hostKey]...)

		entry := &zeroconf.ServiceEntry{
			ServiceRecord: zeroconf.ServiceRecord{
				Instance: instance,
				Service:  remotePairingServiceType,
				Domain:   remotePairingDomain,
			},
			HostName: srv.Target,
			Port:     int(srv.Port),
			Text:     txts[fqdnLower],
			AddrIPv4: v4s,
			AddrIPv6: v6s,
		}
		out = append(out, parseMDNSServiceEntry(entry))
	}
	return out
}

func parseMDNSServiceEntry(entry *zeroconf.ServiceEntry) wirelessEndpoint {
	txt := parseMDNSTXTRecords(entry.Text)

	instance := strings.TrimSpace(entry.Instance)
	// Strip escaped spaces/backslashes that some Bonjour responders emit.
	instance = strings.ReplaceAll(instance, `\.`, ".")
	instance = strings.ReplaceAll(instance, `\ `, " ")

	serviceID := firstNonEmpty(txt["identifier"], txt["id"], txt["serviceidentifier"], instance)
	name := firstNonEmpty(txt["name"], txt["devicename"], txt["displayname"], trimLocalHostSuffix(entry.HostName), instance)
	model := firstNonEmpty(txt["model"], txt["deviceclass"], txt["producttype"])
	osVer := firstNonEmpty(txt["osversion"], txt["productversion"], txt["sysver"])
	udid := firstNonEmpty(txt["udid"], txt["remotepairing_udid"], txt["uniquedeviceid"])
	authTag := firstNonEmpty(txt["authtag"], txt["auth_tag"])

	id := serviceID
	if id == "" {
		id = fmt.Sprintf("%s:%d", strings.TrimSuffix(entry.HostName, "."), entry.Port)
	}

	ipv4 := make([]string, 0, len(entry.AddrIPv4))
	for _, ip := range entry.AddrIPv4 {
		if ip != nil && !ip.IsLoopback() && !ip.IsUnspecified() {
			ipv4 = append(ipv4, ip.String())
		}
	}
	ipv6 := make([]string, 0, len(entry.AddrIPv6))
	for _, ip := range entry.AddrIPv6 {
		if ip != nil && !ip.IsLoopback() && !ip.IsUnspecified() {
			ipv6 = append(ipv6, ip.String())
		}
	}

	return wirelessEndpoint{
		ID:        id,
		ServiceID: serviceID,
		AuthTag:   authTag,
		Name:      name,
		Model:     model,
		OSVersion: osVer,
		UDID:      udid,
		HostName:  strings.TrimSuffix(strings.TrimSpace(entry.HostName), "."),
		IPv4:      dedupStrings(ipv4),
		IPv6:      dedupStrings(ipv6),
		Port:      entry.Port,
		LastSeen:  time.Now(),
	}
}

func mergeWirelessEndpoint(a, b wirelessEndpoint) wirelessEndpoint {
	out := a
	if out.ServiceID == "" {
		out.ServiceID = b.ServiceID
	}
	if out.AuthTag == "" {
		out.AuthTag = b.AuthTag
	}
	if out.Name == "" || out.Name == out.ID {
		if b.Name != "" {
			out.Name = b.Name
		}
	}
	if out.Model == "" {
		out.Model = b.Model
	}
	if out.OSVersion == "" {
		out.OSVersion = b.OSVersion
	}
	if out.UDID == "" {
		out.UDID = b.UDID
	}
	if out.HostName == "" {
		out.HostName = b.HostName
	}
	if b.Port > 0 {
		out.Port = b.Port
	}
	out.IPv4 = dedupStrings(append(out.IPv4, b.IPv4...))
	out.IPv6 = dedupStrings(append(out.IPv6, b.IPv6...))
	if b.LastSeen.After(out.LastSeen) {
		out.LastSeen = b.LastSeen
	}
	return out
}

func parseMDNSTXTRecords(records []string) map[string]string {
	out := make(map[string]string, len(records))
	for _, raw := range records {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		k, v, ok := strings.Cut(raw, "=")
		if !ok {
			continue
		}
		key := strings.ToLower(strings.TrimSpace(k))
		val := strings.TrimSpace(v)
		if key != "" && val != "" {
			out[key] = val
		}
	}
	return out
}

func trimLocalHostSuffix(host string) string {
	h := strings.TrimSpace(host)
	h = strings.TrimSuffix(h, ".")
	h = strings.TrimSuffix(h, ".local")
	return h
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}

func dedupStrings(items []string) []string {
	if len(items) <= 1 {
		return items
	}
	seen := make(map[string]bool, len(items))
	out := make([]string, 0, len(items))
	for _, it := range items {
		if it != "" && !seen[it] {
			seen[it] = true
			out = append(out, it)
		}
	}
	return out
}

// computeWirelessAuthTag implements Apple's _remotepairing._tcp mDNS authTag
// derivation: SipHash-2-4(key=altIRK, msg=serviceIdentifier) -> first 6 bytes
// of the 8-byte little-endian output in reverse order.
func computeWirelessAuthTag(altIRK []byte, serviceIdentifier string) ([6]byte, bool) {
	var tag [6]byte
	if len(altIRK) != 16 || serviceIdentifier == "" {
		return tag, false
	}
	k0 := binary.LittleEndian.Uint64(altIRK[:8])
	k1 := binary.LittleEndian.Uint64(altIRK[8:16])
	h := sipHash24(k0, k1, []byte(serviceIdentifier))
	var le [8]byte
	binary.LittleEndian.PutUint64(le[:], h)
	for i := 0; i < 6; i++ {
		tag[i] = le[5-i]
	}
	return tag, true
}

func validateWirelessAuthTag(altIRK []byte, serviceIdentifier, authTagB64 string) bool {
	if len(altIRK) != 16 || serviceIdentifier == "" || authTagB64 == "" {
		return false
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(authTagB64))
	if err != nil {
		raw, err = base64.RawStdEncoding.DecodeString(strings.TrimSpace(authTagB64))
		if err != nil {
			return false
		}
	}
	if len(raw) != 6 {
		return false
	}
	expected, ok := computeWirelessAuthTag(altIRK, serviceIdentifier)
	if !ok {
		return false
	}
	for i := 0; i < 6; i++ {
		if expected[i] != raw[i] {
			return false
		}
	}
	return true
}

// sipHash24 computes standard SipHash-2-4 over msg with 128-bit key (k0, k1).
func sipHash24(k0, k1 uint64, msg []byte) uint64 {
	v0 := uint64(0x736f6d6570736575) ^ k0
	v1 := uint64(0x646f72616e646f6d) ^ k1
	v2 := uint64(0x6c7967656e657261) ^ k0
	v3 := uint64(0x7465646279746573) ^ k1

	sipRound := func() {
		v0 += v1
		v1 = bits.RotateLeft64(v1, 13)
		v1 ^= v0
		v0 = bits.RotateLeft64(v0, 32)
		v2 += v3
		v3 = bits.RotateLeft64(v3, 16)
		v3 ^= v2
		v0 += v3
		v3 = bits.RotateLeft64(v3, 21)
		v3 ^= v0
		v2 += v1
		v1 = bits.RotateLeft64(v1, 17)
		v1 ^= v2
		v2 = bits.RotateLeft64(v2, 32)
	}

	n := len(msg)
	blocks := n / 8
	for i := 0; i < blocks; i++ {
		m := binary.LittleEndian.Uint64(msg[i*8 : i*8+8])
		v3 ^= m
		sipRound()
		sipRound()
		v0 ^= m
	}

	b := uint64(n&0xff) << 56
	rem := msg[blocks*8:]
	for i := 0; i < len(rem); i++ {
		b |= uint64(rem[i]) << (8 * uint(i))
	}
	v3 ^= b
	sipRound()
	sipRound()
	v0 ^= b

	v2 ^= 0xff
	sipRound()
	sipRound()
	sipRound()
	sipRound()

	return v0 ^ v1 ^ v2 ^ v3
}

// matchEndpointToPairing matches an mDNS _remotepairing._tcp service against
// saved local wireless pairing records using Apple's SipHash-2-4 authTag first,
// falling back to UDID or last-seen service identifier.
func matchEndpointToPairing(ep wirelessEndpoint, pairings []wirelessPairingRecord) (*wirelessPairingRecord, bool) {
	for i := range pairings {
		rec := &pairings[i]
		if ep.UDID != "" && strings.EqualFold(ep.UDID, rec.UDID) {
			return rec, true
		}
		if altIRK, err := rec.altIRKBytes(); err == nil && len(altIRK) == 16 {
			if validateWirelessAuthTag(altIRK, ep.ServiceID, ep.AuthTag) {
				return rec, true
			}
		}
	}
	for i := range pairings {
		rec := &pairings[i]
		if rec.LastServiceID != "" && ep.ServiceID != "" && strings.EqualFold(rec.LastServiceID, ep.ServiceID) {
			return rec, true
		}
	}
	return nil, false
}

func inferDeviceClassFromModel(model string) string {
	lower := strings.ToLower(strings.TrimSpace(model))
	switch {
	case strings.HasPrefix(lower, "ipad"):
		return "iPad"
	case strings.HasPrefix(lower, "appletv"):
		return "AppleTV"
	case strings.HasPrefix(lower, "watch"):
		return "Watch"
	case strings.HasPrefix(lower, "realitydevice"), strings.HasPrefix(lower, "vision"):
		return "Vision"
	default:
		return "iPhone"
	}
}

// buildWirelessCandidates combines live mDNS discoveries with locally persisted
// wireless pairing records. Paired devices that are currently online are matched
// by authTag/UDID and carry their UDID; offline paired records remain listed with
// Online=false so the user can see and manage them.
func buildWirelessCandidates(discovered []wirelessEndpoint, pairings []wirelessPairingRecord, state *wirelessDiscoveryState) []WirelessCandidateDTO {
	matchedUDIDs := make(map[string]bool, len(pairings))
	out := make([]WirelessCandidateDTO, 0, len(discovered)+len(pairings))

	for _, ep := range discovered {
		cand := WirelessCandidateDTO{
			ID:        ep.ID,
			UDID:      ep.UDID,
			Name:      firstNonEmpty(ep.Name, ep.ID),
			OSVersion: ep.OSVersion,
			Paired:    false,
			Online:    true,
		}
		if rec, ok := matchEndpointToPairing(ep, pairings); ok {
			cand.Paired = true
			cand.UDID = rec.UDID
			cand.Name = firstNonEmpty(rec.Name, ep.Name, rec.UDID)
			cand.OSVersion = firstNonEmpty(ep.OSVersion, rec.OSVersion)
			matchedUDIDs[rec.UDID] = true
			if state != nil {
				state.bindUDID(ep.ID, rec.UDID)
			}
		}
		out = append(out, cand)
	}

	for _, rec := range pairings {
		if matchedUDIDs[rec.UDID] {
			continue
		}
		out = append(out, WirelessCandidateDTO{
			ID:        rec.UDID,
			UDID:      rec.UDID,
			Name:      firstNonEmpty(rec.Name, rec.UDID),
			OSVersion: rec.OSVersion,
			Paired:    true,
			Online:    false,
		})
	}

	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Online != out[j].Online {
			return out[i].Online
		}
		if out[i].Paired != out[j].Paired {
			return out[i].Paired
		}
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	return out
}

// mergeConnectedDevices merges usbmuxd devices with paired wireless devices,
// always preferring the USB/usbmuxd channel when the same UDID is online on both.
func mergeConnectedDevices(usbDevices []AppleDeviceDTO, discovered []wirelessEndpoint, pairings []wirelessPairingRecord, state *wirelessDiscoveryState) []AppleDeviceDTO {
	seenUDID := make(map[string]bool, len(usbDevices)+len(pairings))
	out := make([]AppleDeviceDTO, 0, len(usbDevices)+len(pairings))

	for _, d := range usbDevices {
		if d.UDID == "" || seenUDID[d.UDID] {
			continue
		}
		seenUDID[d.UDID] = true
		d.Paired = true
		d.Online = true
		if d.ConnectionType == "" {
			d.ConnectionType = "USB"
		}
		out = append(out, d)
	}

	onlineByUDID := make(map[string]wirelessEndpoint, len(discovered))
	for _, ep := range discovered {
		if rec, ok := matchEndpointToPairing(ep, pairings); ok {
			onlineByUDID[rec.UDID] = ep
			if state != nil {
				state.bindUDID(ep.ID, rec.UDID)
			}
		}
	}

	wirelessRows := make([]AppleDeviceDTO, 0, len(pairings))
	for _, rec := range pairings {
		if rec.UDID == "" || seenUDID[rec.UDID] {
			continue
		}
		seenUDID[rec.UDID] = true
		ep, online := onlineByUDID[rec.UDID]
		name := firstNonEmpty(rec.Name, ep.Name, rec.UDID)
		model := firstNonEmpty(rec.Model, ep.Model)
		devClass := firstNonEmpty(rec.DeviceClass, inferDeviceClassFromModel(model))
		osVer := firstNonEmpty(ep.OSVersion, rec.OSVersion)
		wirelessRows = append(wirelessRows, AppleDeviceDTO{
			UDID:           rec.UDID,
			Name:           name,
			Model:          model,
			DeviceClass:    devClass,
			OSVersion:      osVer,
			ConnectionType: "Wireless",
			Paired:         true,
			Online:         online,
		})
	}

	sort.SliceStable(wirelessRows, func(i, j int) bool {
		if wirelessRows[i].Online != wirelessRows[j].Online {
			return wirelessRows[i].Online
		}
		return strings.ToLower(wirelessRows[i].Name) < strings.ToLower(wirelessRows[j].Name)
	})

	return append(out, wirelessRows...)
}

// ScanWirelessDevices actively scans the LAN for _remotepairing._tcp devices
// (3s timeout) and merges them with locally persisted wireless pairing records.
func (a *App) ScanWirelessDevices() ([]WirelessCandidateDTO, error) {
	ctx := a.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	pairings := loadAllWirelessPairings()
	discovered, err := a.wirelessDiscovery.scan(ctx, true)
	if err != nil && len(pairings) == 0 {
		return []WirelessCandidateDTO{}, err
	}
	return buildWirelessCandidates(discovered, pairings, a.wirelessDiscovery), nil
}

// dialWirelessEndpoint attempts TCP connections to the discovered endpoint's
// IPv4, IPv6, and resolved mDNS hostname addresses in order.
func dialWirelessEndpoint(ctx context.Context, ep wirelessEndpoint, port int, timeout time.Duration) (conn net.Conn, dialedHost string, err error) {
	if port <= 0 {
		port = ep.Port
	}
	if port <= 0 {
		return nil, "", fmt.Errorf("invalid target port %d for wireless device", port)
	}

	candidates := make([]string, 0, len(ep.IPv4)+len(ep.IPv6)+1)
	for _, ip := range ep.IPv4 {
		candidates = append(candidates, ip)
	}
	for _, ip := range ep.IPv6 {
		// Skip link-local IPv6 without zone scope; hostname resolution handles scoped addresses.
		parsed := net.ParseIP(ip)
		if parsed != nil && parsed.IsLinkLocalUnicast() && !strings.Contains(ip, "%") {
			continue
		}
		candidates = append(candidates, ip)
	}
	if ep.HostName != "" {
		host := ep.HostName
		if !strings.HasSuffix(host, ".local") && !strings.Contains(host, ".") {
			host += ".local"
		}
		candidates = append(candidates, host)
	}
	candidates = dedupStrings(candidates)
	if len(candidates) == 0 {
		return nil, "", fmt.Errorf("no reachable network address discovered for wireless device")
	}

	var lastErr error
	for _, host := range candidates {
		if ctx.Err() != nil {
			return nil, "", ctx.Err()
		}
		target := net.JoinHostPort(host, fmt.Sprintf("%d", port))
		dialer := net.Dialer{Timeout: timeout}
		c, dErr := dialer.DialContext(ctx, "tcp", target)
		if dErr == nil {
			return c, host, nil
		}
		lastErr = dErr
	}
	return nil, "", fmt.Errorf("unable to connect to wireless device on Wi-Fi: %w", lastErr)
}
