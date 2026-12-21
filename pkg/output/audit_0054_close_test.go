package output

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const audit0054CloseWait = 10 * time.Second

// audit0054CloseFile records Close calls and returns a chosen close error.
type audit0054CloseFile struct {
	bytes    strings.Builder
	closeErr error
	closes   int
}

func (f *audit0054CloseFile) Write(p []byte) (int, error) { return f.bytes.Write(p) }

func (f *audit0054CloseFile) Close() error {
	f.closes++
	return f.closeErr
}

// audit0054Fault describes a late failure injected through the write callback.
// A real staged file has no close seam, so the callback closes the writer it
// was given. The owner's later Close then fails with os.ErrClosed: a close-only
// fault on the real publication path.
type audit0054Fault struct {
	name      string
	writeFail bool
	closeFail bool
}

var audit0054Faults = []audit0054Fault{
	{"write_error", true, false},
	{"close_error", false, true},
	{"write_and_close_error", true, true},
}

func (f audit0054Fault) callback(t *testing.T, writeErr error) func(io.Writer) error {
	return func(w io.Writer) error {
		_, err := io.WriteString(w, "partial")
		require.NoError(t, err)
		if f.closeFail {
			closer, ok := w.(io.Closer)
			require.True(t, ok, "the staged writer must be closable by the callback")
			require.NoError(t, closer.Close())
		}
		if f.writeFail {
			return writeErr
		}
		return nil
	}
}

func (f audit0054Fault) assertReported(t *testing.T, err, writeErr error) {
	t.Helper()
	require.Error(t, err)
	assert.Equal(t, f.writeFail, errors.Is(err, writeErr), "write error retained exactly when it happened")
	assert.Equal(t, f.closeFail, errors.Is(err, os.ErrClosed), "close error retained exactly when it happened")
}

func audit0054CloseSnapshot(t *testing.T, dir string) map[string]string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	got := make(map[string]string, len(entries))
	for _, entry := range entries {
		if entry.IsDir() {
			got[entry.Name()] = "<dir>"
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		require.NoError(t, err)
		got[entry.Name()] = string(data)
	}
	return got
}

func audit0054CloseWriteString(text string) func(io.Writer) error {
	return func(w io.Writer) error {
		_, err := io.WriteString(w, text)
		return err
	}
}

// Issue 0054: write and close failures of an owned file are both reported, and
// a failed staging step never changes or partly publishes a target.
func TestAudit0054CloseReporting(t *testing.T) {
	writeErr := errors.New("injected write failure")
	closeErr := errors.New("injected close failure")

	t.Run("write_and_close_helper", func(t *testing.T) {
		for _, tc := range []struct {
			name       string
			wErr, cErr error
		}{
			{"success", nil, nil},
			{"write_error", writeErr, nil},
			{"close_error", nil, closeErr},
			{"write_and_close_error", writeErr, closeErr},
		} {
			t.Run(tc.name, func(t *testing.T) {
				file := &audit0054CloseFile{closeErr: tc.cErr}

				err := writeAndClose(file, func(w io.Writer) error {
					_, werr := io.WriteString(w, "payload")
					require.NoError(t, werr)
					return tc.wErr
				})

				assert.Equal(t, "payload", file.bytes.String(), "the callback must write to the file itself")
				assert.Equal(t, 1, file.closes, "the file must be closed once, also after a write error")
				if tc.wErr == nil && tc.cErr == nil {
					assert.NoError(t, err)
					return
				}
				require.Error(t, err)
				assert.Equal(t, tc.wErr != nil, errors.Is(err, writeErr))
				assert.Equal(t, tc.cErr != nil, errors.Is(err, closeErr))
			})
		}
	})

	t.Run("single_file", func(t *testing.T) {
		for _, fault := range audit0054Faults {
			t.Run(fault.name+"/new_file", func(t *testing.T) {
				dir := t.TempDir()
				path := filepath.Join(dir, "out.json")

				err := PublishFile(path, false, fault.callback(t, writeErr))

				fault.assertReported(t, err, writeErr)
				assert.Empty(t, audit0054CloseSnapshot(t, dir), "no partial target and no staging directory")
			})
			t.Run(fault.name+"/forced_replace", func(t *testing.T) {
				dir := t.TempDir()
				path := filepath.Join(dir, "out.json")
				require.NoError(t, os.WriteFile(path, []byte("old"), 0o640))
				before, err := os.Stat(path)
				require.NoError(t, err)

				err = PublishFile(path, true, fault.callback(t, writeErr))

				fault.assertReported(t, err, writeErr)
				assert.Equal(t, map[string]string{"out.json": "old"}, audit0054CloseSnapshot(t, dir))
				after, err := os.Stat(path)
				require.NoError(t, err)
				assert.True(t, os.SameFile(before, after), "the previous file must stay in place")
				assert.Equal(t, before.Mode(), after.Mode())
			})
		}
	})

	t.Run("directory", func(t *testing.T) {
		files := func(second func(io.Writer) error) []dirFile {
			return []dirFile{{"a.json", audit0054CloseWriteString("a-new")}, {"b.json", second}}
		}
		for _, fault := range audit0054Faults {
			t.Run(fault.name+"/new_files", func(t *testing.T) {
				dir := t.TempDir()

				err := publishFiles(dir, files(fault.callback(t, writeErr)), false)

				fault.assertReported(t, err, writeErr)
				assert.ErrorContains(t, err, "b.json", "the error must name the failing file")
				assert.Empty(t, audit0054CloseSnapshot(t, dir), "the good file must not be published before the bad one is closed")
			})
			t.Run(fault.name+"/forced_replace", func(t *testing.T) {
				dir := t.TempDir()
				require.NoError(t, os.WriteFile(filepath.Join(dir, "a.json"), []byte("old-a"), 0o600))

				err := publishFiles(dir, files(fault.callback(t, writeErr)), true)

				fault.assertReported(t, err, writeErr)
				assert.Equal(t, map[string]string{"a.json": "old-a"}, audit0054CloseSnapshot(t, dir))
			})
		}
	})

	t.Run("controls", func(t *testing.T) {
		t.Run("directory_success", func(t *testing.T) {
			dir := t.TempDir()

			require.NoError(t, publishFiles(dir, audit0054CloseFiles(), false))

			assert.Equal(t, map[string]string{"a.json": "a-new", "b.json": "b-new"}, audit0054CloseSnapshot(t, dir))
		})
		t.Run("create_new", func(t *testing.T) {
			dir := t.TempDir()

			require.NoError(t, PublishFile(filepath.Join(dir, "out.json"), false, audit0054CloseWriteString("new")))

			assert.Equal(t, map[string]string{"out.json": "new"}, audit0054CloseSnapshot(t, dir))
		})
		t.Run("existing_without_force", func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "out.json")
			require.NoError(t, os.WriteFile(path, []byte("old"), 0o600))

			err := PublishFile(path, false, audit0054CloseWriteString("new"))

			assert.ErrorIs(t, err, os.ErrExist)
			assert.Equal(t, map[string]string{"out.json": "old"}, audit0054CloseSnapshot(t, dir))
		})
		t.Run("forced_overwrite", func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "out.json")
			require.NoError(t, os.WriteFile(path, []byte("old"), 0o640))
			before, err := os.Stat(path)
			require.NoError(t, err)

			require.NoError(t, PublishFile(path, true, audit0054CloseWriteString("new")))

			assert.Equal(t, map[string]string{"out.json": "new"}, audit0054CloseSnapshot(t, dir))
			after, err := os.Stat(path)
			require.NoError(t, err)
			assert.Equal(t, before.Mode(), after.Mode())
		})
	})

	// Both writers finish staging before either publishes: each callback waits
	// at a barrier, so the check-then-create race is forced, not hoped for.
	t.Run("concurrent_single_file_writers", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, "out.json")
		payloads := []string{strings.Repeat("A", 1<<16), strings.Repeat("B", 1<<16)}

		release := make(chan struct{})
		var once sync.Once
		unblock := func() { once.Do(func() { close(release) }) }
		t.Cleanup(unblock)
		staging := make(chan struct{}, len(payloads))
		done := make(chan struct{})
		errs := make([]error, len(payloads))

		var wg sync.WaitGroup
		for i := range payloads {
			wg.Add(1)
			go func() {
				defer wg.Done()
				errs[i] = PublishFile(path, false, func(w io.Writer) error {
					staging <- struct{}{}
					<-release
					_, err := io.WriteString(w, payloads[i])
					return err
				})
			}()
		}
		go func() {
			wg.Wait()
			close(done)
		}()

		timeout := time.After(audit0054CloseWait)
		for range payloads {
			select {
			case <-staging:
			case <-timeout:
				t.Fatal("both writers must reach staging before either publishes")
			}
		}
		unblock()
		select {
		case <-done:
		case <-timeout:
			t.Fatal("writers did not finish")
		}

		winner, losers := -1, 0
		for i, err := range errs {
			if err == nil {
				winner = i
				continue
			}
			losers++
			assert.ErrorIs(t, err, os.ErrExist, "the losing writer must report a collision")
		}
		require.Equal(t, 1, losers, "exactly one writer must lose: %v", errs)
		require.NotEqual(t, -1, winner)
		assert.Equal(t, map[string]string{"out.json": payloads[winner]}, audit0054CloseSnapshot(t, dir),
			"one complete file, no truncation by the loser, no staging leftovers")
	})
}

func audit0054CloseFiles() []dirFile {
	return []dirFile{
		{"a.json", audit0054CloseWriteString("a-new")},
		{"b.json", audit0054CloseWriteString("b-new")},
	}
}
