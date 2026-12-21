<script lang="ts">
	let { today, week, allTime }: { today: number; week: number; allTime: number } = $props();
	const fmt = (h: number) => (h >= 100 ? Math.round(h).toString() : h.toFixed(1));
</script>

<div class="totals">
	<div class="tile">
		<div class="num">{fmt(today)}<span class="unit">h</span></div>
		<div class="lbl">today</div>
	</div>
	<div class="tile">
		<div class="num">{fmt(week)}<span class="unit">h</span></div>
		<div class="lbl">this week</div>
	</div>
	<div class="tile">
		<div class="num">{fmt(allTime)}<span class="unit">h</span></div>
		<div class="lbl">all time</div>
	</div>
</div>

<style>
	.totals {
		display: grid;
		grid-template-columns: repeat(3, minmax(0, 1fr));
		gap: 14px;
	}
	.tile {
		background: var(--bg-elev);
		border: 1px solid var(--border);
		border-radius: 14px;
		padding: 18px 8px;
		text-align: center;
	}
	.num {
		font-size: 2.2rem;
		font-weight: 600;
		color: var(--fg);
		line-height: 1;
	}
	.unit {
		font-size: 1rem;
		color: var(--muted);
		margin-left: 2px;
	}
	.lbl {
		margin-top: 8px;
		font-size: 0.8rem;
		color: var(--muted);
		text-transform: uppercase;
		letter-spacing: 0.1em;
	}
</style>
