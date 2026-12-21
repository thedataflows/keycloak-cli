//go:build !linux && !darwin

package output

// On other platforms, only publishMu protects the final check and publication.
func lockExportDir(string) (func() error, error) {
	return func() error { return nil }, nil
}
