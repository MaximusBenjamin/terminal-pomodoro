import { describe, expect, it } from 'vitest';
import {
	buildProfile,
	handleStats,
	longestStreak,
	subjectRows,
	type ProfileDeps,
	type ProfileInput
} from '../../../supabase/functions/_shared/profile';

// Thursday 2026-12-17, 12:00 UTC; the week began Monday 2026-12-14.
const NOW = new Date('2026-12-17T12:00:00Z');
const habits = [
	{ id: 1, name: 'Math', color: '#7aa2f7', counts_for_streak: true },
	{ id: 2, name: 'Latin', color: '#9ece6a', counts_for_streak: true }
];
const ses = (start: string, habit_id: number, secs: number) => ({
	habit_id,
	actual_seconds: secs,
	overtime_seconds: 0,
	completed: true,
	start_time: start
});
const H = 3600;
const sessions = [
	ses('2026-12-14T09:00:00Z', 1, 2 * H), // Mon Math
	ses('2026-12-15T09:00:00Z', 1, 1 * H), // Tue Math
	ses('2026-12-15T14:00:00Z', 2, 1 * H), // Tue Latin
	ses('2026-12-17T09:00:00Z', 2, 3 * H), // Thu Latin (today)
	ses('2026-12-10T09:00:00Z', 1, 5 * H), // last week
	ses('2026-12-09T09:00:00Z', 99, 1 * H) // archived subject
];
const input = (over: Partial<ProfileInput> = {}): ProfileInput => ({
	handle: 'alice',
	habits,
	sessions,
	live: null,
	leeway: 0,
	streakMin: 0,
	tz: 'UTC',
	dailyGoalMinutes: 180,
	now: NOW,
	...over
});

describe('subjectRows', () => {
	const rows = subjectRows(sessions, habits, 'UTC', NOW);
	const by = (n: string) => rows.find((r) => r.habit === n)!;
	it('splits today, the week by day and all time per subject', () => {
		expect(by('Math')).toMatchObject({ today: 0, week: 3, allTime: 8, daily: [2, 1, 0, 0, 0, 0, 0] });
		expect(by('Latin')).toMatchObject({ today: 3, week: 4, allTime: 4, daily: [0, 1, 0, 3, 0, 0, 0] });
	});
	it('pools archived subjects as Other so totals add up', () => {
		expect(by('Other')).toMatchObject({ allTime: 1, week: 0 });
		expect(rows.reduce((a, r) => a + r.allTime, 0)).toBe(13);
	});
	it('sorts by this week, most first', () => {
		expect(rows.map((r) => r.habit)).toEqual(['Latin', 'Math', 'Other']);
	});
});

describe('longestStreak', () => {
	const day = (k: string, h = 1) => [k, h * H] as const;
	it('finds the longest run, not the current one', () => {
		const m = new Map([day('2026-01-01'), day('2026-01-02'), day('2026-01-03'), day('2026-01-10')]);
		expect(longestStreak(m, 0, 0)).toBe(3);
	});
	it('a leeway day bridges a gap', () => {
		const m = new Map([day('2026-12-14'), day('2026-12-16'), day('2026-12-17')]);
		expect(longestStreak(m, 0, 1)).toBe(3);
		expect(longestStreak(m, 0, 0)).toBe(2);
	});
	it('is 0 with no qualifying day', () => {
		expect(longestStreak(new Map(), 0, 0)).toBe(0);
	});
});

describe('buildProfile', () => {
	const p = buildProfile(input());
	it('keeps the existing pieces', () => {
		expect(p.today).toBe(3);
		expect(p.week).toBe(7);
		expect(p.allTime).toBe(13);
		expect(p.heatmap).toHaveLength(365);
		expect(p.weekByHabit.map((w) => w.habit)).toEqual(['Latin', 'Math']);
		expect(p.habitTotals[0]).toMatchObject({ habit: 'Math', hours: 8 });
		expect(p.now).toEqual({ working: false });
		expect(p.streak.current).toBe(1); // Thu only: Wed was empty
	});
	it('reports the week by day, with days to come empty', () => {
		expect(p.weekStart).toBe('2026-12-14');
		expect(p.todayKey).toBe('2026-12-17');
		expect(p.weekDays.map((d) => d.hours)).toEqual([2, 2, 0, 3, 0, 0, 0]);
	});
	it('averages over the days of the week so far', () => {
		expect(p.averagePerDay).toBe(1.75); // 7h over Mon..Thu
	});
	it('names the best day of the week and of all time', () => {
		expect(p.bestDay.week).toEqual({ date: '2026-12-17', hours: 3 });
		expect(p.bestDay.allTime).toEqual({ date: '2026-12-10', hours: 5 });
	});
	it('longest streak is at least the current one', () => {
		expect(p.streak.longest).toBeGreaterThanOrEqual(p.streak.current);
		expect(p.streak.longest).toBe(2); // Mon + Tue
	});
	it('reports progress towards the daily goal', () => {
		expect(p.goal).toEqual({ minutes: 180, todayHours: 3, progress: 1, daysHitThisWeek: 1 });
		expect(buildProfile(input({ dailyGoalMinutes: 360 })).goal.progress).toBe(0.5);
	});
	it('shows the subject being studied right now', () => {
		const live = {
			active: true, state: 'running', habit_id: 2, planned_minutes: 25,
			started_at: '2026-12-17T11:50:00Z', elapsed_base_seconds: 0, source: 'ios', updated_at: '2026-12-17T11:59:30Z'
		};
		expect(buildProfile(input({ live })).now).toMatchObject({ working: true, habit: 'Latin' });
	});
	it('a newcomer gets zeros and nulls, not errors', () => {
		const e = buildProfile(input({ sessions: [], habits: [] }));
		expect(e).toMatchObject({ week: 0, averagePerDay: 0, lastSession: null });
		expect(e.bestDay).toEqual({ week: null, allTime: null });
		expect(e.streak.longest).toBe(0);
	});
});

describe('privacy', () => {
	// Rows carry more than the profile may show; a leak would surface here.
	const dirty = input({
		sessions: sessions.map((s) => ({ ...s, note: 'SECRET-NOTE', todo: 'SECRET-TODO', id: 7 })) as never,
		habits: habits.map((h) => ({ ...h, user_id: 'SECRET-UID' })) as never,
		tz: 'Pacific/Auckland'
	});
	const body = JSON.stringify(buildProfile(dirty));
	it('carries no todo, note, user id, row id or time zone', () => {
		for (const bad of ['SECRET', 'Pacific', 'Auckland', 'start_time', 'user_id', 'timezone', 'note', 'todo']) {
			expect(body).not.toContain(bad);
		}
	});
	it('has exactly the documented top-level keys', () => {
		expect(Object.keys(buildProfile(input())).sort()).toEqual(
			[
				'allTime', 'averagePerDay', 'bestDay', 'generatedAt', 'goal', 'handle', 'habitTotals', 'heatmap',
				'lastSession', 'now', 'streak', 'subjects', 'today', 'todayKey', 'week', 'weekByHabit', 'weekDays', 'weekStart'
			].sort()
		);
	});
	it('subjects carry names, colours and hours only', () => {
		for (const s of buildProfile(input()).subjects) {
			expect(Object.keys(s).sort()).toEqual(['allTime', 'color', 'daily', 'habit', 'today', 'week']);
		}
	});
});

describe('handleStats', () => {
	const cors = { 'Access-Control-Allow-Origin': '*' };
	const deps = (uid: string | null, reads: string[] = []): ProfileDeps => ({
		userIdForHandle: async () => uid,
		read: async (u) => {
			reads.push(u);
			const { handle: _h, now: _n, ...rest } = input();
			return rest;
		},
		now: () => NOW
	});
	const get = (q: string) => new Request(`https://x.test/stats${q}`);
	it('returns the profile of a public user', async () => {
		const r = await handleStats(get('?handle=alice'), deps('u1'), cors);
		expect(r.status).toBe(200);
		expect((await r.json()).handle).toBe('alice');
	});
	it('a user who is not public gets 404 and nothing is read', async () => {
		const reads: string[] = [];
		const r = await handleStats(get('?handle=bob'), deps(null, reads), cors);
		expect(r.status).toBe(404);
		expect(await r.json()).toEqual({ error: 'not found' });
		expect(reads).toEqual([]);
	});
	it('needs a handle', async () => {
		expect((await handleStats(get(''), deps('u1'), cors)).status).toBe(400);
	});
	it('a failed read is a 503, never zeros', async () => {
		const d = { ...deps('u1'), read: async () => { throw new Error('x'); } };
		const r = await handleStats(get('?handle=alice'), d, cors);
		expect(r.status).toBe(503);
		expect(r.headers.get('Cache-Control')).toBe('no-store');
	});
});
