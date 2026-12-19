//go:build windows

package postgres

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

// Temporary probe, not for the pull request: shows which error a real os.Rename
// returns on Windows when source and destination are on different volumes.
func TestProbeWindowsRenameAcrossVolumes(t *testing.T) {
	src := filepath.Join(t.TempDir(), "probe")
	if err := os.WriteFile(src, []byte("probe"), 0600); err != nil {
		t.Fatal(err)
	}
	srcVolume := filepath.VolumeName(src)

	var candidates []string
	if home, err := os.UserHomeDir(); err == nil {
		candidates = append(candidates, home)
	}
	candidates = append(candidates, os.Getenv("SystemDrive")+`\`, `C:\`, `D:\`)

	for _, base := range candidates {
		if base == "" || strings.EqualFold(filepath.VolumeName(base), srcVolume) {
			continue
		}
		dir, err := os.MkdirTemp(base, "walg-rename-probe-")
		if err != nil {
			t.Logf("PROBE cannot use %s: %v", base, err)
			continue
		}
		defer os.RemoveAll(dir)

		dst := filepath.Join(dir, "probe")
		err = os.Rename(src, dst)
		var errno syscall.Errno
		errors.As(err, &errno)
		t.Logf("PROBE rename %s -> %s", src, dst)
		t.Logf("PROBE err=%v", err)
		t.Logf("PROBE err=%#v", err)
		t.Logf("PROBE errno=%d isCrossDeviceError=%v", uint32(errno), isCrossDeviceError(err))
		if !isCrossDeviceError(err) {
			t.Errorf("PROBE: rename across volumes is not recognized as cross-device: %#v", err)
		}
		return
	}
	t.Skipf("PROBE: no second volume next to %s", srcVolume)
}
