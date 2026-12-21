package output

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"sync"
)

type stagedFile struct {
	target, path, backup string
	info                 os.FileInfo
}

// publishMu serialises publication in this process. Staging runs outside it,
// so a slow writer cannot block others. It does not guard other processes.
var publishMu sync.Mutex

// Resolve the parent before joining paths. Cleaning first can skip a missing
// directory or change the meaning of .. after a symlink.
func splitDestination(path string) (string, string, error) {
	dir, name := filepath.Split(path)
	if name == "" {
		return "", "", fmt.Errorf("expected an output file: %s", path)
	}
	if dir == "" {
		return ".", name, nil
	}
	dir, err := filepath.EvalSymlinks(dir)
	return dir, name, err
}

// PublishPair writes and closes both files before publishing either with mode 0600.
// If the second publication fails, it tries to restore the first and reports any rollback error.
func PublishPair(first, second string, force bool, writeFirst, writeSecond func(io.Writer) error) error {
	dir, firstName, err := splitDestination(first)
	if err != nil {
		return err
	}
	secondDir, secondName, err := splitDestination(second)
	if err != nil {
		return err
	}
	if secondDir != dir || firstName == secondName {
		return errors.New("publication requires two distinct files in the same directory")
	}
	return publishFilesWithMode(dir, []dirFile{
		{firstName, writeFirst},
		{secondName, writeSecond},
	}, force, 0o600)
}

func publishFiles(dir string, files []dirFile, force bool) error {
	return publishFilesWithMode(dir, files, force, 0)
}

// Keep replacements and backups in a private directory on the same filesystem.
// Neither the short staging names nor the backup names are loadable manifests.
// A zero replacement mode preserves the previous file permissions.
func publishFilesWithMode(dir string, files []dirFile, force bool, mode os.FileMode) (err error) {
	return publishChecked(dir, files, force, mode, nil)
}

// Where supported, directory exports hold an advisory lock from the final
// check through publication or rollback.
func publishChecked(dir string, files []dirFile, force bool, mode os.FileMode, check func() error) (err error) {
	if len(files) == 0 {
		return nil
	}
	stage, err := os.MkdirTemp(dir, ".export-")
	if err != nil {
		return err
	}
	keep := false
	defer func() {
		if !keep {
			err = errors.Join(err, os.RemoveAll(stage))
		}
	}()

	staged := make([]stagedFile, len(files))
	for i, f := range files {
		path := filepath.Join(stage, strconv.Itoa(i))
		target := filepath.Join(dir, f.name)
		file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if err != nil {
			return fmt.Errorf("stage %s: %w", target, err)
		}
		if err := writeAndClose(file, f.write); err != nil {
			return fmt.Errorf("stage %s: %w", target, err)
		}
		staged[i] = stagedFile{target: target, path: path}
	}

	publishMu.Lock()
	defer publishMu.Unlock()
	if check != nil {
		unlock, lockErr := lockExportDir(dir)
		if lockErr != nil {
			return fmt.Errorf("lock export directory %s: %w", dir, lockErr)
		}
		defer func() { err = errors.Join(err, unlock()) }()
		if err := check(); err != nil {
			return err
		}
	}
	for i := range staged {
		if err := staged[i].publish(force, mode); err != nil {
			var rollbackErr error
			for _, f := range slices.Backward(staged[:i]) {
				rollbackErr = errors.Join(rollbackErr, f.restore())
			}
			if rollbackErr != nil {
				keep = true
				return errors.Join(err, fmt.Errorf("rollback failed; kept %s: %w", stage, rollbackErr))
			}
			return err
		}
	}
	return nil
}

func writeAndClose(file io.WriteCloser, write func(io.Writer) error) error {
	return errors.Join(write(file), file.Close())
}

func (f *stagedFile) publish(force bool, mode os.FileMode) error {
	info, err := os.Lstat(f.path)
	if err != nil {
		return err
	}
	f.info = info
	if !force {
		// Unlike rename, link cannot replace a target created after preflight.
		return os.Link(f.path, f.target)
	}

	// Back up without moving the target: a competing directory must stay put.
	f.backup = f.path + ".old"
	if err := os.Link(f.target, f.backup); errors.Is(err, os.ErrNotExist) {
		f.backup = ""
		return os.Link(f.path, f.target)
	} else if err != nil {
		return err
	}
	previous, err := os.Lstat(f.backup)
	if err != nil {
		return err
	}
	if !previous.Mode().IsRegular() {
		return fmt.Errorf("%s already exists and is not a regular file", f.target)
	}
	if mode == 0 {
		mode = previous.Mode().Perm()
	}
	if err := os.Chmod(f.path, mode); err != nil {
		return err
	}
	return os.Rename(f.path, f.target)
}

func (f stagedFile) restore() error {
	current, err := os.Lstat(f.target)
	if err != nil {
		return err
	}
	if !os.SameFile(current, f.info) {
		return fmt.Errorf("cannot restore %s: target changed during publication", f.target)
	}
	if f.backup != "" {
		return os.Rename(f.backup, f.target)
	}
	return os.Remove(f.target)
}
