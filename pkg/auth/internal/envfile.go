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
		return fmt.Errorf("read %s: %w", path, err)
	}
	text := string(content)
	// Appended lines use CRLF only when the file has one. Each existing line keeps its own ending.
	newline := "\n"
	if strings.Contains(text, "\r\n") {
		newline = "\r\n"
	}
	lines := strings.SplitAfter(text, "\n")
	if lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	for _, change := range changes {
		replacement := change.key + "=" + change.value
		found := false
		for i, line := range lines {
			body := strings.TrimSuffix(strings.TrimSuffix(line, "\n"), "\r")
			if key, _, ok := strings.Cut(body, "="); ok && strings.TrimSpace(key) == change.key {
				lines[i] = replacement + line[len(body):]
				found = true
			}
		}
		if !found {
			if n := len(lines); n > 0 && !strings.HasSuffix(lines[n-1], "\n") {
				lines[n-1] += newline
			}
			lines = append(lines, replacement+newline)
		}
	}

	tmp, err := os.CreateTemp(filepath.Dir(path), ".token-*.env")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.WriteString(strings.Join(lines, "")); err != nil {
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
