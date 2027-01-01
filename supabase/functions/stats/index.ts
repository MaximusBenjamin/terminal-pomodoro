// Public stats JSON API for external connectors.
//
//   GET /functions/v1/stats?handle=<public_handle>  ->  CORS-enabled JSON
//
// The reply is built in ../_shared/profile.ts (tested there, including the
// privacy rules: subject names, totals and the latest session; no daily goal).
//
// Resolves the handle to a user_id via the user_id_for_handle RPC (which only
// returns people who chose to be on the board), then reads that user's data with the service role and
// computes the same stats the website shows. Requires verify_jwt = false (see
// supabase/config.toml) so plain unauthenticated GETs work.

import { createClient } from 'npm:@supabase/supabase-js@2';
import { readAll } from '../_shared/board.ts';
import { handleStats } from '../_shared/profile.ts';
import type { PublicHabit, PublicSession, PublicLiveState } from '../_shared/stats.ts';

// Fallback only: each person's own time zone (user_settings.timezone) is used.
const DEFAULT_TZ = Deno.env.get('STATS_TZ') ?? 'Europe/Amsterdam';

const admin = createClient(
	Deno.env.get('SUPABASE_URL')!,
	Deno.env.get('SUPABASE_SERVICE_ROLE_KEY')!,
	{ auth: { persistSession: false } }
);

const cors: Record<string, string> = {
	'Access-Control-Allow-Origin': '*',
	'Access-Control-Allow-Methods': 'GET, OPTIONS',
	'Access-Control-Allow-Headers': 'authorization, apikey, content-type'
};

Deno.serve((req) =>
	handleStats(
		req,
		{
			async userIdForHandle(handle) {
				const { data, error } = await admin.rpc('user_id_for_handle', { handle });
				if (error) throw error;
				return (data as string | null) ?? null;
			},
			async read(uid) {
				const [habitsR, sessions, liveR, settingsR] = await Promise.all([
					admin.from('habits').select('id, name, color, counts_for_streak').eq('user_id', uid).eq('archived', false),
					readAll(async (from, to) => {
						const { data, error } = await admin
							.from('sessions')
							.select('habit_id, actual_seconds, overtime_seconds, completed, start_time')
							.eq('user_id', uid)
							.order('start_time')
							.order('id')
							.range(from, to);
						if (error) throw error;
						return data as PublicSession[];
					}),
					admin.from('live_state').select('active, state, habit_id, planned_minutes, started_at, elapsed_base_seconds, source, updated_at').eq('user_id', uid).maybeSingle(),
					admin
						.from('user_settings')
						.select('leeway_days_per_week, streak_min_minutes, timezone')
						.eq('user_id', uid)
						.maybeSingle()
				]);
				if (habitsR.error || liveR.error || settingsR.error) throw new Error('read failed');
				return {
					habits: (habitsR.data ?? []) as PublicHabit[],
					sessions,
					live: (liveR.data ?? null) as PublicLiveState | null,
					leeway: (settingsR.data?.leeway_days_per_week ?? 0) as number,
					streakMin: (settingsR.data?.streak_min_minutes ?? 0) as number,
					tz: (settingsR.data?.timezone ?? DEFAULT_TZ) as string
				};
			},
			now: () => new Date()
		},
		cors
	)
);
