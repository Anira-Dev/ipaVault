//go:build darwin && cgo

package main

/*
#include <arpa/inet.h>
#include <dns_sd.h>
#include <poll.h>
#include <stdint.h>
#include <stdlib.h>

extern void ipavaultDarwinDNSRegisterCallback(
	DNSServiceRef sdRef,
	DNSServiceFlags flags,
	DNSServiceErrorType errorCode,
	char *name,
	char *regtype,
	char *domain,
	uintptr_t context
);

static void DNSSD_API ipavault_dns_register_trampoline(
	DNSServiceRef sdRef,
	DNSServiceFlags flags,
	DNSServiceErrorType errorCode,
	const char *name,
	const char *regtype,
	const char *domain,
	void *context
) {
	ipavaultDarwinDNSRegisterCallback(
		sdRef,
		flags,
		errorCode,
		(char *)name,
		(char *)regtype,
		(char *)domain,
		(uintptr_t)context
	);
}

static DNSServiceErrorType ipavault_dns_service_register(
	DNSServiceRef *sdRef,
	uint32_t interfaceIndex,
	const char *name,
	const char *regtype,
	const char *domain,
	uint16_t portHostOrder,
	uint16_t txtLen,
	const void *txtRecord,
	uintptr_t handleCtx
) {
	return DNSServiceRegister(
		sdRef,
		0,
		interfaceIndex,
		name,
		regtype,
		domain,
		NULL,
		htons(portHostOrder),
		txtLen,
		txtRecord,
		ipavault_dns_register_trampoline,
		(void *)handleCtx
	);
}

static int ipavault_dns_poll_readable(int fd, int timeoutMs) {
	struct pollfd pfd;
	pfd.fd = fd;
	pfd.events = POLLIN;
	pfd.revents = 0;
	return poll(&pfd, 1, timeoutMs);
}
*/
import "C"

import (
	"context"
	"fmt"
	"runtime/cgo"
	"strings"
	"sync"
	"time"
	"unsafe"
)

type darwinDNSRegisterResult struct {
	code    int
	name    string
	regtype string
	domain  string
}

type darwinDNSRegisterState struct {
	ch chan darwinDNSRegisterResult
}

// startPlatformPairableHostAdvertiser registers _remotepairing-pairable-host._tcp
// directly with macOS's native mDNSResponder via Apple's Bonjour API
// (DNSServiceRegister) with an active DNSServiceRegisterReply callback and
// poll/DNSServiceProcessResult loop so macOS 15+ Local Network Privacy denials
// (e.g. kDNSServiceErr_PolicyDenied -65570) are detected and surfaced clearly
// instead of failing silently.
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

	var txtPtr unsafe.Pointer
	if len(txtWire) > 0 {
		txtPtr = unsafe.Pointer(&txtWire[0])
	}

	state := &darwinDNSRegisterState{
		ch: make(chan darwinDNSRegisterResult, 4),
	}
	handle := cgo.NewHandle(state)

	// Pin Bonjour advertisement to the primary active physical LAN/Wi-Fi interface
	// (e.g. en0) when a single preferred interface is detected, avoiding virtual/VPN
	// or AWDL address pollution while keeping kDNSServiceInterfaceIndexAny as fallback.
	ifaceIdx := uint32(C.kDNSServiceInterfaceIndexAny)
	ifaceIdxLabel := "any"
	if len(ifaces) == 1 && ifaces[0].iface.Index > 0 {
		ifaceIdx = uint32(ifaces[0].iface.Index)
		ifaceIdxLabel = fmt.Sprintf("%d(%s)", ifaceIdx, ifaces[0].iface.Name)
	}

	var sdRef C.DNSServiceRef
	// Pass NULL domain so mDNSResponder registers in its canonical default local domain.
	rc := C.ipavault_dns_service_register(
		&sdRef,
		C.uint32_t(ifaceIdx),
		cName,
		cRegType,
		nil,
		C.uint16_t(port),
		C.uint16_t(len(txtWire)),
		txtPtr,
		C.uintptr_t(handle),
	)
	if rc != C.kDNSServiceErr_NoError {
		handle.Delete()
		return nil, formatDarwinDNSServiceError(int(rc))
	}

	stopCh := make(chan struct{})
	doneCh := make(chan struct{})
	errCh := make(chan error, 1)
	infoCh := make(chan string, 2)

	var stopOnce sync.Once
	stopPump := func() {
		stopOnce.Do(func() {
			close(stopCh)
		})
		<-doneCh
	}

	// Single goroutine owns all DNSServiceProcessResult calls and final
	// DNSServiceRefDeallocate + handle.Delete to guarantee zero CGo races.
	go func() {
		defer close(doneCh)
		defer func() {
			if sdRef != nil {
				C.DNSServiceRefDeallocate(sdRef)
				sdRef = nil
			}
			handle.Delete()
		}()

		fd := int(C.DNSServiceRefSockFD(sdRef))
		if fd < 0 {
			select {
			case errCh <- formatDarwinDNSServiceError(int(C.kDNSServiceErr_Unknown)):
			default:
			}
			return
		}

		for {
			select {
			case <-ctx.Done():
				return
			case <-stopCh:
				return
			default:
			}

			ready := C.ipavault_dns_poll_readable(C.int(fd), 200)
			if ready < 0 {
				continue
			}
			if ready == 0 {
				continue
			}
			procErr := C.DNSServiceProcessResult(sdRef)
			if procErr != C.kDNSServiceErr_NoError {
				select {
				case errCh <- formatDarwinDNSServiceError(int(procErr)):
				default:
				}
				return
			}
		}
	}()

	names := make([]string, 0, len(ifaces))
	for _, info := range ifaces {
		names = append(names, fmt.Sprintf("%s(%s)", info.iface.Name, strings.Join(info.ipv4s, "/")))
	}

	// Wait briefly for mDNSResponder's initial registration callback so immediate
	// Local Network PolicyDenied (-65570) errors fail fast with clear guidance.
	var (
		confirmed string
		warnMsg   string
	)
	select {
	case res := <-state.ch:
		if res.code != int(C.kDNSServiceErr_NoError) {
			stopPump()
			return nil, formatDarwinDNSServiceError(res.code)
		}
		confirmed = fmt.Sprintf("confirmed=%s.%s%s", res.name, res.regtype, res.domain)
	case pErr := <-errCh:
		stopPump()
		return nil, pErr
	case <-time.After(1500 * time.Millisecond):
		// macOS may still be displaying the Local Network permission prompt;
		// keep advertising and forward any subsequent callback result asynchronously.
		warnMsg = "mDNSResponder 尚未返回广播确认（若 macOS 弹出「本地网络」权限窗口，请点击「允许」）"
		go func() {
			select {
			case res := <-state.ch:
				if res.code != int(C.kDNSServiceErr_NoError) {
					select {
					case errCh <- formatDarwinDNSServiceError(res.code):
					default:
					}
					return
				}
				select {
				case infoCh <- fmt.Sprintf("macOS Bonjour registration confirmed late: %s.%s%s", res.name, res.regtype, res.domain):
				default:
				}
			case <-doneCh:
			}
		}()
	case <-ctx.Done():
		stopPump()
		return nil, ctx.Err()
	}

	// Continue forwarding any late async callback errors (e.g. daemon restart / policy revoked)
	if confirmed != "" {
		go func() {
			for {
				select {
				case res := <-state.ch:
					if res.code != int(C.kDNSServiceErr_NoError) {
						select {
						case errCh <- formatDarwinDNSServiceError(res.code):
						default:
						}
						return
					}
				case <-doneCh:
					return
				}
			}
		}()
	}

	summary := fmt.Sprintf("backend=bonjour-native port=%d ifaceIdx=%s ifaces=[%s]", port, ifaceIdxLabel, strings.Join(names, ","))
	if confirmed != "" {
		summary += " " + confirmed
	}

	return &pairableHostAdvertiser{
		backend: "bonjour-native",
		summary: summary,
		warn:    warnMsg,
		errCh:   errCh,
		infoCh:  infoCh,
		closeFn: stopPump,
	}, nil
}
