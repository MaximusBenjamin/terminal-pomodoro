<script lang="ts">
	import { page } from '$app/stores';
	import { onMount } from 'svelte';
	import { fetchPublicStats, liveAt, toStreak, toWeeks, type PublicStats } from '$lib/publicStats';
	import type { PublicHabit, StreakResult } from '$lib/stats';
	import NowWorkingCard from '$lib/components/NowWorkingCard.svelte';
	import TotalsRow from '$lib/components/TotalsRow.svelte';
	import StreakCard from '$lib/components/StreakCard.svelte';
	import Heatmap from '$lib/components/Heatmap.svelte';
	import SubjectBreakdown from '$lib/components/SubjectBreakdown.svelte';
	import WeekFacts from '$lib/components/WeekFacts.svelte';
	import WeekByHabit from '$lib/components/WeekByHabit.svelte';

	const handle = $derived($page.params.handle);
	const widget = $derived($page.url.searchParams.get('widget')); // e.g. ?widget=now for OBS

	// How often to re-read the endpoint (it caches replies for 30 s).
	const POLL_MS = 30000;

	let data = $state<PublicStats | null>(null);
	let loading = $state(true);
	let notFound = $state(false);
	let now = $state(new Date());

	async function load(h: string) {
		try {
			const d = await fetchPublicStats(h);
			if (h !== handle) return; // the handle changed while loading
			notFound = d === null;
			data = d;
		} catch {
			// keep showing the last good data; the next poll retries
		} finally {
			loading = false;
		}
	}

	onMount(() => {
		const clock = setInterval(() => (now = new Date()), 1000);
		const poll = setInterval(() => handle && load(handle), POLL_MS);
		// On refocus the 1 s clock may have been throttled: snap it and re-read.
		const onFocus = () => {
			if (document.visibilityState === 'hidden') return;
			now = new Date();
			if (handle) load(handle);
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

	// (Re)load whenever the handle changes.
	$effect(() => {
		if (handle) {
			loading = true;
			data = null;
			load(handle);
		}
	});

	const live = $derived(data ? liveAt(data, now) : null);
	const liveHabit: PublicHabit | null = $derived(
		data?.now.working ? { id: 0, name: data.now.habit ?? 'focus', color: data.now.color ?? '', counts_for_streak: true } : null
	);
	const streak: StreakResult = $derived(
		data ? toStreak(data) : { currentStreak: 0, leewayUsedWeek: 0, leewayRemaining: 0, leewayPerWeek: 0 }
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
		<p><a href="/board">← leaderboard</a></p>
	</div>
{:else if data}
	{#if widget === 'now'}
		<!-- OBS single-widget mode -->
		<div class="widget"><NowWorkingCard {live} habit={liveHabit} /></div>
	{:else}
		<main>
			<header>
				<div class="brand"><a href="/board" class="back" title="back to the leaderboard">← leaderboard</a></div>
				<div class="who">@{data.handle}</div>
			</header>

			<NowWorkingCard {live} habit={liveHabit} />
			<TotalsRow today={data.today} week={data.week} allTime={data.allTime} />

			<div class="row">
				<StreakCard {streak} longest={data.streak.longest ?? null} />
			</div>
			<WeekFacts {data} />

			<Heatmap entries={data.heatmap} />
			<WeekByHabit weeks={toWeeks(data)} />
			{#if data.subjects}<SubjectBreakdown subjects={data.subjects} />{/if}

			<footer class="muted">
				updates every 30&nbsp;s · days start at 4&nbsp;AM in their time zone
				<span class="privacy">· <a href="/privacy">privacy</a></span>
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
	.back {
		font-size: 1rem;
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
