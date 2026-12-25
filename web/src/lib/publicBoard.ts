// The /board page reads one ranked page at a time from the public leaderboard
// endpoint (supabase/functions/board). It polls; between polls only the
// running clocks tick on the page.

import { SUPABASE_URL, SUPABASE_ANON_KEY } from './config';
import { pageOf, type BoardPage, type PageQuery } from './board';

export const BOARD_URL = `${SUPABASE_URL}/functions/v1/board`;

export interface FetchedBoard {
	board: BoardPage;
	/** Server time minus this device's time, in ms, so live clocks use the server's clock. */
	skewMs: number;
}

export async function fetchBoard(query: PageQuery): Promise<FetchedBoard> {
	const params = new URLSearchParams({ period: query.period, show: String(query.show), find: query.find });
	const sent = Date.now();
	const res = await fetch(`${BOARD_URL}?${params}`, { headers: { apikey: SUPABASE_ANON_KEY } });
	if (!res.ok) throw new Error(`board endpoint: ${res.status}`);
	const reply = await res.json();
	// An endpoint from before pages ignores the question and sends everybody:
	// cut the page here, so the site may be deployed before the function.
	const board: BoardPage = reply.rows ? reply : pageOf(reply.people, new Date(reply.generatedAt), query);
	const received = Date.now();
	// A cached reply may be a few seconds old: then this under-counts the
	// running clocks by that much until the next poll, never over-counts.
	const skewMs = new Date(board.generatedAt).getTime() - (sent + received) / 2;
	return { board, skewMs: Number.isFinite(skewMs) ? skewMs : 0 };
}
