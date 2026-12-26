import { describe, expect, it } from 'vitest';
import * as web from './board';
import * as edge from '../../../supabase/functions/_shared/board';
import type { BoardRow } from './board';

// Every test runs against the web copy and the endpoint's vendored copy, so
// the two cannot drift apart.
const copies: [string, typeof web][] = [
	['web/src/lib/board.ts', web],
	['supabase/functions/_shared/board.ts', edge as unknown as typeof web]
];

// 2026-12-17 is a Thursday: its week starts Monday 2026-12-14.
const row = (over: Partial<BoardRow> = {}): BoardRow => ({
	display_name: 'Alice',
	handle: null,
	today_key: '2026-12-17',
	total_hours: 10,
	days: {},
	current_streak: 0,
	studying_since: null,
	...over
});

describe.each(copies)('%s', (_name, b) => {
	describe('mondayOf', () => {
		it('finds the Monday of the week, Monday itself and Sunday included', () => {
			expect(b.mondayOf('2026-12-17')).toBe('2026-12-14'); // Thursday
			expect(b.mondayOf('2026-12-14')).toBe('2026-12-14'); // Monday
			expect(b.mondayOf('2026-12-20')).toBe('2026-12-14'); // Sunday
			expect(b.mondayOf('2027-01-01')).toBe('2026-12-28'); // across the year
		});
	});

	describe('personFromRow', () => {
		it('today is their own today_key; the week runs Monday to today', () => {
			const p = b.personFromRow(
				row({
					days: {
						'2026-12-11': 9, // last Friday: not this week
						'2026-12-13': 4, // last Sunday: not this week
						'2026-12-14': 1.25, // Monday
						'2026-12-16': 2,
						'2026-12-17': 0.5 // today
					}
				})
			);
			expect(p.today).toBe(0.5);
			expect(p.week).toBe(3.75);
			expect(p.allTime).toBe(10);
		});

		it('on a Monday the week is just today', () => {
			const p = b.personFromRow(row({ today_key: '2026-12-14', days: { '2026-12-13': 3, '2026-12-14': 1 } }));
			expect(p.week).toBe(1);
			expect(p.today).toBe(1);
		});

		it('accepts numeric strings (Postgres numeric) and rounds sums to the hundredth', () => {
			const p = b.personFromRow(
				row({ total_hours: '12.34', days: { '2026-12-15': '0.1', '2026-12-16': '0.2' }, current_streak: 3 })
			);
			expect(p.allTime).toBe(12.34);
			expect(p.week).toBe(0.3);
			expect(p.streak).toBe(3);
		});

		it('copies only the fields the board shows', () => {
			const leaky = {
				...row({ handle: 'alice' }),
				user_id: '00000000-0000-0000-0000-000000000001',
				timezone: 'Europe/Amsterdam',
				habit: 'secret',
				email: 'a@example.com'
			} as BoardRow;
			const p = b.personFromRow(leaky);
			expect(Object.keys(p).sort()).toEqual(
				['allTime', 'days', 'handle', 'id', 'name', 'streak', 'studyingSince', 'today', 'todayKey', 'week'].sort()
			);
			const json = JSON.stringify(b.buildBoard([leaky], new Date('2026-12-17T12:00:00Z')));
			expect(json).not.toMatch(/user_id|timezone|secret|example\.com|0000-0000/);
		});

		it('missing days and streak are zeros, not errors', () => {
			const p = b.personFromRow(row({ days: null, current_streak: null, total_hours: 0 }));
			expect(p).toMatchObject({ today: 0, week: 0, allTime: 0, streak: 0, days: {} });
		});
	});

	describe('rank', () => {
		const people = [
			b.personFromRow(row({ display_name: 'Cleo', total_hours: 5, days: { '2026-12-17': 2 } }), 0),
			b.personFromRow(row({ display_name: 'Abe', total_hours: 50, days: { '2026-12-17': 1 } }), 1),
			b.personFromRow(row({ display_name: 'Bea', total_hours: 20, days: { '2026-12-17': 2, '2026-12-15': 4 } }), 2),
			b.personFromRow(row({ display_name: 'Dan', total_hours: 0, days: {} }), 3)
		];

		it('orders by hours, most first, ties by name, sharing the rank', () => {
			expect(b.rank(people, 'today')).toEqual([
				{ rank: 1, id: 2, name: 'Bea', handle: null, hours: 2 },
				{ rank: 1, id: 0, name: 'Cleo', handle: null, hours: 2 },
				{ rank: 3, id: 1, name: 'Abe', handle: null, hours: 1 },
				{ rank: 4, id: 3, name: 'Dan', handle: null, hours: 0 }
			]);
		});

		it('ranks each metric on its own', () => {
			expect(b.rank(people, 'week').map((e) => [e.rank, e.name])).toEqual([
				[1, 'Bea'],
				[2, 'Cleo'],
				[3, 'Abe'],
				[4, 'Dan']
			]);
			expect(b.rank(people, 'allTime').map((e) => [e.rank, e.name])).toEqual([
				[1, 'Abe'],
				[2, 'Bea'],
				[3, 'Cleo'],
				[4, 'Dan']
			]);
		});

		it('everyone at zero shares first place', () => {
			const zero = ['B', 'A', 'C'].map((n) => b.personFromRow(row({ display_name: n, total_hours: 0 })));
			expect(b.rank(zero, 'today').map((e) => [e.rank, e.name])).toEqual([
				[1, 'A'],
				[1, 'B'],
				[1, 'C']
			]);
		});

		it('hours equal to the hundredth tie', () => {
			const ps = [
				{ ...people[0], name: 'X', today: 1.004 },
				{ ...people[0], name: 'Y', today: 0.996 }
			];
			expect(b.rank(ps, 'today').map((e) => [e.rank, e.hours])).toEqual([
				[1, 1],
				[1, 1]
			]);
		});

		it('people with the same name stay apart, by id', () => {
			const twins = [
				b.personFromRow(row({ display_name: 'Sam', days: { '2026-12-17': 1 } }), 0),
				b.personFromRow(row({ display_name: 'Sam', days: { '2026-12-17': 3 } }), 1)
			];
			expect(b.rank(twins, 'today').map((e) => [e.rank, e.id, e.hours])).toEqual([
				[1, 1, 3],
				[2, 0, 1]
			]);
		});

		it('an empty board ranks nobody', () => {
			expect(b.rank([], 'today')).toEqual([]);
		});
	});

	describe('studyingNow and live time', () => {
		const now = new Date('2026-12-17T12:00:00Z');
		const a = b.personFromRow(row({ display_name: 'Ann', studying_since: '2026-12-17T11:30:00Z', days: { '2026-12-17': 1 } }), 0);
		const z = b.personFromRow(row({ display_name: 'Zed', studying_since: '2026-12-17T10:00:00Z', days: { '2026-12-17': 1.2 } }), 1);
		const idle = b.personFromRow(row({ display_name: 'Ida', days: { '2026-12-17': 1.4 } }), 2);

		it('lists only running timers, longest first', () => {
			expect(b.studyingNow([a, idle, z])).toEqual([
				{ id: 1, name: 'Zed', handle: null, since: '2026-12-17T10:00:00.000Z' },
				{ id: 0, name: 'Ann', handle: null, since: '2026-12-17T11:30:00.000Z' }
			]);
		});

		it('withLive adds the running timer to today, week and all time', () => {
			const live = b.withLive(a, now);
			expect(b.liveSeconds(a, now)).toBe(1800);
			expect(live.today).toBeCloseTo(1.5);
			expect(live.week).toBeCloseTo(1.5);
			expect(live.allTime).toBeCloseTo(10.5);
			expect(b.withLive(idle, now)).toBe(idle);
		});

		it('a running timer can move someone up', () => {
			expect(b.rank([a, idle], 'today').map((e) => e.name)).toEqual(['Ida', 'Ann']);
			expect(b.rank([a, idle].map((p) => b.withLive(p, now)), 'today').map((e) => e.name)).toEqual(['Ann', 'Ida']);
		});

		it('a clock behind studying_since does not count backwards', () => {
			expect(b.liveSeconds(a, new Date('2026-12-17T11:00:00Z'))).toBe(0);
		});
	});

	describe('buildBoard', () => {
		// public_leaderboard() gives 6 decimals. Rounded per day, Ann's four days
		// were 4.00 h against Bob's 4.01, and widgets had them the wrong way round.
		it('adds seconds up before rounding: 4 x 3617 s is more than 14419 s', () => {
			const h = (secs: number) => (secs / 3600).toFixed(6);
			const days = Object.fromEntries(['14', '15', '16', '17'].map((d) => [`2026-12-${d}`, h(3617)]));
			const board = b.buildBoard(
				[
					row({ display_name: 'Bob', total_hours: h(14419), days: { '2026-12-14': h(14419) } }),
					row({ display_name: 'Ann', total_hours: h(4 * 3617), days })
				],
				new Date('2026-12-17T12:00:00Z')
			);
			expect(board.rankings.week.map((e) => [e.rank, e.name, e.hours])).toEqual([
				[1, 'Ann', 4.02],
				[2, 'Bob', 4.01]
			]);
			expect(board.people[1].days['2026-12-14']).toBe(1); // two decimals, as widgets know it
		});

		it('puts people, the three rankings and who studies now in one reply', () => {
			const now = new Date('2026-12-17T12:00:00Z');
			const board = b.buildBoard(
				[
					row({ display_name: 'Ann', handle: 'ann', total_hours: 3, days: { '2026-12-17': 3 }, current_streak: 4 }),
					row({ display_name: 'Bo', total_hours: 8, days: { '2026-12-16': 2 }, studying_since: '2026-12-17T11:00:00Z' })
				],
				now
			);
			expect(board.generatedAt).toBe('2026-12-17T12:00:00.000Z');
			expect(board.people.map((p) => [p.id, p.name])).toEqual([
				[0, 'Ann'],
				[1, 'Bo']
			]);
			expect(board.rankings.today[0]).toEqual({ rank: 1, id: 0, name: 'Ann', handle: 'ann', hours: 3 });
			expect(board.rankings.week.map((e) => e.name)).toEqual(['Ann', 'Bo']);
			expect(board.rankings.allTime.map((e) => e.name)).toEqual(['Bo', 'Ann']);
			expect(board.studyingNow).toEqual([{ id: 1, name: 'Bo', handle: null, since: '2026-12-17T11:00:00.000Z' }]);
		});
	});

	// The same table is in internal/board/data_test.go: app and website write
	// hours the same way.
	it('formatHours writes hours as the app does', () => {
		const want: [number, string][] = [
			[0, '0m'], [45, '45m'], [59, '59m'], [60, '1.0h'], [62, '1.0h'], [63, '1.1h'], [65, '1.1h'], [75, '1.3h'],
			[747, '12.5h'], [5996, '99.9h'], [5997, '100h'], [6029, '100h'], [6030, '101h'], [6040, '101h']
		];
		for (const [minutes, text] of want) expect(b.formatHours(minutes)).toBe(text);
	});

	describe('readAll', () => {
		// A server that never answers with more than `cap` rows.
		const server = (n: number, cap: number) => async (from: number, to: number) =>
			Array.from({ length: n }, (_, i) => i).slice(from, Math.min(to + 1, from + cap));

		it('gets every row past the row cap, once and in order', async () => {
			for (const n of [0, 1, 999, 1000, 1001, 3000, 3001]) {
				for (const cap of [1000, 10000]) {
					expect(await b.readAll(server(n, cap))).toEqual(Array.from({ length: n }, (_, i) => i));
				}
			}
		});
	});
});
