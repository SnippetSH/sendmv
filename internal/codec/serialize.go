package codec

import (
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"os"
	"sendmv/internal/config"
)

// Serialize writes file to w as version, name, perm, modTime, size, body and SHA-256 of the body.
func Serialize(w io.Writer, file, remoteName string) error {
	F, err := os.Open(file)
	if errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("could not find %s: %w", file, err)
	} else if err != nil {
		return fmt.Errorf("cannot open %s: %w", file, err)
	}
	defer F.Close()

	f, err := F.Stat()
	if err != nil {
		return err
	}
	if !f.Mode().IsRegular() {
		return errors.New("must be regular file")
	}

	if err := writeHeader(w, f, remoteName); err != nil {
		return err
	}

	hash := sha256.New()
	wh := io.MultiWriter(w, hash)

	n, err := io.CopyN(wh, F, f.Size())
	if errors.Is(err, io.EOF) {
		return fmt.Errorf("%s shrank while sending: expected %d bytes, read %d", file, f.Size(), n)
	}
	if err != nil {
		return fmt.Errorf("send body: %w", err)
	}

	if _, err := w.Write(hash.Sum(nil)); err != nil {
		return fmt.Errorf("send hash: %w", err)
	}

	return nil
}

func writeHeader(w io.Writer, info fs.FileInfo, remoteName string) error {
	name := remoteName
	if len(name) > math.MaxUint16 {
		return fmt.Errorf("remote name too long: %d bytes", len(name))
	}
	buf := make([]byte, 0, 1+2+len(name)+4+8+8)
	buf = append(buf, config.SerializeVersion)
	buf = binary.BigEndian.AppendUint16(buf, uint16(len(name)))
	buf = append(buf, name...)
	buf = binary.BigEndian.AppendUint32(buf, uint32(info.Mode().Perm()))
	buf = binary.BigEndian.AppendUint64(buf, uint64(info.ModTime().UnixNano()))
	buf = binary.BigEndian.AppendUint64(buf, uint64(info.Size()))
	_, err := w.Write(buf)
	return err
}
