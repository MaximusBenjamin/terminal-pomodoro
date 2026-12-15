// Public stats JSON API for external connectors.
//
//   GET /functions/v1/stats?handle=<public_handle>  ->  CORS-enabled JSON
//
// Resolves the handle to a user_id via the user_id_for_handle RPC (which only
// returns public users), then reads that user's data with the service role and
// computes the same stats the website shows. Requires verify_jwt = false (see
// supabase/config.toml) so plain unauthenticated GETs work.

import { createClient } from 'npm:@supabase/supabase-js@2';
import {
	todayHours,
	weekHours,
	allTimeHours,
	dailyHoursForYear,
	weekByHabit,
	calculateStreak,
	deriveLive,
	type PublicHabit,
	type PublicSession,
	type PublicLiveState
} from '../_shared/stats.ts';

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

const round = (n: number) => Math.round(n * 100) / 100;

function json(obj: unknown, status = 200, extra: Record<string, string> = {}) {
	return new Response(JSON.stringify(obj), {
		status,
		headers: { 'Content-Type': 'application/json', ...cors, ...extra }
	});
}

Deno.serve(async (req) => {
	if (req.method === 'OPTIONS') return new Response('ok', { headers: cors });

	const url = new URL(req.url);
	const handle = url.searchParams.get('handle');
	if (!handle) return json({ error: 'missing handle' }, 400);

	const { data: uid, error: rpcErr } = await admin.rpc('user_id_for_handle', { handle });
	if (rpcErr) return json({ error: 'lookup failed' }, 500);
	if (!uid) return json({ error: 'not found' }, 404);

	const [habitsR, sessionsR, liveR, settingsR] = await Promise.all([
		admin.from('habits').select('id, name, color, counts_for_streak').eq('user_id', uid).eq('archived', false),
		admin.from('sessions').select('habit_id, actual_seconds, overtime_seconds, completed, start_time').eq('user_id', uid),
		admin.from('live_state').select('active, state, habit_id, planned_minutes, started_at, elapsed_base_seconds, source, updated_at').eq('user_id', uid).maybeSingle(),
		admin
			.from('user_settings')
			.select('leeway_days_per_week, streak_min_minutes, timezone')
			.eq('user_id', uid)
			.maybeSingle()
	]);
	// A failed read must not be served as real zeros (and cached).
	if (habitsR.error || sessionsR.error || liveR.error || settingsR.error) {
		return json({ error: 'read failed' }, 503, { 'Cache-Control': 'no-store' });
	}

	const habits = (habitsR.data ?? []) as PublicHabit[];
	const sessions = (sessionsR.data ?? []) as PublicSession[];
	const live = (liveR.data ?? null) as PublicLiveState | null;
	const leeway = (settingsR.data?.leeway_days_per_week ?? 0) as number;
	const streakMin = (settingsR.data?.streak_min_minutes ?? 0) as number;
	const STATS_TZ = (settingsR.data?.timezone ?? DEFAULT_TZ) as string;
	const now = new Date();

	const d = deriveLive(live, now);
	const habitsById = new Map(habits.map((h) => [h.id, h]));
	const liveHabit = d && d.habitId != null ? habitsById.get(d.habitId) : null;
	const streak = calculateStreak(sessions, habits, leeway, STATS_TZ, now, streakMin);

	// Most recent session, so a consumer can render "last studied ..." when
	// nothing is running. Reported as the moment the session ENDED (start +
	// actual_seconds) rather than when it began: "last studied at 16:30" should
	// mean you stopped at 16:30, not that you started a two-hour block then.
	let lastSession: { at: string; habit: string | null; seconds: number } | null = null;
	let lastEnd = -Infinity;
	for (const s of sessions) {
		const end = new Date(s.start_time).getTime() + s.actual_seconds * 1000;
		if (end > lastEnd) {
			lastEnd = end;
			lastSession = {
				at: new Date(end).toISOString(),
				habit: (s.habit_id != null ? habitsById.get(s.habit_id)?.name : null) ?? null,
				seconds: s.actual_seconds
			};
		}
	}

	// All-time hours per habit. `weekByHabit` already exists but only covers the
	// current week; this is the lifetime figure. Keyed off the habits list, so
	// archived habits are excluded — their sessions still count toward allTime,
	// which is intentional: the total is the total, but a retired category
	// should not keep its own line.
	const secondsByHabit = new Map<number, number>();
	for (const s of sessions) {
		if (s.habit_id == null) continue;
		secondsByHabit.set(s.habit_id, (secondsByHabit.get(s.habit_id) ?? 0) + s.actual_seconds);
	}
	const habitTotals = habits
		.map((h) => ({
			habit: h.name,
			color: h.color,
			hours: round((secondsByHabit.get(h.id) ?? 0) / 3600)
		}))
		.sort((a, b) => b.hours - a.hours);

	const body = {
		handle,
		now: d
			? {
					working: true,
					state: d.state,
					habit: liveHabit?.name ?? null,
					color: liveHabit?.color ?? null,
					remainingSeconds: d.remainingSeconds,
					overtimeSeconds: d.overtimeSeconds,
					isOvertime: d.isOvertime,
					plannedMinutes: d.plannedMinutes,
					source: d.source
				}
			: { working: false },
		lastSession,
		habitTotals,
		today: round(todayHours(sessions, STATS_TZ, now)),
		week: round(weekHours(sessions, STATS_TZ, now)),
		allTime: round(allTimeHours(sessions)),
		streak: {
			current: streak.currentStreak,
			leewayUsedWeek: streak.leewayUsedWeek,
			leewayRemaining: streak.leewayRemaining,
			leewayPerWeek: streak.leewayPerWeek
		},
		heatmap: dailyHoursForYear(sessions, STATS_TZ, now).map((e) => ({ date: e.date, hours: round(e.hours) })),
		weekByHabit: weekByHabit(sessions, habits, STATS_TZ, now).map((w) => ({
			habit: w.habitName,
			color: w.color,
			daily: w.daily.map(round)
		})),
		generatedAt: now.toISOString()
	};

	return json(body, 200, { 'Cache-Control': 'public, max-age=30, s-maxage=30' });
});
