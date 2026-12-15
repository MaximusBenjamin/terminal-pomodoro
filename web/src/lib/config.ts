// Runtime config. Defaults are the project's *public* values (the anon key is
// already public in the apps and only grants RLS-scoped reads), so the site
// builds and runs without an .env. Override any of these via VITE_* env vars.
//
// VITE_STATS_TZ is the fixed IANA timezone used for the 4 AM / Monday boundary
// so the public numbers match the owner's apps regardless of the viewer.

export const SUPABASE_URL =
	import.meta.env.VITE_SUPABASE_URL ?? 'https://dqnvsgtksqhbrmqchlds.supabase.co';

export const SUPABASE_ANON_KEY =
	import.meta.env.VITE_SUPABASE_ANON_KEY ??
	'eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.eyJpc3MiOiJzdXBhYmFzZSIsInJlZiI6ImRxbnZzZ3Rrc3FoYnJtcWNobGRzIiwicm9sZSI6ImFub24iLCJpYXQiOjE3NzUxNjQxNDMsImV4cCI6MjA5MDc0MDE0M30.ew7OMJlZQDdpi1d7Mfe6s7kcA6wuNtAIZxFGNdVBxjw';

export const STATS_TZ = import.meta.env.VITE_STATS_TZ ?? 'Europe/Amsterdam';

export const DEFAULT_HANDLE = import.meta.env.VITE_DEFAULT_HANDLE ?? 'maximus';
