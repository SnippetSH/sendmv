package identity

import (
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite"
)

type Peer struct {
	Fingerprint string
	Name        string
	Addr        string
}

func ListPeers(db *sql.DB) ([]Peer, error) {
	rows, err := db.Query("SELECT name, addr, fingerprint FROM peers ORDER BY rowid")
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var peers []Peer
	for rows.Next() {
		var p Peer
		var addr sql.NullString
		if err := rows.Scan(&p.Name, &addr, &p.Fingerprint); err != nil {
			return nil, err
		}
		p.Addr = addr.String
		peers = append(peers, p)
	}

	if err := rows.Err(); err != nil {
		return nil, err
	}

	return peers, nil
}

func LookupPeerByName(db *sql.DB, name string) (Peer, bool, error) {
	p := Peer{Name: name}
	var addr sql.NullString
	err := db.QueryRow(
		`SELECT addr, fingerprint FROM peers WHERE name = ?`, name,
	).Scan(&addr, &p.Fingerprint)
	if errors.Is(err, sql.ErrNoRows) {
		return Peer{}, false, nil
	}
	if err != nil {
		return Peer{}, false, err
	}
	p.Addr = addr.String
	return p, true, nil
}

func dbFilePath(dir string) string {
	return filepath.Join(dir, "peers.db")
}

func ensureDB(dir string) error {
	db, err := OpenDB(dir)
	if err != nil {
		return err
	}
	defer db.Close()
	return CreatePeersTable(db)
}

func OpenDB(dir string) (*sql.DB, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}

	dsn := "file:" + dbFilePath(dir) + "?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}

	if err := db.Ping(); err != nil {
		db.Close()
		return nil, err
	}

	return db, nil
}

func CreatePeersTable(db *sql.DB) error {
	_, err := db.Exec(`
		CREATE TABLE IF NOT EXISTS peers (
			fingerprint TEXT PRIMARY KEY,
			name TEXT NOT NULL,
			addr TEXT,
			updated_at INTEGER NOT NULL
		)
	`)

	return err
}

func UpsertPeers(db *sql.DB, fingerprint, name, addr string) error {
	_, err := db.Exec(`
		INSERT INTO peers (fingerprint, name, addr, updated_at) VALUES (?, ?, ?, ?)
		ON CONFLICT(fingerprint) DO UPDATE SET
			name = excluded.name,
			addr = excluded.addr,
			updated_at = excluded.updated_at`,
		fingerprint, name, addr, time.Now().Unix(),
	)
	return err
}

func UpdatePeerAddr(db *sql.DB, fingerprint, addr string) (bool, error) {
	res, err := db.Exec(`
		UPDATE peers SET addr = ?, updated_at = ? WHERE fingerprint = ?
	`, addr, time.Now().Unix(), fingerprint)

	if err != nil {
		return false, err
	}

	n, err := res.RowsAffected()
	return n > 0, err
}

func DeletePeerFromFingerprint(db *sql.DB, fingerprint string) (bool, error) {
	res, err := db.Exec(`
		DELETE FROM peers WHERE fingerprint = ?
	`, fingerprint)

	if err != nil {
		return false, err
	}

	n, err := res.RowsAffected()
	return n > 0, err
}

func DeletePeerFromName(db *sql.DB, name string) (bool, error) {
	res, err := db.Exec(`
		DELETE FROM peers WHERE name = ?
	`, name)

	if err != nil {
		return false, err
	}

	n, err := res.RowsAffected()
	return n > 0, err
}

func LookupPeer(db *sql.DB, fingerprint string) (Peer, bool, error) {
	p := Peer{Fingerprint: fingerprint}
	var addr sql.NullString
	err := db.QueryRow(
		`SELECT name, addr FROM peers WHERE fingerprint = ?`, fingerprint,
	).Scan(&p.Name, &addr)
	if errors.Is(err, sql.ErrNoRows) {
		return Peer{}, false, nil
	}
	if err != nil {
		return Peer{}, false, err
	}
	p.Addr = addr.String
	return p, true, nil
}
