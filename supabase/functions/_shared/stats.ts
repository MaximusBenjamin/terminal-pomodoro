// VENDORED stats logic for the edge function (Deno).
// KEEP IN SYNC with web/src/lib/stats/* — same algorithms, single-file here so
// the Deno function has no cross-package imports. See those files for docs/tests.

export interface PublicSession {
	habit_id: number;
	actual_seconds: number;
	overtime_seconds: number;
	completed: boolean;
	start_time: string;
}
export interface PublicHabit {
	id: number;
	name: string;
	color: string;
	counts_for_streak: boolean;
}
export interface PublicLiveState {
	active: boolean;
	state: string;
	habit_id: number | null;
	planned_minutes: number;
	started_at: string | null;
	elapsed_base_seconds: number;
	source: string;
	updated_at: string | null;
}
export interface DailyEntry {
	date: string;
	hours: number;
}
export interface HabitWeek {
	habitName: string;
	color: string;
	daily: number[];
}
export interface StreakResult {
	currentStreak: number;
	leewayUsedWeek: number;
	leewayRemaining: number;
	leewayPerWeek: number;
}
export interface LiveDerived {
	state: string;
	habitId: number | null;
	source: string;
	remainingSeconds: number;
	overtimeSeconds: number;
	isOvertime: boolean;
	progress: number;
	plannedMinutes: number;
}

const pad = (n: number) => String(n).padStart(2, '0');

function zonedParts(d: Date, tz: string) {
	const fmt = new Intl.DateTimeFormat('en-US', {
		timeZone: tz,
		year: 'numeric',
		month: '2-digit',
		day: '2-digit',
		hour: '2-digit',
		minute: '2-digit',
		second: '2-digit',
		hour12: false
	});
	const parts = fmt.formatToParts(d);
	const get = (t: string) => parts.find((p) => p.type === t)?.value ?? '0';
	return {
		year: Number(get('year')),
		month: Number(get('month')),
		day: Number(get('day')),
		hour: Number(get('hour')) % 24
	};
}

export function effectiveDateKey(iso: string, tz: string): string {
	const shifted = new Date(new Date(iso).getTime() - 4 * 3600 * 1000);
	const p = zonedParts(shifted, tz);
	return `${p.year}-${pad(p.month)}-${pad(p.day)}`;
}
export function nowEffectiveKey(tz: string, now: Date): string {
	return effectiveDateKey(now.toISOString(), tz);
}
export function keyToUTC(key: string): Date {
	return new Date(`${key}T00:00:00Z`);
}
export function utcToKey(d: Date): string {
	return `${d.getUTCFullYear()}-${pad(d.getUTCMonth() + 1)}-${pad(d.getUTCDate())}`;
}
export function addUTCDays(d: Date, days: number): Date {
	return new Date(d.getTime() + days * 86400000);
}
export function mondayOfWeekUTC(tz: string, now: Date): Date {
	const today = keyToUTC(nowEffectiveKey(tz, now));
	const dow = today.getUTCDay();
	const daysFromMonday = dow === 0 ? 6 : dow - 1;
	return addUTCDays(today, -daysFromMonday);
}
export function isoWeekAndYear(d: Date): [number, number] {
	const date = new Date(Date.UTC(d.getUTCFullYear(), d.getUTCMonth(), d.getUTCDate()));
	const dayNum = (date.getUTCDay() + 6) % 7;
	date.setUTCDate(date.getUTCDate() - dayNum + 3);
	const isoYear = date.getUTCFullYear();
	const firstThursday = new Date(Date.UTC(isoYear, 0, 4));
	const firstDayNum = (firstThursday.getUTCDay() + 6) % 7;
	firstThursday.setUTCDate(firstThursday.getUTCDate() - firstDayNum + 3);
	const week = 1 + Math.round((date.getTime() - firstThursday.getTime()) / (7 * 86400000));
	return [isoYear, week];
}

export function todayHours(sessions: PublicSession[], tz: string, now: Date): number {
	const k = nowEffectiveKey(tz, now);
	let s = 0;
	for (const x of sessions) if (effectiveDateKey(x.start_time, tz) === k) s += x.actual_seconds;
	return s / 3600;
}
export function weekHours(sessions: PublicSession[], tz: string, now: Date): number {
	const monday = mondayOfWeekUTC(tz, now).getTime();
	let s = 0;
	for (const x of sessions)
		if (keyToUTC(effectiveDateKey(x.start_time, tz)).getTime() >= monday) s += x.actual_seconds;
	return s / 3600;
}
export function allTimeHours(sessions: PublicSession[]): number {
	let s = 0;
	for (const x of sessions) s += x.actual_seconds;
	return s / 3600;
}
export function dailyHoursForYear(sessions: PublicSession[], tz: string, now: Date): DailyEntry[] {
	const map = new Map<string, number>();
	for (const x of sessions) {
		const k = effectiveDateKey(x.start_time, tz);
		map.set(k, (map.get(k) ?? 0) + x.actual_seconds / 3600);
	}
	const end = keyToUTC(nowEffectiveKey(tz, now));
	const out: DailyEntry[] = [];
	for (let o = 364; o >= 0; o--) {
		const k = utcToKey(addUTCDays(end, -o));
		out.push({ date: k, hours: map.get(k) ?? 0 });
	}
	return out;
}
export function weekByHabit(
	sessions: PublicSession[],
	habits: PublicHabit[],
	tz: string,
	now: Date
): HabitWeek[] {
	const monday = mondayOfWeekUTC(tz, now).getTime();
	const hd = new Map<number, number[]>();
	for (const x of sessions) {
		const d = keyToUTC(effectiveDateKey(x.start_time, tz));
		if (d.getTime() < monday) continue;
		const dow = d.getUTCDay();
		const idx = dow === 0 ? 6 : dow - 1;
		if (!hd.has(x.habit_id)) hd.set(x.habit_id, new Array(7).fill(0));
		hd.get(x.habit_id)![idx] += x.actual_seconds / 3600;
	}
	return habits
		.map((h) => ({ habitName: h.name, color: h.color, daily: hd.get(h.id) ?? new Array(7).fill(0) }))
		.sort((a, b) => a.habitName.localeCompare(b.habitName));
}
/**
 * The streak rule, shared with the terminal (internal/stats/streak.go), the
 * iPhone app (StatsView.swift), the stats endpoint (vendored copy in
 * supabase/functions/_shared/stats.ts) and the board SQL:
 *
 *  - A day counts when its time on habits that count for the streak reaches
 *    the person's minimum (streak_min_minutes), or any time at all when the
 *    minimum is 0. Habits not in the list (archived) always count.
 *  - Today counts as soon as it qualifies; until then it neither breaks the
 *    streak nor uses leeway.
 *  - Walking back from yesterday, a day that does not count uses one leeway
 *    day of its ISO week: the streak survives but the day adds nothing. With
 *    no leeway left in that week, the streak ends.
 */
export function streakFromDaily(
	secondsByDay: Map<string, number>,
	minMinutes: number,
	leeway: number,
	todayKey: string
): StreakResult {
	const need = Math.max(1, minMinutes * 60);
	const counts = (key: string) => (secondsByDay.get(key) ?? 0) >= need;
	const today = keyToUTC(todayKey);
	const [curYear, curWeek] = isoWeekAndYear(today);
	const curWeekKey = `${curYear}-W${String(curWeek).padStart(2, '0')}`;
	const leewayUsed = new Map<string, number>();

	let streak = counts(todayKey) ? 1 : 0;
	for (let offset = 1; offset <= 366; offset++) {
		const day = addUTCDays(today, -offset);
		if (counts(utcToKey(day))) {
			streak++;
			continue;
		}
		const [y, w] = isoWeekAndYear(day);
		const weekKey = `${y}-W${String(w).padStart(2, '0')}`;
		const used = leewayUsed.get(weekKey) ?? 0;
		if (used >= leeway) break;
		leewayUsed.set(weekKey, used + 1);
	}

	const usedThisWeek = leewayUsed.get(curWeekKey) ?? 0;
	return {
		currentStreak: streak,
		leewayUsedWeek: usedThisWeek,
		leewayRemaining: Math.max(0, leeway - usedThisWeek),
		leewayPerWeek: leeway
	};
}

/** Seconds per effective day on habits that count for the streak. */
export function streakSecondsByDay(
	sessions: PublicSession[],
	habits: PublicHabit[],
	tz: string
): Map<string, number> {
	const excluded = new Set(habits.filter((h) => !h.counts_for_streak).map((h) => h.id));
	const daily = new Map<string, number>();
	for (const s of sessions) {
		if (excluded.has(s.habit_id)) continue;
		const key = effectiveDateKey(s.start_time, tz);
		daily.set(key, (daily.get(key) ?? 0) + s.actual_seconds);
	}
	return daily;
}

/** Current streak for one person's sessions (see streakFromDaily for the rule). */
export function calculateStreak(
	sessions: PublicSession[],
	habits: PublicHabit[],
	leeway: number,
	tz: string,
	now: Date,
	minMinutes = 0
): StreakResult {
	return streakFromDaily(streakSecondsByDay(sessions, habits, tz), minMinutes, leeway, nowEffectiveKey(tz, now));
}

export function deriveLive(
	live: PublicLiveState | null,
	now: Date,
	staleSeconds = 150
): LiveDerived | null {
	if (!live || !live.active || live.state === 'idle') return null;
	const running = live.state === 'running' || live.state === 'overtime';
	if (running && live.updated_at) {
		const age = (now.getTime() - new Date(live.updated_at).getTime()) / 1000;
		if (age > staleSeconds) return null;
	}
	const planned = Math.max(1, live.planned_minutes * 60);
	let elapsed: number;
	if (running) {
		const start = live.started_at ? new Date(live.started_at).getTime() : now.getTime();
		elapsed = live.elapsed_base_seconds + Math.max(0, Math.floor((now.getTime() - start) / 1000));
	} else elapsed = live.elapsed_base_seconds;
	const isOvertime = live.state === 'overtime' || elapsed >= planned;
	return {
		state: live.state,
		habitId: live.habit_id,
		source: live.source,
		remainingSeconds: Math.max(0, planned - elapsed),
		overtimeSeconds: Math.max(0, elapsed - planned),
		isOvertime,
		progress: isOvertime ? 1 : Math.min(1, Math.max(0, elapsed / planned)),
		plannedMinutes: live.planned_minutes
	};
}
