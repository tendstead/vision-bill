import { kitOptions } from './kit-options.ts';
import { sveltekit } from '@sveltejs/kit/vite';
import { defineConfig } from 'vitest/config';

export default defineConfig({
	plugins: [sveltekit(kitOptions)],
	// Component tests render client-side: resolve the `browser` build of svelte
	// (without this, vitest resolves the SSR entry and `mount` is unavailable).
	resolve: {
		conditions: ['browser']
	},
	test: {
		environment: 'jsdom',
		// Let jsdom provide per-test storage instead of Node's file-backed globals.
		execArgv: ['--no-experimental-webstorage'],
		include: ['src/**/*.{test,spec}.{ts,js}']
	}
});
