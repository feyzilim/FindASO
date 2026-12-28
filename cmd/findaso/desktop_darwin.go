package main

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"findaso/internal/apple"
	"findaso/internal/archive"
	"findaso/internal/httpapi"
	"findaso/internal/mcp"
	"findaso/internal/search"
)

// The release and local applications never share secrets, sockets or storage.
var desktopProfile = "FindASO Local"

func init() { desktopCommand = desktop }

// An upgrade must use the same profile, lock and socket as the previous binary.
func profileRoot(home, profile string) (string, error) {
	base := filepath.Join(home, "Library", "Application Support")
	current := filepath.Join(base, profile)
	legacy := filepath.Join(base, "OpenASO"+strings.TrimPrefix(profile, "FindASO"))
	if _, err := os.Lstat(legacy); os.IsNotExist(err) {
		return current, nil
	} else if err != nil {
		return "", err
	}
	if _, err := os.Lstat(current); !os.IsNotExist(err) {
		return "", errors.New("conflicting application profiles, check Application Support")
	}
	return legacy, nil
}

func desktop(parent context.Context, cmd string) (err error) {
	if cmd == "desktop-postmaster" {
		return guardPostgres(parent)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	root, err := profileRoot(home, desktopProfile)
	if err != nil {
		return err
	}
	if cmd == "desktop-mcp" {
		return relay(parent, root)
	}
	syscall.Umask(0077)
	for _, item := range os.Environ() {
		name, _, _ := strings.Cut(item, "=")
		if strings.HasPrefix(name, "PG") || strings.HasPrefix(name, "FINDASO_") || strings.HasPrefix(name, "OPENASO_") {
			os.Unsetenv(name)
		}
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if err = os.MkdirAll(root, 0700); err != nil {
		return err
	}
	if !private(root) {
		return errors.New("unsafe application profile")
	}
	lock, err := os.OpenFile(filepath.Join(root, "lock"), os.O_CREATE|os.O_RDWR|syscall.O_NOFOLLOW, 0600)
	if err != nil {
		return err
	}
	defer lock.Close()
	if syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil {
		return errors.New("profile already running")
	}
	state := filepath.Join(root, "state")
	b, err := os.ReadFile(state)
	if os.IsNotExist(err) {
		entries, e := os.ReadDir(root)
		if e != nil || len(entries) != 1 {
			return errors.New("unrecognized data directory")
		}
		if err = save(state, "installing"); err != nil {
			return err
		}
		b = []byte("installing")
	} else if err != nil {
		return err
	}
	initial := strings.TrimSpace(string(b)) == "installing"
	if !initial && strings.TrimSpace(string(b)) != "ready" {
		return errors.New("unrecognized profile state")
	}
	data := filepath.Join(root, "data")
	_, stat := os.Lstat(data)
	if initial && os.IsNotExist(stat) {
		fmt.Println("NEW")
	} else {
		fmt.Println("EXISTING")
	}
	reader := bufio.NewReaderSize(os.Stdin, 256)
	line, err := reader.ReadSlice('\n')
	if err != nil || len(line) != 129 {
		return errors.New("credentials unavailable")
	}
	keys := string(line[:128])
	if _, err = hex.DecodeString(keys); err != nil || keys[:64] == keys[64:] {
		return errors.New("invalid credentials")
	}
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	go func() {
		defer cancel()
		for {
			line, err := reader.ReadString('\n')
			if err != nil {
				return
			}
			if line == "wake\n" {
				_ = report(root)
			}
		}
	}()
	if err = report(root); err != nil {
		return err
	}
	if err = os.Setenv("FINDASO_DISK_REPORT", filepath.Join(root, "disk")); err != nil {
		return err
	}
	db := localDB{bin: filepath.Dir(exe), data: data, admin: keys[:64], app: keys[64:]}
	defer func() { err = errors.Join(err, db.stop()) }()
	fmt.Println("DATABASE")
	if err = db.start(ctx, initial); err != nil {
		return err
	}
	go func() {
		tick := time.NewTicker(15 * time.Second)
		defer tick.Stop()
		for {
			select {
			case <-db.exited:
				cancel()
				return
			case <-ctx.Done():
				return
			case <-tick.C:
				_ = report(root)
			}
		}
	}()
	fmt.Println("VERIFY")
	if err = db.prepare(ctx, initial); err != nil {
		return err
	}
	p, err := db.connect(ctx, "openaso", false)
	if err != nil {
		return err
	}
	defer p.Close()
	var ready bool
	if err = p.QueryRow(ctx, `SELECT EXISTS(SELECT FROM apple_budget WHERE id=1) AND lower('ABC' COLLATE pg_catalog."und-x-icu")='abc' AND current_setting('listen_addresses')='' AND current_user='openaso' AND NOT (SELECT rolsuper FROM pg_roles WHERE rolname=current_user)`).Scan(&ready); err != nil || !ready {
		return errors.New("database not ready")
	}
	client := apple.NewClient()
	s, err := search.New(p, client)
	if err != nil {
		return err
	}
	configureWorkers(s, client, db.app)
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return err
	}
	defer ln.Close()
	port := strconv.Itoa(ln.Addr().(*net.TCPAddr).Port)
	token := rand.Text() + rand.Text()
	panel := os.DirFS(filepath.Join(db.bin, "..", "Resources", "panel"))
	handler := protect(ln.Addr().String(), token, httpapi.New(p, s, panel))
	fmt.Println("PANEL")
	done := make(chan error, 1)
	go func() { done <- servePanel(ctx, s, ln, handler); cancel() }()
	defer func() { cancel(); err = errors.Join(err, <-done) }()
	deadline := time.After(90 * time.Second)
	for probePanel(ctx, port, token) != nil {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-deadline:
			return errors.New("panel or workers unavailable")
		case <-time.After(150 * time.Millisecond):
		}
	}
	if initial {
		if err = save(state, "ready"); err != nil {
			return err
		}
	}
	path := filepath.Join(db.socket, "mcp")
	sock, err := net.Listen("unix", path)
	if err != nil {
		return err
	}
	defer sock.Close()
	endpoint := filepath.Join(root, "endpoint")
	if err = save(endpoint, path); err != nil {
		return err
	}
	defer os.Remove(endpoint)
	fmt.Printf("READY %d %s %s\n", os.Getpid(), port, token)
	go func() {
		last := ""
		tick := time.NewTicker(15 * time.Second)
		defer tick.Stop()
		for {
			state := "OK"
			if !s.WorkerStatus().Ready {
				state = "WORKERS"
			}
			if _, e := archive.FreeMiB(filepath.Join(root, "disk")); e != nil {
				state = "DISK"
			}
			if state != last {
				fmt.Println("STATE", state)
				last = state
			}
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
			}
		}
	}()
	var sessions sync.WaitGroup
	context.AfterFunc(ctx, func() { sock.Close() })
	for {
		conn, e := sock.Accept()
		if e != nil {
			if ctx.Err() == nil {
				err = e
			}
			break
		}
		sessions.Go(func() {
			defer conn.Close()
			stop := context.AfterFunc(ctx, func() { conn.Close() })
			defer stop()
			_ = mcp.RunLocal(ctx, p, s, conn)
		})
	}
	cancel()
	sessions.Wait()
	return err
}

func private(path string) bool {
	info, err := os.Lstat(path)
	return err == nil && info.IsDir() && info.Mode().Perm()&0077 == 0 && info.Sys().(*syscall.Stat_t).Uid == uint32(os.Getuid())
}
func report(root string) error {
	n, err := freeKiB(root)
	if err != nil {
		return err
	}
	return save(filepath.Join(root, "disk"), strconv.FormatUint(n, 10))
}

func protect(host, token string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != host || r.Header.Get("Origin") != "" && r.Header.Get("Origin") != "http://"+host {
			w.WriteHeader(403)
			return
		}
		name, key, ok := r.BasicAuth()
		if !ok || name != "findaso" || subtle.ConstantTimeCompare([]byte(key), []byte(token)) != 1 {
			w.Header().Set("WWW-Authenticate", `Basic realm="FindASO"`)
			w.Header().Set("Cache-Control", "no-store")
			w.WriteHeader(401)
			return
		}
		r.Header.Del("Authorization")
		next.ServeHTTP(w, r)
	})
}

func relay(ctx context.Context, root string) error {
	if !private(root) {
		return errors.New("start the FindASO app first")
	}
	b, err := os.ReadFile(filepath.Join(root, "endpoint"))
	if err != nil {
		return errors.New("FindASO is not ready")
	}
	path := strings.TrimSpace(string(b))
	if filepath.Base(path) != "mcp" || !private(filepath.Dir(path)) {
		return errors.New("unsafe socket")
	}
	conn, err := net.DialTimeout("unix", path, 3*time.Second)
	if err != nil {
		return err
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	go func() { _, _ = io.Copy(conn, os.Stdin); conn.(*net.UnixConn).CloseWrite() }()
	_, err = io.Copy(os.Stdout, conn)
	return err
}
