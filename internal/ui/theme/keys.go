package theme

import "charm.land/bubbles/v2/key"

// Keys is the single source of truth for workspace keybindings; the help
// overlay is generated from it, so rebinding here updates the docs too.
var Keys = struct {
	ToggleSidebar, NextPane, PrevPane, FocusSidebar, FocusEditor, FocusResults key.Binding
	Help, Disconnect, Cancel, Quit                                             key.Binding
	Run, Complete                                                              key.Binding
	TreeToggle, TreeFilter, TreeReload, TreeSelect                             key.Binding
	CellEdit, RowDelete, SetNull, CellNull, Commit, Undo, Discard, CopyCell    key.Binding
}{
	ToggleSidebar: key.NewBinding(key.WithKeys("ctrl+b"), key.WithHelp("ctrl+b", "toggle sidebar")),
	NextPane:      key.NewBinding(key.WithKeys("f6"), key.WithHelp("f6", "next pane")),
	PrevPane:      key.NewBinding(key.WithKeys("shift+tab"), key.WithHelp("shift+tab", "previous pane")),
	FocusSidebar:  key.NewBinding(key.WithKeys("alt+1"), key.WithHelp("alt+1", "focus sidebar")),
	FocusEditor:   key.NewBinding(key.WithKeys("alt+2"), key.WithHelp("alt+2", "focus editor")),
	FocusResults:  key.NewBinding(key.WithKeys("alt+3"), key.WithHelp("alt+3", "focus results")),
	Help:          key.NewBinding(key.WithKeys("f1"), key.WithHelp("f1 / ?", "help (? outside editor)")),
	Disconnect:    key.NewBinding(key.WithKeys("ctrl+q"), key.WithHelp("ctrl+q", "disconnect")),
	Cancel:        key.NewBinding(key.WithKeys("ctrl+c"), key.WithHelp("ctrl+c", "cancel query / quit")),
	Quit:          key.NewBinding(key.WithKeys("ctrl+c"), key.WithHelp("ctrl+c", "quit")),

	// ctrl+enter needs a terminal with the kitty keyboard protocol or
	// modifyOtherKeys (Bubble Tea requests both); f5 / ctrl+e work everywhere.
	Run:      key.NewBinding(key.WithKeys("ctrl+enter", "f5", "ctrl+e"), key.WithHelp("ctrl+enter / f5", "run statement at cursor (or selection)")),
	Complete: key.NewBinding(key.WithKeys("ctrl+space", "tab"), key.WithHelp("tab / ctrl+space", "autocomplete")),

	TreeToggle: key.NewBinding(key.WithKeys("enter", "space"), key.WithHelp("enter / space", "expand / collapse")),
	TreeFilter: key.NewBinding(key.WithKeys("/"), key.WithHelp("/", "filter tables")),
	TreeReload: key.NewBinding(key.WithKeys("r"), key.WithHelp("r", "reload schema")),
	TreeSelect: key.NewBinding(key.WithKeys("s"), key.WithHelp("s", "SELECT * FROM table")),

	CellEdit:  key.NewBinding(key.WithKeys("e", "enter"), key.WithHelp("e / enter", "edit cell")),
	RowDelete: key.NewBinding(key.WithKeys("d"), key.WithHelp("d", "toggle row delete")),
	SetNull:   key.NewBinding(key.WithKeys("ctrl+n"), key.WithHelp("ctrl+n", "set NULL (while editing)")),
	// "backspace" too: the key labelled delete on Mac keyboards sends backspace.
	CellNull: key.NewBinding(key.WithKeys("delete", "backspace"), key.WithHelp("del / backspace", "set cell to NULL")),
	Commit:   key.NewBinding(key.WithKeys("ctrl+s"), key.WithHelp("ctrl+s", "commit staged changes")),
	Undo:     key.NewBinding(key.WithKeys("ctrl+z"), key.WithHelp("ctrl+z", "undo last staged change")),
	Discard:  key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc esc", "discard all staged changes")),
	CopyCell: key.NewBinding(key.WithKeys("y"), key.WithHelp("y", "show full cell value")),
}

// HelpSections groups bindings for the help overlay.
func HelpSections() []struct {
	Title    string
	Bindings []key.Binding
} {
	k := Keys
	return []struct {
		Title    string
		Bindings []key.Binding
	}{
		{"Global", []key.Binding{k.ToggleSidebar, k.NextPane, k.PrevPane, k.FocusSidebar, k.FocusEditor, k.FocusResults, k.Help, k.Disconnect, k.Cancel}},
		{"Editor", []key.Binding{k.Run, k.Complete,
			key.NewBinding(key.WithHelp("shift+arrows", "select text")),
			key.NewBinding(key.WithHelp("ctrl+bksp / ctrl+del", "delete word left / right")),
			key.NewBinding(key.WithHelp("ctrl+z / ctrl+y", "undo / redo")),
			key.NewBinding(key.WithHelp("ctrl+a", "select all"))}},
		{"Sidebar", []key.Binding{k.TreeToggle, k.TreeFilter, k.TreeReload, k.TreeSelect}},
		{"Results", []key.Binding{k.CellEdit, k.RowDelete, k.CellNull, k.SetNull, k.Commit, k.Undo, k.Discard, k.CopyCell,
			key.NewBinding(key.WithHelp("arrows / hjkl", "move")),
			key.NewBinding(key.WithHelp("pgup / pgdown", "page"))}},
	}
}
