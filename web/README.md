# tpom-web

Public stats page for [tpom](../). A read-only SvelteKit SPA that shows one
person's opt-in public stats: totals, a year heatmap, current streak,
per-habit week, and a "working right now" card.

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

## Develop

```bash
npm install
npm run dev          # http://localhost:5173/maximus
npm test             # stats parity tests (vitest)
npm run build        # static build -> ./build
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

## JSON API

A Supabase Edge Function (`supabase/functions/stats`) serves the same data as
CORS-enabled JSON for external connectors:

```
GET https://<project>.supabase.co/functions/v1/stats?handle=maximus
```
