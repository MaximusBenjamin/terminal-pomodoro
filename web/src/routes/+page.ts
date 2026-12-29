import { redirect } from '@sveltejs/kit';

// The front page is the public board.
export function load() {
	redirect(307, '/board');
}
