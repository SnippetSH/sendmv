package shake

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"sendmv/internal/identity"
	"strings"
	"time"
)

const (
	autoTimeout    = 10 * time.Second
	confirmTimeout = 2 * time.Minute
)

func Listen(addr, port string) (net.Listener, error) {
	dir, err := identity.AppDir()
	if err != nil {
		return nil, fmt.Errorf("app dir: %w", err)
	}
	cfg, err := identity.BaseCertConfig(dir)
	if err != nil {
		return nil, fmt.Errorf("load tls config: %w", err)
	}
	cfg.ClientAuth = tls.RequireAnyClientCert

	hostPort := net.JoinHostPort(addr, port)
	ln, err := tls.Listen("tcp", hostPort, cfg)
	if err != nil {
		return nil, fmt.Errorf("listen on %s: %w", hostPort, err)
	}
	return ln, nil
}

func AcceptOne(ln net.Listener, isRegister bool) (*tls.Conn, error) {
	c, err := ln.Accept()
	if err != nil {
		return nil, fmt.Errorf("accept: %w", err)
	}
	return Verify(c, isRegister)
}

// Verify runs the TLS handshake on an accepted connection and closes it unless the peer is paired (or isRegister is set).
func Verify(c net.Conn, isRegister bool) (*tls.Conn, error) {
	conn, ok := c.(*tls.Conn)
	if !ok {
		c.Close()
		return nil, fmt.Errorf("%s: not a tls connection", c.RemoteAddr())
	}
	conn.SetDeadline(time.Now().Add(autoTimeout))
	if err := conn.Handshake(); err != nil {
		conn.Close()
		return nil, fmt.Errorf("tls handshake with %s: %w", conn.RemoteAddr(), err)
	}

	peerID := identity.DeviceID(conn.ConnectionState().PeerCertificates[0].Raw)
	db, err := identity.OpenAppDB()
	if err != nil {
		conn.Close()
		return nil, fmt.Errorf("open peers db: %w", err)
	}

	_, known, err := identity.LookupPeer(db, peerID)
	db.Close()
	if err != nil || (!known && !isRegister) {
		conn.Write([]byte{0x00})
		conn.Close()
		if err != nil {
			return nil, fmt.Errorf("lookup peer %s: %w", peerID, err)
		}
		return nil, fmt.Errorf("unknown device %s from %s", peerID, conn.RemoteAddr())
	}

	_, err = conn.Write([]byte{0x01})
	if err != nil {
		conn.Close()
		return nil, fmt.Errorf("send ack to %s: %w", conn.RemoteAddr(), err)
	}
	conn.SetDeadline(time.Time{})
	log.Println("connected device: ", peerID)
	return conn, nil
}

func DialPeer(ip, port string) (*tls.Conn, error) {
	dir, err := identity.AppDir()
	if err != nil {
		return nil, fmt.Errorf("app dir: %w", err)
	}
	cfg, err := identity.BaseCertConfig(dir)
	if err != nil {
		return nil, fmt.Errorf("load tls config: %w", err)
	}
	cfg.InsecureSkipVerify = true

	addr := net.JoinHostPort(ip, port)
	conn, err := tls.DialWithDialer(&net.Dialer{Timeout: autoTimeout}, "tcp", addr, cfg)
	if err != nil {
		return nil, fmt.Errorf("dial %s: %w", addr, err)
	}

	var ack [1]byte
	conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	if _, err := io.ReadFull(conn, ack[:]); err != nil {
		conn.Close()
		return nil, fmt.Errorf("wait for ack from %s (server may have rejected this device): %w", addr, err)
	}
	if ack[0] != 0x01 {
		conn.Close()
		return nil, fmt.Errorf("server %s denied this device (ack=0x%02x)", addr, ack[0])
	}
	conn.SetReadDeadline(time.Time{})

	return conn, nil
}

func ExchangeRole(conn *tls.Conn, isSender bool) error {
	var b byte
	if isSender {
		b = 1
	}
	if _, err := conn.Write([]byte{b}); err != nil {
		return err
	}

	var theirs [1]byte
	if _, err := io.ReadFull(conn, theirs[:]); err != nil {
		return err
	}

	if (theirs[0] == 1) == isSender {
		if isSender {
			return errors.New("both devices are senders")
		}
		return errors.New("both devices are receivers")
	}
	return nil
}

// Pair returns the connected peer, pairing it with a 6-digit code first if it is new (isNew).
func Pair(conn *tls.Conn, isServer, isSender bool) (peer identity.Peer, isNew bool, err error) {
	_, peerID, err := getIDs(conn)
	if err != nil {
		return identity.Peer{}, false, err
	}

	db, err := identity.OpenAppDB()
	if err != nil {
		return identity.Peer{}, false, fmt.Errorf("open peers db: %w", err)
	}
	p, known, err := identity.LookupPeer(db, peerID)
	db.Close()
	if err != nil {
		return identity.Peer{}, false, fmt.Errorf("lookup peer %s: %w", peerID, err)
	}

	conn.SetDeadline(time.Now().Add(autoTimeout))
	defer conn.SetDeadline(time.Time{})

	both, err := exchangeByte(conn, known)
	if err != nil {
		return identity.Peer{}, false, fmt.Errorf("exchange registration state: %w", err)
	}
	if both {
		if host, err := remoteHost(conn); err == nil {
			p.Addr = host
		}
		return p, false, nil
	}

	var np identity.Peer
	if isServer {
		np, err = FirstConnectInServer(conn)
	} else {
		np, err = FirstConnectInClient(conn)
	}
	if err != nil {
		return identity.Peer{}, false, err
	}
	return np, true, nil
}

func remoteHost(conn *tls.Conn) (string, error) {
	host, _, err := net.SplitHostPort(conn.RemoteAddr().String())
	if err != nil {
		return "", fmt.Errorf("parse peer addr %q: %w", conn.RemoteAddr().String(), err)
	}
	return host, nil
}

func exchangeByte(conn *tls.Conn, mine bool) (bool, error) {
	var b byte
	if mine {
		b = 1
	}
	if _, err := conn.Write([]byte{b}); err != nil {
		return false, err
	}
	var theirs [1]byte
	if _, err := io.ReadFull(conn, theirs[:]); err != nil {
		return false, err
	}
	return mine && theirs[0] == 1, nil
}

func isTimeout(err error) bool {
	var ne net.Error
	return errors.As(err, &ne) && ne.Timeout()
}

func sas(clientID, serverID string, nC, nS []byte) string {
	h := sha256.New()
	h.Write([]byte(clientID))
	h.Write([]byte(serverID))
	h.Write(nC)
	h.Write(nS)
	sum := h.Sum(nil)
	n := binary.BigEndian.Uint32(sum[:4]) % 1_000_000
	return fmt.Sprintf("%06d", n)
}

func getIDs(conn *tls.Conn) (string, string, error) {
	dir, err := identity.AppDir()
	if err != nil {
		return "", "", fmt.Errorf("app dir: %w", err)
	}

	_, myID, err := identity.LoadCert(dir)
	if err != nil {
		return "", "", fmt.Errorf("load my cert: %w", err)
	}
	peerID := identity.DeviceID(conn.ConnectionState().PeerCertificates[0].Raw)

	return myID, peerID, nil
}

func FirstConnectInClient(conn *tls.Conn) (identity.Peer, error) {
	myID, peerID, err := getIDs(conn)
	if err != nil {
		return identity.Peer{}, err
	}
	nC := make([]byte, 32)
	rand.Read(nC)

	h := sha256.New()
	h.Write(nC)
	h.Write([]byte(myID))
	h.Write([]byte(peerID))
	commit := h.Sum(nil)
	_, err = conn.Write(commit[:])
	if err != nil {
		return identity.Peer{}, fmt.Errorf("send commit: %w", err)
	}

	nS := make([]byte, 32)
	_, err = io.ReadFull(conn, nS)
	if err != nil {
		return identity.Peer{}, fmt.Errorf("read server nonce: %w", err)
	}

	_, err = conn.Write(nC)
	if err != nil {
		return identity.Peer{}, fmt.Errorf("send client nonce: %w", err)
	}

	code := sas(myID, peerID, nC, nS)

	var peerNameLen [2]byte
	if _, err := io.ReadFull(conn, peerNameLen[:]); err != nil {
		return identity.Peer{}, fmt.Errorf("read peer name length: %w", err)
	}
	peerNameByte := make([]byte, binary.BigEndian.Uint16(peerNameLen[:]))
	if _, err := io.ReadFull(conn, peerNameByte); err != nil {
		return identity.Peer{}, fmt.Errorf("read peer name: %w", err)
	}

	name, nameLen, err := identity.GetHostName()
	if err != nil {
		return identity.Peer{}, fmt.Errorf("get hostname: %w", err)
	}
	if _, err := conn.Write(nameLen); err != nil {
		return identity.Peer{}, fmt.Errorf("send name length: %w", err)
	}
	if _, err = conn.Write([]byte(name)); err != nil {
		return identity.Peer{}, fmt.Errorf("send name: %w", err)
	}

	peerName := string(peerNameByte)

	return ConfirmFirstConnect(code, peerID, peerName, conn)
}

func FirstConnectInServer(conn *tls.Conn) (identity.Peer, error) {
	myID, peerID, err := getIDs(conn)
	if err != nil {
		return identity.Peer{}, err
	}

	nS := make([]byte, 32)
	rand.Read(nS)

	var commit [32]byte
	_, err = io.ReadFull(conn, commit[:])
	if err != nil {
		return identity.Peer{}, fmt.Errorf("read client commit: %w", err)
	}

	_, err = conn.Write(nS)
	if err != nil {
		return identity.Peer{}, fmt.Errorf("send server nonce: %w", err)
	}

	nC := make([]byte, 32)
	_, err = io.ReadFull(conn, nC)
	if err != nil {
		return identity.Peer{}, fmt.Errorf("read client nonce: %w", err)
	}

	h := sha256.New()
	h.Write(nC)
	h.Write([]byte(peerID))
	h.Write([]byte(myID))
	myC := h.Sum(nil)

	if subtle.ConstantTimeCompare(commit[:], myC) == 0 {
		return identity.Peer{}, errors.New("client commit does not match its nonce")
	}

	code := sas(peerID, myID, nC, nS)

	name, nameLen, err := identity.GetHostName()
	if err != nil {
		return identity.Peer{}, fmt.Errorf("get hostname: %w", err)
	}
	if _, err := conn.Write(nameLen); err != nil {
		return identity.Peer{}, fmt.Errorf("send name length: %w", err)
	}
	_, err = conn.Write([]byte(name))
	if err != nil {
		return identity.Peer{}, fmt.Errorf("send name: %w", err)
	}

	var peerNameLen [2]byte
	if _, err := io.ReadFull(conn, peerNameLen[:]); err != nil {
		return identity.Peer{}, fmt.Errorf("read peer name length: %w", err)
	}
	peerNameByte := make([]byte, binary.BigEndian.Uint16(peerNameLen[:]))
	if _, err := io.ReadFull(conn, peerNameByte); err != nil {
		return identity.Peer{}, fmt.Errorf("read peer name: %w", err)
	}

	peerName := string(peerNameByte)

	return ConfirmFirstConnect(code, peerID, peerName, conn)
}

func ConfirmFirstConnect(code, peerID, peerName string, conn *tls.Conn) (identity.Peer, error) {
	fmt.Println("Verification Code: ", code)
	fmt.Print("Does this code match? (y/n)   ")
	var answer string
	fmt.Scanf("%s", &answer)

	ok := strings.EqualFold(strings.TrimSpace(answer), "y")
	conn.SetDeadline(time.Now().Add(confirmTimeout))
	both, err := exchangeByte(conn, ok)
	if !ok {
		return identity.Peer{}, errors.New("verification code rejected by user")
	}
	if err != nil {
		if isTimeout(err) {
			return identity.Peer{}, fmt.Errorf("peer did not confirm within %v: %w", confirmTimeout, err)
		}
		return identity.Peer{}, fmt.Errorf("exchange confirmation: %w", err)
	}
	if !both {
		return identity.Peer{}, errors.New("verification code rejected by peer")
	}

	db, err := identity.OpenAppDB()
	if err != nil {
		return identity.Peer{}, fmt.Errorf("open peers db: %w", err)
	}
	defer db.Close()

	addr, err := remoteHost(conn)
	if err != nil {
		return identity.Peer{}, err
	}

	if err := identity.UpsertPeers(db, peerID, peerName, addr); err != nil {
		return identity.Peer{}, fmt.Errorf("save peer %s: %w", peerName, err)
	}
	return identity.Peer{Fingerprint: peerID, Name: peerName, Addr: addr}, nil
}
