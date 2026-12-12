package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/Yarg-mirror/muh/src/envelope"
	"github.com/Yarg-mirror/muh/src/identity"
	"github.com/Yarg-mirror/muh/src/log"
	"github.com/Yarg-mirror/muh/src/server"
	"github.com/Yarg-mirror/muh/src/store"
)

func TestRunRejectsHeadlessWithAPIMode(t *testing.T) {
	err := run(config{headless: true, apiOnly: true}, nil)
	if err == nil || !strings.Contains(err.Error(), "mutually exclusive") {
		t.Fatalf("expected mode conflict error, got %v", err)
	}
}

// newListener creates a TCP listener on an available port.
func newListener() (net.Listener, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	return ln, nil
}

func TestRunRejectsInvalidName(t *testing.T) {
	for _, name := range []string{
		strings.Repeat("a", server.MaxNameSize+1),
		string([]byte{0xff}),
	} {
		err := run(config{name: name}, nil)
		if err == nil || !strings.Contains(err.Error(), "name") {
			t.Fatalf("run with invalid name %q: got %v, want name error", name, err)
		}
	}
}

func TestSetupEndpointRejectsInvalidAdvertise(t *testing.T) {
	srv, err := server.New(0, nil, "test", server.ModeNode)
	if err != nil {
		t.Fatalf("failed to create server: %v", err)
	}
	defer srv.Close()

	mapping, err := setupEndpoint(srv,
		config{advertise: "not-an-address", upnpEnabled: false})
	if err == nil || !strings.Contains(err.Error(), "advertise") {
		t.Fatalf("setupEndpoint = %v, %v; want advertise error", mapping, err)
	}
}

func TestConnectBootstrap(t *testing.T) {
	peer, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatalf("listen bootstrap peer: %v", err)
	}
	defer peer.Close()

	srv, err := server.New(0, nil, "test", server.ModeNode)
	if err != nil {
		t.Fatalf("failed to create server: %v", err)
	}
	defer srv.Close()

	connectBootstrap(srv, peer.LocalAddr().String())

	buf := make([]byte, 2048)
	if err := peer.SetReadDeadline(time.Now().Add(time.Second)); err != nil {
		t.Fatalf("set deadline: %v", err)
	}
	n, _, err := peer.ReadFromUDP(buf)
	if err != nil {
		t.Fatalf("bootstrap peer received no HELLO: %v", err)
	}
	var env envelope.Envelope
	if err := env.UnmarshalBinary(buf[:n]); err != nil {
		t.Fatalf("bootstrap datagram is not a binary envelope: %v", err)
	}
	if env.Type != envelope.HELLO {
		t.Fatalf("bootstrap datagram type = %s, want HELLO", env.Type.String())
	}
	mode, name, peerCount, _, err := envelope.DecodeHello(env.Payload)
	if err != nil {
		t.Fatalf("decode HELLO payload: %v", err)
	}
	if mode != "node" || name != "test" || peerCount != 1 {
		t.Fatalf("HELLO payload = (%q, %q, %d), want (node, test, 1)",
			mode, name, peerCount)
	}
	if peers := srv.PeerInfos(); len(peers) != 0 {
		t.Fatalf("pending bootstrap peers must not be listed: %+v", peers)
	}
}

func TestShutdownWeb(t *testing.T) {
	ln, err := newListener()
	if err != nil {
		t.Fatalf("listen failed: %v", err)
	}
	defer ln.Close()

	srv := &http.Server{}
	done := make(chan error, 1)
	go func() {
		done <- srv.Serve(ln)
	}()

	shutdownWeb(srv)

	select {
	case err := <-done:
		if err != http.ErrServerClosed && err != nil {
			t.Fatalf("unexpected Serve error after shutdown: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Serve did not return after shutdown")
	}
}

func TestConnectBootstrapEmpty(t *testing.T) {
	srv, err := server.New(0, nil, "test", server.ModeNode)
	if err != nil {
		t.Fatalf("failed to create server: %v", err)
	}
	defer srv.Close()

	connectBootstrap(srv, "")
	connectBootstrap(srv, "   ")

	peers := srv.PeerInfos()
	if len(peers) != 0 {
		t.Fatalf("expected 0 peers for empty input, got %d", len(peers))
	}
}

func TestWithDefaultsClampsAndFills(t *testing.T) {
	cfg := withDefaults(config{port: 34568, pingInterval: time.Second}, "/some/dir", true)
	if cfg.pingInterval != pingMinimalInterval {
		t.Fatalf("ping = %v, want clamp to %v", cfg.pingInterval, pingMinimalInterval)
	}
	if want := filepath.Join("/some/dir", "uchat_34568.db"); cfg.dbPath != want {
		t.Fatalf("dbPath = %q, want %q", cfg.dbPath, want)
	}
	if len(cfg.name) != nameLength {
		t.Fatalf("generated name %q len %d, want %d", cfg.name, len(cfg.name), nameLength)
	}
}

func TestWithDefaultsKeepsExplicitValues(t *testing.T) {
	in := config{port: 1, pingInterval: 30 * time.Second, dbPath: "custom.db", name: "alice"}
	out := withDefaults(in, "/some/dir", true)
	if out != in {
		t.Fatalf("withDefaults(explicit) = %+v, want unchanged %+v", out, in)
	}
}

func TestDefaultDBPathWithoutExecutableDir(t *testing.T) {
	if got := defaultDBPath(1234, "/ignored", false); got != "uchat_1234.db" {
		t.Fatalf("defaultDBPath no-exe = %q, want bare filename", got)
	}
}

func TestGenerateRandomNameShape(t *testing.T) {
	for range 50 {
		name := generateRandomName()
		if len(name) != nameLength {
			t.Fatalf("name %q len %d, want %d", name, len(name), nameLength)
		}
		for _, r := range name {
			isAlnum := (r >= '0' && r <= '9') || (r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z')
			if !isAlnum {
				t.Fatalf("name %q contains non-alphanumeric %q", name, r)
			}
		}
	}
}

func TestValidateConfigUPnPPortBounds(t *testing.T) {
	for _, port := range []int{-1, 65536} {
		cfg := config{name: "alice", upnpExternalPort: port}
		if err := validateConfig(cfg); err == nil {
			t.Fatalf("port %d: validateConfig = nil, want error", port)
		}
	}
	if err := validateConfig(config{name: "alice", upnpExternalPort: 65535}); err != nil {
		t.Fatalf("port 65535: validateConfig = %v, want nil", err)
	}
}

func TestSetupEndpointAcceptsValidAdvertise(t *testing.T) {
	srv, err := server.New(0, nil, "test", server.ModeNode)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer srv.Close()
	mapping, err := setupEndpoint(srv, config{advertise: "127.0.0.1:34568", upnpEnabled: false})
	if err != nil || mapping != nil {
		t.Fatalf("setupEndpoint = %v, %v; want nil,nil for valid advertise", mapping, err)
	}
}

// TestWaitForShutdownClosesUDPServer drives the real signal path in a child
// process: SIGTERM must make waitForShutdown return after closing the UDP
// server (a second Close then fails on the closed conn).
func TestWaitForShutdownClosesUDPServer(t *testing.T) {
	if os.Getenv("GO_WANT_SHUTDOWN") == "1" {
		srv, err := server.New(0, nil, "test", server.ModeNode)
		if err != nil {
			os.Exit(2)
		}
		go func() {
			fmt.Println("READY")
			waitForShutdown(nil, srv)
			if err := srv.Close(); err == nil {
				os.Exit(3) // conn was not closed by waitForShutdown
			}
			os.Exit(0)
		}()
		time.Sleep(time.Hour)
	}
	cmd := exec.Command(os.Args[0], "-test.run=TestWaitForShutdownClosesUDPServer")
	cmd.Env = append(os.Environ(), "GO_WANT_SHUTDOWN=1")
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatalf("stdout pipe: %v", err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatalf("start child: %v", err)
	}
	defer cmd.Process.Kill()
	ready := make(chan error, 1)
	go func() {
		line, err := bufio.NewReader(stdout).ReadString('\n')
		if err == nil && line != "READY\n" {
			err = fmt.Errorf("child first line = %q, want READY", line)
		}
		ready <- err
	}()
	select {
	case err := <-ready:
		if err != nil {
			t.Fatalf("child ready: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("child never became ready")
	}
	time.Sleep(200 * time.Millisecond) // let child enter signal.NotifyContext
	if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatalf("signal child: %v", err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("child exit = %v, want 0 (3 = UDP not closed)", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("child did not exit after SIGTERM")
	}
}

func initEndpointsForMode(t *testing.T, headless bool, messageStore *store.Store) *server.Server {
	t.Helper()
	nodeIdentity, err := identity.Generate()
	if err != nil {
		t.Fatalf("generate node identity: %v", err)
	}
	cfg := config{port: 0, name: "endpointtest", headless: headless}
	udpServer, _, err := initUDPEndpoints(cfg, messageStore, nodeIdentity)
	if err != nil {
		t.Fatalf("init endpoints (headless=%v): %v", headless, err)
	}
	t.Cleanup(func() { udpServer.Close() })
	return udpServer
}

func TestInitUDPEndpointsHeadlessSkipsContactStore(t *testing.T) {
	messageStore, err := store.Open(filepath.Join(t.TempDir(), "endpoints.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { messageStore.Close() })

	headlessServer := initEndpointsForMode(t, true, messageStore)
	err = headlessServer.OfferContact("00112233445566778899aabbccddeeff")
	if !errors.Is(err, server.ErrContactStoreUnavailable) {
		t.Fatalf("headless OfferContact error = %v, want ErrContactStoreUnavailable", err)
	}
	normalServer := initEndpointsForMode(t, false, messageStore)
	err = normalServer.OfferContact("00112233445566778899aabbccddeeff")
	if !errors.Is(err, server.ErrContactNotFound) {
		t.Fatalf("normal OfferContact error = %v, want ErrContactNotFound", err)
	}
}

// TestRunSubprocessLifecycle drives the full run() lifecycle in a child
// process: store+UDP startup, then SIGTERM must unwind run() cleanly
// (exit 0). This covers run/initStoreAndBroker/initUDPEndpoints/
// startServices/waitForShutdown together, which in-process tests cannot
// reach because run blocks on signals.
func TestRunSubprocessLifecycle(t *testing.T) {
	if os.Getenv("GO_WANT_RUN") == "1" {
		dbPath := os.Getenv("GO_RUN_DB")
		logStore := log.NewStore(log.HistorySize)
		log.SetDefault(log.NewLoggerWithStore(io.Discard, logStore, "info"))
		cfg := config{port: 0, name: "runchild", headless: true, dbPath: dbPath}
		go func() {
			if err := run(cfg, logStore); err != nil {
				os.Exit(2)
			}
			os.Exit(0)
		}()
		deadline := time.Now().Add(5 * time.Second)
		for {
			if _, err := os.Stat(dbPath); err == nil {
				break
			}
			if time.Now().After(deadline) {
				os.Exit(4) // run never opened the store
			}
			time.Sleep(10 * time.Millisecond)
		}
		fmt.Println("READY")
		time.Sleep(time.Hour)
	}

	dbPath := filepath.Join(t.TempDir(), "run.db")
	cmd := exec.Command(os.Args[0], "-test.run=TestRunSubprocessLifecycle")
	cmd.Env = append(os.Environ(), "GO_WANT_RUN=1", "GO_RUN_DB="+dbPath)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatalf("stdout pipe: %v", err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatalf("start child: %v", err)
	}
	defer cmd.Process.Kill()
	ready := make(chan error, 1)
	go func() {
		line, err := bufio.NewReader(stdout).ReadString('\n')
		if err == nil && line != "READY\n" {
			err = fmt.Errorf("child first line = %q, want READY", line)
		}
		ready <- err
	}()
	select {
	case err := <-ready:
		if err != nil {
			t.Fatalf("child ready: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("child never became ready")
	}
	time.Sleep(300 * time.Millisecond) // let child enter waitForShutdown
	if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatalf("signal child: %v", err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("child exit = %v, want 0 (2 = run returned error, 4 = store never opened)", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("child did not exit after SIGTERM")
	}
	if _, err := os.Stat(dbPath); err != nil {
		t.Fatalf("db file after child exit: %v", err)
	}
}

func TestEndpointRefreshTickTracksCurrentEndpoint(t *testing.T) {
	previousEndpoint := "203.0.113.10:34568"
	sameEndpoint := func() (string, error) { return previousEndpoint, nil }
	if got := endpointRefreshTick(previousEndpoint, sameEndpoint); got != previousEndpoint {
		t.Errorf("unchanged refresh: got %q, want %q", got, previousEndpoint)
	}
	changedEndpoint := func() (string, error) {
		return "203.0.113.99:34568", nil
	}
	changed := "203.0.113.99:34568"
	if got := endpointRefreshTick(previousEndpoint, changedEndpoint); got != changed {
		t.Errorf("changed refresh: got %q, want %q tracked", got, changed)
	}
	failingRefresh := func() (string, error) {
		return "", fmt.Errorf("gateway unreachable")
	}
	if got := endpointRefreshTick(previousEndpoint, failingRefresh); got != previousEndpoint {
		t.Errorf("failed refresh: got %q, want previous %q kept", got, previousEndpoint)
	}
}
