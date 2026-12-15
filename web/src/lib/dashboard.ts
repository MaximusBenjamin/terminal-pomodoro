import { supabase } from './supabase';
import type { PublicSession, PublicHabit, PublicLiveState, PublicProfile } from './stats';

export interface DashboardData {
	userId: string;
	profile: PublicProfile;
	habits: PublicHabit[];
	sessions: PublicSession[];
	live: PublicLiveState | null;
}

/** Resolve a public handle and load its curated stats data. Null if not found / not public. */
export async function loadDashboard(handle: string): Promise<DashboardData | null> {
	const { data: prof } = await supabase
		.from('public_profile')
		.select('user_id, public_handle, leeway_days_per_week')
		.eq('public_handle', handle)
		.maybeSingle();
	if (!prof) return null;

	const userId = prof.user_id as string;
	const [habitsRes, sessionsRes, liveRes] = await Promise.all([
		supabase.from('public_habits').select('id, name, color, counts_for_streak').eq('user_id', userId),
		supabase
			.from('public_sessions')
			.select('habit_id, actual_seconds, overtime_seconds, completed, start_time')
			.eq('user_id', userId)
			.order('start_time', { ascending: false }),
		supabase
			.from('public_live_state')
			.select('active, state, habit_id, planned_minutes, started_at, elapsed_base_seconds, source, updated_at')
			.eq('user_id', userId)
			.maybeSingle()
	]);

	return {
		userId,
		profile: {
			public_handle: prof.public_handle as string,
			leeway_days_per_week: prof.leeway_days_per_week as number
		},
		habits: (habitsRes.data ?? []) as PublicHabit[],
		sessions: (sessionsRes.data ?? []) as PublicSession[],
		live: (liveRes.data ?? null) as PublicLiveState | null
	};
}

export async function fetchSessions(userId: string): Promise<PublicSession[]> {
	const { data } = await supabase
		.from('public_sessions')
		.select('habit_id, actual_seconds, overtime_seconds, completed, start_time')
		.eq('user_id', userId)
		.order('start_time', { ascending: false });
	return (data ?? []) as PublicSession[];
}

export async function fetchHabits(userId: string): Promise<PublicHabit[]> {
	const { data } = await supabase
		.from('public_habits')
		.select('id, name, color, counts_for_streak')
		.eq('user_id', userId);
	return (data ?? []) as PublicHabit[];
}

export async function fetchLive(userId: string): Promise<PublicLiveState | null> {
	const { data } = await supabase
		.from('public_live_state')
		.select('active, state, habit_id, planned_minutes, started_at, elapsed_base_seconds, source, updated_at')
		.eq('user_id', userId)
		.maybeSingle();
	return (data ?? null) as PublicLiveState | null;
}

export interface DashboardHandlers {
	onSessions: () => void;
	onHabits: () => void;
	onLive: () => void;
	/**
	 * Called every time the channel (re)subscribes — on initial connect AND after
	 * any reconnect (sleep, network blip, Realtime restart). postgres_changes are
	 * only delivered while subscribed, so anything that changed during a drop is
	 * never replayed; use this to re-pull and catch up.
	 */
	onResubscribe?: () => void;
}

/**
 * Subscribe to the owner's realtime changes. The browser subscribes to the raw
 * tables (you can't subscribe to a view); the anon RLS policies ensure only
 * this public user's row changes are delivered.
 */
export function subscribeDashboard(userId: string, h: DashboardHandlers) {
	return supabase
		.channel(`public:${userId}`)
		.on(
			'postgres_changes',
			{ event: '*', schema: 'public', table: 'sessions', filter: `user_id=eq.${userId}` },
			h.onSessions
		)
		.on(
			'postgres_changes',
			{ event: '*', schema: 'public', table: 'habits', filter: `user_id=eq.${userId}` },
			h.onHabits
		)
		.on(
			'postgres_changes',
			{ event: '*', schema: 'public', table: 'live_state', filter: `user_id=eq.${userId}` },
			h.onLive
		)
		.subscribe((status) => {
			if (status === 'SUBSCRIBED') h.onResubscribe?.();
		});
}
