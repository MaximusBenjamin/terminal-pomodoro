<script lang="ts">
	import type { StreakResult } from '$lib/stats';
	let { streak, longest = null }: { streak: StreakResult; longest?: number | null } = $props();
</script>

<div class="card streak">
	<div class="flame">🔥</div>
	<div class="body">
		<div class="num">{streak.currentStreak}<span class="unit">days</span></div>
		<div class="lbl">current streak</div>
		{#if longest != null}
			<div class="leeway muted">longest streak: {longest} {longest === 1 ? 'day' : 'days'}</div>
		{/if}
		{#if streak.leewayPerWeek > 0}
			<div class="leeway muted">leeway left this week: {streak.leewayRemaining}/{streak.leewayPerWeek}</div>
		{/if}
	</div>
</div>

<style>
	.streak {
		display: flex;
		align-items: center;
		gap: 18px;
	}
	.flame {
		font-size: 2.6rem;
		line-height: 1;
	}
	.num {
		font-size: 2rem;
		font-weight: 600;
		color: var(--warning);
		line-height: 1;
	}
	.unit {
		font-size: 0.9rem;
		color: var(--muted);
		margin-left: 6px;
	}
	.lbl {
		margin-top: 6px;
		font-size: 0.8rem;
		color: var(--muted);
		text-transform: uppercase;
		letter-spacing: 0.1em;
	}
	.leeway {
		margin-top: 6px;
		font-size: 0.8rem;
	}
</style>
