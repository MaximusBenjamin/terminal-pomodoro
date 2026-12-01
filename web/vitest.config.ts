import { defineConfig } from 'vitest/config';

// Standalone config for unit tests so they don't require a full SvelteKit sync.
// The stats module is framework-free TypeScript.
export default defineConfig({
	test: {
		include: ['src/**/*.{test,spec}.ts'],
		environment: 'node'
	}
});
