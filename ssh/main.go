// Command ssh serves Woordje in the terminal: ssh in, play today's word.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"os/signal"
	"path/filepath"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/ssh"
	"charm.land/wish/v2"
	"charm.land/wish/v2/activeterm"
	"charm.land/wish/v2/bubbletea"
	gossh "golang.org/x/crypto/ssh"
)

// Strangers connect to this, on a machine with other jobs. Everything a client
// can make us remember has a limit.
const (
	maxConnections   = 200
	maxSessions      = 100     // games, over all connections
	maxChannels      = 4       // per connection
	maxReceived      = 1 << 20 // bytes per connection; hours of typing is under 100 kB
	handshakeTimeout = 15 * time.Second
	connIdleTimeout  = idleAfter + 5*time.Minute // the game says goodbye first
	connMaxTimeout   = 3 * time.Hour

	// A game fills the whole window, and needs about 350 bytes per character.
	// Everyone can always get the sure size; what's above that comes out of a
	// shared pot. When it's empty, a big window is no longer filled entirely.
	maxWidth, maxHeight   = 500, 150
	sureWidth, sureHeight = 120, 40
	sharedCells           = 900_000
)

func main() {
	addr := flag.String("addr", ":2222", "address to listen on")
	dataDir := flag.String("data", "data", "directory for the host key, players and visitor counter")
	wordsPath := flag.String("words", "../data/woorden.json", "word list")
	flag.Parse()

	words, err := loadWords(*wordsPath)
	if err != nil {
		log.Fatal(err)
	}
	store, err := openStore(filepath.Join(*dataDir, "players"))
	if err != nil {
		log.Fatal(err)
	}
	app := &app{
		words:    words,
		store:    store,
		visitors: openCounter(filepath.Join(*dataDir, "visitors")),
		programs: map[ssh.Session]*tea.Program{},
	}
	server, err := app.server(*addr, filepath.Join(*dataDir, "host_ed25519"))
	if err != nil {
		log.Fatal(err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		<-ctx.Done()
		app.quitAll() // gives everyone their normal screen back
		grace, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := server.Shutdown(grace); err != nil {
			_ = server.Close()
		}
	}()

	log.Printf("listening on %s", *addr)
	if err := server.ListenAndServe(); !errors.Is(err, ssh.ErrServerClosed) {
		log.Fatal(err)
	}
	<-stopped
}

type app struct {
	words    *Words
	store    *Store
	visitors *Counter

	connections atomic.Int64

	mu       sync.Mutex
	players  int
	cells    int // taken from sharedCells
	programs map[ssh.Session]*tea.Program
}

// server only ever offers the game: no shell, no commands, no file transfer
// and no port forwarding (the ssh package refuses what isn't configured here).
func (a *app) server(addr, hostKeyPath string) (*ssh.Server, error) {
	server, err := wish.NewServer(
		wish.WithAddress(addr),
		wish.WithHostKeyPath(hostKeyPath),
		wish.WithVersion("woordje"),
		// Everyone is welcome. A key is only used to recognise players; people
		// without one get in through keyboard-interactive without a question.
		wish.WithPublicKeyAuth(func(ssh.Context, ssh.PublicKey) bool { return true }),
		wish.WithKeyboardInteractiveAuth(func(ssh.Context, gossh.KeyboardInteractiveChallenge) bool { return true }),
		wish.WithIdleTimeout(connIdleTimeout),
		wish.WithMaxTimeout(connMaxTimeout),
		wish.WithMiddleware( // the last one runs first
			goodbye,
			bubbletea.MiddlewareWithProgramHandler(a.play),
			a.limitSessions(),
			activeterm.Middleware(),
		),
	)
	if err != nil {
		return nil, err
	}
	server.HandshakeTimeout = handshakeTimeout
	server.ConnCallback = a.limitConnections
	server.ChannelHandlers = map[string]ssh.ChannelHandler{"session": limitChannels}
	return server, nil
}

func (a *app) play(sess ssh.Session) *tea.Program {
	profile := &Profile{store: a.store}
	if key := sess.PublicKey(); key != nil {
		id := playerID(key.Marshal())
		if player, err := a.store.load(id); err != nil {
			log.Printf("loading player failed, continuing as guest: %v", err)
		} else {
			profile.id, profile.Player = id, player
		}
	}

	state := stateOf(sess.Context())
	pty, _, _ := sess.Pty()
	options := append(bubbletea.MakeOptions(sess),
		tea.WithWindowSize(a.fit(state, pty.Window.Width, pty.Window.Height)),
		// Sees everything before Bubble Tea does
		tea.WithFilter(func(_ tea.Model, msg tea.Msg) tea.Msg {
			switch msg := msg.(type) {
			case tea.WindowSizeMsg:
				width, height := a.fit(state, msg.Width, msg.Height)
				return tea.WindowSizeMsg{Width: width, Height: height}
			case tea.SuspendMsg: // there's no shell to go back to
				return tea.ResumeMsg{}
			}
			return msg
		}),
	)
	m := newModel(a.words, profile, time.Now)
	m.online = a.online
	m.visitor = a.visitors.next()
	program := tea.NewProgram(m, options...)
	a.mu.Lock()
	a.programs[sess] = program
	a.mu.Unlock()
	return program
}

// limitConnections drops connections beyond the limit before any crypto
// happens, so that a flood can't keep the machine busy.
func (a *app) limitConnections(ctx ssh.Context, conn net.Conn) net.Conn {
	if a.connections.Add(1) > maxConnections {
		a.connections.Add(-1)
		return nil
	}
	ctx.SetValue(connStateKey{}, &connState{})
	return &limitedConn{Conn: conn, left: maxReceived, release: sync.OnceFunc(func() { a.connections.Add(-1) })}
}

// limitedConn hangs up on clients that send far more than a game needs.
type limitedConn struct {
	net.Conn
	left    int // only touched by the SSH library's single reader
	release func()
}

func (c *limitedConn) Read(p []byte) (int, error) {
	if c.left <= 0 {
		return 0, errors.New("client sent too much")
	}
	n, err := c.Conn.Read(p[:min(len(p), c.left)])
	c.left -= n
	return n, err
}

func (c *limitedConn) Close() error {
	c.release()
	return c.Conn.Close()
}

type connStateKey struct{}

type connState struct {
	channels atomic.Int64
	playing  atomic.Bool
	cells    int // this game's part of app.cells
}

func stateOf(ctx ssh.Context) *connState { return ctx.Value(connStateKey{}).(*connState) }

func limitChannels(srv *ssh.Server, conn *gossh.ServerConn, channel gossh.NewChannel, ctx ssh.Context) {
	open := &stateOf(ctx).channels
	defer open.Add(-1)
	if open.Add(1) > maxChannels {
		_ = channel.Reject(gossh.ResourceShortage, "too many channels")
		return
	}
	ssh.DefaultSessionHandler(srv, conn, channel, ctx)
}

func (a *app) join() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.players == maxSessions {
		return false
	}
	a.players++
	return true
}

func (a *app) leave(sess ssh.Session) {
	a.mu.Lock()
	defer a.mu.Unlock()
	state := stateOf(sess.Context())
	a.cells -= state.cells
	state.cells = 0
	a.players--
	delete(a.programs, sess)
}

func (a *app) online() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.players
}

// fit decides how much of a window a game can use. Buffers don't shrink along
// with the window, so a game keeps what it took until it's over.
func (a *app) fit(state *connState, width, height int) (int, int) {
	width, height = min(width, maxWidth), min(height, maxHeight)
	a.mu.Lock()
	defer a.mu.Unlock()
	more := width*height - sureWidth*sureHeight - state.cells
	if more > sharedCells-a.cells {
		return min(width, sureWidth), min(height, sureHeight)
	}
	if more > 0 {
		a.cells += more
		state.cells += more
	}
	return width, height
}

// limitSessions allows one game per connection and maxSessions in total.
func (a *app) limitSessions() wish.Middleware {
	return func(next ssh.Handler) ssh.Handler {
		return func(sess ssh.Session) {
			playing := &stateOf(sess.Context()).playing
			if !playing.CompareAndSwap(false, true) {
				wish.Fatalln(sess, "Je speelt al via deze verbinding.")
				return
			}
			defer playing.Store(false)

			if !a.join() {
				wish.Fatalln(sess, "Het is even te druk. Probeer het straks opnieuw!")
				return
			}
			defer a.leave(sess)
			next(sess)
		}
	}
}

func (a *app) quitAll() {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, program := range a.programs {
		go program.Quit()
	}
}

func goodbye(next ssh.Handler) ssh.Handler {
	return func(sess ssh.Session) {
		wish.Println(sess, fmt.Sprintf("Bedankt om te spelen! Nieuw woord over %s.",
			untilNext(gameIDAt(time.Now()), time.Now())))
		next(sess)
	}
}
