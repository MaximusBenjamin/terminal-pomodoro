# tpom-web

Public pages for [tpom](../). A read-only SvelteKit SPA with three pages (`/`
opens the leaderboard):

- `/<handle>`: the profile of one person who chose to be on the board: what they study right
  now, totals, current and longest streak, average per day and best day, a year
  heatmap, this week per day split by subject, and hours per subject (today,
  this week, all time). Never daily goals, todos, notes or the time zone. Board
  names link here when
  the person has a handle; the page links back to `/board`.
- `/board`: the public leaderboard of everyone who chose to be on the board: who is studying
  now, and the ranking for this week (first), all time or today, 50 rows at a time
  with a search by name. People without time in the period come last, by name. Its JSON is also the
  access point for friends' own widgets (see [Leaderboard JSON](#leaderboard-json-for-widgets)).
- `/privacy`: what tpom stores and who sees it. `npm test` fails while the page
  still has an `OWNER:` marker, so fill those in before deploying.

It reads the stats endpoint (`supabase/functions/stats`), which returns totals
and, of single sessions, only the latest one. Visitors cannot read the database tables directly
(migration `20261216000003_close_public_raw_tables.sql`), so the page polls
every 30 seconds and runs the live clock locally in between.

## Prerequisites (one-time, in Supabase)

1. Apply the migrations and deploy the `stats` function.
2. For the leaderboard: apply `20261221000000_public_leaderboard.sql` and
   `20261221000001_everyone_listed.sql`. Then, in this order: apply
   `20261228000000_board_everyone.sql`, deploy the `board` function, apply
   `20261230000000_listed_and_delete.sql`, deploy this site.
   Listed are only people who chose to be on the board (`v` on the app's
   Settings tab). Each gets a public handle then, made from their display name
   (`maximus`, then `maximus-2` for a second one), and keeps it when they hide.

## Develop

```bash
npm install
npm run dev          # http://localhost:5173/maximus, http://localhost:5173/board
npm run check        # svelte-check; run once first on a fresh checkout (creates .svelte-kit)
npm test             # stats parity, ranking and page tests (vitest)
npm run build        # static build -> ./build
../supabase/tests/run-sql-tests.sh   # leaderboard privacy tests (Docker, throwaway Postgres)
```

## Configuration

Everything has a working default (the project's public URL + anon key). Override
via env (see `.env.example`):

- `VITE_STATS_TZ` — not used by the public page any more: the endpoint uses
  each person's own time zone (`user_settings.timezone`).

## Deploy (Cloudflare Pages)

- Framework preset: **SvelteKit** (or "None").
- Build command: `npm run build`
- Output directory: `build`
- SPA routing is handled by `static/_redirects`.

## URLs

- `/` — opens `/board`
- `/privacy` — what is stored and who sees it
- `/<handle>` — full dashboard (e.g. `/maximus`)
- `/<handle>?obs=1` — transparent background for an OBS browser source
- `/<handle>?widget=now&obs=1` — just the live "working now" card, for overlays
- `/board` — the public leaderboard
- `/board?view=now|today|week|all` — one card only, the first 50 rows (add `&obs=1` for overlays)

No handle can be `board` or `privacy`, which would be hidden by those pages.

## JSON API

A Supabase Edge Function (`supabase/functions/stats`) serves the same data as
CORS-enabled JSON for external connectors, to anyone, without a login, about
people who chose to be on the board (`404` for anyone else):

```
GET https://<project>.supabase.co/functions/v1/stats?handle=maximus
```

It holds the handle, subject names and colours, totals per day and subject,
streaks and leeway days, the running or paused timer (subject, time left or
over, planned length, which app) and `lastSession`: the latest session's subject,
length and the moment it ended. Never daily goals or progress towards them,
todos, notes, older sessions, the time zone or the user id.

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

Only people who chose to be on the board are in it. It shows
their display name, their public handle, hours per day for their last 7 days, all-time hours, their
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
`now - studyingSince` to today, week and all time:
`src/lib/board.ts` (`withLive`, `rank`) has the code. Use `generatedAt` rather
than the device clock when the device clock may be off.

### One ranked page

The `/board` page does not read all of that. It asks for one period:

```
GET .../functions/v1/board?period=week&show=50&find=an
```

`period` is `today`, `week` or `all`; `show` is the number of rows (50 when left
out); `find` is part of a name. Ranked are people with time in the period, by
whole minutes, with running timers counted (at most 16 hours for today); the
others follow without a rank, by name. The database ranks
(`public_board_page()`), from the same function as the app's board.

```jsonc
{
  "generatedAt": "2026-12-17T12:00:00.123456+00:00",
  "period": "week",
  "listed": 214,     // everyone who chose to be on the board
  "ranked": 189,     // those with time in the period
  "top": 2292,       // the leader's minutes
  "matches": 189,    // rows there are: everyone, or all that match `find`
  "rows": [ { "rank": 1, "id": 0, "name": "Ann", "handle": "ann", "minutes": 2292,
              "streak": 23, "studying": true } ],   // rank is null without time
  "studying": 14,    // timers running
  "studyingNow": [ /* the 5 longest running, same shape as above */ ]
}
```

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
