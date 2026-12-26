package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
)

// maxPlayers keeps someone who generates endless SSH keys from filling the
// disk. Beyond it, newcomers can still play, but as a guest.
const maxPlayers = 100_000

var errStoreFull = errors.New("too many players")

// Store keeps one small JSON file per player, named after a hash of their SSH
// public key. The key itself, usernames and addresses are never stored.
type Store struct {
	dir   string
	mu    sync.Mutex
	count int
}

func openStore(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	files, err := filepath.Glob(filepath.Join(dir, "*.json"))
	if err != nil {
		return nil, err
	}
	return &Store{dir: dir, count: len(files)}, nil
}

func playerID(publicKey []byte) string {
	sum := sha256.Sum256(publicKey)
	return hex.EncodeToString(sum[:])
}

func (s *Store) path(id string) string { return filepath.Join(s.dir, id+".json") }

func (s *Store) read(id string) (p Player, isNew bool, err error) {
	raw, err := os.ReadFile(s.path(id))
	if errors.Is(err, fs.ErrNotExist) {
		return p, true, nil
	}
	if err != nil {
		return p, false, err
	}
	return p, false, json.Unmarshal(raw, &p)
}

func (s *Store) load(id string) (Player, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, isNew, err := s.read(id)
	if err == nil && isNew && s.count >= maxPlayers {
		err = errStoreFull
	}
	return p, err
}

// update applies fn to the latest saved state, so that two terminals of the
// same player can't undo each other's guesses. Nothing is saved if fn fails.
func (s *Store) update(id string, fn func(*Player) error) (Player, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	p, isNew, err := s.read(id)
	if err != nil {
		return p, err
	}
	if err := fn(&p); err != nil {
		return p, err
	}

	raw, err := json.Marshal(p)
	if err != nil {
		return p, err
	}
	if err := replaceFile(s.path(id), raw); err != nil {
		return p, err
	}
	if isNew {
		s.count++
	}
	return p, nil
}

// replaceFile writes to the side and renames, so a power cut can't leave half
// a file.
func replaceFile(path string, raw []byte) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// Counter is the visitor counter: a single number in a file. Like on an old
// website it counts visits, so coming back counts again. Nobody should miss
// their game over it, so trouble with the file only ends up in the log.
type Counter struct {
	path  string
	mu    sync.Mutex
	count int
}

func openCounter(path string) *Counter {
	c := &Counter{path: path}
	raw, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return c
	}
	if err == nil {
		c.count, err = strconv.Atoi(strings.TrimSpace(string(raw)))
	}
	if err != nil {
		log.Printf("visitor counter starts over: %v", err)
		c.count = 0
	}
	return c
}

// next counts a visitor and returns their number.
func (c *Counter) next() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.count++
	if err := replaceFile(c.path, []byte(strconv.Itoa(c.count)+"\n")); err != nil {
		log.Printf("saving the visitor counter failed: %v", err)
	}
	return c.count
}

// Profile is the player of one session: saved for people with an SSH key, in
// memory only for guests.
type Profile struct {
	store *Store
	id    string // empty for guests
	Player
}

func (pr *Profile) isGuest() bool { return pr.id == "" }

// update returns fn's error. If the disk lets us down the player carries on as
// a guest instead of getting stuck.
func (pr *Profile) update(fn func(*Player) error) error {
	if pr.isGuest() {
		return fn(&pr.Player)
	}
	var ruleErr error
	p, err := pr.store.update(pr.id, func(p *Player) error {
		ruleErr = fn(p)
		return ruleErr
	})
	if err != nil && ruleErr == nil {
		log.Printf("saving failed, continuing as guest: %v", err)
		pr.id = ""
		return fn(&pr.Player)
	}
	pr.Player = p
	return ruleErr
}
