<script lang="ts">
	import { hm, type Subject } from '$lib/publicStats';

	let { subjects }: { subjects: Subject[] } = $props();

	const top = $derived(Math.max(0.01, ...subjects.map((s) => s.week)));
	const topAll = $derived(Math.max(0.01, ...subjects.map((s) => s.allTime)));
	const weekTotal = $derived(subjects.reduce((a, s) => a + s.week, 0));
</script>

<div class="card">
	<div class="head">
		<span class="title">By subject</span>
		<span class="muted">this week {hm(weekTotal)}</span>
	</div>
	{#if subjects.length === 0}
		<div class="muted">No subjects yet.</div>
	{:else}
		<ul>
			{#each subjects as s (s.habit)}
				<li>
					<span class="sw" style:background={s.color}></span>
					<span class="name">{s.habit}</span>
					<span class="week">{hm(s.week)}</span>
					<span class="bar"><span style:width="{(s.week / top) * 100}%" style:background={s.color}></span></span>
					<span class="sub muted">
						<span>today {hm(s.today)}</span>
						<span>all time {hm(s.allTime)}</span>
					</span>
					<span class="bar thin"><span style:width="{(s.allTime / topAll) * 100}%" style:background={s.color}></span></span>
				</li>
			{/each}
		</ul>
		<div class="key muted">thick bar: this week · thin bar: all time</div>
	{/if}
</div>

<style>
	.head {
		display: flex;
		justify-content: space-between;
		align-items: baseline;
		margin-bottom: 14px;
	}
	.title {
		font-size: 0.8rem;
		text-transform: uppercase;
		letter-spacing: 0.1em;
		color: var(--muted);
	}
	ul {
		list-style: none;
		margin: 0;
		padding: 0;
		display: flex;
		flex-direction: column;
		gap: 16px;
	}
	li {
		display: grid;
		grid-template-columns: 10px minmax(0, 1fr) auto;
		column-gap: 10px;
		row-gap: 5px;
		align-items: baseline;
	}
	.sw {
		width: 10px;
		height: 10px;
		border-radius: 2px;
		align-self: center;
	}
	.name {
		overflow: hidden;
		text-overflow: ellipsis;
		white-space: nowrap;
		color: var(--fg);
	}
	.week {
		font-weight: 600;
		font-variant-numeric: tabular-nums;
		color: var(--fg);
	}
	.bar {
		grid-column: 2 / 4;
		height: 6px;
		background: var(--border);
		border-radius: 3px;
		overflow: hidden;
	}
	.bar.thin {
		height: 3px;
	}
	.bar span {
		display: block;
		height: 100%;
		border-radius: 3px;
	}
	.sub {
		grid-column: 2 / 4;
		display: flex;
		justify-content: space-between;
		gap: 12px;
		font-size: 0.75rem;
		font-variant-numeric: tabular-nums;
	}
	.key {
		margin-top: 14px;
		font-size: 0.7rem;
	}
</style>
