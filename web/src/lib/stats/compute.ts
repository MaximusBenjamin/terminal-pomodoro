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
 * Current streak with weekly leeway. Walks back from yesterday; a day is
 * complete when every counts_for_streak habit has a session that day. Missed
 * days consume that ISO week's leeway; exhausting it breaks the streak.
 */
export function calculateStreak(
	sessions: PublicSession[],
	habits: PublicHabit[],
	leeway: number,
	tz: string,
	now: Date
): StreakResult {
	const required = new Set(habits.filter((h) => h.counts_for_streak).map((h) => h.id));
	if (required.size === 0) {
		return { currentStreak: 0, leewayUsedWeek: 0, leewayRemaining: leeway, leewayPerWeek: leeway };
	}

	const daily = new Map<string, Set<number>>();
	for (const s of sessions) {
		const key = effectiveDateKey(s.start_time, tz);
		if (!daily.has(key)) daily.set(key, new Set());
		daily.get(key)!.add(s.habit_id);
	}

	const today = keyToUTC(nowEffectiveKey(tz, now));
	const [curYear, curWeek] = isoWeekAndYear(today);
	const leewayUsed = new Map<string, number>();
	let streak = 0;
	let leewayUsedThisWeek = 0;

	for (let offset = 1; offset <= 365; offset++) {
		const day = addUTCDays(today, -offset);
		const key = utcToKey(day);
		const [y, w] = isoWeekAndYear(day);
		const weekKey = `${y}-W${String(w).padStart(2, '0')}`;
		const daySet = daily.get(key) ?? new Set<number>();
		const complete = [...required].every((id) => daySet.has(id));

		if (complete) {
			streak++;
		} else {
			const used = leewayUsed.get(weekKey) ?? 0;
			if (used < leeway) {
				leewayUsed.set(weekKey, used + 1);
				streak++;
			} else {
				break;
			}
		}

		if (y === curYear && w === curWeek) leewayUsedThisWeek = leewayUsed.get(weekKey) ?? 0;
	}

	return {
		currentStreak: streak,
		leewayUsedWeek: leewayUsedThisWeek,
		leewayRemaining: Math.max(0, leeway - leewayUsedThisWeek),
		leewayPerWeek: leeway
	};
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
