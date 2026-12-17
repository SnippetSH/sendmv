package identity

import (
	"database/sql"
	"os"
	"path/filepath"
)

func writeFileAtomic(path string, data []byte, perm os.FileMode) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+"-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)

	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmpName, perm); err != nil {
		return err
	}
	return os.Rename(tmpName, path)
}

func OpenAppDB() (*sql.DB, error) {
	dir, err := AppDir()
	if err != nil {
		return nil, err
	}
	db, err := OpenDB(dir)
	if err != nil {
		return nil, err
	}
	if err := CreatePeersTable(db); err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}
