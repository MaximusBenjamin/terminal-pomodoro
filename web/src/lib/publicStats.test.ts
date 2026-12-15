import { describe, it, expect } from 'vitest';
import { liveAt, type PublicStats } from './publicStats';

const base = (now: PublicStats['now']): PublicStats => ({
	handle: 'x',
	now,
	today: 0,
	week: 0,
	allTime: 0,
	streak: { current: 0, leewayRemaining: 0, leewayPerWeek: 0 },
	heatmap: [],
	weekByHabit: [],
	generatedAt: '2026-12-15T10:00:00Z'
});

describe('liveAt', () => {
	it('keeps a running timer counting between polls', () => {
		const s = base({ working: true, state: 'running', plannedMinutes: 25, remainingSeconds: 600, overtimeSeconds: 0 });
		const l = liveAt(s, new Date('2026-12-15T10:01:00Z'))!;
		expect(l.remainingSeconds).toBe(540);
	});
	it('crosses into overtime locally', () => {
		const s = base({ working: true, state: 'running', plannedMinutes: 25, remainingSeconds: 30, overtimeSeconds: 0 });
		const l = liveAt(s, new Date('2026-12-15T10:01:00Z'))!;
		expect(l.isOvertime).toBe(true);
		expect(l.overtimeSeconds).toBe(30);
	});
	it('freezes a paused timer', () => {
		const s = base({ working: true, state: 'paused', plannedMinutes: 25, remainingSeconds: 600, overtimeSeconds: 0 });
		expect(liveAt(s, new Date('2026-12-15T11:00:00Z'))!.remainingSeconds).toBe(600);
	});
	it('is null when nobody is working', () => {
		expect(liveAt(base({ working: false }), new Date())).toBeNull();
	});
});
