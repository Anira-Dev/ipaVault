package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const relaunchWaitPIDPrefix = "--wait-pid="

func parseWaitPIDArg(args []string) int {
	for _, arg := range args {
		if !strings.HasPrefix(arg, relaunchWaitPIDPrefix) {
			continue
		}
		raw := strings.TrimSpace(strings.TrimPrefix(arg, relaunchWaitPIDPrefix))
		if pid, err := strconv.Atoi(raw); err == nil && pid > 0 {
			return pid
		}
	}
	return 0
}

// waitForParentExitIfRequested blocks startup before Wails single-instance lock
// initialization when relaunched by RestartApp, ensuring a zero-console, instant
// handoff without cmd.exe or shell scripts.
func waitForParentExitIfRequested(args []string) {
	pid := parseWaitPIDArg(args)
	if pid <= 0 || pid == os.Getpid() {
		return
	}
	waitForProcessExit(pid, 10*time.Second)
	// Brief cushion so OS kernel teardown of single-instance handles settles.
	time.Sleep(40 * time.Millisecond)
}

func scheduleSelfRelaunch(exePath string, pid int) error {
	cmd := exec.Command(exePath, fmt.Sprintf("%s%d", relaunchWaitPIDPrefix, pid))
	cmd.Dir = filepath.Dir(exePath)
	return cmd.Start()
}
