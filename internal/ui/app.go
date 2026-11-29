// Package ui wires the connection screen and the workspace together.
package ui

import (
	tea "charm.land/bubbletea/v2"

	"qsql/internal/config"
	"qsql/internal/db"
	"qsql/internal/ui/connect"
	"qsql/internal/ui/theme"
	"qsql/internal/ui/workspace"
)

type screen int

const (
	screenConnect screen = iota
	screenWorkspace
)

// App is the root Bubble Tea model.
type App struct {
	store   *config.Store
	driver  db.Driver
	screen  screen
	connect connect.Model
	ws      workspace.Model
	width   int
	height  int
}

func New(store *config.Store, driver db.Driver) App {
	return App{store: store, driver: driver, connect: connect.New(store, driver)}
}

func (a App) Init() tea.Cmd { return a.connect.Init() }

func (a App) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		a.width, a.height = msg.Width, msg.Height
		a.connect.SetSize(msg.Width, msg.Height)
		if a.screen == screenWorkspace {
			a.ws.SetSize(msg.Width, msg.Height)
		}
		return a, nil
	case connect.ConnectedMsg:
		a.ws = workspace.New(msg.Conn, msg.Cfg)
		a.ws.SetSize(a.width, a.height)
		a.screen = screenWorkspace
		return a, a.ws.Init()
	case workspace.DisconnectMsg:
		a.connect = connect.New(a.store, a.driver)
		a.connect.SetSize(a.width, a.height)
		a.connect.SetStatus(theme.Faint.Render(msg.Status))
		a.screen = screenConnect
		return a, nil
	}

	var cmd tea.Cmd
	switch a.screen {
	case screenConnect:
		if k, ok := msg.(tea.KeyPressMsg); ok && k.String() == "ctrl+c" {
			return a, tea.Quit
		}
		a.connect, cmd = a.connect.Update(msg)
	case screenWorkspace:
		a.ws, cmd = a.ws.Update(msg)
	}
	return a, cmd
}

func (a App) View() tea.View {
	var s string
	switch a.screen {
	case screenConnect:
		s = a.connect.View()
	case screenWorkspace:
		s = a.ws.View()
	}
	v := tea.NewView(s)
	v.AltScreen = true
	return v
}
