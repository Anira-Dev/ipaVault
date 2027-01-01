package main

import (
	"bufio"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/danielpaulus/go-ios/ios"
	ioshttp "github.com/danielpaulus/go-ios/ios/http"
	"github.com/danielpaulus/go-ios/ios/tunnel"
	"github.com/danielpaulus/go-ios/ios/tunnel/tlspsk"
)

const (
	cdTunnelMagic                = "CDTunnel"
	cdTunnelRequestedMTU         = 16000
	wirelessTunnelIdleTTL        = 2 * time.Minute
	wirelessDialTimeout          = 10 * time.Second
	wirelessHandshakeTimeout     = 20 * time.Second
	wirelessMetadataProbeTimeout = 15 * time.Second
	wirelessProbeCooldown        = 45 * time.Second
	wirelessEventDevicesUpdated  = "devices:updated"
)

type wirelessDeviceInfo struct {
	UDID        string
	OSVersion   string
	Model       string
	DeviceClass string
}

type cdTunnelParameters struct {
	ServerAddress    string `json:"serverAddress"`
	ServerRSDPort    uint16 `json:"serverRSDPort"`
	ClientParameters struct {
		Address string `json:"address"`
		Netmask string `json:"netmask"`
		Mtu     uint32 `json:"mtu"`
	} `json:"clientParameters"`
}

// shimAwareRsdProvider wraps go-ios's RsdHandshakeResponse so GetPort resolves
// both exact service names (e.g. "com.apple.afc") and iOS 17+/27+ RSD shim
// names ("com.apple.afc.shim.remote").
type shimAwareRsdProvider struct {
	resp ios.RsdHandshakeResponse
}

func (p shimAwareRsdProvider) GetPort(service string) int {
	if port := p.resp.GetPort(service); port > 0 {
		return port
	}
	if !strings.HasSuffix(service, ".shim.remote") {
		if port := p.resp.GetPort(service + ".shim.remote"); port > 0 {
			return port
		}
	}
	return 0
}

func (p shimAwareRsdProvider) GetService(port int) string {
	return p.resp.GetService(port)
}

func (p shimAwareRsdProvider) GetServices() map[string]ios.RsdServiceEntry {
	return p.resp.GetServices()
}

// wirelessFramedIPv6Conn turns the raw TLS-PSK TCP byte stream carrying bare
// IPv6 packets into packet-aligned Read calls required by gVisor's link endpoint.
type wirelessFramedIPv6Conn struct {
	io.WriteCloser
	br *bufio.Reader
}

func newWirelessFramedIPv6Conn(conn io.ReadWriteCloser) *wirelessFramedIPv6Conn {
	return &wirelessFramedIPv6Conn{
		WriteCloser: conn,
		br:          bufio.NewReaderSize(conn, 256*1024),
	}
}

func (c *wirelessFramedIPv6Conn) Read(p []byte) (int, error) {
	const ipv6HeaderLen = 40
	if len(p) < ipv6HeaderLen {
		return 0, fmt.Errorf("wireless tunnel buffer (%d) smaller than IPv6 header", len(p))
	}
	if _, err := io.ReadFull(c.br, p[:ipv6HeaderLen]); err != nil {
		return 0, err
	}
	if p[0]>>4 != 6 {
		return 0, fmt.Errorf("unexpected IP version %d in wireless tunnel stream", p[0]>>4)
	}
	payloadLen := int(binary.BigEndian.Uint16(p[4:6]))
	total := ipv6HeaderLen + payloadLen
	if total > len(p) {
		return 0, fmt.Errorf("wireless tunnel IPv6 packet (%d bytes) exceeds buffer (%d)", total, len(p))
	}
	if _, err := io.ReadFull(c.br, p[ipv6HeaderLen:total]); err != nil {
		return 0, err
	}
	return total, nil
}

// exchangeWirelessCDTunnelParameters executes the CDTunnel JSON handshake over
// the TLS-PSK stream, supporting 16-bit big-endian payload lengths cleanly.
func exchangeWirelessCDTunnelParameters(stream io.ReadWriter) (cdTunnelParameters, error) {
	reqBody, err := json.Marshal(map[string]any{
		"type": "clientHandshakeRequest",
		"mtu":  cdTunnelRequestedMTU,
	})
	if err != nil {
		return cdTunnelParameters{}, err
	}
	if len(reqBody) > 32768 {
		return cdTunnelParameters{}, fmt.Errorf("CDTunnel handshake request too large (%d bytes)", len(reqBody))
	}
	pkt := make([]byte, len(cdTunnelMagic)+2+len(reqBody))
	copy(pkt, cdTunnelMagic)
	binary.BigEndian.PutUint16(pkt[len(cdTunnelMagic):len(cdTunnelMagic)+2], uint16(len(reqBody)))
	copy(pkt[len(cdTunnelMagic)+2:], reqBody)

	if _, err := stream.Write(pkt); err != nil {
		return cdTunnelParameters{}, fmt.Errorf("write CDTunnel handshake request: %w", err)
	}

	hdr := make([]byte, len(cdTunnelMagic)+2)
	if _, err := io.ReadFull(stream, hdr); err != nil {
		return cdTunnelParameters{}, fmt.Errorf("read CDTunnel handshake header: %w", err)
	}
	if string(hdr[:len(cdTunnelMagic)]) != cdTunnelMagic {
		return cdTunnelParameters{}, errors.New("invalid CDTunnel handshake magic header")
	}
	bodyLen := int(binary.BigEndian.Uint16(hdr[len(cdTunnelMagic):]))
	if bodyLen <= 0 || bodyLen > 32768 {
		return cdTunnelParameters{}, fmt.Errorf("invalid CDTunnel handshake length %d", bodyLen)
	}
	body := make([]byte, bodyLen)
	if _, err := io.ReadFull(stream, body); err != nil {
		return cdTunnelParameters{}, fmt.Errorf("read CDTunnel handshake body: %w", err)
	}

	var params cdTunnelParameters
	if err := json.Unmarshal(body, &params); err != nil {
		return cdTunnelParameters{}, fmt.Errorf("decode CDTunnel parameters: %w", err)
	}
	if params.ClientParameters.Address == "" || params.ServerAddress == "" || params.ServerRSDPort == 0 {
		return cdTunnelParameters{}, errors.New("incomplete CDTunnel parameters from device")
	}
	if params.ClientParameters.Mtu < 1280 {
		params.ClientParameters.Mtu = 1500
	}
	return params, nil
}

type activeWirelessTunnel struct {
	udid       string
	device     ios.DeviceEntry
	meta       wirelessDeviceInfo
	controlCon net.Conn
	tlsConn    net.Conn
	listener   net.Listener
	closeOnce  sync.Once
	closed     bool

	mu        sync.Mutex
	refCount  int
	lastUsed  time.Time
	idleTimer *time.Timer
	onClosed  func()
}

func (t *activeWirelessTunnel) Close() error {
	var err error
	t.closeOnce.Do(func() {
		t.mu.Lock()
		t.closed = true
		if t.idleTimer != nil {
			t.idleTimer.Stop()
			t.idleTimer = nil
		}
		cb := t.onClosed
		t.mu.Unlock()

		var errs []error
		if t.listener != nil {
			if e := t.listener.Close(); e != nil {
				errs = append(errs, e)
			}
		}
		if t.tlsConn != nil {
			if e := t.tlsConn.Close(); e != nil {
				errs = append(errs, e)
			}
		}
		if t.controlCon != nil {
			if e := t.controlCon.Close(); e != nil {
				errs = append(errs, e)
			}
		}
		err = errors.Join(errs...)
		if cb != nil {
			cb()
		}
	})
	return err
}

func (t *activeWirelessTunnel) acquire() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.closed {
		return false
	}
	if t.idleTimer != nil {
		t.idleTimer.Stop()
		t.idleTimer = nil
	}
	t.refCount++
	t.lastUsed = time.Now()
	return true
}

func (t *activeWirelessTunnel) release() {
	t.mu.Lock()
	if t.refCount > 0 {
		t.refCount--
	}
	t.lastUsed = time.Now()
	if t.refCount == 0 && !t.closed {
		if t.idleTimer != nil {
			t.idleTimer.Stop()
		}
		t.idleTimer = time.AfterFunc(wirelessTunnelIdleTTL, func() {
			t.mu.Lock()
			shouldClose := t.refCount == 0 && !t.closed && time.Since(t.lastUsed) >= wirelessTunnelIdleTTL
			t.mu.Unlock()
			if shouldClose {
				_ = t.Close()
			}
		})
	}
	t.mu.Unlock()
}

type wirelessTunnelManager struct {
	mu        sync.Mutex
	tunnels   map[string]*activeWirelessTunnel
	probing   map[string]bool
	lastProbe map[string]time.Time
}

func newWirelessTunnelManager() *wirelessTunnelManager {
	return &wirelessTunnelManager{
		tunnels:   make(map[string]*activeWirelessTunnel),
		probing:   make(map[string]bool),
		lastProbe: make(map[string]time.Time),
	}
}

func (m *wirelessTunnelManager) closeUDID(udid string) {
	if m == nil || udid == "" {
		return
	}
	m.mu.Lock()
	t := m.tunnels[udid]
	delete(m.tunnels, udid)
	m.mu.Unlock()
	if t != nil {
		_ = t.Close()
	}
}

func (m *wirelessTunnelManager) closeAll() {
	if m == nil {
		return
	}
	m.mu.Lock()
	list := make([]*activeWirelessTunnel, 0, len(m.tunnels))
	for k, t := range m.tunnels {
		list = append(list, t)
		delete(m.tunnels, k)
	}
	m.mu.Unlock()
	for _, t := range list {
		_ = t.Close()
	}
}

func (a *App) acquireWirelessTunnel(ctx context.Context, udid string) (*activeWirelessTunnel, error) {
	a.wirelessTunnels.mu.Lock()
	if existing, ok := a.wirelessTunnels.tunnels[udid]; ok && existing.acquire() {
		a.wirelessTunnels.mu.Unlock()
		return existing, nil
	}
	a.wirelessTunnels.mu.Unlock()

	rec, err := loadWirelessPairing(udid)
	if err != nil {
		return nil, fmt.Errorf("未找到该设备的无线配对记录，请先完成无线配对 (wireless pairing record not found): %w", err)
	}

	ep, err := a.resolveWirelessEndpointForPairing(ctx, rec)
	if err != nil {
		return nil, err
	}

	tun, err := openWirelessTunnel(ctx, rec, ep)
	if err != nil {
		return nil, err
	}
	tun.onClosed = func() {
		a.wirelessTunnels.mu.Lock()
		if a.wirelessTunnels.tunnels[udid] == tun {
			delete(a.wirelessTunnels.tunnels, udid)
		}
		a.wirelessTunnels.mu.Unlock()
	}
	tun.acquire()

	a.wirelessTunnels.mu.Lock()
	if prev := a.wirelessTunnels.tunnels[udid]; prev != nil && prev != tun {
		_ = prev.Close()
	}
	a.wirelessTunnels.tunnels[udid] = tun
	a.wirelessTunnels.mu.Unlock()

	// Refresh last-connected metadata & RSD device properties on disk best-effort.
	prevOS := rec.OSVersion
	prevModel := rec.Model
	prevClass := rec.DeviceClass

	rec.LastConnectedAt = time.Now().Format(time.RFC3339)
	if ep.ServiceID != "" {
		rec.LastServiceID = ep.ServiceID
	}
	if ep.Port > 0 {
		rec.LastPort = ep.Port
	}
	if tun.meta.OSVersion != "" {
		rec.OSVersion = tun.meta.OSVersion
	}
	if tun.meta.Model != "" {
		rec.Model = tun.meta.Model
	}
	if tun.meta.DeviceClass != "" {
		rec.DeviceClass = tun.meta.DeviceClass
	} else if rec.DeviceClass == "" && rec.Model != "" {
		rec.DeviceClass = inferDeviceClassFromModel(rec.Model)
	}

	metaChanged := rec.OSVersion != prevOS || rec.Model != prevModel || rec.DeviceClass != prevClass
	if saveErr := saveWirelessPairing(rec); saveErr != nil {
		a.addLog("warn", "install", "Failed to persist wireless device metadata", saveErr.Error())
	} else if metaChanged {
		a.addLog("info", "install", "Updated wireless device metadata from RSD", fmt.Sprintf("%s (%s %s)", rec.Name, rec.Model, rec.OSVersion))
		a.emitEvent(wirelessEventDevicesUpdated, map[string]any{
			"udid":        rec.UDID,
			"osVersion":   rec.OSVersion,
			"model":       rec.Model,
			"deviceClass": rec.DeviceClass,
		})
	}

	return tun, nil
}

// probeWirelessDeviceMetadata opens (or reuses) a wireless tunnel briefly so
// the RSD handshake populates OSVersion, Model, and DeviceClass into the
// persisted wireless-pairings/<udid>.json record, then releases the tunnel.
func (a *App) probeWirelessDeviceMetadata(ctx context.Context, udid string) bool {
	if a == nil || a.wirelessTunnels == nil || !isSafeWirelessUDID(udid) {
		return false
	}
	if ctx == nil {
		ctx = context.Background()
	}
	probeCtx, cancel := context.WithTimeout(ctx, wirelessMetadataProbeTimeout)
	defer cancel()

	tun, err := a.acquireWirelessTunnel(probeCtx, udid)
	if err != nil {
		a.addLog("warn", "install", "Wireless device metadata probe failed", fmt.Sprintf("%s: %v", udid, err))
		return false
	}
	defer tun.release()
	return tun.meta.OSVersion != "" || tun.meta.Model != ""
}

// probeWirelessDeviceMetadataAsync schedules a deduplicated, rate-limited
// background RSD metadata probe for an online paired wireless device whose
// OSVersion or Model has not yet been populated.
func (a *App) probeWirelessDeviceMetadataAsync(udid string) {
	if a == nil || a.wirelessTunnels == nil || !isSafeWirelessUDID(udid) {
		return
	}
	a.wirelessTunnels.mu.Lock()
	if a.wirelessTunnels.probing[udid] {
		a.wirelessTunnels.mu.Unlock()
		return
	}
	if last, ok := a.wirelessTunnels.lastProbe[udid]; ok && time.Since(last) < wirelessProbeCooldown {
		a.wirelessTunnels.mu.Unlock()
		return
	}
	a.wirelessTunnels.probing[udid] = true
	a.wirelessTunnels.lastProbe[udid] = time.Now()
	a.wirelessTunnels.mu.Unlock()

	go func() {
		defer func() {
			a.wirelessTunnels.mu.Lock()
			delete(a.wirelessTunnels.probing, udid)
			a.wirelessTunnels.mu.Unlock()
		}()
		parent := a.ctx
		if parent == nil {
			parent = context.Background()
		}
		_ = a.probeWirelessDeviceMetadata(parent, udid)
	}()
}

func (a *App) resolveWirelessEndpointForPairing(ctx context.Context, rec wirelessPairingRecord) (wirelessEndpoint, error) {
	if ep, ok := a.wirelessDiscovery.lookupEndpoint(rec.UDID); ok && ep.Port > 0 {
		return ep, nil
	}
	discovered, _ := a.wirelessDiscovery.scan(ctx, true)
	for _, ep := range discovered {
		if matched, ok := matchEndpointToPairing(ep, []wirelessPairingRecord{rec}); ok && matched.UDID == rec.UDID {
			a.wirelessDiscovery.bindUDID(ep.ID, rec.UDID)
			return ep, nil
		}
	}
	if rec.LastHost != "" && rec.LastPort > 0 {
		ep := wirelessEndpoint{
			ID:        rec.UDID,
			UDID:      rec.UDID,
			ServiceID: rec.LastServiceID,
			Name:      rec.Name,
			Port:      rec.LastPort,
		}
		if ip := net.ParseIP(rec.LastHost); ip != nil {
			if ip.To4() != nil {
				ep.IPv4 = []string{rec.LastHost}
			} else {
				ep.IPv6 = []string{rec.LastHost}
			}
		} else {
			ep.HostName = rec.LastHost
		}
		return ep, nil
	}
	return wirelessEndpoint{}, errors.New("未在当前局域网发现该已配对设备，请确认设备与电脑处于同一 Wi-Fi 且屏幕已解锁 (paired wireless device not reachable on Wi-Fi)")
}

func openWirelessTunnel(ctx context.Context, rec wirelessPairingRecord, ep wirelessEndpoint) (*activeWirelessTunnel, error) {
	priv, err := rec.ed25519PrivateKey()
	if err != nil {
		return nil, fmt.Errorf("无线配对凭据已损坏，请删除后重新配对: %w", err)
	}

	hsCtx, hsCancel := context.WithTimeout(ctx, wirelessHandshakeTimeout)
	defer hsCancel()

	controlConn, dialedHost, err := dialWirelessEndpoint(hsCtx, ep, ep.Port, wirelessDialTimeout)
	if err != nil {
		return nil, fmt.Errorf("连接无线设备失败，请确认设备与电脑在同一 Wi-Fi 且未息屏休眠 (Wi-Fi connection failed): %w", err)
	}

	rpClient := newRPPairingClient(controlConn, firstNonEmpty(rec.HostName, wirelessHostDisplayName()))
	if _, err := rpClient.handshake(hsCtx); err != nil {
		_ = controlConn.Close()
		return nil, fmt.Errorf("无线握手失败 (RPPairing handshake failed): %w", err)
	}

	if err := rpClient.pairVerify(hsCtx, rec.HostID, priv); err != nil {
		_ = controlConn.Close()
		if errors.Is(err, errWirelessPairVerifyFailed) {
			return nil, fmt.Errorf("设备拒绝了当前无线配对凭据（可能已在手机端重置信任），请移除后重新无线配对: %w", err)
		}
		return nil, fmt.Errorf("无线配对校验失败 (pair-verify failed): %w", err)
	}

	tunnelPort, err := rpClient.createTCPListener(hsCtx)
	if err != nil {
		_ = controlConn.Close()
		return nil, fmt.Errorf("请求设备建立无线加密隧道失败 (createListener failed): %w", err)
	}

	tunnelTarget := net.JoinHostPort(dialedHost, fmt.Sprintf("%d", tunnelPort))
	dialer := net.Dialer{Timeout: wirelessDialTimeout}
	tcpConn, err := dialer.DialContext(hsCtx, "tcp", tunnelTarget)
	if err != nil {
		_ = controlConn.Close()
		return nil, fmt.Errorf("连接设备无线隧道端口失败 (Wi-Fi tunnel dial failed): %w", err)
	}
	if tc, ok := tcpConn.(*net.TCPConn); ok {
		_ = tc.SetNoDelay(true)
		_ = tc.SetWriteBuffer(4 * 1024 * 1024)
		_ = tc.SetReadBuffer(4 * 1024 * 1024)
	}

	tlsConn, err := tlspsk.Client(tcpConn, rpClient.sharedSecret)
	if err != nil {
		_ = tcpConn.Close()
		_ = controlConn.Close()
		return nil, fmt.Errorf("无线 TLS-PSK 加密隧道握手失败 (TLS-PSK handshake failed): %w", err)
	}

	params, err := exchangeWirelessCDTunnelParameters(tlsConn)
	if err != nil {
		_ = tlsConn.Close()
		_ = controlConn.Close()
		return nil, fmt.Errorf("无线隧道参数协商失败 (CDTunnel handshake failed): %w", err)
	}

	framedConn := newWirelessFramedIPv6Conn(tlsConn)
	var iface tunnel.UserSpaceTUNInterface
	if err := iface.Init(params.ClientParameters.Mtu, framedConn, params.ClientParameters.Address, 64); err != nil {
		_ = tlsConn.Close()
		_ = controlConn.Close()
		return nil, fmt.Errorf("初始化用户态网络栈失败 (userspace TUN init failed): %w", err)
	}

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		_ = tlsConn.Close()
		_ = controlConn.Close()
		return nil, fmt.Errorf("启动本地用户态隧道监听失败: %w", err)
	}
	localPort := listener.Addr().(*net.TCPAddr).Port

	go serveWirelessUserspaceTunnel(&iface, listener)

	devEntry := ios.DeviceEntry{
		Properties: ios.DeviceProperties{
			SerialNumber:   rec.UDID,
			ConnectionType: "Wireless",
		},
		Address:          params.ServerAddress,
		UserspaceTUN:     true,
		UserspaceTUNHost: "127.0.0.1",
		UserspaceTUNPort: localPort,
	}

	rsdResp, rsdMeta, err := performWirelessRSDHandshake(params.ServerAddress, int(params.ServerRSDPort), devEntry)
	if err != nil {
		_ = listener.Close()
		_ = tlsConn.Close()
		_ = controlConn.Close()
		return nil, fmt.Errorf("无线隧道 RSD 服务发现失败 (RSD handshake failed): %w", err)
	}

	if rsdResp.Udid != "" {
		devEntry.Properties.SerialNumber = rsdResp.Udid
	}
	devEntry.Rsd = shimAwareRsdProvider{resp: rsdResp}

	return &activeWirelessTunnel{
		udid:       rec.UDID,
		device:     devEntry,
		meta:       rsdMeta,
		controlCon: controlConn,
		tlsConn:    tlsConn,
		listener:   listener,
		lastUsed:   time.Now(),
	}, nil
}

// performWirelessRSDHandshake executes the XPC-over-HTTP/2 RSD handshake
// directly so we preserve Apple's Properties dictionary (OSVersion,
// HumanReadableProductVersionString, ProductType, DeviceClass) that go-ios's
// RsdService.Handshake() discards.
func performWirelessRSDHandshake(addr string, port int, devEntry ios.DeviceEntry) (ios.RsdHandshakeResponse, wirelessDeviceInfo, error) {
	conn, err := ios.ConnectTUNDevice(addr, port, devEntry)
	if err != nil {
		return ios.RsdHandshakeResponse{}, wirelessDeviceInfo{}, fmt.Errorf("RSD connect failed: %w", err)
	}
	h, err := ioshttp.NewHttpConnection(conn)
	if err != nil {
		_ = conn.Close()
		return ios.RsdHandshakeResponse{}, wirelessDeviceInfo{}, fmt.Errorf("RSD HTTP/2 init failed: %w", err)
	}
	defer h.Close()

	x, err := ios.CreateXpcConnection(h)
	if err != nil {
		return ios.RsdHandshakeResponse{}, wirelessDeviceInfo{}, fmt.Errorf("RSD XPC init failed: %w", err)
	}
	m, err := x.ReceiveOnClientServerStream()
	if err != nil {
		return ios.RsdHandshakeResponse{}, wirelessDeviceInfo{}, fmt.Errorf("RSD receive handshake failed: %w", err)
	}
	return parseWirelessRSDHandshake(m)
}

func parseWirelessRSDHandshake(m map[string]any) (ios.RsdHandshakeResponse, wirelessDeviceInfo, error) {
	var info wirelessDeviceInfo
	if props, ok := m["Properties"].(map[string]any); ok {
		propStr := func(keys ...string) string {
			for _, k := range keys {
				if v, exists := props[k]; exists {
					if s, ok := v.(string); ok {
						if trimmed := strings.TrimSpace(s); trimmed != "" {
							return trimmed
						}
					}
				}
			}
			return ""
		}
		info.UDID = propStr("UniqueDeviceID")
		info.OSVersion = propStr("OSVersion", "HumanReadableProductVersionString", "ProductVersion")
		info.Model = propStr("ProductType", "HardwareModel")
		info.DeviceClass = propStr("DeviceClass")
		if info.DeviceClass == "" && info.Model != "" {
			info.DeviceClass = inferDeviceClassFromModel(info.Model)
		}
	}
	if info.UDID == "" {
		return ios.RsdHandshakeResponse{}, wirelessDeviceInfo{}, errors.New("RSD handshake missing UniqueDeviceID")
	}
	if msgType, _ := m["MessageType"].(string); msgType != "Handshake" {
		return ios.RsdHandshakeResponse{}, wirelessDeviceInfo{}, fmt.Errorf("unexpected RSD MessageType %q", msgType)
	}

	servicesMap, ok := m["Services"].(map[string]any)
	if !ok {
		return ios.RsdHandshakeResponse{}, wirelessDeviceInfo{}, errors.New("RSD handshake missing Services map")
	}
	services := make(map[string]ios.RsdServiceEntry, len(servicesMap))
	for name, rawEntry := range servicesMap {
		entryMap, ok := rawEntry.(map[string]any)
		if !ok {
			continue
		}
		var portNum uint32
		switch pv := entryMap["Port"].(type) {
		case string:
			if p, err := strconv.ParseUint(strings.TrimSpace(pv), 10, 32); err == nil {
				portNum = uint32(p)
			}
		case uint64:
			portNum = uint32(pv)
		case int64:
			if pv > 0 {
				portNum = uint32(pv)
			}
		case float64:
			if pv > 0 {
				portNum = uint32(pv)
			}
		}
		if portNum > 0 {
			services[name] = ios.RsdServiceEntry{Port: portNum}
		}
	}

	return ios.RsdHandshakeResponse{
		Udid:     info.UDID,
		Services: services,
	}, info, nil
}

func serveWirelessUserspaceTunnel(iface *tunnel.UserSpaceTUNInterface, listener net.Listener) {
	for {
		client, err := listener.Accept()
		if err != nil {
			return
		}
		go handleWirelessUserspaceConn(iface, client)
	}
}

func handleWirelessUserspaceConn(iface *tunnel.UserSpaceTUNInterface, client net.Conn) {
	if tc, ok := client.(*net.TCPConn); ok {
		_ = tc.SetNoDelay(true)
		_ = tc.SetWriteBuffer(2 * 1024 * 1024)
		_ = tc.SetReadBuffer(2 * 1024 * 1024)
	}
	preamble := make([]byte, 20)
	if _, err := io.ReadFull(client, preamble); err != nil {
		_ = client.Close()
		return
	}
	remoteAddr := net.IP(preamble[:16])
	port := binary.LittleEndian.Uint32(preamble[16:20])
	_ = iface.TunnelRWCThroughInterface(0, remoteAddr, uint16(port), client)
}
