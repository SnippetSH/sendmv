package codec

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/binary"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sendmv/internal/config"
	"strings"
	"time"
)

func SplitDrive(name string) (drive, rest string, ok bool) {
	if len(name) >= 3 && name[1] == ':' && name[2] == '/' &&
		('a' <= name[0] && name[0] <= 'z' || 'A' <= name[0] && name[0] <= 'Z') {
		return strings.ToUpper(name[:2]), name[3:], true
	}
	return "", "", false
}

// targetPath resolves a received name to a path under root, or on a drive ("D:/...") when allowDrive is set.
func targetPath(root, name string, allowDrive bool) (string, error) {
	if drive, rest, ok := SplitDrive(name); ok {
		if !allowDrive {
			return "", fmt.Errorf("%s: drive paths are only accepted by windows receivers", name)
		}
		rel := filepath.FromSlash(rest)
		if !filepath.IsLocal(rel) {
			return "", fmt.Errorf("%s is not a valid path", name)
		}
		return filepath.Join(drive+string(filepath.Separator), rel), nil
	}

	rel := filepath.FromSlash(name)
	if !filepath.IsLocal(rel) {
		return "", fmt.Errorf("%s is not sub directory", name)
	}
	return filepath.Join(root, rel), nil
}

// Deserialize reads one file written by Serialize, saves it under dir and returns the saved path.
func Deserialize(r io.Reader, dir string) (string, error) {
	ver := [1]byte{}
	if _, err := io.ReadFull(r, ver[:]); err != nil {
		return "", fmt.Errorf("read bytes: %w", err)
	}

	if ver[0] != config.SerializeVersion {
		return "", fmt.Errorf("version is not equal: %d", ver[0])
	}
	lenBuf := [2]byte{}
	if _, err := io.ReadFull(r, lenBuf[:]); err != nil {
		return "", fmt.Errorf("read bytes: %w", err)
	}
	fileNameLen := binary.BigEndian.Uint16(lenBuf[:])
	fileNameBuf := make([]byte, fileNameLen)
	if _, err := io.ReadFull(r, fileNameBuf); err != nil {
		return "", fmt.Errorf("read bytes: %w", err)
	}
	file, err := targetPath(dir, string(fileNameBuf), runtime.GOOS == "windows")
	if err != nil {
		return "", err
	}

	permBuf := [4]byte{}
	if _, err := io.ReadFull(r, permBuf[:]); err != nil {
		return "", fmt.Errorf("read bytes: %w", err)
	}

	modTimeBuf := [8]byte{}
	if _, err := io.ReadFull(r, modTimeBuf[:]); err != nil {
		return "", fmt.Errorf("read bytes: %w", err)
	}

	fileLenBuf := [8]byte{}
	if _, err := io.ReadFull(r, fileLenBuf[:]); err != nil {
		return "", fmt.Errorf("read bytes: %w", err)
	}
	fileLen := binary.BigEndian.Uint64(fileLenBuf[:])

	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return "", fmt.Errorf("cannot make folder %s: %w", filepath.Dir(file), err)
	}

	h := sha256.New()

	tmp, err := os.CreateTemp(filepath.Dir(file), ".recv-*")
	if err != nil {
		return "", fmt.Errorf("cannot make temp file: %w", err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := io.CopyN(io.MultiWriter(tmp, h), r, int64(fileLen)); err != nil {
		tmp.Close()
		return "", fmt.Errorf("read body: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return "", fmt.Errorf("close temp file: %w", err)
	}
	sum := h.Sum(nil)

	hashBuf := [32]byte{}
	if _, err := io.ReadFull(r, hashBuf[:]); err != nil {
		return "", fmt.Errorf("read bytes: %w", err)
	}

	if subtle.ConstantTimeCompare(hashBuf[:], sum) == 0 {
		return "", fmt.Errorf("hash is not equal")
	}

	perm := binary.BigEndian.Uint32(permBuf[:])
	if err := os.Chmod(tmpName, os.FileMode(perm)); err != nil {
		return "", fmt.Errorf("cannot change mode: %w", err)
	}
	mt := time.Unix(0, int64(binary.BigEndian.Uint64(modTimeBuf[:])))
	if err := os.Chtimes(tmpName, time.Now(), mt); err != nil {
		return "", fmt.Errorf("cannot set mod time: %w", err)
	}
	if err := os.Rename(tmpName, file); err != nil {
		return "", fmt.Errorf("cannot write file: %w", err)
	}

	return file, nil
}
