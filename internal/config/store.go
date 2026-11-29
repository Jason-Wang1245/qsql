// Package config persists saved connections. Passwords are kept in the OS
// keychain (macOS Keychain, Windows Credential Manager, Linux Secret Service),
// never in the JSON file.
package config

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/zalando/go-keyring"

	"qsql/internal/db"
)

const keyringService = "qsql"

// Store reads and writes connections.json.
type Store struct {
	Path  string
	conns []db.ConnConfig
}

// DefaultPath is <user config dir>/qsql/connections.json.
func DefaultPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "qsql", "connections.json"), nil
}

type fileFormat struct {
	Connections []db.ConnConfig `json:"connections"`
}

// Open loads the store from path; a missing file is an empty store.
func Open(path string) (*Store, error) {
	s := &Store{Path: path}
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	var f fileFormat
	if err := json.Unmarshal(b, &f); err != nil {
		return nil, err
	}
	s.conns = f.Connections
	return s, nil
}

// List returns saved connections sorted by name, without passwords.
func (s *Store) List() []db.ConnConfig {
	out := append([]db.ConnConfig(nil), s.conns...)
	sort.SliceStable(out, func(i, j int) bool { return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name) })
	return out
}

// Save inserts or updates c (assigning an ID if empty) and stores its
// password in the keychain. The returned warning is non-empty when the keychain
// was unavailable; the connection is still saved, just without its password.
func (s *Store) Save(c db.ConnConfig) (saved db.ConnConfig, warn string, err error) {
	if c.ID == "" {
		c.ID = newID()
	}
	if c.Password != "" {
		if kerr := keyring.Set(keyringService, c.ID, c.Password); kerr != nil {
			warn = "keychain unavailable; password not saved: " + kerr.Error()
		}
	} else {
		_ = keyring.Delete(keyringService, c.ID)
	}
	replaced := false
	for i := range s.conns {
		if s.conns[i].ID == c.ID {
			s.conns[i] = c
			replaced = true
		}
	}
	if !replaced {
		s.conns = append(s.conns, c)
	}
	return c, warn, s.flush()
}

// Delete removes a connection and its keychain entry.
func (s *Store) Delete(id string) error {
	out := s.conns[:0]
	for _, c := range s.conns {
		if c.ID != id {
			out = append(out, c)
		}
	}
	s.conns = out
	_ = keyring.Delete(keyringService, id)
	return s.flush()
}

// Password fetches a saved password; "" if none or the keychain is unavailable.
func (s *Store) Password(id string) string {
	pw, err := keyring.Get(keyringService, id)
	if err != nil {
		return ""
	}
	return pw
}

func (s *Store) flush() error {
	if err := os.MkdirAll(filepath.Dir(s.Path), 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(fileFormat{Connections: s.conns}, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.Path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.Path)
}

func newID() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}
