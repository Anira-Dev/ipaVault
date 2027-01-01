//go:build !windows

package main

func trimProcessTreeWorkingSet() int {
	return 0
}
