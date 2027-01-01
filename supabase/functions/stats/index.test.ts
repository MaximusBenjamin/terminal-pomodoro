// deno test --allow-env supabase/functions/stats/
// The function's handler with the database replaced by a stubbed fetch that,
// as PostgREST, sends at most 1,000 rows a reply.

const DAY = 86400_000;

Deno.test('a person with 2,500 sessions is counted whole, and nothing else becomes public', async () => {
	Deno.env.set('SUPABASE_URL', 'http://database.invalid');
	Deno.env.set('SUPABASE_SERVICE_ROLE_KEY', 'test');
	let handler!: (req: Request) => Promise<Response>;
	Deno.serve = ((h: typeof handler) => void (handler = h)) as unknown as typeof Deno.serve;

	// Ten half hours a day for 250 days up to today, oldest first.
	const noon = Math.floor(Date.now() / DAY) * DAY - DAY / 2;
	const sessions = Array.from({ length: 2500 }, (_, n) => ({
		habit_id: 1 + (n % 2),
		actual_seconds: 1800,
		overtime_seconds: 0,
		completed: true,
		start_time: new Date(noon - (249 - Math.floor(n / 10)) * DAY + (n % 10) * 1800_000).toISOString()
	}));
	const asked: string[] = [];
	globalThis.fetch = (input, init) => {
		const url = new URL(new Request(input, init).url);
		const table = url.pathname.split('/').at(-1)!;
		const offset = Number(url.searchParams.get('offset') ?? 0);
		const limit = Math.min(Number(url.searchParams.get('limit') ?? 1000), 1000);
		if (table !== 'user_id_for_handle') asked.push(`${table}: ${url.searchParams.get('select')}`);
		const rows: Record<string, unknown> = {
			user_id_for_handle: 'user-a',
			habits: [
				{ id: 1, name: 'Maths', color: '#fff', counts_for_streak: true },
				{ id: 2, name: 'Latin', color: '#000', counts_for_streak: true }
			],
			sessions: sessions.slice(offset, offset + limit),
			live_state: [],
			user_settings: [{ leeway_days_per_week: 0, streak_min_minutes: 0, timezone: 'UTC' }]
		};
		return Promise.resolve(Response.json(rows[table]));
	};
	await import('./index.ts');

	const reply = await (await handler(new Request('http://f/stats?handle=alice'))).json();
	const got = {
		allTime: reply.allTime,
		subjects: reply.subjects.map((s: { allTime: number }) => s.allTime),
		longest: reply.streak.longest,
		daysInHeatmap: reply.heatmap.filter((d: { hours: number }) => d.hours > 0).length,
		lastSession: reply.lastSession.at
	};
	const want = {
		allTime: 1250,
		subjects: [625, 625],
		longest: 250,
		daysInHeatmap: 250,
		lastSession: new Date(noon + 5 * 3600_000).toISOString()
	};
	if (JSON.stringify(got) !== JSON.stringify(want)) {
		throw new Error(`got  ${JSON.stringify(got)}\nwant ${JSON.stringify(want)}`);
	}

	const columns = [
		'habits: id,name,color,counts_for_streak',
		'live_state: active,state,habit_id,planned_minutes,started_at,elapsed_base_seconds,source,updated_at',
		'sessions: habit_id,actual_seconds,overtime_seconds,completed,start_time',
		'user_settings: leeway_days_per_week,streak_min_minutes,timezone'
	];
	if (JSON.stringify([...new Set(asked)].sort()) !== JSON.stringify(columns)) {
		throw new Error(`read ${JSON.stringify(asked)}`);
	}
});
