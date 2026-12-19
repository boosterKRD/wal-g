package postgres

import (
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/spf13/viper"
	"github.com/stretchr/testify/require"
	"github.com/wal-g/wal-g/internal"
	conf "github.com/wal-g/wal-g/internal/config"
)

// prepareCachedWAL puts a prefetched segment into the cache and returns its path,
// the path wal-fetch writes to and the content of the segment in storage.
func prepareCachedWAL(t *testing.T, name string) (prefetched, location string, cached, stored []byte) {
	t.Helper()
	dir := t.TempDir()
	old := viper.Get(conf.PrefetchDir)
	viper.Set(conf.PrefetchDir, dir)
	t.Cleanup(func() { viper.Set(conf.PrefetchDir, old) })

	cached = make([]byte, WalSegmentSize)
	binary.LittleEndian.PutUint32(cached, 0xD119)
	cached[len(cached)-1] = 1
	stored = make([]byte, WalSegmentSize)
	binary.LittleEndian.PutUint32(stored, 0xD119)
	stored[len(stored)-1] = 2

	prefetchDir, _, _, prefetched := getPrefetchLocations(dir, name)
	require.NoError(t, os.MkdirAll(prefetchDir, 0700))
	require.NoError(t, os.WriteFile(prefetched, cached, 0600))
	location = filepath.Join(t.TempDir(), "RECOVERYXLOG")
	return prefetched, location, cached, stored
}

func replaceRename(t *testing.T, err error) {
	t.Helper()
	old := renameFile
	renameFile = func(oldpath, newpath string) error {
		return &os.LinkError{Op: "rename", Old: oldpath, New: newpath, Err: err}
	}
	t.Cleanup(func() { renameFile = old })
}

func TestWALFetchCopiesPrefetchedFileAcrossFilesystems(t *testing.T) {
	name := "000000010000000000000003"
	prefetched, location, cached, stored := prepareCachedWAL(t, name)
	replaceRename(t, crossDeviceTestError)
	f := &prefetchTestFolder{data: stored}

	err := HandleWALFetch(t.Context(), internal.NewFolderReader(f), name, location, NopPrefetcher{})
	require.NoError(t, err)

	body, err := os.ReadFile(location)
	require.NoError(t, err)
	require.Equal(t, cached, body, "the cached segment must be copied")
	_, err = os.Stat(prefetched)
	require.True(t, os.IsNotExist(err), "the copied segment must leave the cache: %v", err)
	require.Zero(t, f.calls.Load(), "a copied segment must not be downloaded")
}

func TestWALFetchDownloadsWhenCopyFails(t *testing.T) {
	name := "000000010000000000000003"
	_, location, _, stored := prepareCachedWAL(t, name)
	replaceRename(t, crossDeviceTestError)
	oldCopy := copyPrefetched
	copyPrefetched = func(_, dst string) error {
		require.NoError(t, os.WriteFile(dst, []byte("partial"), 0600))
		return syscall.ENOSPC
	}
	t.Cleanup(func() { copyPrefetched = oldCopy })
	f := &prefetchTestFolder{data: stored}

	err := HandleWALFetch(t.Context(), internal.NewFolderReader(f), name, location, NopPrefetcher{})
	require.NoError(t, err)

	body, err := os.ReadFile(location)
	require.NoError(t, err)
	require.Equal(t, stored, body, "the segment must be downloaded from storage")
	require.Positive(t, f.calls.Load())
}

func TestWALFetchReturnsOtherRenameErrors(t *testing.T) {
	name := "000000010000000000000003"
	prefetched, location, _, stored := prepareCachedWAL(t, name)
	replaceRename(t, syscall.EACCES)
	f := &prefetchTestFolder{data: stored}

	err := HandleWALFetch(t.Context(), internal.NewFolderReader(f), name, location, NopPrefetcher{})
	require.True(t, errors.Is(err, syscall.EACCES), "unexpected error: %v", err)
	_, err = os.Stat(prefetched)
	require.NoError(t, err, "the cached segment must stay")
	require.Zero(t, f.calls.Load())
}
