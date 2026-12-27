<script lang="ts">
	import { dayLabel, hm, type PublicStats } from '$lib/publicStats';

	let { data }: { data: PublicStats } = $props();
	const best = $derived(data.bestDay);
</script>

<div class="facts">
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
	.sub {
		margin-top: 8px;
		font-size: 0.8rem;
	}
</style>
