// The /board page reads the public leaderboard endpoint
// (supabase/functions/board), the same JSON friends' widgets read. It polls;
// between polls the running timers are advanced locally (board.ts withLive).

import { SUPABASE_URL, SUPABASE_ANON_KEY } from './config';
import type { Board } from './board';

export const BOARD_URL = `${SUPABASE_URL}/functions/v1/board`;

export interface FetchedBoard {
	board: Board;
	/** Server time minus this device's time, in ms, so live clocks use the server's clock. */
	skewMs: number;
}

export async function fetchBoard(): Promise<FetchedBoard> {
	const sent = Date.now();
	const res = await fetch(BOARD_URL, { headers: { apikey: SUPABASE_ANON_KEY } });
	if (!res.ok) throw new Error(`board endpoint: ${res.status}`);
	const board = (await res.json()) as Board;
	const received = Date.now();
	// A cached reply may be a few seconds old: then this under-counts the
	// running clocks by that much until the next poll, never over-counts.
	const skewMs = new Date(board.generatedAt).getTime() - (sent + received) / 2;
	return { board, skewMs: Number.isFinite(skewMs) ? skewMs : 0 };
}
