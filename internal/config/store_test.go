package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zalando/go-keyring"

	"qsql/internal/db"
)

func TestRoundTrip(t *testing.T) {
	keyring.MockInit()
	path := filepath.Join(t.TempDir(), "sub", "connections.json")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	c, warn, err := s.Save(db.ConnConfig{Driver: "postgres", Name: "local", Host: "localhost", Port: 5432, User: "u", Password: "s3cret", Database: "d"})
	if err != nil || warn != "" {
		t.Fatal(err, warn)
	}
	b, _ := os.ReadFile(path)
	if strings.Contains(string(b), "s3cret") {
		t.Fatal("password leaked into config file")
	}
	s2, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	got := s2.List()
	if len(got) != 1 || got[0].Name != "local" || got[0].ID != c.ID {
		t.Fatalf("unexpected list %+v", got)
	}
	if pw := s2.Password(c.ID); pw != "s3cret" {
		t.Fatalf("password = %q", pw)
	}
	c.Name = "renamed"
	if _, _, err := s2.Save(c); err != nil {
		t.Fatal(err)
	}
	if l := s2.List(); len(l) != 1 || l[0].Name != "renamed" {
		t.Fatalf("update failed: %+v", l)
	}
	if err := s2.Delete(c.ID); err != nil {
		t.Fatal(err)
	}
	if len(s2.List()) != 0 || s2.Password(c.ID) != "" {
		t.Fatal("delete failed")
	}
}
