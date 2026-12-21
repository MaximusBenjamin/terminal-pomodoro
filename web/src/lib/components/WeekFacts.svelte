<script lang="ts">
	import { dayLabel, hm, type PublicStats } from '$lib/publicStats';

	let { data }: { data: PublicStats } = $props();
	const goal = $derived(data.goal);
	const best = $derived(data.bestDay);
</script>

<div class="facts">
	{#if goal}
		<div class="card tile">
			<div class="lbl">daily goal</div>
			<div class="num">{Math.round(goal.progress * 100)}<span class="unit">%</span></div>
			<div class="meter"><span style:width="{goal.progress * 100}%" class:done={goal.progress >= 1}></span></div>
			<div class="sub muted">{hm(goal.todayHours)} of {hm(goal.minutes / 60)} today</div>
			<div class="sub muted">goal met {goal.daysHitThisWeek} {goal.daysHitThisWeek === 1 ? 'day' : 'days'} this week</div>
		</div>
	{/if}
	{#if data.averagePerDay != null}
		<div class="card tile">
			<div class="lbl">average per day</div>
			<div class="num">{hm(data.averagePerDay)}</div>
			<div class="sub muted">this week so far</div>
		</div>
	{/if}
	{#if best}
		<div class="card tile">
			<div class="lbl">best day</div>
			{#if best.week}
				<div class="num">{hm(best.week.hours)}</div>
				<div class="sub muted">this week · {dayLabel(best.week.date)}</div>
			{:else}
				<div class="num muted">–</div>
				<div class="sub muted">nothing yet this week</div>
			{/if}
			{#if best.allTime}
				<div class="sub muted">record {hm(best.allTime.hours)} · {dayLabel(best.allTime.date)}</div>
			{/if}
		</div>
	{/if}
</div>

<style>
	.facts {
		display: grid;
		grid-template-columns: repeat(auto-fit, minmax(210px, 1fr));
		gap: 18px;
	}
	.lbl {
		font-size: 0.8rem;
		color: var(--muted);
		text-transform: uppercase;
		letter-spacing: 0.1em;
		margin-bottom: 10px;
	}
	.num {
		font-size: 2rem;
		font-weight: 600;
		line-height: 1;
		color: var(--fg);
	}
	.unit {
		font-size: 0.9rem;
		color: var(--muted);
		margin-left: 2px;
	}
	.sub {
		margin-top: 8px;
		font-size: 0.8rem;
	}
	.meter {
		margin-top: 12px;
		height: 6px;
		background: var(--border);
		border-radius: 3px;
		overflow: hidden;
	}
	.meter span {
		display: block;
		height: 100%;
		background: var(--accent);
		border-radius: 3px;
	}
	.meter span.done {
		background: var(--success);
	}
</style>
