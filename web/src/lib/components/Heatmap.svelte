<script lang="ts">
	import type { DailyEntry } from '$lib/stats';
	import { HEATMAP_COLORS, intensityLevel } from '$lib/stats';

	let { entries }: { entries: DailyEntry[] } = $props();

	const CELL = 11;
	const GAP = 3;
	const STEP = CELL + GAP;

	// Monday-first weekday index for a YYYY-MM-DD key.
	const dow = (key: string) => {
		const d = new Date(key + 'T00:00:00Z').getUTCDay();
		return d === 0 ? 6 : d - 1;
	};

	type Cell = { date: string; hours: number; level: number } | null;

	const grid = $derived.by(() => {
		if (entries.length === 0) return { cells: [] as Cell[], weeks: 0 };
		const cells: Cell[] = [];
		for (let i = 0; i < dow(entries[0].date); i++) cells.push(null); // pad to start on Monday
		for (const e of entries) cells.push({ date: e.date, hours: e.hours, level: intensityLevel(e.hours) });
		return { cells, weeks: Math.ceil(cells.length / 7) };
	});

	// Month labels above the first column of each month.
	const monthLabels = $derived.by(() => {
		const out: { x: number; label: string }[] = [];
		let last = '';
		grid.cells.forEach((c, i) => {
			if (!c || i % 7 !== 0) return; // only check top-of-column cells
			const m = c.date.slice(0, 7);
			if (m !== last) {
				last = m;
				const name = new Date(c.date + 'T00:00:00Z').toLocaleString('en-US', { month: 'short', timeZone: 'UTC' });
				out.push({ x: Math.floor(i / 7) * STEP, label: name });
			}
		});
		return out;
	});

	const width = $derived(grid.weeks * STEP + 4);
	const height = 7 * STEP + 18;
	const fmtH = (h: number) => `${h.toFixed(1)}h`;
</script>

<div class="card heat">
	<div class="head">
		<span class="title">Activity</span>
		<span class="legend">
			less
			{#each HEATMAP_COLORS as c}
				<span class="sw" style:background={c}></span>
			{/each}
			more
		</span>
	</div>
	<div class="scroll">
		<svg {width} {height} role="img" aria-label="contribution heatmap">
			{#each monthLabels as ml}
				<text x={ml.x} y={10} class="month">{ml.label}</text>
			{/each}
			{#each grid.cells as cell, i}
				{#if cell}
					<rect
						x={Math.floor(i / 7) * STEP}
						y={(i % 7) * STEP + 16}
						width={CELL}
						height={CELL}
						rx={2}
						fill={HEATMAP_COLORS[cell.level]}
					>
						<title>{cell.date}: {fmtH(cell.hours)}</title>
					</rect>
				{/if}
			{/each}
		</svg>
	</div>
</div>

<style>
	.head {
		display: flex;
		align-items: center;
		justify-content: space-between;
		margin-bottom: 12px;
	}
	.title {
		font-size: 0.8rem;
		text-transform: uppercase;
		letter-spacing: 0.1em;
		color: var(--muted);
	}
	.legend {
		display: inline-flex;
		align-items: center;
		gap: 4px;
		font-size: 0.7rem;
		color: var(--muted);
	}
	.sw {
		width: 11px;
		height: 11px;
		border-radius: 2px;
		display: inline-block;
	}
	.scroll {
		overflow-x: auto;
	}
	.month {
		fill: var(--muted);
		font-size: 9px;
		font-family: inherit;
	}
</style>
