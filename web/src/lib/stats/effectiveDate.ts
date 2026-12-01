// Effective-date logic, ported from the Go TUI (internal/api/client.go
// EffectiveDate + internal/stats/streak.go) and the iOS app
// (DataService.swift). A "day" runs 4 AM -> 4 AM; the week starts Monday.
//
// IMPORTANT: the apps compute this in the *device's* local timezone. For a
// public website viewed by anyone, we pin a fixed IANA timezone (STATS_TZ) so
// the numbers agree with the owner's apps regardless of the viewer's location.
//
// The boundary trick mirrors Go exactly: shift the absolute instant by -4h,
// then read the wall-clock Y-M-D in the configured timezone.

/** Wall-clock parts of an instant in a given IANA timezone. */
export function zonedParts(d: Date, tz: string) {
	const fmt = new Intl.DateTimeFormat('en-US', {
		timeZone: tz,
		year: 'numeric',
		month: '2-digit',
		day: '2-digit',
		hour: '2-digit',
		minute: '2-digit',
		second: '2-digit',
		hour12: false
	});
	const parts = fmt.formatToParts(d);
	const get = (t: string) => parts.find((p) => p.type === t)?.value ?? '0';
	return {
		year: Number(get('year')),
		month: Number(get('month')),
		day: Number(get('day')),
		hour: Number(get('hour')) % 24, // some engines emit "24" at midnight
		minute: Number(get('minute')),
		second: Number(get('second'))
	};
}

const pad = (n: number) => String(n).padStart(2, '0');

/** Effective day key "YYYY-MM-DD" for an ISO timestamp, in STATS_TZ. */
export function effectiveDateKey(iso: string, tz: string): string {
	const instant = new Date(iso);
	const shifted = new Date(instant.getTime() - 4 * 3600 * 1000);
	const p = zonedParts(shifted, tz);
	return `${p.year}-${pad(p.month)}-${pad(p.day)}`;
}

/** The effective day key for "now". */
export function nowEffectiveKey(tz: string, now: Date): string {
	return effectiveDateKey(now.toISOString(), tz);
}

/** A YYYY-MM-DD key as a UTC-midnight Date, for pure calendar arithmetic. */
export function keyToUTC(key: string): Date {
	return new Date(`${key}T00:00:00Z`);
}

/** Format a UTC-midnight Date back to a YYYY-MM-DD key. */
export function utcToKey(d: Date): string {
	return `${d.getUTCFullYear()}-${pad(d.getUTCMonth() + 1)}-${pad(d.getUTCDate())}`;
}

/** Add (or subtract) whole days to a UTC-midnight Date. */
export function addUTCDays(d: Date, days: number): Date {
	return new Date(d.getTime() + days * 86400000);
}

/**
 * Monday-of-this-week as a UTC-midnight Date, derived from the effective today.
 * Matches Go (Weekday: Sun=0 -> 6 days from Monday) and Swift.
 */
export function mondayOfWeekUTC(tz: string, now: Date): Date {
	const today = keyToUTC(nowEffectiveKey(tz, now));
	const dow = today.getUTCDay(); // 0=Sun..6=Sat
	const daysFromMonday = dow === 0 ? 6 : dow - 1;
	return addUTCDays(today, -daysFromMonday);
}

/**
 * ISO week-numbering year and week for a UTC-midnight Date.
 * Matches Go's time.ISOWeek() and Swift's yearForWeekOfYear/weekOfYear.
 */
export function isoWeekAndYear(d: Date): [number, number] {
	const date = new Date(Date.UTC(d.getUTCFullYear(), d.getUTCMonth(), d.getUTCDate()));
	const dayNum = (date.getUTCDay() + 6) % 7; // Mon=0..Sun=6
	date.setUTCDate(date.getUTCDate() - dayNum + 3); // Thursday of this week
	const isoYear = date.getUTCFullYear();
	const firstThursday = new Date(Date.UTC(isoYear, 0, 4));
	const firstDayNum = (firstThursday.getUTCDay() + 6) % 7;
	firstThursday.setUTCDate(firstThursday.getUTCDate() - firstDayNum + 3);
	const week = 1 + Math.round((date.getTime() - firstThursday.getTime()) / (7 * 86400000));
	return [isoYear, week];
}
