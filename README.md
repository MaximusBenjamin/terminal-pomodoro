# tpom - Terminal Pomodoro

A minimalist pomodoro timer for the terminal, built with Go. Lazygit-style TUI with habit tracking, heatmaps, and statistics. Cloud sync via Supabase with an iOS companion app.

![Go](https://img.shields.io/badge/Go-1.26-blue) ![License](https://img.shields.io/badge/License-MIT-green)

<p align="center">
  <img src="assets/timer.png" alt="Timer" width="700">
</p>

<p align="center">
  <img src="assets/stats.png" alt="Stats" width="700">
</p>

## Features

- **Timer** - Countdown with adjustable duration, pause/resume, overtime tracking, "Still studying?" check
- **Todo** - Daily plain-text todo list that resets at the 4 AM day boundary; past days are kept and navigable read-only
- **Habits** - Track time across your own subjects; archiving a habit keeps its hours
- **Board** - Your friends group ranked by hours this week or today, with who is studying right now; create or join a group from the tab
- **Stats** - Year-long heatmap, weekly per-category bar chart, today/week/all-time totals
- **Log** - View, add, edit, and delete sessions with natural language input
- **Cloud Sync** - Supabase backend with real-time sync across devices
- **iOS App** - Companion app with WidgetKit widgets for home screen
- **iPhone widgets without sideloading** - Home and lock screen widgets via the free Scriptable app ([widgets/scriptable](widgets/scriptable/README.md))
- **Dark theme** - Tokyo Night inspired color palette

## Install

### Homebrew (recommended)

```bash
brew install MaximusBenjamin/tap/tpom
```

### From source

```bash
go install github.com/MaximusBenjamin/terminal-pomodoro@latest
```

### Clone and build

```bash
git clone https://github.com/MaximusBenjamin/terminal-pomodoro.git
cd terminal-pomodoro
go build -o tpom .
```

## Getting Started

```bash
tpom
```

The first time, tpom asks whether to sign in, create an account or use it offline, then sets you up: your name (as friends see it), your subjects, a daily goal and your time zone (days start at 4 AM there). Run `tpom setup` to change them later. `tpom login` and `tpom register` do the same from the command line.

**Offline** keeps your subjects, sessions, todos and settings in `~/.pomo/offline.json` on this computer; everything but friends groups works. To sign in later, press `s` on the Board or Settings tab. What you studied offline then moves to your account (the file is kept as `offline-uploaded-<date>.json`).

### Friends

```bash
tpom group create "Study club"   # prints a join code to send to friends
tpom group join ab12-cd34-ef56   # join with a code
tpom group                       # your groups and their codes
tpom group share --public        # appear on the group's public board, if any
tpom group publish club          # creator: publish the board for anyone (off: members only)
tpom group leave
```

The **Board** tab shows the group in the app, and can create or join one too (`c`, `j`).

Members see each other's hours per day and whether someone is studying right now, never individual sessions or subject names. Hide "studying now" from a group with `s` on the Board tab, or `tpom group share --live=false`.

To sign out:

```bash
tpom logout
```

## Usage

### Navigation

| Key | Action |
|-----|--------|
| `h` / `l` | Switch tabs (left/right) |
| `q` | Quit (asks first while a timer runs) |

### Timer

| Key | Action |
|-----|--------|
| `space` | Start / pause |
| `s` | Stop (prompts save/discard) |
| `r` | Reset (prompts save/discard) |
| `j` / `k` | Cycle habit |
| `+` / `-` | Adjust time by 5 min |

#### "Still studying?"

The timer asks every 2 hours of timer time; running past the planned time does not trigger an extra question. Press `y` to answer. After 10 minutes without an answer it pauses, and the time since your last answer is only counted if you confirm it (`y`), not if you press `n`. On macOS it also asks sooner after 15 minutes without keyboard or mouse input.

If you stop late, you can save all the time, only the planned time (`p`), or type the real time (`e`).

If a session cannot be saved because you are offline, tpom keeps it in `~/.pomo/` and saves it when the connection is back.

### Streak

A day counts when you studied at all, or reached the minimum you set in Settings (`[` / `]`). Only habits checked under "Counts toward streak" add to that minimum. Leeway days (Settings, `-` / `+`) let you miss days without breaking the streak, but they do not add to it.

### Todo

| Key | Action |
|-----|--------|
| `j` / `k` | Navigate |
| `a` | Add todo |
| `space` | Toggle done |
| `e` | Edit todo |
| `d` | Delete todo (asks to confirm) |
| `←` / `→` | Previous / next day |
| `0` | Today |

Past days are read-only.

### Stats

| Key | Action |
|-----|--------|
| `j` / `k` | Scroll |
| `←` / `→` | Previous / next week |
| `0` | This week |

### Board

| Key | Action |
|-----|--------|
| `←` / `→` | Rank by this week / today |
| `g` | Next group (when you are in several) |
| `c` | Create a group |
| `j` | Join a group with its code |
| `s` | Show or hide, for this group, when you are studying now |
| `x` | Leave the group (asks first) |
| `r` | Refresh (it also refreshes every 20 seconds) |

A green dot marks who is studying now, with how long their timer has run. Bars compare each person with the leader. In a wide window, `M T W T F S S` shows each day of the week against the person's daily goal (a full green block: goal met). Under the table, a line says what the group sees of you.

### Habits

| Key | Action |
|-----|--------|
| `j` / `k` | Navigate |
| `enter` | Select habit |
| `a` | Add habit |
| `d` | Archive habit (its hours stay) |

### Log

| Key | Action |
|-----|--------|
| `j` / `k` | Navigate |
| `a` | Add session (natural language) |
| `e` | Edit session (keeps its date and start time) |
| `d` | Delete session |

## Adding Sessions Manually

The log tab accepts natural language input:

```
30m math
2h programming
1h30m math
1.5h finance
1pm to 2pm programming
1:30pm - 2:30pm math yesterday
from 9am to 11am programming monday
45 minutes finance 25 march
30m math 01/04/2026
```

Habit names support prefix matching: `math` -> `mathematics`, `prog` -> `programming`.

## Migrating from Local SQLite

If you previously used tpom with local-only storage, you can migrate your data:

```bash
tpom migrate
```

This uploads your local sessions and habits to the cloud. Safe to run multiple times (skips duplicates).

## Data

All data is synced via Supabase. Local auth credentials are stored at `~/.pomo/auth.json`; when used offline, data is in `~/.pomo/offline.json`.

### Developing against a local Supabase

To try changes without touching real accounts, run the migrations in a local stack and point tpom at it:

```bash
supabase start
export TPOM_SUPABASE_URL=http://127.0.0.1:54321
export TPOM_SUPABASE_ANON_KEY=<anon key from `supabase status`>
tpom register
```

With these set, tpom keeps its sign-in, offline sessions and settings in `~/.pomo/backends/<host>/`, apart from your real `~/.pomo/auth.json`.

## License

MIT
