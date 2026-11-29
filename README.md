# qsql

A fast terminal SQL client built with Go and [Charm](https://charm.land) (Bubble Tea v2, Bubbles, Lip Gloss).
It supports PostgreSQL today. The driver layer is pluggable, so other databases can be added later.

- **Connection screen**: saved connections on the left and a form on the right (host, port, user, password, database, SSL mode). You can also paste a `postgres://` URL to fill the form in. Passwords go in the OS keychain (macOS Keychain, Windows Credential Manager, Linux Secret Service). The connections file never holds them. If you leave the password empty, qsql asks for it each time you connect or test. That typed password is never saved, and you can just press enter for trust/peer auth or `.pgpass`.
- **Workspace**: a schema sidebar you can toggle, a SQL editor with syntax highlighting and schema-aware autocomplete, and a results grid. In the grid you can edit cells and delete rows. Changes are staged and then committed in one transaction.

## Install / build

```sh
make build          # -> bin/qsql
make dist           # cross-compile macOS / Linux (amd64, arm64) and Windows (amd64)
```

Everything is pure Go (`CGO_ENABLED=0`). Config lives in `<user config dir>/qsql/connections.json`; override it with `--config`.

## Keys

The Help overlay (`f1`, or `?` outside the editor) is generated from `internal/ui/theme/keys.go`, so that file is the single place to rebind keys.

| Where   | Key | Action |
|---------|-----|--------|
| Global  | `ctrl+b` | show/hide the table sidebar (hidden at start) |
|         | `f6` / `shift+tab`, `alt+1/2/3` | cycle panes / jump to a pane |
|         | `ctrl+c` | cancel running query, otherwise quit |
|         | `ctrl+q` | disconnect |
| Editor  | `ctrl+enter` / `f5` / `ctrl+e` | run the statement under the cursor (or the selection); `ctrl+enter` needs a terminal that reports it, see below |
|         | `tab` / `ctrl+space` | autocomplete (it also opens while you type and after `.`) |
|         | `ctrl+z` / `ctrl+y`, `ctrl+a`, `shift+arrows` | undo/redo, select all, select |
| Sidebar | `enter`, `/`, `s`, `r` | expand, filter, `SELECT *` the table, reload |
| Results | `e`/`enter`, `d` | edit cell, toggle row delete |
|         | `del` / `backspace` | set the highlighted cell to NULL (staged) |
|         | `ctrl+n` (while editing) | set NULL |
|         | `ctrl+s`, `ctrl+z`, `esc esc` | commit (shows the SQL first), undo, discard |
|         | `y` | show the full cell value |

A result can be edited only if every column comes straight from one table and that table's primary key columns are all in the result. Otherwise the footer says why the result is read-only. Edits are sent as literals, so PostgreSQL handles type conversion. Leaving the edit box empty means NULL for types that can't hold an empty string (uuid, numbers, dates, json…). For text columns it means `''`, except that opening a NULL cell and pressing enter without typing leaves it NULL. Every UPDATE or DELETE must affect exactly one row, or the whole batch rolls back.

`ctrl+enter` works in terminals that support the kitty keyboard protocol or xterm's modifyOtherKeys: kitty, Ghostty, WezTerm, foot, Alacritty, iTerm2, xterm and Windows Terminal. macOS Terminal.app sends `ctrl+enter` as plain Enter, so use `f5` or `ctrl+e` there.

Results stop at 1000 rows; use `LIMIT` for big tables. Queries run on one dedicated session, so `SET`, temp tables and manual `BEGIN` carry over from one statement to the next.

## Tests

```sh
make test
docker run --rm -d --name qsql-pg -e POSTGRES_PASSWORD=pw -p 5432:5432 postgres:17
make test-integration
```

## Adding a database

1. Create `internal/db/<name>/` implementing `db.Driver`, `db.Conn` and `db.Dialect` (see `internal/db/driver.go`).
2. Call `db.Register(...)` in its `init`.
3. Blank-import it in `main.go`.

The UI talks only to those interfaces. The connect screen currently picks `postgres`; a driver selector field is the only UI change needed.
