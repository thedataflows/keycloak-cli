package internal

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/joho/godotenv"
)

type setting struct {
	key, value string
}

// Lock a stable sidecar, not the file that the next rename replaces.
func lockEnv(path string) (*os.File, error) {
	return lockEnvContext(context.Background(), path)
}

func lockEnvContext(ctx context.Context, path string) (*os.File, error) {
	lock, err := os.OpenFile(path+".lock", os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	for {
		locked, err := tryLockFile(lock)
		if err != nil {
			lock.Close()
			return nil, fmt.Errorf("lock %s: %w", path, err)
		}
		if locked {
			return lock, nil
		}
		select {
		case <-ctx.Done():
			lock.Close()
			return nil, ctx.Err()
		case <-time.After(10 * time.Millisecond):
		}
	}
}

const rotationFile = ".keycloak-cli-renewal.env"

func readRotation() (string, error) {
	info, err := os.Lstat(rotationFile)
	if os.IsNotExist(err) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("%s is not a regular file", rotationFile)
	}
	f, err := os.OpenInRoot(".", rotationFile)
	if err != nil {
		return "", err
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil {
		return "", err
	}
	if !os.SameFile(info, opened) {
		return "", fmt.Errorf("%s changed while opening", rotationFile)
	}
	// Three hex digests, two separators and one byte to detect excess data.
	data, err := io.ReadAll(io.LimitReader(f, 3*(2*sha256.Size+1)))
	return string(data), err
}

func storedTokens(baseURL, realm string) (tokenPair, bool, error) {
	values, err := godotenv.Read(".env")
	if err != nil && !os.IsNotExist(err) {
		// A syntax error from godotenv can include the credentials.
		var pathErr *os.PathError
		if errors.As(err, &pathErr) {
			return tokenPair{}, false, err
		}
		return tokenPair{}, false, errors.New("invalid .env syntax")
	}
	server, target := strings.TrimSpace(values["KEYCLOAK_BASE_URL"]), strings.TrimSpace(values["KEYCLOAK_REALM"])
	sameScope := (server == "" || server == baseURL) && (target == "" || target == realm)
	return tokenPair{values[accessKey], values[refreshKey]}, sameScope, nil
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

	if err := replaceEnvFile(path, strings.Join(lines, "")); err != nil {
		return err
	}
	return setProcessEnv(changes...)
}

func replaceEnvFile(path, content string) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".token-*.env")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.WriteString(content); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

func setProcessEnv(changes ...setting) error {
	for _, change := range changes {
		if err := os.Setenv(change.key, change.value); err != nil {
			return fmt.Errorf("set env %s: %w", change.key, err)
		}
	}
	return nil
}
