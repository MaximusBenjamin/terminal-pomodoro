import { describe, expect, it } from 'vitest';
import page from '../routes/privacy/+page.svelte?raw';

describe('privacy page', () => {
	// Fails until the owner's facts are written in, so it cannot go live unfinished.
	it('has no fact left to fill in', () => {
		expect(page.match(/OWNER:[^<.{]*/g)).toBeNull();
	});
});
