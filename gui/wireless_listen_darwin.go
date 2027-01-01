//go:build darwin

package main

import (
	"context"
	"net"
	"syscall"
)

// soRecvAnyIf is Darwin's SO_RECV_ANYIF (0x1104) socket option, allowing a
// listening socket to accept inbound TCP connections arriving on restricted
// peer-to-peer / alternate interfaces such as awdl0 as well as en0.
const soRecvAnyIf = 0x1104

func listenWirelessPairableHost(ctx context.Context) (net.Listener, error) {
	lc := net.ListenConfig{
		Control: func(_, _ string, c syscall.RawConn) error {
			var setErr error
			if err := c.Control(func(fd uintptr) {
				setErr = syscall.SetsockoptInt(int(fd), syscall.SOL_SOCKET, soRecvAnyIf, 1)
			}); err != nil {
				return err
			}
			// Best-effort: never fail listening if an older/sandboxed kernel rejects SO_RECV_ANYIF.
			_ = setErr
			return nil
		},
	}
	if ln, err := lc.Listen(ctx, "tcp", ":0"); err == nil {
		return ln, nil
	}
	return lc.Listen(ctx, "tcp4", ":0")
}
