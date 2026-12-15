// Shapes used by the stats computations. They match the rows of the sessions,
// habits and live_state tables (the public_* views were removed in
// 20261216000003_close_public_raw_tables; the stats endpoint uses these too).

export interface PublicSession {
	habit_id: number;
	actual_seconds: number;
	overtime_seconds: number;
	completed: boolean;
	start_time: string; // ISO8601 (timestamptz)
}

export interface PublicHabit {
	id: number;
	name: string;
	color: string;
	counts_for_streak: boolean;
}

export interface PublicLiveState {
	active: boolean;
	state: string; // idle | running | paused | overtime
	habit_id: number | null;
	planned_minutes: number;
	started_at: string | null;
	elapsed_base_seconds: number;
	source: string; // terminal | ios
	updated_at: string | null;
}

export interface DailyEntry {
	date: string; // YYYY-MM-DD (effective day)
	hours: number;
}

export interface HabitWeek {
	habitName: string;
	color: string;
	daily: number[]; // 7 elements, Mon..Sun
}

export interface StreakResult {
	currentStreak: number;
	leewayUsedWeek: number;
	leewayRemaining: number;
	leewayPerWeek: number;
}

export interface LiveDerived {
	state: string; // running | paused | overtime
	habitId: number | null;
	source: string;
	remainingSeconds: number;
	overtimeSeconds: number;
	isOvertime: boolean;
	progress: number; // 0..1
	plannedMinutes: number;
}
