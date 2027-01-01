# tpom - Terminal Pomodoro

A minimalist pomodoro timer for the terminal, built with Go. Lazygit-style TUI with habit tracking, heatmaps, and statistics. Cloud sync via Supabase. Hours studied can be compared on the [public leaderboard](https://tpom.maxbakker.com/board).

![Go](https://img.shields.io/badge/Go-1.26-blue) ![License](https://img.shields.io/badge/License-MIT-green)

<p align="center">
  <img src="assets/demo.gif" alt="Timer, Stats and the leaderboard" width="800">
</p>

<p align="center">
  <img src="assets/stats.png" alt="Stats" width="700">
</p>

## Features

- **Timer** - Countdown with adjustable duration, pause/resume, overtime tracking, "Still studying?" check
- **Todo** - Daily plain-text todo list that resets at the 4 AM day boundary; past days are kept and navigable read-only
- **Habits** - Track time across your own subjects; archiving a habit keeps its hours
- **Board** - People on the public board, ranked by hours this week and all time, with who is studying right now; open their profiles (you always see your own row)
- **Stats** - Three pages: today, all time, streak, a heatmap and the week by subject; hours a week over the past year, with your best day, best week and longest streak under it; and every subject. Overview appears in the fourth week. A running timer counts in; works offline too
- **Log** - View, add, edit, and delete sessions with natural language input
- **Cloud Sync** - Supabase backend with real-time sync across devices
- **iPhone widgets without sideloading** - Home and lock screen widgets via the free Scriptable app ([widgets/scriptable](widgets/scriptable/README.md))
- **Public leaderboard** - The board is also a web page at `/board` that anyone can open, with open JSON for your own widgets ([web](web/README.md#leaderboard-json-for-widgets)); you can [stay off it](#the-board)
- **Dark theme** - Tokyo Night inspired color palette

## Install

Using an AI coding agent (Claude Code, Codex, Cursor, ...)? Paste this repo's link and say "install this": it follows [llms-install.md](llms-install.md).

### Homebrew (recommended)

```bash
brew install MaximusBenjamin/tap/tpom
```

### Windows

Download `tpom_<version>_windows_amd64.zip` (`windows_arm64` on an ARM PC) from [Releases](https://github.com/MaximusBenjamin/terminal-pomodoro/releases/latest), then in PowerShell put `tpom.exe` in a folder on your `PATH`:

```powershell
$dir = "$env:LOCALAPPDATA\Programs\tpom"
New-Item -ItemType Directory -Force $dir | Out-Null
Expand-Archive -Force "$HOME\Downloads\tpom_*_windows_amd64.zip" $dir
$p = [Environment]::GetEnvironmentVariable('Path', 'User')
if (";$p;" -notlike "*;$dir;*") { [Environment]::SetEnvironmentVariable('Path', "$p;$dir", 'User') }
```

Open a new terminal and run `tpom`. Windows Terminal (the default on Windows 11) shows it best. With Go installed, `go install` below works too: it installs `terminal-pomodoro.exe`, so copy it to `tpom.exe` in the same folder (`Copy-Item "$(go env GOPATH)\bin\terminal-pomodoro.exe" "$(go env GOPATH)\bin\tpom.exe"`, again after each update). WSL works as well, the same as Linux.

### Updating

Once a day tpom checks GitHub in the background for a newer release and, if there is one, shows `tpom vX.Y.Z available - run: ...` under the tabs. Homebrew installs update with `brew upgrade tpom`; any other install (the Windows zip, a downloaded binary) with `tpom update`, which downloads the release, verifies its checksum and replaces `tpom.exe`/`tpom` in place. Set `TPOM_NO_UPDATE_CHECK=1` to turn the check off.

### From source

```bash
go install github.com/MaximusBenjamin/terminal-pomodoro@latest
```

This installs `terminal-pomodoro`. On macOS and Linux, link it as `tpom`:

```bash
ln -sf "$(go env GOPATH)/bin/terminal-pomodoro" "$(go env GOPATH)/bin/tpom"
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

The first time, tpom asks whether to sign in, create an account or use it offline, then sets you up: your name (shown on the public board if you join it), your subjects, a daily goal and, last, whether to show you on the public board: yes, unless you answer no. Your time zone (days start at 4 AM there) is taken from your computer; setup asks for it only when the computer cannot tell (and `tpom setup` also when its input is piped). Change these later on the Settings tab or with `tpom setup`. Where you type a time zone, a city (`london`), a country with one time zone (`uk`), an offset (`GMT+1`, which has no summer time) or `auto` for your computer's all work. `tpom login` and `tpom register` do the same from the command line.

**Offline** keeps your subjects, sessions, todos and settings in `~/.pomo/offline.json` on this computer; everything but the Board works. To sign in later, press `s` on the Board or Settings tab. What you studied offline then moves to your account (the file is kept as `offline-uploaded-<date>.json`).

### The board

Setup asks whether to show you on the public **Board**, with yes filled in: pressing enter puts you on it, `n` keeps you off. Accounts made before tpom asked are on it already. To change your answer, press `v` on the Settings tab. Hiding works at once; a web page that is already open can show old data for up to a minute.

While you are on the board, anyone, without an account, can see:

- on the leaderboard (`/board`): your name, hours today, this week and all time, hours per day for your last 7 days, your streak, and whether a timer is running and since when
- on your page (`/<handle>`, made from your name) and its JSON: totals, hours per day over the past year, hours per subject by name, streak and leeway days, the running or paused timer with its subject, and your latest session (subject, length and when it ended)

People signed in to tpom can also open your **profile** in the app: when you joined, hours per day since your first day, hours per subject (this week and all time) and when you last studied it, streak and longest streak, and what you are studying right now. The server also sends the app your hours per hour of the day and your last ten sessions, which it does not show.

While you are not on the board, visitors and other users see none of this; you still see your own row and profile. Your daily goal, todos and email are never shown to others. Offline use is never listed. What tpom stores and where is on the [privacy page](https://tpom.maxbakker.com/privacy).

### Your account

- **Sign out:** press `o` in Settings, or run `tpom logout`.
- **New password:** press `n` in Settings (at least 6 characters). Your other computers then have to sign in again.
- **Forgot your password:** press `ctrl+f` on the sign-in screen, or run `tpom reset-password`. tpom mails you a code, valid for 15 minutes, and you choose a new password. If no mail can be sent, write to the address on the [privacy page](https://tpom.maxbakker.com/privacy) from your account's address.
- **Delete your account:** press `x` in Settings and type your email address. Your account, sessions, subjects, todos and settings are removed for good; you can [export them](#your-data) first. Exports and some other files on your computers stay.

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
| `j` / `k` | Cycle habit |
| `+` / `-` | Adjust time by 5 min |

#### "Still studying?"

A session lasts at most 2 hours: then the timer stops and asks whether to save it. On macOS and Windows tpom asks "Still studying?" after 15 minutes without keyboard or mouse input. Press `y` to answer. After 10 minutes without an answer it pauses, and the time since your last answer is only counted if you confirm it (`y`), not if you press `n`.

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
| `j` / `k` (`↓` / `↑`) | Scroll, then on to the next / previous page |
| `Ctrl+d` / `Ctrl+u` | The same, half a window at a time |
| `gg` / `G` | First / last page |
| `1` - `3` | Open a page |
| `Tab` / `Shift+Tab` | Next / previous page |
| `←` / `→` | Previous / next week (Today) |
| `0` | Back to this week |

Studied time is written in hours with one decimal, here and everywhere in the app: `1.1h` is 1 hour and 6 minutes, and `<0.1h` is less than 3 minutes. The running clock, times of day and what you type stay as they are.

Where there is room the large numbers use slanted characters. Terminals not known to draw them, and tmux, screen and Zellij, get half blocks; `TPOM_DIGITS=smooth` or `blocks` picks one yourself.

### Board

| Key | Action |
|-----|--------|
| `↑` / `↓` (`k` / `j`) | Choose a person (the line under the board sums them up) |
| `Enter` | Open their profile |
| `p` | Open your own profile |
| `←` / `→` | This week / all time |
| `r` | Refresh (it also refreshes every 20 seconds) |

A green dot marks who is studying now. Bars compare each person with the leader.

A profile is the same pages as Stats, with the same keys, and your own row opens your own Stats. `Esc` goes back, `[` / `]` open the previous / next person, `p` opens yours. Beside or above the pages are their name, when they joined and a running or paused timer. Days are in their own time zone. Their hours per day are not known by subject, so for others the bars and the curve have one colour.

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

A session is at most 2 hours, and two sessions cannot overlap. Without a start time, tpom uses the last free time before now (or before noon on another day).

## Migrating from Local SQLite

If you previously used tpom with local-only storage, you can migrate your data:

```bash
tpom migrate
```

This uploads your local sessions and habits to the cloud. Safe to run multiple times (skips duplicates).

## Your data

You can take everything tpom holds about you and leave whenever you want: press `e` in Settings, or run

```bash
tpom export            # or: tpom export <folder>
```

This makes a new folder `tpom-export-<date>` in your home folder (or in the folder you name) and never writes over an earlier one. It holds:

- `sessions.csv`: every session with its subject, start and end, length, planned length, overtime and whether it was completed. Times are in your time zone; the UTC offset is next to them.
- `subjects.csv` (archived ones too) and `todos.csv` (every day).
- `tpom-data.json`: everything, exactly as it is stored: also your settings, profile, groups, live status, email, and what is only on this computer, such as sessions still waiting to be sent and timer runs not yet saved.

The CSV files open in Excel with a double click. In them a text that begins with `=`, `+`, `-` or `@` gets a `'` in front, so that Excel does not run it as a formula. If a file on this computer is damaged, the rest is still exported: the damaged file is put in the folder as it is, and tpom names it. Your password and sign-in are never in an export. Signed in, it needs an internet connection; used offline, it exports what is on this computer.

## Data

All data is synced via Supabase. Local auth credentials are stored at `~/.pomo/auth.json`; when used offline, data is in `~/.pomo/offline.json`. On Windows `~` is your user folder (`%USERPROFILE%`, e.g. `C:\Users\you\.pomo`).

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
