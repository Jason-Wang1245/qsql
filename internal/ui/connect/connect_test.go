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
