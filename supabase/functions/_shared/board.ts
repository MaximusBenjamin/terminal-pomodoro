// The public leaderboard: shaping the rows of public_leaderboard() (migration
// 20261221000000_public_leaderboard.sql) into the board JSON, and ranking.
//
// VENDORED copy of web/src/lib/board.ts for the edge function (Deno cannot
// import from web/). KEEP IN SYNC: web/src/lib/board.test.ts runs every test
// against both copies.
//
// Framework-free: the endpoint uses it to build its replies, the /board page
// takes its types from it, and widgets may copy it.

/** One row as public_leaderboard() returns it (everyone who finished setup). */
export interface BoardRow {
	display_name: string;
	handle: string | null;
	today_key: string;
	total_hours: number | string;
	days: Record<string, number | string> | null;
	current_streak: number | null;
	studying_since: string | null;
}

/** One person on the board. Hours are finished sessions only. */
export interface BoardPerson {
	/**
	 * Their place in `people` (0-based), to join rankings to people. Names
	 * need not be unique. Steady between replies while nobody joins or
	 * leaves the board; not a user id.
	 */
	id: number;
	name: string;
	handle: string | null;
	/** Their own day (4:00 day start in their time zone), YYYY-MM-DD. */
	todayKey: string;
	today: number;
	/** Monday to today, by their own days. */
	week: number;
	allTime: number;
	streak: number;
	/** ISO time the running timer started (pauses taken out), or null. */
	studyingSince: string | null;
	/** Hours per day for their last 7 days, only days with time. */
	days: Record<string, number>;
}

export interface RankEntry {
	/** 1-based; people with equal hours share a rank (1, 2, 2, 4). */
	rank: number;
	id: number;
	name: string;
	handle: string | null;
	hours: number;
}

export interface StudyingEntry {
	id: number;
	name: string;
	handle: string | null;
	since: string;
}

export interface Board {
	generatedAt: string;
	people: BoardPerson[];
	rankings: { today: RankEntry[]; week: RankEntry[]; allTime: RankEntry[] };
	studyingNow: StudyingEntry[];
}

export type Metric = 'today' | 'week' | 'allTime';

export const round2 = (n: number) => Math.round(n * 100) / 100;

const num = (v: unknown) => {
	const n = typeof v === 'number' ? v : Number(v);
	return Number.isFinite(n) ? n : 0;
};

/** The Monday on or before a YYYY-MM-DD day key. */
export function mondayOf(key: string): string {
	const d = new Date(`${key}T00:00:00Z`);
	const back = (d.getUTCDay() + 6) % 7; // Monday 0 ... Sunday 6
	return new Date(d.getTime() - back * 86400000).toISOString().slice(0, 10);
}

/**
 * A row into a person. Copies only the fields the board shows, so anything
 * else a row might carry never reaches the reply.
 */
export function personFromRow(row: BoardRow, id = 0): BoardPerson {
	const todayKey = String(row.today_key).slice(0, 10);
	const monday = mondayOf(todayKey);
	const days: Record<string, number> = {};
	let today = 0;
	let week = 0;
	for (const [k, v] of Object.entries(row.days ?? {})) {
		const key = k.slice(0, 10);
		if (key > todayKey) continue;
		const h = num(v);
		days[key] = h;
		if (key === todayKey) today += h;
		if (key >= monday) week += h;
	}
	return {
		id,
		name: String(row.display_name ?? 'Someone'),
		handle: row.handle ? String(row.handle) : null,
		todayKey,
		today: round2(today),
		week: round2(week),
		allTime: round2(num(row.total_hours)),
		streak: Math.max(0, Math.trunc(num(row.current_streak))),
		studyingSince: row.studying_since ? new Date(row.studying_since).toISOString() : null,
		days
	};
}

/**
 * Everyone ranked by one metric: most hours first, ties by name. People
 * with equal hours (to the hundredth) share a rank and the next rank skips.
 */
export function rank(people: BoardPerson[], metric: Metric): RankEntry[] {
	const sorted = people
		.map((p) => ({ id: p.id, name: p.name, handle: p.handle, hours: round2(p[metric]) }))
		.sort((a, b) => b.hours - a.hours || a.name.localeCompare(b.name) || a.id - b.id);
	let prev = NaN;
	let prevRank = 0;
	return sorted.map((e, i) => {
		const r = e.hours === prev ? prevRank : i + 1;
		prev = e.hours;
		prevRank = r;
		return { rank: r, ...e };
	});
}

/** Who has a timer running, longest-running first. */
export function studyingNow(people: BoardPerson[]): StudyingEntry[] {
	return people
		.filter((p) => p.studyingSince)
		.map((p) => ({ id: p.id, name: p.name, handle: p.handle, since: p.studyingSince! }))
		.sort((a, b) => a.since.localeCompare(b.since) || a.name.localeCompare(b.name) || a.id - b.id);
}

/** The endpoint's reply. */
export function buildBoard(rows: BoardRow[], now: Date): Board {
	const people = rows.map((r, i) => personFromRow(r, i));
	return {
		generatedAt: now.toISOString(),
		people,
		rankings: {
			today: rank(people, 'today'),
			week: rank(people, 'week'),
			allTime: rank(people, 'allTime')
		},
		studyingNow: studyingNow(people)
	};
}

/** Seconds a running timer has run at `now` (0 when none runs). */
export function liveSeconds(p: BoardPerson, now: Date): number {
	if (!p.studyingSince) return 0;
	return Math.max(0, Math.floor((now.getTime() - new Date(p.studyingSince).getTime()) / 1000));
}

/**
 * The person with their running timer's time added to today, this week and
 * all time, as the board page shows it between polls. The session itself is
 * saved when it ends; until then this is the only place its time shows.
 */
export function withLive(p: BoardPerson, now: Date): BoardPerson {
	const h = liveSeconds(p, now) / 3600;
	if (h === 0) return p;
	return { ...p, today: p.today + h, week: p.week + h, allTime: p.allTime + h };
}

// The /board page's view: one period, ranked by the rules of board_page()
// (migration 20261224000000_board_page.sql, as limited by 20261226000000):
// only people with time are ranked, a running timer counts, at most 16 hours
// count for today, and equal whole minutes share a rank.

export type Period = 'today' | 'week' | 'all';

export interface PageQuery {
	period: Period;
	/** How many rows to send. */
	show: number;
	/** Part of a name, or '' for the ranked board. */
	find: string;
}

export interface PageRow {
	/** 1-based; null without time in the period (only `find` returns those). */
	rank: number | null;
	id: number;
	name: string;
	handle: string | null;
	minutes: number;
	streak: number;
	studying: boolean;
}

export interface BoardPage {
	generatedAt: string;
	period: Period;
	/** Everyone who finished setup. */
	listed: number;
	/** Those with time in the period. */
	ranked: number;
	/** The leader's minutes, for the bars. */
	top: number;
	/** Rows there are to show: the ranked people, or everyone `find` matches. */
	matches: number;
	/** The first `show` of them. */
	rows: PageRow[];
	/** How many have a timer running. */
	studying: number;
	/** The longest running of them, at most STUDYING_SHOWN. */
	studyingNow: StudyingEntry[];
}

const STUDYING_SHOWN = 5;

export function pageOf(people: BoardPerson[], now: Date, { period, show, find }: PageQuery): BoardPage {
	const metric: Metric = period === 'all' ? 'allTime' : period;
	const scored = people
		.map((p) => {
			const today = Math.min(p.today + liveSeconds(p, now) / 3600, 16);
			return { p, minutes: Math.round((p[metric] - p.today + today) * 60) };
		})
		.sort(
			(a, b) =>
				b.minutes - a.minutes ||
				Number(!!b.p.studyingSince) - Number(!!a.p.studyingSince) ||
				a.p.name.toLowerCase().localeCompare(b.p.name.toLowerCase()) ||
				a.p.id - b.p.id
		);
	let rank = 0;
	const all: PageRow[] = scored.map(({ p, minutes }, i) => {
		if (minutes !== scored[i - 1]?.minutes) rank = i + 1;
		return {
			rank: minutes > 0 ? rank : null,
			id: p.id,
			name: p.name,
			handle: p.handle,
			minutes,
			streak: p.streak,
			studying: !!p.studyingSince
		};
	});
	const ranked = all.filter((r) => r.rank !== null);
	const want = find.trim().toLowerCase();
	const matching = want ? all.filter((r) => r.name.toLowerCase().includes(want)) : ranked;
	const studying = studyingNow(people);
	return {
		generatedAt: now.toISOString(),
		period,
		listed: all.length,
		ranked: ranked.length,
		top: ranked[0]?.minutes ?? 0,
		matches: matching.length,
		rows: matching.slice(0, show),
		studying: studying.length,
		studyingNow: studying.slice(0, STUDYING_SHOWN)
	};
}

/**
 * Every row of a read the server cuts at its row cap (supabase/config.toml
 * max_rows, 1000 or more): without this, person 1001 is not on the board.
 */
export async function readAll<T>(read: (from: number, to: number) => Promise<T[]>): Promise<T[]> {
	const all: T[] = [];
	for (;;) {
		const rows = await read(all.length, all.length + 999);
		all.push(...rows);
		if (rows.length < 1000) return all;
	}
}
