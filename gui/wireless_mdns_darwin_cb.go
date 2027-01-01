//go:build darwin && cgo

package main

/*
#include <dns_sd.h>
#include <stdint.h>
*/
import "C"

import "runtime/cgo"

func safeCGoString(p *C.char) string {
	if p == nil {
		return ""
	}
	return C.GoString(p)
}

//export ipavaultDarwinDNSRegisterCallback
func ipavaultDarwinDNSRegisterCallback(
	sdRef C.DNSServiceRef,
	flags C.DNSServiceFlags,
	errorCode C.DNSServiceErrorType,
	name *C.char,
	regtype *C.char,
	domain *C.char,
	context C.uintptr_t,
) {
	_, _ = sdRef, flags
	if context == 0 {
		return
	}
	h := cgo.Handle(context)
	state, ok := h.Value().(*darwinDNSRegisterState)
	if !ok || state == nil {
		return
	}
	res := darwinDNSRegisterResult{
		code:    int(errorCode),
		name:    safeCGoString(name),
		regtype: safeCGoString(regtype),
		domain:  safeCGoString(domain),
	}
	select {
	case state.ch <- res:
	default:
	}
}
