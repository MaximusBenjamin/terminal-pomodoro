# tpom-web

Public pages for [tpom](../). A read-only SvelteKit SPA with two pages:

- `/<handle>`: one person's opt-in (`is_public`) profile: what they study right
  now, totals, current and longest streak, daily-goal progress, average per day
  and best day, a year heatmap, this week per day split by subject, and hours
  per subject (today, this week, all time). Only subject names and totals; never
  todos, notes, sessions, their times or time zone. Board names link here when
  the person has a handle; the page links back to `/board`.
- `/board`: the public leaderboard of everyone who opted in: who is studying
  now, and rankings for today, this week and all time. Its JSON is also the
  access point for friends' own widgets (see [Leaderboard JSON](#leaderboard-json-for-widgets)).

It reads the stats endpoint (`supabase/functions/stats`), which returns only
totals, never raw sessions. Visitors cannot read the database tables directly
(migration `20261216000003_close_public_raw_tables.sql`), so the page polls
every 30 seconds and runs the live clock locally in between.

## Prerequisites (one-time, in Supabase)

1. Apply the migrations and deploy the `stats` function.
2. Make your row public:
   ```sql
   update user_settings
   set is_public = true, public_handle = 'maximus'
   where user_id = auth.uid();
   ```

3. For the leaderboard: apply `20261221000000_public_leaderboard.sql`, deploy
   the `board` function, and each person who wants to be listed turns it on
   for their own row (off by default; there is no app or terminal toggle yet):
   ```sql
   update user_settings set on_public_board = true where user_id = auth.uid();
   ```

## Develop

```bash
npm install
npm run dev          # http://localhost:5173/maximus, http://localhost:5173/board
npm run check        # svelte-check; run once first on a fresh checkout (creates .svelte-kit)
npm test             # stats parity and leaderboard ranking tests (vitest)
npm run build        # static build -> ./build
../supabase/tests/run-sql-tests.sh   # leaderboard privacy tests (Docker, throwaway Postgres)
```

## Configuration

Everything has a working default (the project's public URL + anon key). Override
via env (see `.env.example`):

- `VITE_STATS_TZ` — not used by the public page any more: the endpoint uses
  each person's own time zone (`user_settings.timezone`).
- `VITE_DEFAULT_HANDLE` — handle the root path `/` redirects to.

## Deploy (Cloudflare Pages)

- Framework preset: **SvelteKit** (or "None").
- Build command: `npm run build`
- Output directory: `build`
- SPA routing is handled by `static/_redirects`.

## URLs

- `/<handle>` — full dashboard (e.g. `/maximus`)
- `/<handle>?obs=1` — transparent background for an OBS browser source
- `/<handle>?widget=now&obs=1` — just the live "working now" card, for overlays
- `/board` — the public leaderboard
- `/board?view=now|today|week|all` — one card only (add `&obs=1` for overlays)

A public handle named `board` would be hidden by the leaderboard page.

## JSON API

A Supabase Edge Function (`supabase/functions/stats`) serves the same data as
CORS-enabled JSON for external connectors:

```
GET https://<project>.supabase.co/functions/v1/stats?handle=maximus
```

## Leaderboard JSON for widgets

The leaderboard page and any widget read the same endpoint, which reads the
database at request time: there is no hop through the website.

```
GET https://dqnvsgtksqhbrmqchlds.supabase.co/functions/v1/board
```

- No key and no login: a plain GET. CORS is open (`Access-Control-Allow-Origin: *`),
  so a page on any site can call it from the browser.
- Replies may be cached for 5 seconds (`Cache-Control: public, max-age=5`).
  Polling more often than that gains nothing; every 30 to 60 seconds is plenty
  for a page, and a phone widget refreshes when iOS lets it anyway.
- `503` with `{"error": "read failed"}` when the database could not be read:
  keep showing what you had.

Only people who turned on `on_public_board` are ever in it. Of them it shows
their display name, their public handle (only if they also have a public
`/<handle>` page), hours per day for their last 7 days, all-time hours, their
current streak, and since when their running timer runs. Never sessions,
subject names, todos, time zones or user ids.

```jsonc
{
  "generatedAt": "2026-12-17T12:00:00.000Z",   // server time of this reply
  "people": [
    {
      "id": 0,                  // place in this list; joins rankings to people (names may repeat)
      "name": "Maximus",        // display name
      "handle": "maximus",      // public /<handle> page, or null
      "todayKey": "2026-12-17", // their own day: 4:00 day start in their time zone
      "today": 3.25,            // hours today, finished sessions
      "week": 12.35,            // hours Monday to today, finished sessions
      "allTime": 412.5,         // hours ever, finished sessions
      "streak": 23,             // current streak in days
      "studyingSince": "2026-12-17T11:12:00.000Z", // running timer started (pauses taken out), or null
      "days": { "2026-12-17": 3.25, "2026-12-16": 5.1 } // last 7 days, only days with time
    }
  ],
  "rankings": {                 // most hours first; equal hours share a rank (1, 2, 2, 4)
    "today":   [ { "rank": 1, "id": 0, "name": "Maximus", "handle": "maximus", "hours": 3.25 } ],
    "week":    [ /* same shape */ ],
    "allTime": [ /* same shape */ ]
  },
  "studyingNow": [              // running timers, longest-running first
    { "id": 0, "name": "Maximus", "handle": "maximus", "since": "2026-12-17T11:12:00.000Z" }
  ]
}
```

Hours and rankings count finished sessions; a session is saved the moment it
ends. A running timer is in `studyingSince` instead (cleared on pause or stop,
and after 3 minutes without a heartbeat from the app). To show it live, add
`now - studyingSince` to today, week and all time, as the `/board` page does:
`src/lib/board.ts` (`withLive`, `rank`) has the code. Use `generatedAt` rather
than the device clock when the device clock may be off.

A minimal widget, e.g. for Scriptable on iPhone:

```js
const r = await new Request('https://dqnvsgtksqhbrmqchlds.supabase.co/functions/v1/board').loadJSON();
const w = new ListWidget();
for (const e of r.rankings.today.slice(0, 5)) w.addText(`${e.rank}. ${e.name}  ${e.hours.toFixed(1)}h`);
Script.setWidget(w);
```

### How fast a finished session shows up

- The endpoint has it on the next request: the session row is written when
  the session ends, and the endpoint reads the database directly (at most
  5 s of cache).
- The `/board` page polls every 30 s and re-reads when you switch back to the
  tab, so a finished session appears within about 30 s (15 s on average).
  "Studying now" and the running clocks change at the same poll; between
  polls the clocks tick on the page.
- A phone widget shows it at its next refresh, and iOS decides when that is:
  WidgetKit and Scriptable widgets usually refresh every 15 minutes or more,
  whatever the widget asks for. That limit is the phone's, not the endpoint's.
