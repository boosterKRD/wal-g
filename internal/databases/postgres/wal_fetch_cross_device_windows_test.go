//go:build windows

package postgres

import "golang.org/x/sys/windows"

// crossDeviceTestError is the error rename returns for a destination on another volume.
var crossDeviceTestError error = windows.ERROR_NOT_SAME_DEVICE
