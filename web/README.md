# tpom-web

Public, live stats dashboard for [tpom](../). A read-only SvelteKit SPA that
reads opt-in public data from Supabase (anon key, RLS-gated) and updates in
real time — totals, a year heatmap, current streak, per-habit week, and a live
"working right now" card driven by the `live_state` table.

## Prerequisites (one-time, in Supabase)

1. Apply the migrations `20260618000000_add_live_state.sql` and
   `20260618000001_public_sharing.sql`.
2. Enable **Realtime authorization** for the project (so anon realtime events
   are filtered by RLS) — Dashboard → Realtime settings.
3. Make your row public:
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

- `VITE_STATS_TZ` — fixed IANA timezone for the 4 AM / Monday day boundary, so
  the public numbers match your apps regardless of the viewer's location.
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
