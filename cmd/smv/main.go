package main

import (
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/netip"
	"os"
	"path"
	"path/filepath"
	"sendmv/internal/autostart"
	"sendmv/internal/codec"
	"sendmv/internal/identity"
	"sendmv/internal/shake"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/SnippetSH/ezarg"
)

func main() {
	p := ezarg.New(ezarg.NewHelpArg())
	p.AllowPositional()

	p.Add("--listen", ezarg.Help("receive files from registered peers"), ezarg.Arg("?<directory>"), ezarg.Optional())
	p.Add("--register", ezarg.Help("register to a peer (ip or ip:port)"), ezarg.Short("-r"), ezarg.Arg("?<peer IP>"), ezarg.Optional())
	p.Add("--peer", ezarg.Help("send <file> to <dst>: ~/dir, or D:/dir on a windows peer (e.g. -p 0 ./a.png ~/Desktop); -p list shows paired devices"), ezarg.Short("-p"), ezarg.Arg("<peer IP | peer Index | peer Name | list>"))

	p.Add("--update", ezarg.Help("change the saved address of a peer (e.g. --update 0 100.64.0.10)"), ezarg.Short("-u"), ezarg.Arg("<peer Index | peer Name> <new IP>"))

	p.Add("--restart", ezarg.Help("start --listen at login: on (default), off, status"), ezarg.Arg("?<on|off|status>"), ezarg.Optional())

	p.Add("--help", ezarg.Help("show this help message"), ezarg.Short("-h"), ezarg.Flag())
	args := p.MustParse()

	if args == nil {
		return
	}

	if b, err := args.Bool("help"); err == nil && b {
		p.Helper.PrintArgs()
		return
	}

	if v, err := args.String("restart"); err == nil {
		exitOnErr("restart", runRestart(v, args))
		return
	}

	if dst, err := args.String("listen"); err == nil {
		exitOnErr("listen", setupLog())
		root := dst
		if root == "" {
			home, err := os.UserHomeDir()
			exitOnErr("listen", err)
			root = home
		}
		exitOnErr("listen", runListen(root))

		return
	}

	if p := optString(args, "peer"); p != "" {
		if p == "list" {
			exitOnErr("peer", runPeerList())
			return
		}

		peer, err := resolvePeers(p)
		if err != nil {
			exitOnErr("peer", err)
		}

		rest := args.Positional()
		if len(rest) < 2 {
			exitOnErr("connect", errors.New("must input <src> <dst>"))
		}
		exitOnErr("connect", runConnect(peer.Addr, rest[0], rest[1]))

		return
	}

	if p := optString(args, "update"); p != "" {
		rest := args.Positional()
		if len(rest) != 1 {
			exitOnErr("update", errors.New("must input <peer> <new ip>"))
		}
		exitOnErr("update", runUpdate(p, rest[0]))

		return
	}

	if ip, err := args.String("register"); err == nil && ip == "" {
		exitOnErr("register", runRegisterWait())
	} else if err == nil && ip != "" {
		if !isIPOrIPPort(ip) {
			exitOnErr("register", fmt.Errorf("%s is not an ip or ip:port", ip))
		}
		exitOnErr("register", runRegisterDial(ip))
	} else if errors.Is(err, ezarg.ErrNotSet) {
		p.Helper.PrintArgs()
	} else {
		exitOnErr("register", err)
	}
}

const maxLogSize = 5 << 20

// setupLog also writes log output to smv.log in the app folder.
func setupLog() error {
	dir, err := identity.AppDir()
	if err != nil {
		return fmt.Errorf("app dir: %w", err)
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}

	name := filepath.Join(dir, "smv.log")
	if info, err := os.Stat(name); err == nil && info.Size() > maxLogSize {
		os.Rename(name, name+".old")
	}
	f, err := os.OpenFile(name, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return fmt.Errorf("open log %s: %w", name, err)
	}
	log.SetOutput(io.MultiWriter(f, os.Stderr))
	return nil
}

// runRestart turns starting smv --listen at login on or off, or reports its status.
func runRestart(mode string, args *ezarg.Args) error {
	switch mode {
	case "", "on":
		listenArgs := []string{"--listen"}
		if dir, err := args.String("listen"); err == nil && dir != "" {
			abs, err := filepath.Abs(dir)
			if err != nil {
				return err
			}
			listenArgs = append(listenArgs, abs)
		}
		if err := autostart.Enable(listenArgs...); err != nil {
			return err
		}
		fmt.Println("autostart on:", autostart.Location())
	case "off":
		if err := autostart.Disable(); err != nil {
			return err
		}
		fmt.Println("autostart off")
	case "status":
		on, err := autostart.Enabled()
		if err != nil {
			return err
		}
		if on {
			fmt.Println("autostart on:", autostart.Location())
		} else {
			fmt.Println("autostart off")
		}
	default:
		return fmt.Errorf("unknown mode %q (use on, off or status)", mode)
	}
	return nil
}

func isIPOrIPPort(s string) bool {
	_, err1 := netip.ParseAddr(s)
	_, err2 := netip.ParseAddrPort(s)
	return err1 == nil || err2 == nil
}

// runPeerList prints paired devices with the index that -p and --update take.
func runPeerList() error {
	db, err := identity.OpenAppDB()
	if err != nil {
		return err
	}
	defer db.Close()
	peers, err := identity.ListPeers(db)
	if err != nil {
		return err
	}
	if len(peers) == 0 {
		fmt.Println("no paired devices")
		return nil
	}
	for i, p := range peers {
		fmt.Printf("%d: %s (%s)\n", i, p.Name, p.Addr)
	}
	return nil
}

// runUpdate changes the address saved for a paired device, given by index or name.
func runUpdate(target, addr string) error {
	if isIPOrIPPort(target) {
		return fmt.Errorf("%s is an address; choose the peer by index or name", target)
	}
	if !isIPOrIPPort(addr) {
		return fmt.Errorf("%s is not an ip or ip:port", addr)
	}
	peer, err := resolvePeers(target)
	if err != nil {
		return err
	}

	db, err := identity.OpenAppDB()
	if err != nil {
		return err
	}
	defer db.Close()
	ok, err := identity.UpdatePeerAddr(db, peer.Fingerprint, addr)
	if err != nil {
		return fmt.Errorf("update %s: %w", peer.Name, err)
	}
	if !ok {
		return fmt.Errorf("%s is no longer in peers", peer.Name)
	}
	fmt.Printf("updated %s: %s -> %s\n", peer.Name, peer.Addr, addr)
	return nil
}

func resolvePeers(s string) (identity.Peer, error) {
	if isIPOrIPPort(s) {
		return identity.Peer{Addr: s}, nil
	}
	db, err := identity.OpenAppDB()
	if err != nil {
		return identity.Peer{}, err
	}
	defer db.Close()
	if i, err := strconv.Atoi(s); err == nil {
		ps, err := identity.ListPeers(db)
		if err != nil {
			return identity.Peer{}, err
		}
		if i >= len(ps) || i < 0 {
			return identity.Peer{}, errors.New("idx is not valid")
		}
		return ps[i], nil
	}
	p, ok, err := identity.LookupPeerByName(db, s)
	if err != nil || !ok {
		return identity.Peer{}, fmt.Errorf("cannot find %s in peers", s)
	}

	return p, nil
}

func exitOnErr(name string, err error) {
	if err != nil {
		fmt.Fprintf(os.Stderr, "%s: %v\n", name, err)
		os.Exit(1)
	}
}

// toRemote turns <dst> into the slash-separated name sent to the receiver, e.g. "~/Desktop" -> "Desktop/a.png".
func toRemote(dst, file string) (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return toRemoteFrom(dst, file, home)
}

func toRemoteFrom(dst, file, home string) (string, error) {
	d := strings.ReplaceAll(dst, `\`, "/")
	base := filepath.Base(file)

	h := strings.ReplaceAll(home, `\`, "/")
	if d == h || strings.HasPrefix(d, h+"/") {
		d = "~" + d[len(h):]
	}

	switch {
	case d == "~":
		return base, nil
	case strings.HasPrefix(d, "~/"):
		return path.Join(d[2:], base), nil
	case isDriveLetter(d):
		rest := path.Join("/", d[2:], base)
		return strings.ToUpper(d[:1]) + ":" + rest, nil
	case path.IsAbs(d):
		return "", errors.New("use a path under ~ (e.g. ~/Desktop) or a windows drive path (e.g. D:/Projects)")
	}
	return path.Join(d, base), nil
}

func isDriveLetter(d string) bool {
	return len(d) >= 2 && d[1] == ':' &&
		('a' <= d[0] && d[0] <= 'z' || 'A' <= d[0] && d[0] <= 'Z')
}

func optString(args *ezarg.Args, name string) string {
	v, err := args.String(name)
	switch {
	case errors.Is(err, ezarg.ErrNotSet):
		return ""
	case err != nil:
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	return v
}

// networkConfig returns listen_addr and port from config.toml.
func networkConfig() (addr, port string, err error) {
	dir, created, err := identity.IdentityEntry()
	if err != nil {
		return "", "", fmt.Errorf("app dir %s: %w", dir, err)
	}
	if created {
		fmt.Println("created", dir)
	}
	cfg, err := identity.LoadConfig(dir)
	if err != nil {
		return "", "", err
	}
	return cfg.Network.ListenAddr, strconv.Itoa(cfg.Network.Port), nil
}

const listenRetryInterval = 5 * time.Second

// wsaEADDRNOTAVAIL is what Windows returns; syscall.EADDRNOTAVAIL does not match it there.
const wsaEADDRNOTAVAIL = syscall.Errno(10049)

func isAddrNotAvail(err error) bool {
	return errors.Is(err, syscall.EADDRNOTAVAIL) || errors.Is(err, wsaEADDRNOTAVAIL)
}

// listenWhenReady waits while addr is not on this machine yet, e.g. when smv starts at login before Tailscale.
func listenWhenReady(addr, port string) (net.Listener, error) {
	waiting := false
	for {
		ln, err := shake.Listen(addr, port)
		if err == nil || !isAddrNotAvail(err) {
			return ln, err
		}
		if !waiting {
			log.Printf("%v; retrying every %v (check network.listen_addr, or that Tailscale is running)", err, listenRetryInterval)
			waiting = true
		}
		time.Sleep(listenRetryInterval)
	}
}

func runListen(dst string) error {
	addr, port, err := networkConfig()
	if err != nil {
		return err
	}

	ln, err := listenWhenReady(addr, port)
	if err != nil {
		return err
	}
	log.Printf("listening on %s, saving files under %s", net.JoinHostPort(addr, port), filepath.Clean(dst))

	for {
		c, err := ln.Accept()
		if err != nil {
			log.Println("accept:", err)
			continue
		}

		go func() {
			conn, err := shake.Verify(c, false)
			if err != nil {
				log.Println(err)
				return
			}
			defer conn.Close()
			if err := receiveFrom(conn, dst); err != nil {
				log.Println(err)
			}
		}()
	}
}

func receiveFrom(conn *tls.Conn, dst string) error {
	addr := conn.RemoteAddr().String()
	peer, _, err := shake.Pair(conn, true, false)
	if err != nil {
		return fmt.Errorf("pair with %s: %w", addr, err)
	}
	from := fmt.Sprintf("%s (%s)", peer.Name, addr)
	log.Printf("connected to %s", from)

	if err := shake.ExchangeRole(conn, false); err != nil {
		return fmt.Errorf("exchange role with %s: %w", from, err)
	}

	saved, derr := codec.Deserialize(conn, filepath.Clean(dst))
	status := byte(0x01)
	if derr != nil {
		status = 0x00
	}
	if _, err := conn.Write([]byte{status}); err != nil && derr == nil {
		return fmt.Errorf("send result to %s: %w", from, err)
	}
	if derr != nil {
		return fmt.Errorf("receive from %s: %w", from, derr)
	}
	log.Printf("received %s from %s", saved, from)
	return nil
}

// dial connects to addr (ip or ip:port), using port if addr has none.
func dial(addr, port string) (*tls.Conn, error) {
	ip := addr
	if h, pt, err := net.SplitHostPort(addr); err == nil {
		ip, port = h, pt
	}

	conn, err := shake.DialPeer(ip, port)
	if err != nil {
		return nil, err
	}

	return conn, nil
}

func runConnect(addr string, file, dst string) error {
	_, port, err := networkConfig()
	if err != nil {
		return err
	}
	conn, err := dial(addr, port)
	if err != nil {
		return err
	}
	defer conn.Close()

	if err := pairAndReport(conn, false, true); err != nil {
		return err
	}

	if err := shake.ExchangeRole(conn, true); err != nil {
		return err
	}

	s := filepath.Clean(file)

	remote, err := toRemote(dst, file)
	if err != nil {
		return err
	}
	if err := codec.Serialize(conn, s, remote); err != nil {
		return err
	}
	conn.SetReadDeadline(time.Now().Add(30 * time.Second))
	var st [1]byte
	if _, err := io.ReadFull(conn, st[:]); err != nil {
		return fmt.Errorf("wait for receiver result: %w", err)
	}
	if st[0] != 0x01 {
		return errors.New("receiver failed to save the file")
	}
	shown := remote
	if _, _, ok := codec.SplitDrive(remote); !ok {
		shown = "~/" + remote
	}
	fmt.Printf("sent %s -> %s\n", filepath.Base(s), shown)
	return nil
}

// registerPort differs from network.port so that pairing works while --listen is running.
const registerPort = "9001"

func runRegisterWait() error {
	addr, _, err := networkConfig()
	if err != nil {
		return err
	}
	ln, err := shake.Listen(addr, registerPort)
	if err != nil {
		return err
	}
	defer ln.Close()

	fmt.Println("waiting for a device to register on", net.JoinHostPort(addr, registerPort))
	conn, err := shake.AcceptOne(ln, true)
	if err != nil {
		return err
	}
	defer conn.Close()

	return pairAndReport(conn, true, false)
}

func runRegisterDial(addr string) error {
	// Creates the app folder and certificate on first use.
	if _, _, err := networkConfig(); err != nil {
		return err
	}
	conn, err := dial(addr, registerPort)
	if err != nil {
		return err
	}
	defer conn.Close()

	return pairAndReport(conn, false, false)
}

func pairAndReport(conn *tls.Conn, isServer, isSender bool) error {
	peer, isNew, err := shake.Pair(conn, isServer, isSender)
	if err != nil {
		return err
	}
	if isNew {
		fmt.Printf("paired with %s (%s), saved to peers\n", peer.Name, peer.Addr)
	} else {
		fmt.Printf("connected to %s (%s)\n", peer.Name, peer.Addr)
	}
	return nil
}
