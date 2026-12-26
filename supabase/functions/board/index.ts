// Public leaderboard JSON: the one access point for the /board page and for
// friends' own widgets and pages.
//
//   GET /functions/v1/board  ->  CORS-open JSON, shape in web/README.md
//   GET /functions/v1/board?period=week&show=50&find=an  ->  one ranked page,
//   for the /board page
//
// Reads the database at request time through public_leaderboard() (migration
// 20261221000000_public_leaderboard.sql), which lists everyone who finished
// setup (migration 20261221000001_everyone_listed.sql), so the website and every widget read the
// same source with no hop between them. Replies may be cached for 5 seconds.
// Requires verify_jwt = false (supabase/config.toml): plain GETs, no key.

import { createClient } from 'npm:@supabase/supabase-js@2';
import { buildBoard, pageOf, readAll, type BoardRow, type Period } from '../_shared/board.ts';

const admin = createClient(Deno.env.get('SUPABASE_URL')!, Deno.env.get('SUPABASE_SERVICE_ROLE_KEY')!, {
	auth: { persistSession: false }
});

const cors: Record<string, string> = {
	'Access-Control-Allow-Origin': '*',
	'Access-Control-Allow-Methods': 'GET, OPTIONS',
	'Access-Control-Allow-Headers': 'authorization, apikey, content-type',
	'Access-Control-Max-Age': '86400'
};

function json(obj: unknown, status: number, cache: string) {
	return new Response(JSON.stringify(obj), {
		status,
		headers: { 'Content-Type': 'application/json; charset=utf-8', 'Cache-Control': cache, ...cors }
	});
}

Deno.serve(async (req) => {
	if (req.method === 'OPTIONS') return new Response(null, { status: 204, headers: cors });
	if (req.method !== 'GET') return json({ error: 'method not allowed' }, 405, 'no-store');

	const params = new URL(req.url).searchParams;
	const period = params.get('period') as Period | null;
	if (period !== null && !['today', 'week', 'all'].includes(period)) {
		return json({ error: 'period must be today, week or all' }, 400, 'no-store');
	}

	let rows: BoardRow[];
	try {
		rows = await readAll(async (from, to) => {
			const { data, error } = await admin.rpc('public_leaderboard').range(from, to);
			if (error) throw error;
			return data as BoardRow[];
		});
	} catch {
		// A failed read must not be served (and cached) as an empty board.
		return json({ error: 'read failed' }, 503, 'no-store');
	}

	const board = buildBoard(rows, new Date());
	const reply = period
		? pageOf(board.people, new Date(board.generatedAt), {
				period,
				show: Math.max(1, Math.trunc(Number(params.get('show'))) || 50),
				find: params.get('find') ?? ''
			})
		: board;
	return json(reply, 200, 'public, max-age=5, s-maxage=5');
});
