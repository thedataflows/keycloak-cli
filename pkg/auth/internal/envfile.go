package internal

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

type setting struct {
	key, value string
}

// Lock a stable sidecar, not the file that the next rename replaces.
func lockEnv(path string) (*os.File, error) {
	lock, err := os.OpenFile(path+".lock", os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := lockFile(lock); err != nil {
		lock.Close()
		return nil, fmt.Errorf("lock %s: %w", path, err)
	}
	return lock, nil
}

// saveEnv runs under lockEnv. Publish the entire file before updating the process.
func saveEnv(path string, changes ...setting) error {
	content, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	text := string(content)
	newline := "\n"
	if strings.Contains(text, "\r\n") {
		newline = "\r\n"
	}
	lines := strings.Split(strings.TrimSuffix(text, newline), newline)
	if text == "" {
		lines = nil
	}
	for _, change := range changes {
		replacement := change.key + "=" + change.value
		found := false
		for i, line := range lines {
			if key, _, ok := strings.Cut(line, "="); ok && strings.TrimSpace(key) == change.key {
				lines[i] = replacement
				found = true
			}
		}
		if !found {
			lines = append(lines, replacement)
		}
	}

	tmp, err := os.CreateTemp(filepath.Dir(path), ".token-*.env")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.WriteString(strings.Join(lines, newline) + newline); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return err
	}
	for _, change := range changes {
		if err := os.Setenv(change.key, change.value); err != nil {
			return fmt.Errorf("set env %s: %w", change.key, err)
		}
	}
	return nil
}
