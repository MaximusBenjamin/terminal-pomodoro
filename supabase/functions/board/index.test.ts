// deno test --allow-env supabase/functions/board/
// The function's handler with the database replaced by a stubbed fetch.

Deno.test('a zero byte is dropped from the search', async () => {
	Deno.env.set('SUPABASE_URL', 'http://database.invalid');
	Deno.env.set('SUPABASE_SERVICE_ROLE_KEY', 'test');
	let handler!: (req: Request) => Promise<Response>;
	Deno.serve = ((h: typeof handler) => void (handler = h)) as unknown as typeof Deno.serve;
	let sent: { find?: string } = {};
	globalThis.fetch = async (input, init) => {
		sent = await new Request(input, init).json();
		return Response.json({});
	};
	await import('./index.ts');

	await handler(new Request('http://f/board?period=week&find=%00a%00n%00'));
	if (sent.find !== 'an') throw new Error(`find sent as ${JSON.stringify(sent.find)}`);
});
