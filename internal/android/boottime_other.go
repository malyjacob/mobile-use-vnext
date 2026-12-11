//go:build !linux

package android

// boottimeMilliseconds is unavailable on host development platforms. A zero
// value tells the managed path to use its own receive time plus the timeout.
func boottimeMilliseconds() int64 { return 0 }
