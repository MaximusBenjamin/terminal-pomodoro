<script lang="ts">
	import { page } from '$app/stores';
	import { onMount } from 'svelte';
	import { fetchBoard, BOARD_URL } from '$lib/publicBoard';
	import { rank, studyingNow, withLive, liveSeconds, type Board, type Metric } from '$lib/board';

	// ?view=today|week|all|now shows one card only, e.g. for an embed or OBS.
	const view = $derived($page.url.searchParams.get('view'));

	// How often to re-read the endpoint (it caches replies for 5 s).
	const POLL_MS = 30000;

	let board = $state<Board | null>(null);
	let skewMs = $state(0);
	let failed = $state(false);
	let now = $state(new Date());

	async function load() {
		try {
			const r = await fetchBoard();
			board = r.board;
			skewMs = r.skewMs;
			failed = false;
		} catch {
			// keep showing the last good board; the next poll retries
			if (!board) failed = true;
		}
	}

	onMount(() => {
		load();
		const clock = setInterval(() => (now = new Date()), 1000);
		const poll = setInterval(load, POLL_MS);
		// On refocus the 1 s clock may have been throttled: snap it and re-read.
		const onFocus = () => {
			if (document.visibilityState === 'hidden') return;
			now = new Date();
			load();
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

	// The server's clock now, so running timers do not depend on this device's.
	const serverNow = $derived(new Date(now.getTime() + skewMs));
	// Running timers count towards today, this week and all time on the page.
	const people = $derived(board ? board.people.map((p) => withLive(p, serverNow)) : []);
	const studying = $derived(board ? studyingNow(board.people) : []);
	const byId = $derived(new Map(people.map((p) => [p.id, p])));

	const boards: { metric: Metric; key: string; title: string }[] = [
		{ metric: 'today', key: 'today', title: 'today' },
		{ metric: 'week', key: 'week', title: 'this week' },
		{ metric: 'allTime', key: 'all', title: 'all time' }
	];

	const hm = (h: number) => {
		const m = Math.floor(h * 60 + 1e-9);
		return m >= 60 ? `${Math.floor(m / 60)}h ${String(m % 60).padStart(2, '0')}m` : `${m}m`;
	};
	const hours = (h: number) => (h >= 100 ? `${Math.floor(h)}h` : `${(Math.floor(h * 10 + 1e-9) / 10).toFixed(1)}h`);
	const clock = (s: number) => {
		const h = Math.floor(s / 3600);
		const m = Math.floor((s % 3600) / 60);
		const sec = s % 60;
		const mmss = `${String(m).padStart(2, '0')}:${String(sec).padStart(2, '0')}`;
		return h > 0 ? `${h}:${mmss}` : mmss;
	};

</script>

<svelte:head>
	<title>leaderboard · tpom</title>
</svelte:head>

{#snippet who(name: string, handle: string | null)}
	{#if handle}<a href="/{handle}">{name}</a>{:else}{name}{/if}
{/snippet}

{#snippet nowCard()}
	<section class="card now">
		<div class="label">studying now</div>
		{#if studying.length === 0}
			<div class="nobody">
				<span class="dot" style:background="var(--muted)"></span>
				<span class="muted">NOBODY RIGHT NOW</span>
			</div>
		{:else}
			<ul>
				{#each studying as s (s.id)}
					{@const p = byId.get(s.id)}
					<li>
						<span class="dot pulse" style:background="var(--success)"></span>
						<span class="name">{@render who(s.name, s.handle)}</span>
						<span class="clock">{p ? clock(liveSeconds(p, serverNow)) : ''}</span>
					</li>
				{/each}
			</ul>
		{/if}
	</section>
{/snippet}

{#snippet rankCard(metric: Metric, title: string)}
	{@const entries = rank(people, metric)}
	{@const top = Math.max(entries[0]?.hours ?? 0, 0.01)}
	<section class="card ranking">
		<div class="label">{title}</div>
		<ol>
			{#each entries as e (e.id)}
				{@const p = byId.get(e.id)}
				<li class:first={e.rank === 1 && e.hours > 0}>
					<span class="rank">{e.rank}</span>
					<span class="name">
						{@render who(e.name, e.handle)}
						{#if p?.studyingSince}<span class="dot small pulse" style:background="var(--success)" title="studying now"></span>{/if}
						{#if metric === 'today' && p && p.streak > 0}
							<span class="streak" title="current streak">{p.streak}d</span>
						{/if}
					</span>
					<span class="hours">{metric === 'allTime' ? hours(e.hours) : hm(e.hours)}</span>
					<span class="bar"><span style:width="{Math.min(100, (e.hours / top) * 100)}%"></span></span>
				</li>
			{/each}
		</ol>
	</section>
{/snippet}

{#if !board}
	<div class="state muted">
		{#if failed}
			<h1>Could not load the board</h1>
			<p>Retrying every 30 seconds.</p>
		{:else}Loading…{/if}
	</div>
{:else if view}
	<div class="widget">
		{#if view === 'now'}
			{@render nowCard()}
		{:else}
			{#each boards.filter((x) => x.key === view) as b (b.key)}
				{@render rankCard(b.metric, b.title)}
			{/each}
		{/if}
	</div>
{:else}
	<main>
		<header>
			<div class="brand">tpom</div>
			<div class="who">leaderboard</div>
		</header>

		{#if board.people.length === 0}
			<div class="card empty muted">Nobody is on the public board yet.</div>
		{:else}
			{@render nowCard()}
			<div class="grid">
				{#each boards as b (b.key)}
					{@render rankCard(b.metric, b.title)}
				{/each}
			</div>
		{/if}

		<footer class="muted">
			updates every 30&nbsp;s · running timers count live · days start at 4&nbsp;AM in each person's time zone
			· <a href={BOARD_URL}>JSON</a> for your own widget
		</footer>
	</main>
{/if}

<style>
	main {
		max-width: 1080px;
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
	.grid {
		display: grid;
		grid-template-columns: repeat(3, minmax(0, 1fr));
		gap: 18px;
	}
	@media (max-width: 820px) {
		.grid {
			grid-template-columns: 1fr;
		}
	}
	.label {
		font-size: 0.8rem;
		color: var(--muted);
		text-transform: uppercase;
		letter-spacing: 0.1em;
		margin-bottom: 14px;
	}
	ul,
	ol {
		list-style: none;
		margin: 0;
		padding: 0;
		display: flex;
		flex-direction: column;
		gap: 12px;
	}
	.now li,
	.nobody {
		display: flex;
		align-items: center;
		gap: 14px;
	}
	.nobody {
		font-size: 0.75rem;
		font-weight: 700;
		letter-spacing: 0.18em;
	}
	.now .name {
		font-size: 1.15rem;
		font-weight: 600;
		flex: 1;
		min-width: 0;
		overflow: hidden;
		text-overflow: ellipsis;
		white-space: nowrap;
	}
	.clock {
		font-size: 1.6rem;
		font-weight: 600;
		font-variant-numeric: tabular-nums;
		color: var(--fg);
	}
	.dot {
		width: 12px;
		height: 12px;
		border-radius: 50%;
		flex: none;
		display: inline-block;
	}
	.dot.small {
		width: 7px;
		height: 7px;
		margin-left: 6px;
		vertical-align: middle;
	}
	.dot.pulse {
		animation: pulse 1.6s ease-in-out infinite;
	}
	@keyframes pulse {
		0%,
		100% {
			opacity: 1;
		}
		50% {
			opacity: 0.5;
		}
	}
	.ranking li {
		display: grid;
		grid-template-columns: 1.6em minmax(0, 1fr) auto;
		grid-template-rows: auto 4px;
		column-gap: 10px;
		row-gap: 5px;
		align-items: baseline;
	}
	.rank {
		color: var(--muted);
		font-variant-numeric: tabular-nums;
		text-align: right;
	}
	.ranking .name {
		overflow: hidden;
		text-overflow: ellipsis;
		white-space: nowrap;
		color: var(--fg);
	}
	.ranking li.first .rank,
	.ranking li.first .hours {
		color: var(--warning);
	}
	.streak {
		margin-left: 6px;
		font-size: 0.75rem;
		color: var(--muted);
	}
	.hours {
		font-variant-numeric: tabular-nums;
		color: var(--fg);
		font-weight: 600;
	}
	.bar {
		grid-column: 2 / 4;
		height: 4px;
		background: var(--border);
		border-radius: 2px;
		overflow: hidden;
	}
	.bar span {
		display: block;
		height: 100%;
		background: var(--accent);
		border-radius: 2px;
	}
	.ranking li.first .bar span {
		background: var(--warning);
	}
	.empty {
		text-align: center;
	}
	.state {
		max-width: 860px;
		margin: 0 auto;
		padding: 64px 20px;
		text-align: center;
	}
	.widget {
		padding: 16px;
		max-width: 520px;
	}
	footer {
		text-align: center;
		font-size: 0.75rem;
		margin-top: 8px;
	}
</style>
