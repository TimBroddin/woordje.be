package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	server "charm.land/ssh"
	"github.com/charmbracelet/x/ansi"
	"golang.org/x/crypto/ssh"
)

func startServer(t *testing.T) (*app, string) {
	t.Helper()
	dir := t.TempDir()
	store, err := openStore(filepath.Join(dir, "players"))
	if err != nil {
		t.Fatal(err)
	}
	a := &app{
		words:    smallWords(),
		store:    store,
		visitors: openCounter(filepath.Join(dir, "visitors")),
		programs: map[server.Session]*tea.Program{},
	}
	srv, err := a.server("", filepath.Join(dir, "host_ed25519"))
	if err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go srv.Serve(listener)
	t.Cleanup(func() { srv.Close() })
	return a, listener.Addr().String()
}

func newKey(t *testing.T) ssh.Signer {
	t.Helper()
	_, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(private)
	if err != nil {
		t.Fatal(err)
	}
	return signer
}

var noQuestions = ssh.KeyboardInteractive(func(_, _ string, questions []string, _ []bool) ([]string, error) {
	return make([]string, len(questions)), nil
})

func dial(t *testing.T, addr string, auth ...ssh.AuthMethod) *ssh.Client {
	t.Helper()
	client, err := ssh.Dial("tcp", addr, &ssh.ClientConfig{
		User: "iemand", Auth: auth, HostKeyCallback: ssh.InsecureIgnoreHostKey(), Timeout: 5 * time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { client.Close() })
	return client
}

type terminal struct {
	t       *testing.T
	session *ssh.Session
	in      interface{ Write([]byte) (int, error) }
	mu      sync.Mutex
	out     strings.Builder
}

func (term *terminal) Write(p []byte) (int, error) {
	term.mu.Lock()
	defer term.mu.Unlock()
	return term.out.Write(p)
}

func (term *terminal) waitFor(text string) {
	term.t.Helper()
	for range 100 {
		term.mu.Lock()
		found := strings.Contains(term.out.String(), text)
		term.mu.Unlock()
		if found {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	term.t.Fatalf("never saw %q in:\n%q", text, term.out.String())
}

// waitForText is waitFor without the colours in between.
func (term *terminal) waitForText(text string) {
	term.t.Helper()
	for range 100 {
		term.mu.Lock()
		found := strings.Contains(ansi.Strip(term.out.String()), text)
		term.mu.Unlock()
		if found {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	term.t.Fatalf("never saw %q in:\n%q", text, term.out.String())
}

func (term *terminal) press(keys string) {
	term.t.Helper()
	if _, err := term.in.Write([]byte(keys)); err != nil {
		term.t.Fatal(err)
	}
}

func openGame(t *testing.T, client *ssh.Client) *terminal {
	t.Helper()
	return openWindow(t, client, 80, 30)
}

func openWindow(t *testing.T, client *ssh.Client, width, height int) *terminal {
	t.Helper()
	session, err := client.NewSession()
	if err != nil {
		t.Fatal(err)
	}
	term := &terminal{t: t, session: session}
	session.Stdout, session.Stderr = term, term
	term.in, _ = session.StdinPipe()
	if err := session.RequestPty("xterm-256color", height, width, nil); err != nil {
		t.Fatal(err)
	}
	if err := session.Shell(); err != nil {
		t.Fatal(err)
	}
	return term
}

func TestKeyRemembersPlayer(t *testing.T) {
	a, addr := startServer(t)
	key := newKey(t)

	term := openGame(t, dial(t, addr, ssh.PublicKeys(key)))
	term.waitFor("Hoofdmenu")
	term.press("s") // the first time, this explains the game
	term.waitFor("Hoe speel je")
	term.press("\r5bomen\r")
	time.Sleep(time.Second) // the letters turn over
	term.press("kabel\r")
	term.waitFor("GERADEN IN 2 POGINGEN")
	term.press("\x03")
	term.waitFor("Bedankt om te spelen")

	player, err := a.store.load(playerID(key.PublicKey().Marshal()))
	if err != nil {
		t.Fatal(err)
	}
	if got := player.Results[5][player.GameID]; got != 2 {
		t.Fatalf("saved result = %d, want 2", got)
	}

	again := openGame(t, dial(t, addr, ssh.PublicKeys(key)))
	again.waitFor("Hoofdmenu")
	again.press("s") // no explanation this time
	again.waitFor("GERADEN IN 2 POGINGEN")
}

func TestGuestIsNotSaved(t *testing.T) {
	a, addr := startServer(t)
	term := openGame(t, dial(t, addr, noQuestions))
	term.waitFor("Hoofdmenu")
	term.press("s")
	term.waitFor("Je speelt als gast")
	term.press("\r5kabel\r")
	term.waitFor("GERADEN IN 1 POGING")
	if a.store.count != 0 {
		t.Fatal("a guest was saved")
	}
}

// Everyone who gets to see the game counts, also after a restart; someone who
// only knocks on the door doesn't.
func TestVisitorCounter(t *testing.T) {
	a, addr := startServer(t)
	for _, number := range []string{"0│0│0│0│0│1", "0│0│0│0│0│2"} {
		client := dial(t, addr, noQuestions)
		if session, err := client.NewSession(); err != nil {
			t.Fatal(err)
		} else if err := session.Run("id"); err == nil {
			t.Fatal("ran a command")
		}
		term := openGame(t, client)
		term.waitFor("Hoofdmenu")
		term.press("x") // no need to wait for the printing
		term.waitForText(number)
	}
	if got := openCounter(a.visitors.path).next(); got != 3 {
		t.Fatalf("first visitor after a restart is number %d, want 3", got)
	}
}

func TestVisitorCounterSurvivesTrouble(t *testing.T) {
	path := filepath.Join(t.TempDir(), "visitors")
	if err := os.WriteFile(path, []byte("veel"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := openCounter(path).next(); got != 1 {
		t.Fatalf("after a broken file: %d, want 1", got)
	}

	unwritable := openCounter(filepath.Join(t.TempDir(), "gone", "visitors"))
	unwritable.next()
	if got := unwritable.next(); got != 2 {
		t.Fatalf("without a place to save: %d, want 2", got)
	}

	var everyone sync.WaitGroup
	busy := openCounter(filepath.Join(t.TempDir(), "visitors"))
	for range 50 {
		everyone.Go(func() { busy.next() })
	}
	everyone.Wait()
	if got := openCounter(busy.path).count; got != 50 {
		t.Fatalf("50 visitors at once: saved %d", got)
	}
}

// stolenKey offers someone else's public key, but can't sign with it.
type stolenKey struct{ ssh.Signer }

func (k stolenKey) Sign(random io.Reader, data []byte) (*ssh.Signature, error) {
	return nil, errors.New("only have the public half")
}

func TestPublicKeyAloneIsNotEnough(t *testing.T) {
	a, addr := startServer(t)
	victim := newKey(t)
	id := playerID(victim.PublicKey().Marshal())
	if _, err := a.store.update(id, func(p *Player) error { p.SeenHelp = true; return nil }); err != nil {
		t.Fatal(err)
	}

	config := &ssh.ClientConfig{
		User: "dief", HostKeyCallback: ssh.InsecureIgnoreHostKey(), Timeout: 5 * time.Second,
		Auth: []ssh.AuthMethod{ssh.PublicKeys(stolenKey{victim}), noQuestions},
	}
	client, err := ssh.Dial("tcp", addr, config)
	if err != nil {
		return // refused altogether is fine too
	}
	defer client.Close()
	term := openGame(t, client)
	term.waitFor("Hoofdmenu")
	term.press("u")
	term.waitFor("Je speelt als gast")
}

func TestOnlyTheGame(t *testing.T) {
	_, addr := startServer(t)
	client := dial(t, addr, noQuestions)

	if conn, err := client.Dial("tcp", addr); err == nil {
		conn.Close()
		t.Error("local port forwarding works")
	}
	if l, err := client.Listen("tcp", "127.0.0.1:0"); err == nil {
		l.Close()
		t.Error("remote port forwarding works")
	}

	session, err := client.NewSession()
	if err != nil {
		t.Fatal(err)
	}
	if out, err := session.CombinedOutput("id"); err == nil || strings.Contains(string(out), "uid=") {
		t.Errorf("running a command: %q, %v", out, err)
	}

	session, err = client.NewSession()
	if err != nil {
		t.Fatal(err)
	}
	if err := session.RequestSubsystem("sftp"); err == nil {
		t.Error("sftp works")
	}
}

func TestOneGamePerConnection(t *testing.T) {
	_, addr := startServer(t)
	client := dial(t, addr, noQuestions)
	first := openGame(t, client)
	first.waitFor("Hoofdmenu")
	openGame(t, client).waitFor("Je speelt al via deze verbinding")

	first.press("\x03")
	first.waitFor("Bedankt om te spelen")
	if err := first.session.Wait(); err != nil {
		t.Fatal(err)
	}
	openGame(t, client).waitFor("Hoofdmenu")
}

// A deploy shouldn't leave people with a broken terminal.
func TestShutdownRestoresTerminal(t *testing.T) {
	a, addr := startServer(t)
	term := openGame(t, dial(t, addr, noQuestions))
	term.waitFor("Hoofdmenu")
	a.quitAll()
	term.waitFor("\x1b[?1049l") // leaves the alternate screen
	term.waitFor("Bedankt")
}

func TestConnectionLimit(t *testing.T) {
	a, addr := startServer(t)
	for range maxConnections {
		conn, err := net.Dial("tcp", addr)
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close()
	}
	for range 100 {
		if a.connections.Load() == maxConnections {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	extra, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer extra.Close()
	extra.SetDeadline(time.Now().Add(5 * time.Second))
	if n, err := extra.Read(make([]byte, 1)); err != io.EOF {
		t.Fatalf("connection over the limit: read %d, %v", n, err)
	}
	if got := a.connections.Load(); got != maxConnections {
		t.Fatalf("%d connections, want %d", got, maxConnections)
	}
}

// The client picks its window size, and we keep a buffer of that size.
func TestHugeWindow(t *testing.T) {
	_, addr := startServer(t)
	term := openWindow(t, dial(t, addr, noQuestions), 9_999, 9_999)
	term.waitFor("Hoofdmenu")
	if err := term.session.WindowChange(1_000_000, 1_000_000); err != nil {
		t.Fatal(err)
	}
	term.press("s")
	term.waitFor("Hoe speel je")

	var mem runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&mem)
	if mem.HeapInuse > 100<<20 {
		t.Fatalf("one player takes %d MB", mem.HeapInuse>>20)
	}
}

// Big windows share a limited amount of memory; without it you still get a
// normal screen.
func TestBigWindowsShareMemory(t *testing.T) {
	a := &app{}
	first := &connState{}
	if w, h := a.fit(first, 9_999, 9_999); w != maxWidth || h != maxHeight {
		t.Fatalf("first huge window: %d×%d", w, h)
	}
	a.fit(first, 80, 24)
	if a.cells != first.cells || a.cells != maxWidth*maxHeight-sureWidth*sureHeight {
		t.Fatalf("after shrinking: %d in use, %d of them for the game", a.cells, first.cells)
	}
	for range maxSessions {
		a.fit(&connState{}, maxWidth, maxHeight)
	}
	if a.cells > sharedCells {
		t.Fatalf("%d in use, limit is %d", a.cells, sharedCells)
	}
	if w, h := a.fit(&connState{}, maxWidth, maxHeight); w != sureWidth || h != sureHeight {
		t.Fatalf("huge window without memory left: %d×%d", w, h)
	}
	if w, h := a.fit(&connState{}, 100, 40); w != 100 || h != 40 {
		t.Fatalf("normal window without memory left: %d×%d", w, h)
	}
	if w, h := a.fit(first, maxWidth, maxHeight); w != maxWidth || h != maxHeight {
		t.Fatalf("back to the size it already had: %d×%d", w, h)
	}
}

func TestChannelLimit(t *testing.T) {
	_, addr := startServer(t)
	client := dial(t, addr, noQuestions)
	for i := range maxChannels {
		if _, err := client.NewSession(); err != nil {
			t.Fatalf("channel %d: %v", i, err)
		}
	}
	if _, err := client.NewSession(); err == nil {
		t.Fatal("no limit on channels")
	}
}

func TestFloodIsCutOff(t *testing.T) {
	_, addr := startServer(t)
	client := dial(t, addr, noQuestions)
	session, err := client.NewSession()
	if err != nil {
		t.Fatal(err)
	}
	value := strings.Repeat("x", 16_000)
	for range 2 * maxReceived / len(value) {
		if err := session.Setenv("FLOOD", value); err != nil {
			return
		}
	}
	t.Fatal("the client could send as much as it liked")
}
