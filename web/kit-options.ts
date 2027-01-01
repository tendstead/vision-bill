import adapter from '@sveltejs/adapter-static';
import { vitePreprocess } from '@sveltejs/vite-plugin-svelte';
import type { Config } from '@sveltejs/kit/vite';

export const kitOptions = {
	preprocess: vitePreprocess(),
	adapter: adapter({ pages: 'out', fallback: 'index.html' })
} satisfies Config;
