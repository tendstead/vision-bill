import { cleanup, fireEvent, render, screen } from '@testing-library/svelte';
import { afterEach, expect, it, vi } from 'vitest';
import { queryClient } from '#lib/query/client.ts';
import type { LlmCatalogResult } from '#lib/types.ts';
import SettingsPage from './+page.svelte';

vi.mock('$app/navigation', () => ({ goto: vi.fn() }));

const original = {
	llm: {
		provider: 'openai',
		host: 'http://saved.example/v1',
		model_name: 'original',
		temperature: 0,
		context_size: 16384
	},
	allow_registration: false,
	test_mode: false
};

afterEach(() => {
	cleanup();
	queryClient.clear();
	vi.unstubAllGlobals();
});

function renderSettings(
	models: LlmCatalogResult['models'],
	result: Partial<LlmCatalogResult> = {}
) {
	const fetch = vi.fn(async (path: string, init?: RequestInit) => {
		if (path.endsWith('/llm/test')) {
			return Response.json({
				outcome: models.length ? 'listed' : 'unsupported',
				reached: true,
				authentication: 'accepted',
				models,
				...result
			});
		}
		const settings = init?.method === 'PUT' ? JSON.parse(String(init.body)) : original;
		return Response.json({ ...settings, restart_required: true, sources: {} });
	});
	vi.stubGlobal('fetch', fetch);
	render(SettingsPage);
	return fetch;
}

it('tests the edited endpoint and saves only after selecting and submitting an exact model ID', async () => {
	const fetch = renderSettings([
		{ id: 'namespace/Model:Tag', image_input: 'supported' },
		{ id: 'text-only', image_input: 'unsupported' },
		{ id: 'unspecified', image_input: 'unknown' }
	]);
	const input = (await screen.findByRole('textbox', { name: /Default model/ })) as HTMLInputElement;
	const host = screen.getByRole('textbox', { name: /Host/ });
	const test = screen.getByRole('button', { name: 'Test LLM connection' });
	expect(fetch.mock.calls.filter(([path]) => path.endsWith('/llm/test'))).toHaveLength(0);
	await fireEvent.input(host, { target: { value: 'http://unsaved.example' } });
	await fireEvent.click(test);
	expect(fetch.mock.calls.find(([path]) => path.endsWith('/llm/test'))?.[1]?.body).toBe(
		JSON.stringify({ provider: 'openai', host: 'http://unsaved.example' })
	);

	const picker = (await screen.findByRole('combobox', {
		name: 'Models from the tested endpoint'
	})) as HTMLSelectElement;
	expect(picker.disabled).toBe(false);
	expect(input.value).toBe('original');
	expect(fetch.mock.calls.find(([path]) => path.endsWith('/llm/test'))?.[1]).toMatchObject({
		method: 'POST'
	});
	await fireEvent.change(picker, { target: { value: 'namespace/Model:Tag' } });
	expect(input.value).toBe('namespace/Model:Tag');
	expect(screen.getByRole('option', { name: /Image input unsupported/ })).toBeDefined();
	expect(screen.getByRole('option', { name: /Image support unknown/ })).toBeDefined();
	expect(fetch.mock.calls.some(([, init]) => init?.method === 'PUT')).toBe(false);
	await fireEvent.input(host, { target: { value: 'http://another.example' } });
	expect(screen.queryByRole('combobox', { name: 'Models from the tested endpoint' })).toBeNull();
	await fireEvent.input(host, { target: { value: 'http://unsaved.example' } });

	await fireEvent.click(screen.getByRole('button', { name: 'Save' }));
	await screen.findByText('Settings saved.');
	const save = fetch.mock.calls.find(([, init]) => init?.method === 'PUT');
	expect(save?.[0]).toBe('/api/v1/system/settings');
	expect(JSON.parse(String(save?.[1]?.body))).toEqual({
		...original,
		llm: { ...original.llm, host: 'http://unsaved.example', model_name: 'namespace/Model:Tag' }
	});
});

it('preserves manual exact ID entry when catalog discovery is unavailable', async () => {
	const fetch = renderSettings([]);
	const input = await screen.findByRole('textbox', { name: /Default model/ });
	await fireEvent.click(screen.getByRole('button', { name: 'Test LLM connection' }));
	await screen.findByText('Model listing is unavailable for this connection.');
	await fireEvent.input(input, { target: { value: 'custom:exact' } });
	await fireEvent.click(screen.getByRole('button', { name: 'Save' }));
	await screen.findByText('Settings saved.');
	const save = fetch.mock.calls.find(([, init]) => init?.method === 'PUT');
	expect(JSON.parse(String(save?.[1]?.body)).llm.model_name).toBe('custom:exact');
});

it('explains that testing credentials at a changed endpoint requires a restart', async () => {
	renderSettings([], { outcome: 'credentials_required', authentication: 'restart_required' });
	await fireEvent.click(await screen.findByRole('button', { name: 'Test LLM connection' }));
	await screen.findByText('The endpoint denied the request without credentials.');
	expect(
		screen.getByText(/Restart the server to test the configured credentials at this endpoint/)
	).toBeDefined();
	expect(screen.queryByText(/Credentials rejected/)).toBeNull();
});

it('turns test mode on only after saving', async () => {
	const fetch = renderSettings([]);
	const option = (await screen.findByRole('checkbox', {
		name: /Store processing steps/
	})) as HTMLInputElement;
	expect(option.checked).toBe(false);
	await fireEvent.click(option);
	expect(fetch.mock.calls.some(([, init]) => init?.method === 'PUT')).toBe(false);
	await fireEvent.click(screen.getByRole('button', { name: 'Save' }));
	await screen.findByText('Settings saved.');
	const save = fetch.mock.calls.find(([, init]) => init?.method === 'PUT');
	expect(JSON.parse(String(save?.[1]?.body)).test_mode).toBe(true);
});

it('offers the context size only for Ollama', async () => {
	const fetch = renderSettings([]);
	const provider = await screen.findByRole('combobox', { name: /Provider/ });
	expect(screen.queryByRole('spinbutton', { name: /Context size/ })).toBeNull();
	await fireEvent.change(provider, { target: { value: 'ollama' } });
	const size = screen.getByRole<HTMLInputElement>('spinbutton', { name: /Context size/ });
	expect(size.value).toBe('16384');
	await fireEvent.input(size, { target: { value: '32768' } });
	await fireEvent.click(screen.getByRole('button', { name: 'Save' }));
	const put = fetch.mock.calls.find(([, init]) => init?.method === 'PUT');
	expect(JSON.parse(String(put?.[1]?.body)).llm.context_size).toBe(32768);
});

it('warns when the context size may be too small', async () => {
	renderSettings([{ id: 'original', image_input: 'supported', context_size: 8192 }]);
	const provider = await screen.findByRole('combobox', { name: /Provider/ });
	expect(screen.queryByText(/16384 is recommended/)).toBeNull();
	await fireEvent.click(screen.getByRole('button', { name: 'Test LLM connection' }));
	await screen.findByText(/The model server uses a context size of 8192 tokens/);

	await fireEvent.change(provider, { target: { value: 'ollama' } });
	expect(screen.queryByText(/16384 is recommended/)).toBeNull();
	const size = screen.getByRole('spinbutton', { name: /Context size/ });
	await fireEvent.input(size, { target: { value: '4096' } });
	expect(screen.getByText(/The context size is 4096 tokens/)).toBeDefined();
	await fireEvent.input(size, { target: { value: '0' } });
	expect(screen.getByText(/Ollama chooses the context size itself/)).toBeDefined();
});
