// The public /<handle> page reads the stats endpoint
// (supabase/functions/stats), which returns only totals for a member who
// finished setup. Visitors cannot read raw tables any more (migration
// 20261216000003_close_public_raw_tables), so there is no Realtime here: the
// page polls, and between polls the running clock is advanced locally.

import { SUPABASE_URL, SUPABASE_ANON_KEY } from './config';
import type { DailyEntry, HabitWeek, LiveDerived, StreakResult } from './stats';

export interface EndpointNow {
	working: boolean;
	state?: string;
	habit?: string | null;
	color?: string | null;
	remainingSeconds?: number;
	overtimeSeconds?: number;
	isOvertime?: boolean;
	plannedMinutes?: number;
	source?: string;
}

export interface Subject {
	habit: string;
	color: string;
	today: number;
	week: number;
	allTime: number;
	/** Hours Monday..Sunday of this week. */
	daily: number[];
}
export type BestDay = { date: string; hours: number };

export interface PublicStats {
	handle: string;
	now: EndpointNow;
	today: number;
	week: number;
	allTime: number;
	streak: { current: number; longest?: number; leewayUsedWeek?: number; leewayRemaining: number; leewayPerWeek: number };
	heatmap: DailyEntry[];
	weekByHabit: { habit: string; color: string; daily: number[] }[];
	// The fuller profile. Optional: an endpoint deployed before it lacks them,
	// and the page then shows only what it has.
	todayKey?: string;
	weekStart?: string;
	weekDays?: { date: string; hours: number }[];
	subjects?: Subject[];
	averagePerDay?: number;
	bestDay?: { week: BestDay | null; allTime: BestDay | null };
	goal?: { minutes: number; todayHours: number; progress: number; daysHitThisWeek: number };
	generatedAt: string;
}

/** Fetch a public handle's stats. null = no such public handle. Throws on other errors. */
export async function fetchPublicStats(handle: string): Promise<PublicStats | null> {
	const res = await fetch(`${SUPABASE_URL}/functions/v1/stats?handle=${encodeURIComponent(handle)}`, {
		headers: { apikey: SUPABASE_ANON_KEY }
	});
	if (res.status === 404) return null;
	if (!res.ok) throw new Error(`stats endpoint: ${res.status}`);
	return (await res.json()) as PublicStats;
}

export function toStreak(s: PublicStats): StreakResult {
	return {
		currentStreak: s.streak.current,
		leewayUsedWeek: s.streak.leewayUsedWeek ?? s.streak.leewayPerWeek - s.streak.leewayRemaining,
		leewayRemaining: s.streak.leewayRemaining,
		leewayPerWeek: s.streak.leewayPerWeek
	};
}

export function toWeeks(s: PublicStats): HabitWeek[] {
	return s.weekByHabit.map((w) => ({ habitName: w.habit, color: w.color, daily: w.daily }));
}

/**
 * The live clock at `now`, from the endpoint's snapshot at generatedAt: a
 * running or overtime timer keeps counting, a paused one stays frozen.
 */
export function liveAt(s: PublicStats, now: Date): LiveDerived | null {
	const n = s.now;
	if (!n.working || !n.state || n.plannedMinutes == null) return null;
	const planned = Math.max(1, n.plannedMinutes * 60);
	const atSnapshot = planned - (n.remainingSeconds ?? 0) + (n.overtimeSeconds ?? 0);
	const running = n.state === 'running' || n.state === 'overtime';
	const since = Math.max(0, Math.floor((now.getTime() - new Date(s.generatedAt).getTime()) / 1000));
	const elapsed = atSnapshot + (running ? since : 0);
	const isOvertime = n.state === 'overtime' || elapsed >= planned;
	return {
		state: n.state,
		habitId: null,
		source: n.source ?? '',
		remainingSeconds: Math.max(0, planned - elapsed),
		overtimeSeconds: Math.max(0, elapsed - planned),
		isOvertime,
		progress: isOvertime ? 1 : Math.min(1, Math.max(0, elapsed / planned)),
		plannedMinutes: n.plannedMinutes
	};
}

/** Hours as 1h 05m / 45m, the board's style. */
export function hm(h: number): string {
	const m = Math.floor(h * 60 + 1e-9);
	return m >= 60 ? `${Math.floor(m / 60)}h ${String(m % 60).padStart(2, '0')}m` : `${m}m`;
}

/** 'Thu 17 Dec' from a YYYY-MM-DD day key (no time zone involved). */
export function dayLabel(key: string): string {
	return new Date(`${key}T00:00:00Z`).toLocaleDateString('en-GB', {
		weekday: 'short',
		day: 'numeric',
		month: 'short',
		timeZone: 'UTC'
	});
}
