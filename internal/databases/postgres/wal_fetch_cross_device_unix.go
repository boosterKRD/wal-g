//go:build !windows

package postgres

import (
	"errors"
	"syscall"
)

// isCrossDeviceError reports whether a rename failed because source and destination are on different filesystems.
func isCrossDeviceError(err error) bool {
	return errors.Is(err, syscall.EXDEV)
}
