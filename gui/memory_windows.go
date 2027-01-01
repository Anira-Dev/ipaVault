//go:build windows

package main

import (
	"os"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	kernel32MemDLL      = windows.NewLazySystemDLL("kernel32.dll")
	procK32EmptyWorkSet = kernel32MemDLL.NewProc("K32EmptyWorkingSet")
)

func emptyProcessWorkingSet(h windows.Handle) bool {
	if procK32EmptyWorkSet.Find() != nil {
		return false
	}
	r1, _, _ := procK32EmptyWorkSet.Call(uintptr(h))
	return r1 != 0
}

// collectDescendantWebViewPIDs finds all active msedgewebview2.exe processes
// rooted at rootPID using a Win32 Toolhelp process snapshot.
func collectDescendantWebViewPIDs(rootPID uint32) []uint32 {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil
	}
	defer windows.CloseHandle(snap)

	type procNode struct {
		pid  uint32
		ppid uint32
		name string
	}

	var (
		entry windows.ProcessEntry32
		all   []procNode
	)
	entry.Size = uint32(unsafe.Sizeof(entry))
	if err := windows.Process32First(snap, &entry); err != nil {
		return nil
	}
	for {
		all = append(all, procNode{
			pid:  entry.ProcessID,
			ppid: entry.ParentProcessID,
			name: windows.UTF16ToString(entry.ExeFile[:]),
		})
		if err := windows.Process32Next(snap, &entry); err != nil {
			break
		}
	}

	childrenByParent := make(map[uint32][]procNode, len(all))
	for _, n := range all {
		childrenByParent[n.ppid] = append(childrenByParent[n.ppid], n)
	}

	visited := map[uint32]bool{rootPID: true}
	queue := []uint32{rootPID}
	var out []uint32
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		for _, child := range childrenByParent[cur] {
			if visited[child.pid] {
				continue
			}
			visited[child.pid] = true
			queue = append(queue, child.pid)
			if strings.EqualFold(child.name, "msedgewebview2.exe") {
				out = append(out, child.pid)
			}
		}
	}
	return out
}

// trimProcessTreeWorkingSet asks Windows to reclaim unused physical pages from
// the ipaVault Go process and its descendant WebView2 processes when idle or
// hidden to the system tray.
func trimProcessTreeWorkingSet() int {
	trimmed := 0
	if emptyProcessWorkingSet(windows.CurrentProcess()) {
		trimmed++
	}
	const access = windows.PROCESS_SET_QUOTA | windows.PROCESS_QUERY_LIMITED_INFORMATION
	for _, pid := range collectDescendantWebViewPIDs(uint32(os.Getpid())) {
		h, err := windows.OpenProcess(access, false, pid)
		if err != nil {
			continue
		}
		if emptyProcessWorkingSet(h) {
			trimmed++
		}
		_ = windows.CloseHandle(h)
	}
	return trimmed
}
