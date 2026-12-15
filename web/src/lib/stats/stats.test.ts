import { describe, it, expect } from 'vitest';
import {
	effectiveDateKey,
	isoWeekAndYear,
	keyToUTC,
	mondayOfWeekUTC
} from './effectiveDate';
import {
	todayHours,
	weekHours,
	allTimeHours,
	dailyHoursForYear,
	weekByHabit,
	calculateStreak,
	streakFromDaily,
	deriveLive
} from './compute';
import { intensityLevel } from './heatmap';
import type { PublicSession, PublicHabit, PublicLiveState } from './types';

const UTC = 'UTC';

function session(start: string, habitId = 1, secs = 3600): PublicSession {
	return { habit_id: habitId, actual_seconds: secs, overtime_seconds: 0, completed: true, start_time: start };
}

describe('effectiveDateKey (4 AM boundary)', () => {
	it('before 4 AM belongs to the previous day (UTC)', () => {
		expect(effectiveDateKey('2026-06-18T03:59:00Z', UTC)).toBe('2026-06-17');
		expect(effectiveDateKey('2026-06-18T04:00:00Z', UTC)).toBe('2026-06-18');
		expect(effectiveDateKey('2026-06-18T02:00:00Z', UTC)).toBe('2026-06-17');
		expect(effectiveDateKey('2026-06-18T12:00:00Z', UTC)).toBe('2026-06-18');
	});

	it('respects a fixed non-UTC zone (America/New_York)', () => {
		// 02:00 EDT (06:00Z) -> before 4 AM local -> previous day
		expect(effectiveDateKey('2026-06-18T06:00:00Z', 'America/New_York')).toBe('2026-06-17');
		// 05:00 EDT (09:00Z) -> after 4 AM local -> same day
		expect(effectiveDateKey('2026-06-18T09:00:00Z', 'America/New_York')).toBe('2026-06-18');
	});
});

describe('isoWeekAndYear (year boundary — the Go streak bug regression)', () => {
	it('2027-01-01 is ISO week 53 of ISO-year 2026', () => {
		expect(isoWeekAndYear(keyToUTC('2027-01-01'))).toEqual([2026, 53]);
	});
	it('2026-12-28 is ISO week 53 of 2026', () => {
		expect(isoWeekAndYear(keyToUTC('2026-12-28'))).toEqual([2026, 53]);
	});
	it('2024-12-30 is ISO week 1 of 2025', () => {
		expect(isoWeekAndYear(keyToUTC('2024-12-30'))).toEqual([2025, 1]);
	});
	it('mid-year sanity: 2026-06-18 is week 25 of 2026', () => {
		expect(isoWeekAndYear(keyToUTC('2026-06-18'))).toEqual([2026, 25]);
	});
});

describe('mondayOfWeekUTC', () => {
	it('Thu 2026-06-18 -> Monday 2026-06-15', () => {
		const now = new Date('2026-06-18T12:00:00Z');
		expect(mondayOfWeekUTC(UTC, now).toISOString().slice(0, 10)).toBe('2026-06-15');
	});
	it('Sunday maps back to the same week Monday', () => {
		const now = new Date('2026-06-21T12:00:00Z'); // Sunday
		expect(mondayOfWeekUTC(UTC, now).toISOString().slice(0, 10)).toBe('2026-06-15');
	});
});

describe('aggregate hours', () => {
	const now = new Date('2026-06-18T12:00:00Z'); // Thursday
	const sessions = [
		session('2026-06-18T10:00:00Z', 1, 3600), // today
		session('2026-06-18T02:00:00Z', 1, 1800), // 2 AM -> belongs to 2026-06-17
		session('2026-06-15T10:00:00Z', 2, 7200), // Monday this week
		session('2026-06-10T10:00:00Z', 1, 3600) // last week
	];

	it('todayHours counts only effective-today sessions', () => {
		expect(todayHours(sessions, UTC, now)).toBeCloseTo(1.0, 6);
	});
	it('weekHours counts from Monday', () => {
		// today 1h + 2AM(prev day, still this week) 0.5h + Monday 2h = 3.5h
		expect(weekHours(sessions, UTC, now)).toBeCloseTo(3.5, 6);
	});
	it('allTimeHours sums everything', () => {
		expect(allTimeHours(sessions)).toBeCloseTo(4.5, 6);
	});
});

describe('dailyHoursForYear', () => {
	const now = new Date('2026-06-18T12:00:00Z');
	it('has 365 entries ending on the effective today', () => {
		const entries = dailyHoursForYear([session('2026-06-18T10:00:00Z')], UTC, now);
		expect(entries.length).toBe(365);
		expect(entries[364].date).toBe('2026-06-18');
		expect(entries[364].hours).toBeCloseTo(1.0, 6);
	});
	it('places a 2 AM session on the previous effective day cell', () => {
		const entries = dailyHoursForYear([session('2026-06-18T02:00:00Z', 1, 3600)], UTC, now);
		const today = entries.find((e) => e.date === '2026-06-18')!;
		const yday = entries.find((e) => e.date === '2026-06-17')!;
		expect(today.hours).toBe(0);
		expect(yday.hours).toBeCloseTo(1.0, 6);
	});
});

describe('weekByHabit', () => {
	const now = new Date('2026-06-18T12:00:00Z'); // Thursday -> index 3
	const habits: PublicHabit[] = [
		{ id: 1, name: 'programming', color: '#7aa2f7', counts_for_streak: true },
		{ id: 2, name: 'reading', color: '#e0af68', counts_for_streak: false }
	];
	it('buckets sessions by weekday index and includes all habits', () => {
		const rows = weekByHabit([session('2026-06-18T10:00:00Z', 1, 3600)], habits, UTC, now);
		const prog = rows.find((r) => r.habitName === 'programming')!;
		expect(prog.daily[3]).toBeCloseTo(1.0, 6); // Thursday
		expect(rows.length).toBe(2); // both habits present
	});
});

describe('calculateStreak', () => {
	const habits: PublicHabit[] = [
		{ id: 1, name: 'maths', color: '#7aa2f7', counts_for_streak: true },
		{ id: 2, name: 'programming', color: '#bb9af7', counts_for_streak: true },
		{ id: 3, name: 'reading', color: '#e0af68', counts_for_streak: false }
	];
	const now = new Date('2026-06-18T12:00:00Z'); // Thursday; today = 2026-06-18

	it('one subject a day is enough (was 0 when every habit was required)', () => {
		const sessions = [
			session('2026-06-17T10:00:00Z', 1),
			session('2026-06-16T10:00:00Z', 1),
			session('2026-06-15T10:00:00Z', 1)
		];
		expect(calculateStreak(sessions, habits, 0, UTC, now).currentStreak).toBe(3);
	});

	it('today counts once studied; an unfinished today does not break', () => {
		const sessions = [session('2026-06-18T09:00:00Z', 1, 600), session('2026-06-17T10:00:00Z', 1)];
		expect(calculateStreak(sessions, habits, 0, UTC, now).currentStreak).toBe(2);
		expect(calculateStreak(sessions.slice(1), habits, 0, UTC, now).currentStreak).toBe(1);
	});

	it('no sessions means no streak, whatever the leeway (was 2 and 365)', () => {
		expect(calculateStreak([], habits, 1, UTC, now).currentStreak).toBe(0);
		expect(calculateStreak([], habits, 7, UTC, now).currentStreak).toBe(0);
	});

	it('a leeway day bridges a gap but adds nothing', () => {
		const sessions = [session('2026-06-17T10:00:00Z', 1), session('2026-06-15T10:00:00Z', 1)];
		expect(calculateStreak(sessions, habits, 0, UTC, now).currentStreak).toBe(1);
		const r = calculateStreak(sessions, habits, 1, UTC, now);
		expect(r.currentStreak).toBe(2);
		expect(r.leewayUsedWeek).toBe(1);
		expect(r.leewayRemaining).toBe(0);
	});

	it('honours the minimum and ignores habits that do not count', () => {
		const sessions = [
			session('2026-06-17T10:00:00Z', 1, 20 * 60),
			session('2026-06-17T11:00:00Z', 3, 60 * 60), // reading: not counted
			session('2026-06-16T10:00:00Z', 2, 30 * 60)
		];
		expect(calculateStreak(sessions, habits, 0, UTC, now, 30).currentStreak).toBe(0);
		expect(calculateStreak(sessions, habits, 0, UTC, now, 20).currentStreak).toBe(2);
	});

	it('sessions of an archived habit (not in the list) count', () => {
		expect(calculateStreak([session('2026-06-17T10:00:00Z', 99)], habits, 0, UTC, now).currentStreak).toBe(1);
	});

	it('streakFromDaily works on the board\'s per-day totals', () => {
		const daily = new Map([
			['2026-06-17', 3600],
			['2026-06-15', 3600]
		]);
		expect(streakFromDaily(daily, 0, 1, '2026-06-18').currentStreak).toBe(2);
	});
});

describe('deriveLive', () => {
	const now = new Date('2026-06-18T12:10:00Z');
	it('returns null when inactive', () => {
		expect(deriveLive(null, now)).toBeNull();
		expect(
			deriveLive(
				{ active: false, state: 'idle', habit_id: null, planned_minutes: 25, started_at: null, elapsed_base_seconds: 0, source: 'terminal', updated_at: null },
				now
			)
		).toBeNull();
	});

	it('computes remaining for a running timer', () => {
		const live: PublicLiveState = {
			active: true, state: 'running', habit_id: 1, planned_minutes: 25,
			started_at: '2026-06-18T12:00:00Z', elapsed_base_seconds: 0,
			source: 'terminal', updated_at: '2026-06-18T12:09:30Z'
		};
		const d = deriveLive(live, now)!;
		expect(d.remainingSeconds).toBe(25 * 60 - 600); // 10 min elapsed
		expect(d.isOvertime).toBe(false);
		expect(d.progress).toBeCloseTo(600 / 1500, 3);
	});

	it('freezes a paused timer', () => {
		const live: PublicLiveState = {
			active: true, state: 'paused', habit_id: 1, planned_minutes: 25,
			started_at: null, elapsed_base_seconds: 300, source: 'ios', updated_at: '2026-06-18T11:00:00Z'
		};
		const d = deriveLive(live, now)!;
		expect(d.remainingSeconds).toBe(25 * 60 - 300);
	});

	it('reports overtime counting up', () => {
		const live: PublicLiveState = {
			active: true, state: 'overtime', habit_id: 1, planned_minutes: 5,
			started_at: '2026-06-18T12:00:00Z', elapsed_base_seconds: 0,
			source: 'terminal', updated_at: '2026-06-18T12:09:30Z'
		};
		const d = deriveLive(live, now)!;
		expect(d.isOvertime).toBe(true);
		expect(d.overtimeSeconds).toBe(600 - 300); // 10 min elapsed, 5 min planned
	});

	it('treats a stale running row as inactive', () => {
		const live: PublicLiveState = {
			active: true, state: 'running', habit_id: 1, planned_minutes: 25,
			started_at: '2026-06-18T11:00:00Z', elapsed_base_seconds: 0,
			source: 'terminal', updated_at: '2026-06-18T12:00:00Z' // 10 min old > 150s
		};
		expect(deriveLive(live, now)).toBeNull();
	});
});

describe('intensityLevel', () => {
	it('matches the Go thresholds', () => {
		expect(intensityLevel(0)).toBe(0);
		expect(intensityLevel(0.4)).toBe(1);
		expect(intensityLevel(0.9)).toBe(2);
		expect(intensityLevel(1.5)).toBe(3);
		expect(intensityLevel(3)).toBe(4);
	});
});
