import { afterEach, expect, it, vi } from 'vitest';

afterEach(() => {
	vi.unstubAllGlobals();
	vi.resetModules();
});

it('discards late bodies and blocks delayed dispatch after a session change', async () => {
	const { bindAccount, accountFetch, retireAccount } = await import('./account');
	bindAccount('alice');
	const body = Promise.withResolvers<string>();
	const send = vi.fn().mockResolvedValue({ status: 200, json: () => body.promise });
	vi.stubGlobal('fetch', send);
	const response = await accountFetch('/statistics/habits', {
		method: 'POST',
		headers: { 'Content-Type': 'application/json' }
	});
	const headers = send.mock.calls[0][1].headers as Headers;
	expect(headers.get('X-Expected-Account')).toBe('alice');
	expect(headers.get('Content-Type')).toBe('application/json');
	const pending = response.json();
	retireAccount();
	body.resolve('private');
	await expect(pending).rejects.toMatchObject({ name: 'AbortError' });
	await expect(accountFetch('/images', { method: 'POST' })).rejects.toMatchObject({
		name: 'AbortError'
	});
	expect(send).toHaveBeenCalledOnce();
});

it('retires the document once and ignores an earlier request arriving later', async () => {
	const { bindAccount, accountFetch, onUnauthorized } = await import('./account');
	const reset = vi.fn();
	onUnauthorized(reset);
	bindAccount('alice');
	const delayed = Promise.withResolvers<Response>();
	vi.stubGlobal(
		'fetch',
		vi.fn().mockReturnValueOnce(delayed.promise).mockResolvedValueOnce({ status: 412 })
	);
	const old = accountFetch('/receipts');
	await expect(accountFetch('/images', { method: 'POST' })).rejects.toMatchObject({
		name: 'AbortError'
	});
	delayed.resolve(new Response('[]'));
	await expect(old).rejects.toMatchObject({ name: 'AbortError' });
	expect(reset).toHaveBeenCalledOnce();
});
