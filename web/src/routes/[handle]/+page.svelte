<script lang="ts">
	import { page } from '$app/stores';
	import { onMount, onDestroy } from 'svelte';
	import { STATS_TZ } from '$lib/config';
	import {
		loadDashboard,
		subscribeDashboard,
		fetchSessions,
		fetchHabits,
		fetchLive,
		type DashboardData
	} from '$lib/dashboard';
	import {
		todayHours,
		weekHours,
		allTimeHours,
		dailyHoursForYear,
		weekByHabit,
		calculateStreak,
		deriveLive,
		type StreakResult
	} from '$lib/stats';
	import NowWorkingCard from '$lib/components/NowWorkingCard.svelte';
	import TotalsRow from '$lib/components/TotalsRow.svelte';
	import StreakCard from '$lib/components/StreakCard.svelte';
	import Heatmap from '$lib/components/Heatmap.svelte';
	import WeekByHabit from '$lib/components/WeekByHabit.svelte';

	const handle = $derived($page.params.handle);
	const widget = $derived($page.url.searchParams.get('widget')); // e.g. ?widget=now for OBS

	let data = $state<DashboardData | null>(null);
	let loading = $state(true);
	let notFound = $state(false);
	let now = $state(new Date());

	let channel: ReturnType<typeof subscribeDashboard> | null = null;

	function teardown() {
		if (channel) {
			channel.unsubscribe();
			channel = null;
		}
	}

	/**
	 * Re-pull everything for the current user. Used by the realtime resubscribe
	 * catch-up, the low-frequency safety poll, and the refocus handler — any of
	 * which may run while the realtime channel is dropped, so the page can't get
	 * stuck on stale data until a manual reload.
	 */
	async function refreshAll() {
		if (!data) return;
		const uid = data.userId;
		const [sessions, habits, liveRow] = await Promise.all([
			fetchSessions(uid),
			fetchHabits(uid),
			fetchLive(uid)
		]);
		// The handle may have changed (data reset/reloaded) while awaiting.
		if (data && data.userId === uid) {
			data = { ...data, sessions, habits, live: liveRow };
		}
	}

	async function init(h: string) {
		loading = true;
		notFound = false;
		teardown();
		const d = await loadDashboard(h);
		if (!d) {
			notFound = true;
			loading = false;
			return;
		}
		data = d;
		loading = false;
		channel = subscribeDashboard(d.userId, {
			onSessions: async () => {
				if (data) data = { ...data, sessions: await fetchSessions(data.userId) };
			},
			onHabits: async () => {
				if (data) data = { ...data, habits: await fetchHabits(data.userId) };
			},
			onLive: async () => {
				if (data) data = { ...data, live: await fetchLive(data.userId) };
			},
			// On every (re)subscribe, replay anything missed while the socket was down.
			onResubscribe: () => {
				refreshAll();
			}
		});
	}

	onMount(() => {
		const clock = setInterval(() => (now = new Date()), 1000);
		// Low-frequency safety poll, independent of the realtime channel: if the
		// socket is dropped (and its resubscribe never fires) this still pulls
		// fresh data so the page can't sit stale until a manual reload.
		const poll = setInterval(() => refreshAll(), 30000);
		// On refocus, the 1s clock may have been throttled while hidden and the
		// socket may have dropped — snap the clock to real time and re-pull.
		const onFocus = () => {
			if (document.visibilityState === 'hidden') return;
			now = new Date();
			refreshAll();
		};
		document.addEventListener('visibilitychange', onFocus);
		window.addEventListener('focus', onFocus);
		return () => {
			clearInterval(clock);
			clearInterval(poll);
			document.removeEventListener('visibilitychange', onFocus);
			window.removeEventListener('focus', onFocus);
		};
	});
	onDestroy(teardown);

	// (Re)load whenever the handle changes.
	$effect(() => {
		if (handle) init(handle);
	});

	const habitsById = $derived(new Map((data?.habits ?? []).map((h) => [h.id, h])));
	const live = $derived(data ? deriveLive(data.live, now) : null);
	const liveHabit = $derived(live && live.habitId != null ? (habitsById.get(live.habitId) ?? null) : null);
	const today = $derived(data ? todayHours(data.sessions, STATS_TZ, now) : 0);
	const week = $derived(data ? weekHours(data.sessions, STATS_TZ, now) : 0);
	const allTime = $derived(data ? allTimeHours(data.sessions) : 0);
	const heat = $derived(data ? dailyHoursForYear(data.sessions, STATS_TZ, now) : []);
	const weekBars = $derived(data ? weekByHabit(data.sessions, data.habits, STATS_TZ, now) : []);
	const streak: StreakResult = $derived(
		data
			? calculateStreak(data.sessions, data.habits, data.profile.leeway_days_per_week, STATS_TZ, now)
			: { currentStreak: 0, leewayUsedWeek: 0, leewayRemaining: 0, leewayPerWeek: 0 }
	);
</script>

<svelte:head>
	<title>{handle} · tpom</title>
</svelte:head>

{#if loading}
	<div class="state muted">Loading…</div>
{:else if notFound}
	<div class="state">
		<h1>Not found</h1>
		<p class="muted">No public stats for “{handle}”.</p>
	</div>
{:else if data}
	{#if widget === 'now'}
		<!-- OBS single-widget mode -->
		<div class="widget"><NowWorkingCard {live} habit={liveHabit} /></div>
	{:else}
		<main>
			<header>
				<div class="brand">tpom</div>
				<div class="who">@{data.profile.public_handle}</div>
			</header>

			<NowWorkingCard {live} habit={liveHabit} />
			<TotalsRow {today} {week} {allTime} />

			<div class="row">
				<StreakCard {streak} />
			</div>

			<Heatmap entries={heat} />
			<WeekByHabit weeks={weekBars} />

			<footer class="muted">
				live · times in {STATS_TZ} · day boundary 4&nbsp;AM
			</footer>
		</main>
	{/if}
{/if}

<style>
	main {
		max-width: 860px;
		margin: 0 auto;
		padding: 32px 20px 64px;
		display: flex;
		flex-direction: column;
		gap: 18px;
	}
	header {
		display: flex;
		align-items: baseline;
		justify-content: space-between;
		margin-bottom: 6px;
	}
	.brand {
		font-size: 1.3rem;
		font-weight: 700;
		color: var(--accent);
	}
	.who {
		color: var(--muted);
	}
	.row {
		display: grid;
		gap: 18px;
	}
	.state {
		max-width: 860px;
		margin: 0 auto;
		padding: 64px 20px;
		text-align: center;
	}
	.widget {
		padding: 16px;
	}
	footer {
		text-align: center;
		font-size: 0.75rem;
		margin-top: 8px;
	}
</style>
