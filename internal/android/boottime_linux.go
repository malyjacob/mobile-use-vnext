//go:build linux

package android

import "golang.org/x/sys/unix"

// boottimeMilliseconds returns CLOCK_BOOTTIME in milliseconds. The device
// service and the control App share this clock; a zero value means the
// platform cannot read it and the managed path falls back to its own receive
// time plus the remaining timeout.
func boottimeMilliseconds() int64 {
	var timespec unix.Timespec
	if err := unix.ClockGettime(unix.CLOCK_BOOTTIME, &timespec); err != nil {
		return 0
	}
	return timespec.Nano()/1_000_000 + timespec.Sec*1000
}
