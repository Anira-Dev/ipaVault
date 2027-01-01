//go:build darwin && cgo

package main

/*
#include <arpa/inet.h>
#include <dns_sd.h>
#include <stdlib.h>

static DNSServiceErrorType ipavault_dns_service_register(
	DNSServiceRef *sdRef,
	const char *name,
	const char *regtype,
	const char *domain,
	uint16_t portHostOrder,
	uint16_t txtLen,
	const void *txtRecord
) {
	return DNSServiceRegister(
		sdRef,
		0,
		kDNSServiceInterfaceIndexAny,
		name,
		regtype,
		domain,
		NULL,
		htons(portHostOrder),
		txtLen,
		txtRecord,
		NULL,
		NULL
	);
}
*/
import "C"

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"unsafe"
)

// startPlatformPairableHostAdvertiser registers _remotepairing-pairable-host._tcp
// directly with macOS's native mDNSResponder via Apple's Bonjour API
// (DNSServiceRegister). This avoids UDP 5353 SO_REUSEPORT bind conflicts with
// mDNSResponder, publishes from official source port 5353 across IPv4/IPv6
// interfaces, integrates with macOS 15+ Local Network permissions, and emits a
// clean TTL=0 goodbye automatically on Close() or process exit.
func startPlatformPairableHostAdvertiser(
	ctx context.Context,
	hostID, _ string,
	port int,
	ifaces []wirelessInterfaceInfo,
	txt []string,
) (*pairableHostAdvertiser, error) {
	txtWire, err := encodeDNSTXTRecord(txt)
	if err != nil {
		return nil, fmt.Errorf("encode Bonjour TXT record: %w", err)
	}
	if len(txtWire) > 0xFFFF {
		return nil, fmt.Errorf("Bonjour TXT record too large (%d bytes)", len(txtWire))
	}

	cName := C.CString(hostID)
	defer C.free(unsafe.Pointer(cName))
	cRegType := C.CString(pairableHostServiceType)
	defer C.free(unsafe.Pointer(cRegType))
	cDomain := C.CString(remotePairingDomain)
	defer C.free(unsafe.Pointer(cDomain))

	var txtPtr unsafe.Pointer
	if len(txtWire) > 0 {
		txtPtr = unsafe.Pointer(&txtWire[0])
	}

	var sdRef C.DNSServiceRef
	rc := C.ipavault_dns_service_register(
		&sdRef,
		cName,
		cRegType,
		cDomain,
		C.uint16_t(port),
		C.uint16_t(len(txtWire)),
		txtPtr,
	)
	if rc != C.kDNSServiceErr_NoError {
		return nil, fmt.Errorf(
			"macOS Bonjour 广播注册失败 (DNSServiceRegister error %d)，请检查「系统设置 → 隐私与安全性 → 本地网络」是否已允许 ipaVault",
			int(rc),
		)
	}

	var closeOnce sync.Once
	dealloc := func() {
		closeOnce.Do(func() {
			if sdRef != nil {
				C.DNSServiceRefDeallocate(sdRef)
				sdRef = nil
			}
		})
	}

	stopWatch := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			dealloc()
		case <-stopWatch:
		}
	}()

	names := make([]string, 0, len(ifaces))
	for _, info := range ifaces {
		names = append(names, info.iface.Name)
	}
	summary := fmt.Sprintf("backend=bonjour-native port=%d ifaces=[%s]", port, strings.Join(names, ","))

	return &pairableHostAdvertiser{
		backend: "bonjour-native",
		summary: summary,
		closeFn: func() {
			close(stopWatch)
			dealloc()
		},
	}, nil
}
