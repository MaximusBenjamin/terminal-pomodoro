// Public leaderboard JSON: the one access point for the /board page and for
// friends' own widgets and pages.
//
//   GET /functions/v1/board  ->  CORS-open JSON, shape in web/README.md
//
// Reads the database at request time through public_leaderboard() (migration
// 20261221000000_public_leaderboard.sql), which lists everyone who finished
// setup (migration 20261221000001_everyone_listed.sql), so the website and every widget read the
// same source with no hop between them. Replies may be cached for 5 seconds.
// Requires verify_jwt = false (supabase/config.toml): plain GETs, no key.

import { createClient } from 'npm:@supabase/supabase-js@2';
import { buildBoard, type BoardRow } from '../_shared/board.ts';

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

	const { data, error } = await admin.rpc('public_leaderboard');
	// A failed read must not be served (and cached) as an empty board.
	if (error) return json({ error: 'read failed' }, 503, 'no-store');

	const board = buildBoard((data ?? []) as BoardRow[], new Date());
	return json(board, 200, 'public, max-age=5, s-maxage=5');
});
