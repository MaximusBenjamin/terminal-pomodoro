# Install and set up tpom (instructions for an AI coding agent)

tpom is a terminal pomodoro / study timer with a public leaderboard, synced through an account. Follow these steps in order. Run commands yourself where marked **You**; stop and hand over where marked **User**.

## Rules

- **Never type, ask for, read, log or store the user's password.** Sign-in prompts for it on the terminal; only the user types it.
- Never create or edit anything under `~/.pomo/` yourself (on Windows `%USERPROFILE%\.pomo\`). tpom writes the sign-in there (`~/.pomo/auth.json`).
- Do not set `TPOM_SUPABASE_URL` or `TPOM_SUPABASE_ANON_KEY`. They point tpom at a development server, not the real one.
- The full-screen `tpom` app needs a real terminal. Do not launch bare `tpom` from your own shell tool; use the subcommands below.

## 1. Check what is already there

**You:** run `tpom --version`. If it prints `tpom version X.Y.Z`, skip to step 3. If it says command not found (or `terminal-pomodoro` exists but `tpom` does not), go to step 2.

Supported: macOS, Linux and Windows (amd64, arm64). On Windows, run the PowerShell commands marked **Windows** below. If the user works in WSL instead, treat it as Linux there (a tpom installed in WSL and one installed in Windows are separate installs, each with its own sign-in).

## 2. Install

**You:** pick the first that applies.

1. Homebrew present (`brew --version` works; also on Linux):
   ```bash
   brew install MaximusBenjamin/tap/tpom
   ```
2. No Homebrew, Go 1.26.1 or newer present (`go version`):
   ```bash
   go install github.com/MaximusBenjamin/terminal-pomodoro@latest
   ```
   This installs a binary named `terminal-pomodoro` into `$(go env GOPATH)/bin` (or `$GOBIN`). Link it as `tpom` in the same folder:
   ```bash
   ln -sf "$(go env GOPATH)/bin/terminal-pomodoro" "$(go env GOPATH)/bin/tpom"
   ```
   If `tpom` is still not found, that folder is not on `PATH`; tell the user to add it to their shell profile (do not edit the profile unasked).
3. Neither present: tell the user to install Homebrew from https://brew.sh (it asks for their password; they do it), or Go from https://go.dev/dl, then repeat this step.

**Windows** (PowerShell), instead of the above: pick the first that applies.

1. Download the release zip and put `tpom.exe` on the user's `PATH`. Use `windows_arm64` instead of `windows_amd64` when `$env:PROCESSOR_ARCHITECTURE` is `ARM64`.
   ```powershell
   $dir = "$env:LOCALAPPDATA\Programs\tpom"
   $url = (Invoke-RestMethod https://api.github.com/repos/MaximusBenjamin/terminal-pomodoro/releases/latest).assets |
     Where-Object name -like '*_windows_amd64.zip' | Select-Object -ExpandProperty browser_download_url
   New-Item -ItemType Directory -Force $dir | Out-Null
   Invoke-WebRequest $url -OutFile "$env:TEMP\tpom.zip"
   Expand-Archive -Force "$env:TEMP\tpom.zip" $dir
   $p = [Environment]::GetEnvironmentVariable('Path', 'User')
   if (";$p;" -notlike "*;$dir;*") { [Environment]::SetEnvironmentVariable('Path', "$p;$dir", 'User') }
   $env:Path += ";$dir"
   ```
   This adds the folder to the user's own `PATH` (no administrator needed). Tell the user you did, and that terminals opened before now need reopening to find `tpom`. If `$url` is empty, the latest release has no Windows build yet: use item 2.
2. Go 1.26.1 or newer present (`go version`):
   ```powershell
   go install github.com/MaximusBenjamin/terminal-pomodoro@latest
   Copy-Item "$(go env GOPATH)\bin\terminal-pomodoro.exe" "$(go env GOPATH)\bin\tpom.exe"
   ```
   It is a copy, not a link, so after each later `go install` repeat the `Copy-Item`. If `tpom` is still not found, `$(go env GOPATH)\bin` is not on `PATH`: tell the user (the Go installer normally adds it).
3. Neither works: tell the user to install Go from https://go.dev/dl (or to use WSL), then repeat this step.

Then run `tpom --version`. It must print a version.

## 3. Sign in or create an account

tpom has one shared service. Setup (step 4, or the first run of the app) asks a new account whether to be on the public board, with yes filled in; on it, anyone on the internet, also without an account, can see their name, hours, subjects and latest sessions. Tell the user this before they create an account. What is stored: https://tpom.maxbakker.com/privacy

**You:** ask the user which applies:

- They already have an account, or
- they want a new account (needs an email address and a password of at least 6 characters), or
- they only want to try it offline (no account): skip steps 3 and 4. Tell the user to run `tpom` in their own terminal and press `o` (Use offline); it asks the goal and subjects itself. Then do step 5 item 1 only.

**User:** runs the command themselves, because the password prompt is hidden and can only be typed by them. In Claude Code they can type `! tpom login` (or `! tpom register`) at the prompt. In other agents, ask them to run it in their own terminal:

```bash
tpom login       # existing account: asks Email, then Password
tpom register    # new account: asks Email, Password, Confirm password
```

On Windows they run the same commands in PowerShell or Windows Terminal.

Wait for them to say it is done. Success prints `Logged in as <email>` or `Account created and logged in as <email>`.

If the user is told to confirm their email (error "Email not confirmed"), they open the link in the email they received, then run `tpom login`. You cannot do this for them.

## 4. First-run setup (name, subjects, goal, time zone, public board)

Only for a **new account** (`tpom register`). If the user signed in to an existing account, it is already set up: skip to step 5. (If unsure, ask the user whether this account has been used before.)

Right after signing in, setup is still needed. `tpom setup`, with its input piped as below, asks five questions as plain prompts. Ask the user these first, then answer them yourself by piping, so you never hold a password:

| Question | What to ask the user | Rules |
|---|---|---|
| Your name | Name shown on the public board if they join it | 1 to 24 characters |
| Subjects | What they study, comma separated, e.g. `maths, biology` | at least one |
| Daily goal in hours | Private to them | 0.25 to 16, e.g. `3` or `2.5` |
| Time zone | Their IANA zone; days start at 4:00 AM there | e.g. `Europe/Amsterdam`; pressing enter keeps the detected one |
| Show me on the public board? | Whether anyone on the internet may see their name, hours, subjects and latest sessions | `yes` or `no`; enter means yes, input that ends before this question means no. **Ask them and pass their answer; never answer for them** |

**You:** run, with the answers substituted (one line per answer, in this order; leave the time zone line empty to keep the detected one; the last line is the user's own answer, `'yes'` or `'no'`):

```bash
printf '%s\n' 'NAME' 'SUBJECT1, SUBJECT2' 'GOAL_HOURS' '' 'YES_OR_NO' | tpom setup
```

**Windows** (PowerShell). The first line makes non-ASCII names (accents, other scripts) arrive intact:

```powershell
$OutputEncoding = [System.Text.UTF8Encoding]::new($false)
'NAME', 'SUBJECT1, SUBJECT2', 'GOAL_HOURS', '', 'YES_OR_NO' | tpom setup
```

Notes: a new account has no subjects, so all five prompts appear in this order. Never send the fifth line empty: that means yes. tpom v0.10.2 and older asks only the first four, ignores the fifth line and leaves a new account off the board; if the user said yes, update tpom first (`brew upgrade tpom` or `tpom update`). It ends with `All set.` If it says `not logged in` (the lines after it are usage text; ignore them), go back to step 3. If it says `Use 1 to 24 characters`, `Enter hours...`, `Use a name like Europe/Amsterdam`, `Not a time zone tpom knows` or `has more than one time zone`, an answer was invalid: fix it and rerun. Pass names via quoting as above; do not interpolate untrusted text into the shell.

The user can also skip this step: running `tpom` once asks the same questions inside the app, except the time zone, which it takes from the computer.

## 5. Verify

**You:**

1. `tpom --version` prints a version.
2. Step 4 ended with `All set.` That call read and wrote the account on the server, so it proves sign-in and sync work. If you skipped step 4 because the account already existed, the user's first `tpom` run below is the check.
3. Confirm the sign-in file exists without printing it: `test -f ~/.pomo/auth.json && echo signed-in` (Windows: `if (Test-Path "$HOME\.pomo\auth.json") { 'signed-in' }`).

**User:** runs `tpom` in their own terminal. They should see the timer and a `Board` tab (switch tabs with `h`/`l`). `space` starts the timer, `q` quits. A session they save appears in the Log tab and on the Board, which confirms sync.

## Troubleshooting

- `tpom: command not found` after `go install`: the Go bin folder is not on `PATH`, or the `terminal-pomodoro` link from step 2 was not made.
- Windows: `tpom : The term 'tpom' is not recognized`: the terminal was opened before `PATH` changed (reopen it), or the install folder is not on `PATH`.
- `go: ... requires go >= 1.26.1`: Go is too old. Prefer Homebrew, or update Go.
- `not logged in: run tpom login (or tpom register)`: step 3 was not completed. The user must run it.
- `Wrong email or password`: the user retries, or creates an account with `tpom register` instead.
- `There is already an account with this email`: they use `tpom login`.
- `Email not confirmed`: they open the confirmation email, then `tpom login`.
- `Could not reach the tpom server` / `dial tcp` / `timeout`: no internet or a firewall. Retry later; the user can use tpom offline meanwhile (`tpom`, then choose "Use offline"). Offline hours move to the account once they sign in later.
- `Too many tries`: wait a minute and retry.
- `reading password: inappropriate ioctl for device` (Windows: `reading password: The handle is invalid.`): `tpom login` was run without a terminal (for example through your shell tool). Ask the user to run it in their own terminal.
- Wrong time zone: rerun `tpom setup`, or change it in Settings (`p` inside the app).
- `Use a password of at least 6 characters` or `does not look right` (email): the user retries with a longer password or a valid address.
- To sign out: `tpom logout`.
