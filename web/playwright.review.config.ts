import { defineConfig } from '@playwright/test';

const baseURL = 'http://127.0.0.1:53626';

export default defineConfig({
	testDir: './e2e',
	testMatch: 'mobile-receipt-review.e2e.ts',
	use: { baseURL, locale: 'en-US', trace: 'retain-on-failure' },
	webServer: {
		command: 'npm run dev -- --host 127.0.0.1 --port 53626 --strictPort',
		url: baseURL
	}
});
