//go:build !windows

package postgres

import "syscall"

// crossDeviceTestError is the error rename returns for a destination on another filesystem.
var crossDeviceTestError error = syscall.EXDEV
