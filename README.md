# log_monitor

A terminal-based log monitoring tool that lets you watch multiple remote log files over SSH — all in one screen, in real time.

Built with [Bubble Tea](https://github.com/charmbracelet/bubbletea) and [Lip Gloss](https://github.com/charmbracelet/lipgloss). Zero runtime dependencies beyond a working SSH setup.

---

## Features

- **Multi-server, multi-log** — monitor logs from different servers simultaneously
- **Stacked or column layout** — optimised for wide/ultrawide screens or tall terminals
- **Resizable panes** — keyboard (`+`/`-`) or mouse drag on the border between panes
- **Independent scrolling per pane** — mouse wheel or keyboard, each pane keeps its own position
- **Mouse mode toggle** — switch between scroll mode (app handles mouse) and select mode (terminal handles mouse for copy/paste)
- **Auto-reconnect** — if an SSH session drops it reconnects automatically with exponential backoff
- **ssh-agent aware** — uses your existing agent; falls back to prompting for the key passphrase once before opening the UI
- **Zero config repetition** — define a server once, reference it from multiple log entries
- **Persistent layout** — open and everything connects automatically, no manual steps

---

## Installation

**Requirements**: Go 1.21+

```sh
git clone https://github.com/youruser/log_monitor
cd log_monitor
go build -o log_monitor .
```

Or install directly:

```sh
go install github.com/youruser/log_monitor@latest
```

---

## Configuration

Copy the example config and edit it:

```sh
cp config.example.yaml config.yaml
```

The app looks for `config.yaml` in the current directory, then falls back to `~/.config/log_monitor/config.yaml`.

### Example `config.yaml`

```yaml
servers:
  prod-web:
    host: 192.168.1.10
    port: 22
    user: deploy
    key: ~/.ssh/id_ed25519

  prod-db:
    host: db.example.com
    user: ubuntu
    key: ~/.ssh/id_rsa

logs:
  - label: nginx access
    server: prod-web
    path: /var/log/nginx/access.log
    color: "#7FBBFF"

  - label: nginx error
    server: prod-web
    path: /var/log/nginx/error.log
    color: "#FF7F7F"

  - label: app
    server: prod-web
    path: /var/log/app/app.log
    color: "#A0FFA0"

  - label: postgres
    server: prod-db
    path: /var/log/postgresql/postgresql.log
    color: "#FFD27F"

# Layout: rows (stacked, full width), columns (side by side), grid (balanced NxN)
layout: rows

# Maximum lines kept in memory per pane
buffer_lines: 2000
```

### Config reference

| Field | Description |
|---|---|
| `servers.<name>.host` | Hostname or IP |
| `servers.<name>.port` | SSH port (default: 22) |
| `servers.<name>.user` | SSH username |
| `servers.<name>.key` | Path to private key (`~` is expanded) |
| `logs[].label` | Title shown in the pane header |
| `logs[].server` | Must match a key under `servers:` |
| `logs[].path` | Absolute path to the log file on the remote server |
| `logs[].color` | Hex color for the pane label (e.g. `"#FF7F7F"`) |
| `layout` | `rows`, `columns`, or `grid` |
| `buffer_lines` | Lines kept in memory per pane (default: 2000) |

---

## SSH Authentication

The app resolves auth in this order:

1. **ssh-agent** — if `SSH_AUTH_SOCK` is set and the agent already has your key loaded, no prompt is shown at all. On macOS, keys added with `ssh-add --apple-use-keychain` are available automatically after login.
2. **ssh-add** — if the agent is running but doesn't have the key, the app runs `ssh-add <keypath>` for you before opening the UI. You enter the passphrase once, it stays in the agent for the session.
3. **In-memory** — if no agent is available, the key is decrypted and held in memory for the duration of the session.

Either way, the passphrase prompt (if any) happens **before** the TUI opens, in your normal terminal.

---

## Usage

```sh
./log_monitor                 # uses ./config.yaml
./log_monitor -c /path/to/config.yaml
```

---

## Keyboard shortcuts

| Key | Action |
|---|---|
| `Tab` / `↓` / `j` | Focus next pane |
| `Shift+Tab` / `↑` / `k` | Focus previous pane |
| `PgUp` / `Ctrl+U` | Scroll up (half page / full page) |
| `PgDn` / `Ctrl+D` | Scroll down |
| `G` / `End` | Jump to live tail (bottom) |
| `g` | Jump to top of buffer |
| `+` / `=` | Grow focused pane |
| `-` | Shrink focused pane |
| `r` | Reset all panes to equal size |
| `m` | Toggle mouse mode (scroll ↔ text select) |
| `q` / `Ctrl+C` | Quit |

---

## Mouse

By default the app is in **scroll mode** (green tag in the status bar):

- **Wheel** over a pane → scrolls that pane
- **Click** on a pane → focuses it
- **Drag the border** between two panes → resizes them (border turns yellow while dragging)

Press `m` to switch to **select mode** (yellow tag): the terminal takes back control of the mouse so you can click-and-drag to copy text normally. Press `m` again to return to scroll mode.

---

## Layouts

| Value | Description |
|---|---|
| `rows` | One pane per row, stacked vertically — best for a tall or full-width terminal |
| `columns` | One pane per column, side by side — best for ultrawide screens |
| `grid` | Balanced grid (approx. √N × √N) |

---

## Auto-reconnect

If an SSH session drops, the affected pane shows a red `[disconnected: …]` line and automatically tries to reconnect with exponential backoff (1 s → 2 s → 4 s … up to 30 s). Once reconnected, `tail -F` resumes from where it left off.

---

## Security note

Host key verification is currently disabled (`InsecureIgnoreHostKey`). If you need it, replace the callback in `internal/sshconn/tail.go` with:

```go
callback, err := knownhosts.New(filepath.Join(os.Getenv("HOME"), ".ssh", "known_hosts"))
```

---

## License

MIT
