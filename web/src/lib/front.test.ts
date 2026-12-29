import { describe, expect, it } from 'vitest';
import { load } from '../routes/+page';

describe('front page', () => {
	it('opens the public board', () => {
		expect(load).toThrow(expect.objectContaining({ status: 307, location: '/board' }));
	});
});
