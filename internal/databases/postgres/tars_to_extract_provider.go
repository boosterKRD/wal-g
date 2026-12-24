package postgres

import (
	"context"
	"regexp"
	"slices"

	"github.com/pkg/errors"
	"github.com/wal-g/tracelog"
	"github.com/wal-g/wal-g/internal"
)

var (
	pgControlTarRe   = regexp.MustCompile(`^.*?pg_control\.tar(\..+$|$)`)
	backupLabelTarRe = regexp.MustCompile(`^.*?backup_label\.tar(\..+$|$)`)
)

type FilesToExtractProvider interface {
	Get(ctx context.Context, backup Backup, filesToUnwrap map[string]bool, skipRedundantTars bool) (
		tarsToExtract []internal.ReaderMaker, pgControlKey string, err error)
}

type FilesToExtractProviderImpl struct {
	// FailOnTarsCheck turns the warning about missing tars into an error.
	FailOnTarsCheck bool
}

func (t FilesToExtractProviderImpl) Get(ctx context.Context, backup Backup, filesToUnwrap map[string]bool, skipRedundantTars bool) (
	concurrentTarsToExtract []internal.ReaderMaker, sequentialTarsToExtract []internal.ReaderMaker, err error) {
	_, filesMeta, err := backup.GetSentinelAndFilesMetadata(ctx)
	if err != nil {
		return nil, nil, err
	}

	tarNames, err := backup.GetTarNames(ctx)
	if err != nil {
		return nil, nil, err
	}
	tracelog.DebugLogger.Printf("Tars to extract: '%+v'\n", tarNames)

	if err = t.checkMissingTars(backup, tarNames, filesMeta, filesToUnwrap); err != nil {
		return nil, nil, err
	}

	concurrentTarsToExtract = make([]internal.ReaderMaker, 0, len(tarNames))
	sequentialTarsToExtract = make([]internal.ReaderMaker, 0, 2)

	for _, tarName := range tarNames {
		// Separate the pg_control tarName from the others to
		// extract it at the end, as to prevent server startup
		// with incomplete backup restoration.  But only if it
		// exists: it won't in the case of WAL-E backup
		// backwards compatibility.
		if pgControlTarRe.MatchString(tarName) {
			tarToExtract := internal.NewStorageReaderMaker(backup.GetTarPartitionFolder(), tarName)
			sequentialTarsToExtract = append(sequentialTarsToExtract, tarToExtract)
			continue
		}

		// wal-g creates fictional `backup_label.tar` at the end of backup.
		// It contains values from `pg_stop_backup`. Postgres datadir may have other `backup_label` file
		// from some exclusive backup (likely not ours).
		// We should override it in order to reach correct end of backup point.
		// so, we should extract our `backup_label` after extracting regular tars.
		if backupLabelTarRe.MatchString(tarName) {
			tarToExtract := internal.NewStorageReaderMaker(backup.GetTarPartitionFolder(), tarName)
			sequentialTarsToExtract = append(sequentialTarsToExtract, tarToExtract)
			continue
		}

		if skipRedundantTars && !shouldUnwrapTar(tarName, filesMeta, filesToUnwrap) {
			continue
		}

		tarToExtract := internal.NewStorageReaderMaker(backup.GetTarPartitionFolder(), tarName)
		concurrentTarsToExtract = append(concurrentTarsToExtract, tarToExtract)
	}
	return concurrentTarsToExtract, sequentialTarsToExtract, nil
}

// checkMissingTars compares the tars listed in the files metadata with the tars found in storage.
// A missing tar is reported only if this restore needs at least one of its files.
func (t FilesToExtractProviderImpl) checkMissingTars(backup Backup, tarNames []string,
	filesMeta FilesMetadataDto, filesToUnwrap map[string]bool) error {
	var missingTars []string
	mustFail := t.FailOnTarsCheck
	unwrapAll := filesToUnwrap == nil

	// The pg_control tar is never listed in the files metadata, so it is checked even without the list.
	if isPgControlTarMissing(backup, tarNames, filesToUnwrap) {
		missingTars = append(missingTars, "pg_control.tar")
		mustFail = true
	}

	if len(filesMeta.TarFileSets) == 0 && len(missingTars) == 0 {
		if t.FailOnTarsCheck {
			tracelog.WarningLogger.Printf("Backup '%s' has no list of tars in its metadata, can't check for missing tars", backup.Name)
		}
		return nil
	}

	storedTars := make(map[string]bool, len(tarNames))
	for _, tarName := range tarNames {
		storedTars[tarName] = true
	}

	for tarName := range filesMeta.TarFileSets {
		// The name is empty if the backup has no backup_label tar.
		if tarName == "" || storedTars[tarName] {
			continue
		}
		if !unwrapAll && !shouldUnwrapTar(tarName, filesMeta, filesToUnwrap) {
			continue
		}
		missingTars = append(missingTars, tarName)
		// Without backup_label PostgreSQL can start on inconsistent data.
		mustFail = mustFail || backupLabelTarRe.MatchString(tarName)
	}

	if len(missingTars) == 0 {
		return nil
	}
	slices.Sort(missingTars)

	if mustFail {
		return errors.Errorf("backup '%s' in storage '%s' is incomplete, missing tars: %v",
			backup.Name, backup.GetStorageName(), missingTars)
	}
	tracelog.WarningLogger.Printf("Backup '%s' in storage '%s' is incomplete, files from missing tars will not be restored: %v",
		backup.Name, backup.GetStorageName(), missingTars)
	return nil
}

// isPgControlTarMissing tells if this restore needs the pg_control tar, but storage does not have it.
func isPgControlTarMissing(backup Backup, tarNames []string, filesToUnwrap map[string]bool) bool {
	needed := IsPgControlRequired(backup) && (filesToUnwrap == nil || filesToUnwrap[PgControlPath])
	return needed && !slices.ContainsFunc(tarNames, pgControlTarRe.MatchString)
}
