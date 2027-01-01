//go:build !darwin

package main

import (
	"context"
	"net"
)

func listenWirelessPairableHost(ctx context.Context) (net.Listener, error) {
	var lc net.ListenConfig
	if ln, err := lc.Listen(ctx, "tcp", ":0"); err == nil {
		return ln, nil
	}
	return lc.Listen(ctx, "tcp4", ":0")
}
