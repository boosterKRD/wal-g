//go:build windows

package postgres

import (
	"errors"

	"golang.org/x/sys/windows"
)

// isCrossDeviceError reports whether a rename failed because source and destination are on different volumes.
func isCrossDeviceError(err error) bool {
	return errors.Is(err, windows.ERROR_NOT_SAME_DEVICE)
}
