// Package connect is the TablePlus-style connection screen: saved connections
// on the left, connection form on the right.
package connect

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"charm.land/bubbles/v2/spinner"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"qsql/internal/config"
	"qsql/internal/db"
	"qsql/internal/ui/theme"
)

// ConnectedMsg is emitted when a connection opened successfully.
type ConnectedMsg struct {
	Conn db.Conn
	Cfg  db.ConnConfig
}

type openedMsg struct {
	conn db.Conn
	cfg  db.ConnConfig
	test bool
	err  error
	took time.Duration
}

const (
	fURL = iota
	fName
	fHost
	fPort
	fUser
	fPassword
	fDatabase
	fSSL
	numFields
)

var labels = [numFields]string{"URL", "Name", "Host", "Port", "User", "Password", "Database", "SSL mode"}

type Model struct {
	store  *config.Store
	driver db.Driver

	saved     []db.ConnConfig
	listSel   int // 0 = "+ New connection", i>0 = saved[i-1]
	inForm    bool
	field     int
	inputs    [numFields]textinput.Model
	sslIdx    int
	editingID string

	busy       string
	spin       spinner.Model
	status     string
	confirmDel bool

	// password prompt shown on connect/test when the saved password is empty
	prompting  bool
	prompt     textinput.Model
	promptCfg  db.ConnConfig
	promptTest bool

	width, height int
}

func New(store *config.Store, driver db.Driver) Model {
	m := Model{store: store, driver: driver, spin: spinner.New(spinner.WithSpinner(spinner.Dot))}
	for i := range m.inputs {
		in := textinput.New()
		in.Prompt = ""
		in.SetWidth(36)
		m.inputs[i] = in
	}
	m.inputs[fURL].Placeholder = "postgres://user:pass@host:5432/db  (paste + enter)"
	m.inputs[fName].Placeholder = "My database"
	m.inputs[fHost].Placeholder = "localhost"
	m.inputs[fPort].Placeholder = strconv.Itoa(driver.DefaultPort())
	m.inputs[fUser].Placeholder = "postgres"
	m.inputs[fPassword].EchoMode = textinput.EchoPassword
	m.inputs[fPassword].EchoCharacter = '•'
	m.inputs[fPassword].Placeholder = "leave empty to be asked on connect"
	m.prompt = textinput.New()
	m.prompt.Prompt = ""
	m.prompt.EchoMode = textinput.EchoPassword
	m.prompt.EchoCharacter = '•'
	m.prompt.SetWidth(36)
	m.inputs[fDatabase].Placeholder = "postgres"
	m.saved = store.List()
	if len(m.saved) > 0 {
		m.listSel = 1
		m.load(m.saved[0])
	} else {
		m.inForm = true
		m.field = fURL
		m.inputs[fURL].Focus()
	}
	return m
}

func (m Model) Init() tea.Cmd { return nil }

func (m *Model) SetSize(w, h int) { m.width, m.height = w, h }

// SetStatus shows a message (e.g. after a disconnect).
func (m *Model) SetStatus(s string) { m.status = s }

func (m *Model) load(c db.ConnConfig) {
	m.editingID = c.ID
	m.inputs[fURL].SetValue("")
	m.inputs[fName].SetValue(c.Name)
	m.inputs[fHost].SetValue(c.Host)
	m.inputs[fPort].SetValue("")
	if c.Port != 0 {
		m.inputs[fPort].SetValue(strconv.Itoa(c.Port))
	}
	m.inputs[fUser].SetValue(c.User)
	pw := c.Password
	if pw == "" && c.ID != "" {
		pw = m.store.Password(c.ID)
	}
	m.inputs[fPassword].SetValue(pw)
	m.inputs[fDatabase].SetValue(c.Database)
	m.sslIdx = 0
	for i, s := range m.driver.SSLModes() {
		if s == c.SSLMode {
			m.sslIdx = i
		}
	}
}

func (m *Model) clearForm() {
	m.load(db.ConnConfig{})
	m.editingID = ""
}

func (m Model) config() (db.ConnConfig, error) {
	c := db.ConnConfig{
		ID:       m.editingID,
		Driver:   m.driver.Name(),
		Name:     strings.TrimSpace(m.inputs[fName].Value()),
		Host:     strings.TrimSpace(m.inputs[fHost].Value()),
		User:     strings.TrimSpace(m.inputs[fUser].Value()),
		Password: m.inputs[fPassword].Value(),
		Database: strings.TrimSpace(m.inputs[fDatabase].Value()),
		SSLMode:  m.driver.SSLModes()[m.sslIdx],
		Port:     m.driver.DefaultPort(),
	}
	if p := strings.TrimSpace(m.inputs[fPort].Value()); p != "" {
		n, err := strconv.Atoi(p)
		if err != nil || n <= 0 || n > 65535 {
			return c, fmt.Errorf("invalid port %q", p)
		}
		c.Port = n
	}
	if c.Host == "" {
		c.Host = "localhost"
	}
	if c.User == "" {
		c.User = "postgres"
	}
	if c.Database == "" {
		c.Database = c.User
	}
	if c.Name == "" {
		c.Name = fmt.Sprintf("%s@%s/%s", c.User, c.Host, c.Database)
	}
	return c, nil
}

func (m *Model) focusField(i int) tea.Cmd {
	for j := range m.inputs {
		m.inputs[j].Blur()
	}
	m.field = (i + numFields) % numFields
	if m.field == fSSL {
		return nil
	}
	return m.inputs[m.field].Focus()
}

func (m *Model) open(test bool) tea.Cmd {
	c, err := m.config()
	if err != nil {
		m.status = theme.Err.Render(err.Error())
		return nil
	}
	if c.Password == "" {
		// ask now; the typed password is used for this connection only
		m.prompting, m.promptCfg, m.promptTest = true, c, test
		m.prompt.SetValue("")
		m.status = ""
		return m.prompt.Focus()
	}
	return m.dial(c, test)
}

// dial opens (or test-opens) a connection asynchronously.
func (m *Model) dial(c db.ConnConfig, test bool) tea.Cmd {
	if test {
		m.busy = "Testing connection…"
	} else {
		m.busy = "Connecting…"
	}
	m.status = ""
	d := m.driver
	return tea.Batch(m.spin.Tick, func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		start := time.Now()
		conn, err := d.Open(ctx, c)
		took := time.Since(start)
		if err == nil && test {
			conn.Close()
			conn = nil
		}
		return openedMsg{conn: conn, cfg: c, test: test, err: err, took: took}
	})
}

func (m *Model) save() {
	c, err := m.config()
	if err != nil {
		m.status = theme.Err.Render(err.Error())
		return
	}
	saved, warn, err := m.store.Save(c)
	if err != nil {
		m.status = theme.Err.Render("save failed: " + err.Error())
		return
	}
	m.editingID = saved.ID
	m.inputs[fName].SetValue(saved.Name)
	m.saved = m.store.List()
	for i, s := range m.saved {
		if s.ID == saved.ID {
			m.listSel = i + 1
		}
	}
	m.status = theme.OK.Render("saved " + saved.Name)
	if warn != "" {
		m.status = theme.Warn.Render(warn)
	}
}

func (m Model) Update(msg tea.Msg) (Model, tea.Cmd) {
	switch msg := msg.(type) {
	case spinner.TickMsg:
		if m.busy == "" {
			return m, nil
		}
		var cmd tea.Cmd
		m.spin, cmd = m.spin.Update(msg)
		return m, cmd
	case openedMsg:
		m.busy = ""
		if msg.err != nil {
			m.status = theme.Err.Render(firstLine(msg.err.Error()))
			return m, nil
		}
		if msg.test {
			m.status = theme.OK.Render(fmt.Sprintf("connection OK (%s)", msg.took.Round(time.Millisecond)))
			return m, nil
		}
		return m, func() tea.Msg { return ConnectedMsg{Conn: msg.conn, Cfg: msg.cfg} }
	case tea.PasteMsg:
		if m.prompting {
			var cmd tea.Cmd
			m.prompt, cmd = m.prompt.Update(msg)
			return m, cmd
		}
		if m.inForm && m.field != fSSL {
			var cmd tea.Cmd
			m.inputs[m.field], cmd = m.inputs[m.field].Update(msg)
			if m.field == fURL {
				m.parseURL()
			}
			return m, cmd
		}
	case tea.KeyPressMsg:
		if m.busy != "" {
			return m, nil
		}
		if m.prompting {
			return m.updatePrompt(msg)
		}
		if m.confirmDel {
			m.confirmDel = false
			if msg.String() == "y" && m.listSel > 0 {
				c := m.saved[m.listSel-1]
				if err := m.store.Delete(c.ID); err != nil {
					m.status = theme.Err.Render(err.Error())
				} else {
					m.status = theme.Faint.Render("deleted " + c.Name)
				}
				m.saved = m.store.List()
				m.listSel = min(m.listSel, len(m.saved))
				m.selectList()
			} else {
				m.status = ""
			}
			return m, nil
		}
		switch msg.String() {
		case "ctrl+s":
			m.save()
			return m, nil
		case "ctrl+t":
			return m, m.open(true)
		case "ctrl+o":
			return m, m.open(false)
		case "ctrl+n":
			m.listSel = 0
			m.clearForm()
			m.inForm = true
			return m, m.focusField(fURL)
		}
		if m.inForm {
			return m.updateForm(msg)
		}
		return m.updateList(msg)
	}
	return m, nil
}

func (m Model) updatePrompt(k tea.KeyPressMsg) (Model, tea.Cmd) {
	switch k.String() {
	case "esc":
		m.prompting = false
		m.prompt.Blur()
		m.status = theme.Faint.Render("cancelled")
		return m, nil
	case "enter":
		m.prompting = false
		m.prompt.Blur()
		c := m.promptCfg
		c.Password = m.prompt.Value() // may stay empty (trust / peer auth, .pgpass)
		m.prompt.SetValue("")
		return m, m.dial(c, m.promptTest)
	}
	var cmd tea.Cmd
	m.prompt, cmd = m.prompt.Update(k)
	return m, cmd
}

func (m *Model) selectList() {
	if m.listSel == 0 {
		m.clearForm()
	} else {
		m.load(m.saved[m.listSel-1])
	}
}

func (m Model) updateList(k tea.KeyPressMsg) (Model, tea.Cmd) {
	switch k.String() {
	case "up", "k":
		if m.listSel > 0 {
			m.listSel--
			m.selectList()
		}
	case "down", "j":
		if m.listSel < len(m.saved) {
			m.listSel++
			m.selectList()
		}
	case "enter":
		if m.listSel == 0 {
			m.inForm = true
			return m, m.focusField(fURL)
		}
		return m, m.open(false)
	case "tab", "right", "l", "e":
		m.inForm = true
		start := fName
		if m.listSel == 0 {
			start = fURL
		}
		return m, m.focusField(start)
	case "ctrl+d", "delete", "x":
		if m.listSel > 0 {
			m.confirmDel = true
			m.status = theme.Warn.Render(fmt.Sprintf("delete %q? y/n", m.saved[m.listSel-1].Name))
		}
	}
	return m, nil
}

func (m *Model) parseURL() {
	raw := strings.TrimSpace(m.inputs[fURL].Value())
	if raw == "" {
		return
	}
	c, err := m.driver.ParseURL(raw)
	if err != nil {
		m.status = theme.Err.Render(err.Error())
		return
	}
	id := m.editingID
	name := m.inputs[fName].Value()
	m.load(c)
	m.editingID = id
	m.inputs[fName].SetValue(name)
	m.status = theme.OK.Render("filled in from URL")
}

func (m Model) updateForm(k tea.KeyPressMsg) (Model, tea.Cmd) {
	switch k.String() {
	case "esc":
		if len(m.saved) == 0 && m.listSel == 0 {
			return m, nil
		}
		m.inForm = false
		for j := range m.inputs {
			m.inputs[j].Blur()
		}
		return m, nil
	case "tab", "down":
		return m, m.focusField(m.field + 1)
	case "shift+tab", "up":
		return m, m.focusField(m.field - 1)
	case "enter":
		if m.field == fURL {
			m.parseURL()
			m.inputs[fURL].SetValue("")
			return m, m.focusField(fName)
		}
		return m, m.open(false)
	}
	if m.field == fSSL {
		modes := m.driver.SSLModes()
		switch k.String() {
		case "left", "h":
			m.sslIdx = (m.sslIdx - 1 + len(modes)) % len(modes)
		case "right", "l", "space":
			m.sslIdx = (m.sslIdx + 1) % len(modes)
		}
		return m, nil
	}
	var cmd tea.Cmd
	m.inputs[m.field], cmd = m.inputs[m.field].Update(k)
	return m, cmd
}

// --- view ---

func (m Model) View() string {
	listW, formW := 30, 58
	if m.width < listW+formW+8 {
		listW = max(m.width/3, 16)
		formW = max(m.width-listW-8, 30)
	}

	// saved connections list
	var ll []string
	ll = append(ll, theme.Title.Render("Connections"), "")
	items := append([]string{"+ New connection"}, func() []string {
		var s []string
		for _, c := range m.saved {
			s = append(s, c.Name)
		}
		return s
	}()...)
	for i, it := range items {
		line := ansi.Truncate(it, listW-4, "…")
		if i == 0 {
			line = theme.Faint.Render(line)
		}
		if i == m.listSel {
			st := lipgloss.NewStyle().Width(listW - 4)
			if !m.inForm {
				st = st.Background(theme.CursorBg).Bold(true)
			} else {
				st = st.Background(theme.SelBg)
			}
			line = st.Render(line)
		}
		ll = append(ll, line)
		if i > 0 {
			c := m.saved[i-1]
			ll = append(ll, theme.Faint.Render(ansi.Truncate(fmt.Sprintf("  %s:%d", c.Host, c.Port), listW-4, "…")))
		}
	}
	formH := numFields*2 + 3
	list := theme.Panel(!m.inForm, listW, formH+2).Padding(0, 1).Render(strings.Join(ll, "\n"))

	// form
	var fl []string
	title := "New connection"
	if m.editingID != "" {
		title = "Edit connection"
	}
	fl = append(fl, theme.Title.Render(title)+theme.Faint.Render("  PostgreSQL"), "")
	labelW := 10
	for i := 0; i < numFields; i++ {
		lbl := lipgloss.NewStyle().Width(labelW).Foreground(theme.Muted)
		if m.inForm && m.field == i {
			lbl = lbl.Foreground(theme.Accent).Bold(true)
		}
		var val string
		if i == fSSL {
			modes := m.driver.SSLModes()
			val = theme.Faint.Render("◂ ") + modes[m.sslIdx] + theme.Faint.Render(" ▸")
		} else {
			in := m.inputs[i]
			in.SetWidth(formW - labelW - 6)
			val = in.View()
		}
		fl = append(fl, lbl.Render(labels[i])+" "+val)
		if i == fURL {
			fl = append(fl, theme.Faint.Render(strings.Repeat("─", formW-4)))
		} else {
			fl = append(fl, "")
		}
	}
	form := theme.Panel(m.inForm, formW, formH+2).Padding(0, 1).Render(strings.Join(fl, "\n"))

	body := lipgloss.JoinHorizontal(lipgloss.Top, list, " ", form)
	head := theme.Title.Render("qsql") + theme.Faint.Render("  terminal SQL client")
	status := m.status
	if m.busy != "" {
		status = m.spin.View() + " " + m.busy
	}
	var hints string
	if m.inForm {
		hints = theme.Hint("tab/↑↓", "field", "enter", "connect", "ctrl+t", "test", "ctrl+s", "save", "ctrl+n", "new", "esc", "list", "ctrl+c", "quit")
	} else {
		hints = theme.Hint("↑↓", "select", "enter", "connect", "e/tab", "edit", "ctrl+n", "new", "x", "delete", "ctrl+c", "quit")
	}
	page := lipgloss.JoinVertical(lipgloss.Left, head, "", body, "", status, hints)
	screen := lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center, page)
	if m.prompting {
		c := m.promptCfg
		box := theme.Title.Render("Password") + "\n" +
			theme.Faint.Render(ansi.Truncate(fmt.Sprintf("%s@%s:%d/%s", c.User, c.Host, c.Port, c.Database), 40, "…")) + "\n\n" +
			m.prompt.View() + "\n\n" + theme.Hint("enter", "connect", "esc", "cancel")
		screen = theme.Center(screen, theme.Modal.Width(44).Render(box))
	}
	return screen
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}
