package identity

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

const appDirName = "sendmv"

func AppDir() (string, error) {
	if v := os.Getenv("SENDMV_HOME"); v != "" {
		return filepath.Abs(v)
	}
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}

	return filepath.Join(base, appDirName), nil
}

func IdentityEntry() (dir string, created bool, err error) {
	if dir, err = AppDir(); err != nil {
		return "", false, err
	}

	info, err := os.Stat(dir)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		created = true
	case err != nil:
		return dir, false, err
	case !info.IsDir():
		return dir, false, fmt.Errorf("%s is not a directory", dir)
	}

	if err := ensureAppDir(dir); err != nil {
		return dir, created, err
	}

	return dir, created, ValidateAppDir(dir)
}

func ensureAppDir(dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	if err := ensureConfig(dir); err != nil {
		return fmt.Errorf("config.toml: %w", err)
	}
	if err := ensureCert(dir); err != nil {
		return fmt.Errorf("cert/key: %w", err)
	}
	if err := ensureDB(dir); err != nil {
		return fmt.Errorf("peers.db: %w", err)
	}

	return nil
}

func exists(path string) (bool, error) {
	_, err := os.Stat(path)
	if err == nil {
		return true, nil
	}
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	return false, err
}
