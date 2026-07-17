// Package paths resolves ccmon's on-disk locations, honoring the CCMON_DIR
// override used by tests.
package paths

import (
	"fmt"
	"os"
	"path/filepath"
)

// DataDir returns ccmon's data root, honoring the CCMON_DIR override, and ensures
// it exists. Default: ~/.ccmon.
func DataDir() (string, error) {
	dir := os.Getenv("CCMON_DIR")
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("resolve home dir: %w", err)
		}
		dir = filepath.Join(home, ".ccmon")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", fmt.Errorf("create data dir: %w", err)
	}
	return dir, nil
}

// EventsDir returns the spool directory (DataDir/events) and ensures it exists.
func EventsDir() (string, error) {
	root, err := DataDir()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(root, "events")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", fmt.Errorf("create events dir: %w", err)
	}
	return dir, nil
}

// ServeFile returns the path to the serve advertisement file (DataDir/serve.json).
func ServeFile() (string, error) {
	root, err := DataDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(root, "serve.json"), nil
}
