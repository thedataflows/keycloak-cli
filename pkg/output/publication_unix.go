//go:build linux || darwin

package output

import (
	"errors"
	"os"
	"syscall"
)

func lockExportDir(dir string) (func() error, error) {
	f, err := os.Open(dir)
	if err != nil {
		return nil, err
	}
	// Do not block unrelated publications under publishMu while another process writes.
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		return nil, errors.Join(err, f.Close())
	}
	return f.Close, nil
}
