<script lang="ts">
	import type { LiveDerived, PublicHabit } from '$lib/stats';

	let { live, habit }: { live: LiveDerived | null; habit: PublicHabit | null } = $props();

	const mmss = (s: number) => {
		const m = Math.floor(s / 60);
		const sec = s % 60;
		return `${String(m).padStart(2, '0')}:${String(sec).padStart(2, '0')}`;
	};

	const timeText = $derived(
		live ? (live.isOvertime ? '+' + mmss(live.overtimeSeconds) : mmss(live.remainingSeconds)) : ''
	);
	const phase = $derived(
		live ? (live.state === 'paused' ? 'PAUSED' : live.isOvertime ? 'OVERTIME' : 'FOCUS') : ''
	);
	const accent = $derived(
		!live ? 'var(--muted)' : live.isOvertime ? 'var(--overtime)' : live.state === 'paused' ? 'var(--warning)' : 'var(--success)'
	);
	const habitColor = $derived(habit?.color ?? 'var(--accent)');
</script>

<div class="card now" class:idle={!live}>
	{#if live}
		<div class="left">
			<span class="dot" class:pulse={live.state === 'running' || live.state === 'overtime'} style:background={accent}></span>
			<div>
				<div class="phase" style:color={accent}>{phase}</div>
				<div class="habit" style:color={habitColor}>{habit?.name ?? 'focus'}</div>
			</div>
		</div>
		<div class="time" style:color={live.isOvertime ? 'var(--overtime)' : 'var(--fg)'}>{timeText}</div>
	{:else}
		<div class="left">
			<span class="dot" style:background="var(--muted)"></span>
			<div class="phase muted">NOT WORKING RIGHT NOW</div>
		</div>
	{/if}
</div>

<style>
	.now {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: 16px;
	}
	.left {
		display: flex;
		align-items: center;
		gap: 14px;
	}
	.dot {
		width: 14px;
		height: 14px;
		border-radius: 50%;
		flex: none;
	}
	.dot.pulse {
		animation: pulse 1.6s ease-in-out infinite;
	}
	@keyframes pulse {
		0%,
		100% {
			opacity: 1;
			box-shadow: 0 0 0 0 currentColor;
		}
		50% {
			opacity: 0.6;
		}
	}
	.phase {
		font-size: 0.75rem;
		font-weight: 700;
		letter-spacing: 0.18em;
	}
	.habit {
		font-size: 1.4rem;
		font-weight: 600;
		margin-top: 2px;
	}
	.time {
		font-size: 2.6rem;
		font-weight: 600;
		font-variant-numeric: tabular-nums;
	}
</style>
