// The public profile reply, built from one person's rows. Pure and
// dependency-free so tests run it without Deno or a database; index.ts only
// wires it to Supabase.
//
// PRIVACY: a profile shows subject names and totals, nothing else. The reply is assembled field by field from the computed numbers below;
// no row (session, todo, note, setting) is ever spread into it. The time zone,
// raw sessions and their start/end times never appear. profile.test.ts pins
// the exact key set.

import {
	todayHours,
	weekHours,
	allTimeHours,
	dailyHoursForYear,
	weekByHabit,
	calculateStreak,
	streakFromDaily,
	streakSecondsByDay,
	deriveLive,
	effectiveDateKey,
	nowEffectiveKey,
	mondayOfWeekUTC,
	keyToUTC,
	utcToKey,
	addUTCDays,
	type PublicHabit,
	type PublicSession,
	type PublicLiveState
} from './stats.ts';

export const round2 = (n: number) => Math.round(n * 100) / 100;

/** Name and colour for time on a subject that is no longer in the list (archived). */
export const OTHER = { habit: 'Other', color: '#565f89' };

export interface SubjectRow {
	habit: string;
	color: string;
	today: number;
	week: number;
	allTime: number;
	/** Hours Monday..Sunday of this week. */
	daily: number[];
}

/** Hours per subject for today, this week (per day) and all time. Archived subjects are pooled as "Other" so every total adds up. */
export function subjectRows(sessions: PublicSession[], habits: PublicHabit[], tz: string, now: Date): SubjectRow[] {
	const byId = new Map(habits.map((h) => [h.id, h]));
	const monday = mondayOfWeekUTC(tz, now).getTime();
	const todayKey = nowEffectiveKey(tz, now);
	const rows = new Map<string, SubjectRow>();
	for (const s of sessions) {
		const h = byId.get(s.habit_id);
		const name = h ? h.name : OTHER.habit;
		let r = rows.get(name);
		if (!r) {
			r = { habit: name, color: h ? h.color : OTHER.color, today: 0, week: 0, allTime: 0, daily: new Array(7).fill(0) };
			rows.set(name, r);
		}
		const hours = s.actual_seconds / 3600;
		const key = effectiveDateKey(s.start_time, tz);
		const day = keyToUTC(key);
		r.allTime += hours;
		if (key === todayKey) r.today += hours;
		if (day.getTime() >= monday && key <= todayKey) {
			r.week += hours;
			r.daily[(day.getUTCDay() + 6) % 7] += hours;
		}
	}
	return [...rows.values()]
		.map((r) => ({
			...r,
			today: round2(r.today),
			week: round2(r.week),
			allTime: round2(r.allTime),
			daily: r.daily.map(round2)
		}))
		.sort((a, b) => b.week - a.week || b.allTime - a.allTime || a.habit.localeCompare(b.habit));
}

/**
 * The longest streak ever, by the same rule as the current one: the best
 * `streakFromDaily` over every day that qualifies, taken as the last day.
 * (The walk back is capped at a year, so a streak is counted up to ~367 days.)
 */
export function longestStreak(secondsByDay: Map<string, number>, minMinutes: number, leeway: number): number {
	const need = Math.max(1, minMinutes * 60);
	let best = 0;
	for (const [key, secs] of secondsByDay) {
		if (secs < need) continue;
		best = Math.max(best, streakFromDaily(secondsByDay, minMinutes, leeway, key).currentStreak);
	}
	return best;
}

/** The most seconds of one day that count, as in the database's boards and profiles. */
export const DAY_CAP = 57600;

/** Of a day with more than 16 hours every session counts in proportion, so subjects and days add up to 16. */
export function capDays(sessions: PublicSession[], tz: string): PublicSession[] {
	const perDay = new Map<string, number>();
	for (const s of sessions) {
		const k = effectiveDateKey(s.start_time, tz);
		perDay.set(k, (perDay.get(k) ?? 0) + s.actual_seconds);
	}
	return sessions.map((s) => {
		const day = perDay.get(effectiveDateKey(s.start_time, tz))!;
		return day <= DAY_CAP ? s : { ...s, actual_seconds: (s.actual_seconds * DAY_CAP) / day };
	});
}

export interface ProfileInput {
	handle: string;
	habits: PublicHabit[];
	sessions: PublicSession[];
	live: PublicLiveState | null;
	leeway: number;
	streakMin: number;
	tz: string;
	dailyGoalMinutes: number;
	now: Date;
}

export function buildProfile(i: ProfileInput) {
	const { habits, tz, now } = i;
	const sessions = capDays(i.sessions, tz);
	const habitsById = new Map(habits.map((h) => [h.id, h]));
	const d = deriveLive(i.live, now);
	const liveHabit = d && d.habitId != null ? habitsById.get(d.habitId) : null;
	const streak = calculateStreak(i.sessions, habits, i.leeway, tz, now, i.streakMin);
	const longest = Math.max(
		streak.currentStreak,
		longestStreak(streakSecondsByDay(i.sessions, habits, tz), i.streakMin, i.leeway)
	);

	// Most recent session, so a consumer can render "last studied ..." when
	// nothing is running. Reported as the moment it ENDED (start + actual).
	let lastSession: { at: string; habit: string | null; seconds: number } | null = null;
	let lastEnd = -Infinity;
	for (const s of i.sessions) {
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

	const subjects = subjectRows(sessions, habits, tz, now);

	// All-time hours per (non-archived) habit, as before.
	const secondsByHabit = new Map<number, number>();
	for (const s of sessions) {
		if (s.habit_id == null) continue;
		secondsByHabit.set(s.habit_id, (secondsByHabit.get(s.habit_id) ?? 0) + s.actual_seconds);
	}
	const habitTotals = habits
		.map((h) => ({ habit: h.name, color: h.color, hours: round2((secondsByHabit.get(h.id) ?? 0) / 3600) }))
		.sort((a, b) => b.hours - a.hours);

	// This week by day, Monday .. Sunday (days after today are 0).
	const todayKey = nowEffectiveKey(tz, now);
	const monday = mondayOfWeekUTC(tz, now);
	const weekStart = utcToKey(monday);
	const perDay = new Map<string, number>();
	for (const s of sessions) {
		const k = effectiveDateKey(s.start_time, tz);
		perDay.set(k, (perDay.get(k) ?? 0) + s.actual_seconds / 3600);
	}
	const weekDays = Array.from({ length: 7 }, (_, n) => {
		const date = utcToKey(addUTCDays(monday, n));
		return { date, hours: round2(date <= todayKey ? perDay.get(date) ?? 0 : 0) };
	});
	const elapsed = Math.round((keyToUTC(todayKey).getTime() - monday.getTime()) / 86400000) + 1;
	const week = weekHours(sessions, tz, now);
	let weekBest: { date: string; hours: number } | null = null;
	for (const w of weekDays) if (w.hours > 0 && (!weekBest || w.hours > weekBest.hours)) weekBest = w;
	let allBest: { date: string; hours: number } | null = null;
	for (const [date, h] of perDay) {
		const hours = round2(h);
		if (hours > 0 && (!allBest || hours > allBest.hours || (hours === allBest.hours && date > allBest.date))) {
			allBest = { date, hours };
		}
	}

	const goalHours = i.dailyGoalMinutes / 60;
	const today = todayHours(sessions, tz, now);
	const goal = {
		minutes: i.dailyGoalMinutes,
		todayHours: round2(today),
		progress: round2(Math.min(1, goalHours > 0 ? today / goalHours : 0)),
		daysHitThisWeek: weekDays.filter((w) => w.hours >= goalHours - 1e-9 && w.hours > 0).length
	};

	return {
		handle: i.handle,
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
		today: round2(today),
		week: round2(week),
		allTime: round2(allTimeHours(sessions)),
		streak: {
			current: streak.currentStreak,
			longest,
			leewayUsedWeek: streak.leewayUsedWeek,
			leewayRemaining: streak.leewayRemaining,
			leewayPerWeek: streak.leewayPerWeek
		},
		heatmap: dailyHoursForYear(sessions, tz, now).map((e) => ({ date: e.date, hours: round2(e.hours) })),
		weekByHabit: weekByHabit(sessions, habits, tz, now).map((w) => ({
			habit: w.habitName,
			color: w.color,
			daily: w.daily.map(round2)
		})),
		// New: the fuller profile.
		todayKey,
		weekStart,
		weekDays,
		subjects,
		averagePerDay: round2(week / Math.max(1, elapsed)),
		bestDay: { week: weekBest, allTime: allBest },
		goal,
		generatedAt: now.toISOString()
	};
}

/** What the handler needs from the outside world; index.ts wires Supabase in. */
export interface ProfileDeps {
	/** user id for a handle, only when that user is public; null otherwise. Throws on failure. */
	userIdForHandle(handle: string): Promise<string | null>;
	/** All reads for one user; throws on any failed read. */
	read(uid: string): Promise<Omit<ProfileInput, 'handle' | 'now'>>;
	now(): Date;
}

/** The whole GET: 400 / 404 / 503 / 200, with the CORS and cache headers. */
export async function handleStats(req: Request, deps: ProfileDeps, cors: Record<string, string>): Promise<Response> {
	const json = (obj: unknown, status = 200, extra: Record<string, string> = {}) =>
		new Response(JSON.stringify(obj), { status, headers: { 'Content-Type': 'application/json', ...cors, ...extra } });
	if (req.method === 'OPTIONS') return new Response('ok', { headers: cors });
	const handle = new URL(req.url).searchParams.get('handle');
	if (!handle) return json({ error: 'missing handle' }, 400);
	let uid: string | null;
	try {
		uid = await deps.userIdForHandle(handle);
	} catch {
		return json({ error: 'lookup failed' }, 500);
	}
	// Not public (or no such handle): nothing is read and nothing is said about why.
	if (!uid) return json({ error: 'not found' }, 404);
	let input;
	try {
		input = await deps.read(uid);
	} catch {
		// A failed read must not be served as real zeros (and cached).
		return json({ error: 'read failed' }, 503, { 'Cache-Control': 'no-store' });
	}
	return json(buildProfile({ ...input, handle, now: deps.now() }), 200, {
		'Cache-Control': 'public, max-age=30, s-maxage=30'
	});
}
