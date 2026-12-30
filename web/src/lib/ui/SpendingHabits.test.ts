import { cleanup, fireEvent, render, screen } from '@testing-library/svelte';
import { afterEach, expect, it, vi } from 'vitest';
import { locale } from '$lib/i18n';
import { session } from '$lib/auth';
import SpendingHabits from './SpendingHabits.svelte';
import { tick } from 'svelte';

afterEach(() => {
	cleanup();
	vi.unstubAllGlobals();
});

it.each(['de', 'en'])('requests the current %s locale and discards late results', async (lang) => {
	session.set('loading');
	await locale.set(lang);
	const pending = Promise.withResolvers<Response>();
	const fetchMock = vi.fn<typeof fetch>().mockReturnValue(pending.promise);
	vi.stubGlobal('fetch', fetchMock);
	render(SpendingHabits);
	expect(fetchMock).not.toHaveBeenCalled();
	await fireEvent.click(screen.getByRole('button'));
	const [url, init] = fetchMock.mock.calls[0];
	expect(String(url)).toContain('weeks=4&locale=' + lang);
	expect(init?.method).toBe('POST');
	session.set(null);
	await tick();
	expect(init?.signal?.aborted).toBe(true);
	pending.resolve(Response.json({ count: 1, reduced: false, verdict: 'private answer' }));
	await new Promise((resolve) => setTimeout(resolve, 0));
	expect(screen.queryByText('private answer')).toBeNull();
});

it('uses the receipt scope and displays a reduced verdict as plain text', async () => {
	await locale.set('en');
	const fetchMock = vi
		.fn<typeof fetch>()
		.mockResolvedValue(
			Response.json({ count: 7, reduced: true, verdict: '<strong>Sample</strong>' })
		);
	vi.stubGlobal('fetch', fetchMock);
	render(SpendingHabits);
	await fireEvent.change(screen.getByRole('combobox'), { target: { value: 'receipts' } });
	await fireEvent.input(screen.getByRole('spinbutton'), { target: { value: '7' } });
	await fireEvent.click(screen.getByRole('button'));
	expect(String(fetchMock.mock.calls[0][0])).toContain('receipts=7&locale=en');
	expect(await screen.findByText('<strong>Sample</strong>')).toBeTruthy();
	expect(screen.getByText(/Only selected groups/)).toBeTruthy();
});
