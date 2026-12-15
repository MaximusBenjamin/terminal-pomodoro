// Stats computations, ported behavior-for-behavior from the iOS app
// (DataService.swift) and Go TUI (internal/stats), with the two bugs fixed that
// were found during this work:
//   - streak leeway is keyed by ISO year+week (not calendar year)
//   - the heatmap range is anchored on the effective "today" (not raw now)
//
// All functions take an explicit `now` so they are deterministic and testable.

import type {
	PublicSession,
	PublicHabit,
	PublicLiveState,
	DailyEntry,
	HabitWeek,
	StreakResult,
	LiveDerived
} from './types';
import {
	effectiveDateKey,
	nowEffectiveKey,
	keyToUTC,
	utcToKey,
	addUTCDays,
	mondayOfWeekUTC,
	isoWeekAndYear
} from './effectiveDate';

export function todayHours(sessions: PublicSession[], tz: string, now: Date): number {
	const todayKey = nowEffectiveKey(tz, now);
	let secs = 0;
	for (const s of sessions) {
		if (effectiveDateKey(s.start_time, tz) === todayKey) secs += s.actual_seconds;
	}
	return secs / 3600;
}

export function weekHours(sessions: PublicSession[], tz: string, now: Date): number {
	const monday = mondayOfWeekUTC(tz, now).getTime();
	let secs = 0;
	for (const s of sessions) {
		if (keyToUTC(effectiveDateKey(s.start_time, tz)).getTime() >= monday) secs += s.actual_seconds;
	}
	return secs / 3600;
}

export function allTimeHours(sessions: PublicSession[]): number {
	let secs = 0;
	for (const s of sessions) secs += s.actual_seconds;
	return secs / 3600;
}

/** Hours per effective day for the last 365 days (oldest first), for the heatmap. */
export function dailyHoursForYear(sessions: PublicSession[], tz: string, now: Date): DailyEntry[] {
	const dayMap = new Map<string, number>();
	for (const s of sessions) {
		const key = effectiveDateKey(s.start_time, tz);
		dayMap.set(key, (dayMap.get(key) ?? 0) + s.actual_seconds / 3600);
	}
	const end = keyToUTC(nowEffectiveKey(tz, now));
	const entries: DailyEntry[] = [];
	for (let offset = 364; offset >= 0; offset--) {
		const key = utcToKey(addUTCDays(end, -offset));
		entries.push({ date: key, hours: dayMap.get(key) ?? 0 });
	}
	return entries;
}

/** Per-habit hours for each day of the current week (Mon..Sun). Includes all habits. */
export function weekByHabit(
	sessions: PublicSession[],
	habits: PublicHabit[],
	tz: string,
	now: Date
): HabitWeek[] {
	const monday = mondayOfWeekUTC(tz, now).getTime();
	const habitDays = new Map<number, number[]>();
	for (const s of sessions) {
		const d = keyToUTC(effectiveDateKey(s.start_time, tz));
		if (d.getTime() < monday) continue;
		const dow = d.getUTCDay();
		const idx = dow === 0 ? 6 : dow - 1; // 0=Mon..6=Sun
		if (!habitDays.has(s.habit_id)) habitDays.set(s.habit_id, new Array(7).fill(0));
		habitDays.get(s.habit_id)![idx] += s.actual_seconds / 3600;
	}
	return habits
		.map((h) => ({
			habitName: h.name,
			color: h.color,
			daily: habitDays.get(h.id) ?? new Array(7).fill(0)
		}))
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

/**
 * Derive the live countdown from a live_state row at instant `now`, without any
 * DB reads. Returns null when there is no active, non-stale timer.
 * Mirrors the contract in the add_live_state migration.
 */
export function deriveLive(
	live: PublicLiveState | null,
	now: Date,
	staleSeconds = 150
): LiveDerived | null {
	if (!live || !live.active || live.state === 'idle') return null;

	const running = live.state === 'running' || live.state === 'overtime';
	if (running && live.updated_at) {
		const ageSecs = (now.getTime() - new Date(live.updated_at).getTime()) / 1000;
		if (ageSecs > staleSeconds) return null; // crashed client
	}

	const plannedSecs = Math.max(1, live.planned_minutes * 60);
	let elapsed: number;
	if (running) {
		const start = live.started_at ? new Date(live.started_at).getTime() : now.getTime();
		elapsed = live.elapsed_base_seconds + Math.max(0, Math.floor((now.getTime() - start) / 1000));
	} else {
		elapsed = live.elapsed_base_seconds; // paused (frozen)
	}

	const isOvertime = live.state === 'overtime' || elapsed >= plannedSecs;
	return {
		state: live.state,
		habitId: live.habit_id,
		source: live.source,
		remainingSeconds: Math.max(0, plannedSecs - elapsed),
		overtimeSeconds: Math.max(0, elapsed - plannedSecs),
		isOvertime,
		progress: isOvertime ? 1 : Math.min(1, Math.max(0, elapsed / plannedSecs)),
		plannedMinutes: live.planned_minutes
	};
}
