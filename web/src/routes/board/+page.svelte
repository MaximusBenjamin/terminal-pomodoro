<script lang="ts">
	import { page } from '$app/stores';
	import { onMount, tick } from 'svelte';
	import { fetchBoard, BOARD_URL } from '$lib/publicBoard';
	import { formatHours, type BoardPage, type Period } from '$lib/board';

	// ?view=today|week|all|now shows one card only, e.g. for an embed or OBS.
	const view = $derived($page.url.searchParams.get('view'));

	// How often to re-read the endpoint (it caches replies for 5 s).
	const POLL_MS = 30000;
	const MORE = 50;
	const REPO_URL = 'https://github.com/MaximusBenjamin/terminal-pomodoro#readme';

	const periods: { key: Period; title: string }[] = [
		{ key: 'week', title: 'this week' },
		{ key: 'all', title: 'all time' },
		{ key: 'today', title: 'today' }
	];

	let chosen = $state<Period>('week');
	let show = $state(MORE);
	let typed = $state('');
	const period = $derived<Period>(view === null ? chosen : view === 'today' || view === 'all' ? view : 'week');
	const find = $derived(typed.trim());

	// The last reply, and the name it was asked for.
	let got = $state<{ board: BoardPage; find: string } | null>(null);
	let skewMs = $state(0);
	let failed = $state(false);
	let now = $state(new Date());
	let asked = 0;

	let listEl = $state<HTMLOListElement>();
	// The first row "show more" adds: it gets the focus when the button goes.
	let firstNew = -1;

	async function load() {
		const mine = ++asked;
		const query = { period, show, find };
		try {
			const r = await fetchBoard(query);
			// A slow reply must not replace the answer to a newer question.
			if (mine !== asked) return;
			got = { board: r.board, find: query.find };
			skewMs = r.skewMs;
			failed = false;
			if (firstNew >= 0) {
				const at = firstNew;
				firstNew = -1;
				await tick();
				// Only when it was lost with the button, not when it is elsewhere by now.
				if (document.activeElement === document.body) (listEl?.children[at] as HTMLElement)?.focus();
			}
		} catch {
			// keep showing the last good board; the next poll retries
			if (mine === asked) failed = true;
		}
	}

	// Read at once, and again when the question changes (typing waits a moment).
	$effect(() => {
		void [period, show];
		const t = setTimeout(load, find ? 250 : 0);
		return () => clearTimeout(t);
	});

	onMount(() => {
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
	const board = $derived(got?.board ?? null);
	// The list only when it answers what is asked now.
	const list = $derived(got && got.board.period === period && got.find === find ? got.board : null);

	// Names that more than one person on the screen has: those show their address.
	const shared = $derived.by(() => {
		const ids = new Map<string, number>();
		const twice = new Set<string>();
		for (const p of [...(list?.rows ?? []), ...(board?.studyingNow ?? [])]) {
			const name = p.name.toLowerCase();
			if ((ids.get(name) ?? p.id) !== p.id) twice.add(name);
			ids.set(name, p.id);
		}
		return twice;
	});

	function showMore() {
		if (!list) return;
		firstNew = list.rows.length;
		show = firstNew + MORE;
	}
	const clock = (since: string) => {
		const s = Math.max(0, Math.floor((serverNow.getTime() - new Date(since).getTime()) / 1000));
		const h = Math.floor(s / 3600);
		const mmss = `${String(Math.floor((s % 3600) / 60)).padStart(2, '0')}:${String(s % 60).padStart(2, '0')}`;
		return h > 0 ? `${h}:${mmss}` : mmss;
	};
	const when = $derived(period === 'today' ? ' today' : period === 'week' ? ' this week' : '');
	const people = (n: number) => `${n.toLocaleString('en')} ${n === 1 ? 'person' : 'people'}`;
</script>

<svelte:head>
	<title>leaderboard · tpom</title>
</svelte:head>

{#snippet who(name: string, handle: string | null)}
	{#if handle}<a href="/{handle}"
			>{name}{#if shared.has(name.toLowerCase())}{' '}<span class="address">/{handle}</span>{/if}</a
		>{:else}{name}{/if}
{/snippet}

{#snippet old(b: BoardPage)}
	Could not refresh. This is the board of {new Date(b.generatedAt).toLocaleString([], {
		weekday: 'short',
		hour: '2-digit',
		minute: '2-digit'
	})}. Retrying every 30 seconds.
{/snippet}

{#snippet nowCard(b: BoardPage)}
	<section class="card now">
		<div class="label">studying now</div>
		{#if b.studying === 0}
			<div class="nobody">
				<span class="dot" style:background="var(--muted)"></span>
				<span class="muted">NOBODY RIGHT NOW</span>
			</div>
		{:else}
			<ul>
				{#each b.studyingNow as s (s.id)}
					<li>
						<span class="dot pulse" style:background="var(--success)"></span>
						<span class="name">{@render who(s.name, s.handle)}</span>
						<span class="clock">{clock(s.since)}</span>
					</li>
				{/each}
			</ul>
			{#if b.studying > b.studyingNow.length}
				<div class="note muted">and {(b.studying - b.studyingNow.length).toLocaleString('en')} more</div>
			{/if}
		{/if}
	</section>
{/snippet}

{#snippet rows(b: BoardPage)}
	<!-- As wide as the longest rank shown: four figures and more stay straight. -->
	<ol bind:this={listEl} style:--rankw="{Math.max(2, ...b.rows.map((r) => String(r.rank ?? '').length))}ch">
		{#each b.rows as r (r.id)}
			<li class:first={r.rank === 1} tabindex="-1">
				<span class="rank">{r.rank ?? '–'}</span>
				<span class="name">
					{@render who(r.name, r.handle)}
					{#if r.studying}<span class="dot small pulse" style:background="var(--success)" title="studying now"></span>{/if}
					{#if b.period === 'today' && r.streak > 0}
						<span class="streak" title="current streak">{r.streak}d</span>
					{/if}
				</span>
				<span class="hours">{formatHours(r.minutes)}</span>
				<span class="bar"><span style:width="{Math.min(100, (r.minutes / Math.max(b.top, 1)) * 100)}%"></span></span>
			</li>
		{/each}
	</ol>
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
		{#if failed}<div class="note old" role="status">{@render old(board)}</div>{/if}
		{#if view === 'now'}
			{@render nowCard(board)}
		{:else if view === period && list}
			<section class="card ranking">
				<div class="label">{periods.find((p) => p.key === period)?.title}</div>
				{@render rows(list)}
			</section>
		{/if}
	</div>
{:else}
	<main>
		<header>
			<div class="brand">tpom <span class="who">leaderboard</span></div>
			<a class="button" href={REPO_URL}>Get tpom</a>
		</header>

		{#if failed}<div class="note old" role="status">{@render old(board)}</div>{/if}
		{#if board.listed === 0}
			<div class="card empty muted">Nobody is on the public board yet.</div>
		{:else}
			{@render nowCard(board)}
			<section class="card ranking">
				<nav>
					{#each periods as p (p.key)}
						<button
							class="tab"
							aria-pressed={period === p.key}
							onclick={() => {
								chosen = p.key;
								show = MORE;
							}}>{p.title}</button
						>
					{/each}
				</nav>
				<input
					type="search"
					placeholder="Find a name"
					aria-label="Find a name"
					autocomplete="off"
					bind:value={typed}
					oninput={() => (show = MORE)}
				/>
				{#if !list}
					<div class="note muted">{failed ? 'Could not load this. Retrying every 30 seconds.' : 'Loading…'}</div>
				{:else}
					<div class="note muted">
						{#if find}
							{list.matches === 0 ? 'Nobody by that name.' : `${people(list.matches)} found`}
						{:else if list.ranked === 0}
							Nobody has any time{when} yet.
						{:else}
							{people(list.ranked)}{period === 'all' ? '' : ` studying${when}`}{#if list.listed > list.ranked}
								{' · '}{(list.listed - list.ranked).toLocaleString('en')} without time{/if}
						{/if}
					</div>
					{@render rows(list)}
					{#if list.matches > list.rows.length}
						<button class="button more" onclick={showMore}>
							Show {Math.min(MORE, list.matches - list.rows.length)} more
						</button>
						{#if failed}<div class="note old">{@render old(board)}</div>{/if}
					{/if}
				{/if}
			</section>
		{/if}

		<footer class="muted">
			updates every 30&nbsp;s · running timers count · days start at 4&nbsp;AM in each person's time zone
			· <a href={BOARD_URL}>JSON</a> for your own widget
			<span class="privacy">· <a href="/privacy">privacy</a></span>
		</footer>
	</main>
{/if}

<style>
	main {
		max-width: 720px;
		margin: 0 auto;
		padding: 32px 20px 64px;
		display: flex;
		flex-direction: column;
		gap: 18px;
	}
	header {
		display: flex;
		align-items: center;
		justify-content: space-between;
		margin-bottom: 6px;
	}
	.brand {
		font-size: 1.3rem;
		font-weight: 700;
		color: var(--accent);
	}
	.who {
		margin-left: 10px;
		font-size: 1rem;
		font-weight: 400;
		color: var(--muted);
	}
	.button,
	.tab,
	input {
		font: inherit;
		background: transparent;
		border: 1px solid var(--border);
		border-radius: 8px;
		padding: 8px 12px;
	}
	.button,
	.tab {
		color: var(--accent);
		cursor: pointer;
	}
	nav {
		display: flex;
		flex-wrap: wrap;
		gap: 8px;
		margin-bottom: 12px;
	}
	.tab {
		/* All three on one line on a 360px phone. */
		flex: 1;
		white-space: nowrap;
		padding-inline: 6px;
		color: var(--muted);
	}
	.tab[aria-pressed='true'] {
		color: var(--accent);
		border-color: var(--accent);
	}
	input {
		width: 100%;
		color: var(--fg);
		/* Below 16px, phones zoom the page when the field is tapped. */
		font-size: 16px;
	}
	.note {
		font-size: 0.8rem;
		margin: 14px 0;
	}
	.old {
		color: var(--warning);
	}
	.address {
		font-weight: 400;
		color: var(--muted);
	}
	.now .note,
	.ranking .note:last-child {
		margin-bottom: 0;
	}
	.more {
		width: 100%;
		margin-top: 16px;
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
		grid-template-columns: var(--rankw) minmax(0, 1fr) auto;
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
