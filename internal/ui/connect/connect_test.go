package connect

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/zalando/go-keyring"

	"qsql/internal/config"
	"qsql/internal/db/postgres"
)

func TestURLPasteSaveAndReload(t *testing.T) {
	keyring.MockInit()
	path := filepath.Join(t.TempDir(), "c.json")
	store, _ := config.Open(path)
	m := New(store, postgres.Driver{})
	m.SetSize(100, 30)
	if !m.inForm || m.field != fURL {
		t.Fatal("empty store should start in the URL field")
	}
	m, _ = m.Update(tea.PasteMsg{Content: "postgres://bob:pw@db.local:6000/shop?sslmode=require"})
	if m.inputs[fHost].Value() != "db.local" || m.inputs[fPort].Value() != "6000" || m.driver.SSLModes()[m.sslIdx] != "require" {
		t.Fatalf("url not parsed: host=%q port=%q", m.inputs[fHost].Value(), m.inputs[fPort].Value())
	}
	m, _ = m.Update(tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
	if !strings.Contains(ansi.Strip(m.status), "saved bob@db.local/shop") {
		t.Fatalf("status = %q", ansi.Strip(m.status))
	}
	if p := os.Getenv("QSQL_SNAPSHOT"); p != "" {
		_ = os.WriteFile(p, []byte(ansi.Strip(m.View())), 0o644)
	}

	store2, _ := config.Open(path)
	m2 := New(store2, postgres.Driver{})
	if m2.inForm || m2.listSel != 1 || m2.inputs[fPassword].Value() != "pw" || m2.inputs[fDatabase].Value() != "shop" {
		t.Fatalf("reload: inForm=%v sel=%d pw=%q", m2.inForm, m2.listSel, m2.inputs[fPassword].Value())
	}
}

func TestEmptyPasswordPrompts(t *testing.T) {
	keyring.MockInit()
	store, _ := config.Open(filepath.Join(t.TempDir(), "c.json"))
	m := New(store, postgres.Driver{})
	m.SetSize(100, 30)
	m, _ = m.Update(tea.PasteMsg{Content: "postgres://bob@127.0.0.1:1/shop?sslmode=disable"})
	m, _ = m.Update(tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
	if saved := store.List(); len(saved) != 1 || store.Password(saved[0].ID) != "" {
		t.Fatal("expected saved connection without password")
	}
	m, cmd := m.Update(tea.KeyPressMsg{Code: 'o', Mod: tea.ModCtrl})
	if !m.prompting || m.busy != "" {
		t.Fatalf("expected password prompt, prompting=%v busy=%q", m.prompting, m.busy)
	}
	_ = cmd
	if !strings.Contains(ansi.Strip(m.View()), "Password") {
		t.Fatal("prompt not rendered")
	}
	m, _ = m.Update(tea.PasteMsg{Content: "typed-pw"})
	m, cmd = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if m.prompting || m.busy == "" || cmd == nil {
		t.Fatalf("expected dial after prompt, prompting=%v busy=%q", m.prompting, m.busy)
	}
	if m.inputs[fPassword].Value() != "" || store.Password(store.List()[0].ID) != "" {
		t.Fatal("prompted password must not be stored")
	}
	// esc cancels the prompt
	m.busy = ""
	m, _ = m.Update(tea.KeyPressMsg{Code: 't', Mod: tea.ModCtrl})
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	if m.prompting || m.busy != "" {
		t.Fatal("esc should cancel the prompt")
	}
}
