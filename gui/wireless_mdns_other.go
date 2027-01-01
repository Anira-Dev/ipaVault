//go:build !darwin || !cgo

package main

import (
	"context"
	"fmt"
	"net"
	"strings"
	"sync"

	"github.com/grandcat/zeroconf"
)

// startPlatformPairableHostAdvertiser publishes _remotepairing-pairable-host._tcp
// on Windows and Linux via zeroconf.RegisterProxy alongside periodic outbound
// announcements so iOS 27+ devices can discover the host even under restrictive
// Windows Public Wi-Fi firewall profiles.
func startPlatformPairableHostAdvertiser(
	ctx context.Context,
	hostID, hostFQDN string,
	port int,
	ifaces []wirelessInterfaceInfo,
	txt []string,
) (*pairableHostAdvertiser, error) {
	netIfaces := make([]net.Interface, 0, len(ifaces))
	ips := make([]string, 0, len(ifaces))
	names := make([]string, 0, len(ifaces))
	for _, info := range ifaces {
		netIfaces = append(netIfaces, info.iface)
		names = append(names, info.iface.Name)
		ips = append(ips, info.ipv4s...)
	}

	srv, srvErr := zeroconf.RegisterProxy(
		hostID,
		pairableHostServiceType,
		remotePairingDomain,
		port,
		strings.TrimSuffix(hostFQDN, ".local."),
		ips,
		txt,
		netIfaces,
	)

	advCtx, cancel := context.WithCancel(ctx)
	sentInitial := sendPairableHostAnnouncementBurst(hostID, hostFQDN, port, ips, txt, 120)
	if srvErr != nil && sentInitial == 0 {
		cancel()
		return nil, fmt.Errorf("register mDNS pairable-host service: %w", srvErr)
	}

	go runUnsolicitedPairableHostAnnouncements(advCtx, hostID, hostFQDN, port, ips, txt)

	backend := "zeroconf+announcements"
	warnMsg := ""
	if srvErr != nil {
		backend = "announcements-fallback"
		warnMsg = fmt.Sprintf("zeroconf.RegisterProxy failed (%v); running outbound mDNS announcements fallback", srvErr)
	}

	summary := fmt.Sprintf("backend=%s port=%d ifaces=[%s] ips=%d", backend, port, strings.Join(names, ","), len(ips))
	var closeOnce sync.Once
	return &pairableHostAdvertiser{
		backend: backend,
		summary: summary,
		warn:    warnMsg,
		closeFn: func() {
			closeOnce.Do(func() {
				cancel()
				if srv != nil {
					srv.Shutdown()
				}
			})
		},
	}, nil
}
