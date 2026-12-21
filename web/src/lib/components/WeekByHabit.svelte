<script lang="ts">
	import type { HabitWeek } from '$lib/stats';

	let { weeks }: { weeks: HabitWeek[] } = $props();

	const DAYS = ['Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat', 'Sun'];

	// Total hours per day across habits, and the max for scaling.
	const dayTotals = $derived(
		DAYS.map((_, d) => weeks.reduce((sum, w) => sum + (w.daily[d] ?? 0), 0))
	);
	const maxDay = $derived(Math.max(0.5, ...dayTotals));
	const weekTotal = $derived(dayTotals.reduce((a, b) => a + b, 0));
</script>

<div class="card">
	<div class="head">
		<span class="title">This week by subject</span>
		<span class="muted">{weekTotal.toFixed(1)}h</span>
	</div>
	<div class="chart">
		{#each DAYS as day, d}
			<div class="col">
				<div class="bar" title="{day}: {dayTotals[d].toFixed(1)}h">
					{#each weeks as w}
						{#if (w.daily[d] ?? 0) > 0}
							<div
								class="seg"
								style:height="{((w.daily[d] ?? 0) / maxDay) * 140}px"
								style:background={w.color}
								title="{w.habitName} {day}: {(w.daily[d] ?? 0).toFixed(1)}h"
							></div>
						{/if}
					{/each}
				</div>
				<div class="val muted">{dayTotals[d] > 0 ? dayTotals[d].toFixed(1) : ''}</div>
				<div class="day muted">{day}</div>
			</div>
		{/each}
	</div>
	<div class="legend">
		{#each weeks as w}
			{#if w.daily.some((h) => h > 0)}
				<span class="item"><span class="sw" style:background={w.color}></span>{w.habitName}</span>
			{/if}
		{/each}
	</div>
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
	.chart {
		display: grid;
		grid-template-columns: repeat(7, 1fr);
		gap: 10px;
		align-items: end;
		height: 190px;
	}
	.col {
		display: flex;
		flex-direction: column;
		align-items: center;
		height: 100%;
		justify-content: flex-end;
	}
	.bar {
		display: flex;
		flex-direction: column-reverse;
		width: 60%;
		min-height: 2px;
		border-radius: 4px;
		overflow: hidden;
		background: var(--border);
	}
	.seg {
		width: 100%;
	}
	.val {
		order: -1;
		font-size: 0.65rem;
		margin-bottom: 4px;
		min-height: 1em;
	}
	.day {
		margin-top: 8px;
		font-size: 0.7rem;
	}
	.legend {
		display: flex;
		flex-wrap: wrap;
		gap: 14px;
		margin-top: 16px;
		font-size: 0.78rem;
	}
	.item {
		display: inline-flex;
		align-items: center;
		gap: 6px;
		color: var(--fg);
	}
	.sw {
		width: 10px;
		height: 10px;
		border-radius: 2px;
		display: inline-block;
	}
</style>
