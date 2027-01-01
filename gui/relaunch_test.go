package main

import (
	"testing"
	"time"
)

func TestParseWaitPIDArg(t *testing.T) {
	cases := []struct {
		args []string
		want int
	}{
		{nil, 0},
		{[]string{"app.ipa"}, 0},
		{[]string{"--wait-pid=0"}, 0},
		{[]string{"--wait-pid=-5"}, 0},
		{[]string{"--wait-pid=abc"}, 0},
		{[]string{"--wait-pid=12345"}, 12345},
		{[]string{"foo", "--wait-pid=9876", "bar"}, 9876},
	}
	for _, tc := range cases {
		if got := parseWaitPIDArg(tc.args); got != tc.want {
			t.Errorf("parseWaitPIDArg(%v) = %d, want %d", tc.args, got, tc.want)
		}
	}
}

func TestWaitForProcessExitReturnsQuicklyForInvalidPID(t *testing.T) {
	start := time.Now()
	waitForProcessExit(0, 2*time.Second)
	waitForProcessExit(99999999, 2*time.Second)
	if elapsed := time.Since(start); elapsed > 500*time.Millisecond {
		t.Fatalf("expected waitForProcessExit to return quickly for non-existent PID, took %v", elapsed)
	}
}
