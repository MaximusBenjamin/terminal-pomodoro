// Heatmap intensity + palette, matching the Go TUI (internal/stats/heatmap.go
// thresholds and internal/theme/theme.go colors).

export const HEATMAP_COLORS = ['#3b4261', '#1e3a1e', '#2d6b2d', '#52a852', '#9ece6a'];

/** 0..4 intensity bucket for a number of hours on a day. */
export function intensityLevel(hours: number): number {
	if (hours <= 0) return 0;
	if (hours < 0.5) return 1;
	if (hours < 1) return 2;
	if (hours < 2) return 3;
	return 4;
}

export function heatmapColor(hours: number): string {
	return HEATMAP_COLORS[intensityLevel(hours)];
}
