package identity

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base32"
	"encoding/pem"
	"errors"
	"math/big"
	"path/filepath"
	"time"
)

func saveCert(path string) error {
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return err
	}

	buf := make([]byte, 16)

	if _, err = rand.Read(buf); err != nil {
		return err
	}
	sn := new(big.Int).SetBytes(buf)
	now := time.Now()
	template := x509.Certificate{
		SerialNumber: sn,
		Subject: pkix.Name{
			CommonName: "SENDMV",
		},
		NotBefore:   now.Add(-time.Hour),
		NotAfter:    now.AddDate(20, 0, 0),
		KeyUsage:    x509.KeyUsageDigitalSignature,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth, x509.ExtKeyUsageServerAuth},
		IsCA:        false,
	}

	derBytes, err := x509.CreateCertificate(rand.Reader, &template, &template, public, private)
	if err != nil {
		return err
	}

	certPem := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: derBytes})
	keyBytes, err := x509.MarshalPKCS8PrivateKey(private)
	if err != nil {
		return err
	}
	keyPem := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyBytes})

	if err := writeFileAtomic(filepath.Join(path, "key.pem"), keyPem, 0o600); err != nil {
		return err
	}
	return writeFileAtomic(filepath.Join(path, "cert.pem"), certPem, 0o644)
}

func ensureCert(dir string) error {
	certOK, err := exists(filepath.Join(dir, "cert.pem"))
	if err != nil {
		return err
	}
	keyOK, err := exists(filepath.Join(dir, "key.pem"))
	if err != nil {
		return err
	}

	switch {
	case certOK && keyOK:
		return nil
	case !certOK && !keyOK:
		return saveCert(dir)
	default:
		return errors.New("only one of cert.pem / key.pem exists; refusing to regenerate (device ID would change)")
	}
}

func loadX509(dir string) (tls.Certificate, error) {
	return tls.LoadX509KeyPair(filepath.Join(dir, "cert.pem"), filepath.Join(dir, "key.pem"))
}

func LoadCert(dir string) (tls.Certificate, string, error) {
	cert, err := loadX509(dir)
	if err != nil {
		return tls.Certificate{}, "", err
	}

	return cert, DeviceID(cert.Certificate[0]), nil
}

func DeviceID(der []byte) string {
	sum := sha256.Sum256(der)
	return base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(sum[:])
}

func BaseCertConfig(dir string) (*tls.Config, error) {
	cert, err := loadX509(dir)
	if err != nil {
		return nil, err
	}

	return &tls.Config{
		Certificates: []tls.Certificate{cert},
		MinVersion:   tls.VersionTLS13,
	}, nil
}
