//go:build !windows

package main

func openURIOnOS(uri string) error {
	return openPathInOS(uri, false)
}
