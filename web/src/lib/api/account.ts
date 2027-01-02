// One authenticated principal per document. Retiring it is irreversible so even
// work still preparing a photo or waiting on a retry cannot adopt a new login.
let account: string | undefined;
let retired = false;
let unauthorizedHandler: (() => void) | undefined;

export function onUnauthorized(handler: () => void) {
	unauthorizedHandler = handler;
}

export function bindAccount(id: string) {
	if (account && account !== id) retireAccount();
	assertCurrent();
	account = id;
}

export function retireAccount() {
	retired = true;
}

function assertCurrent() {
	if (retired) throw new DOMException('Session changed', 'AbortError');
}

export async function accountFetch(url: string, init?: RequestInit) {
	assertCurrent();
	if (account) {
		const headers = new Headers(init?.headers);
		headers.set('X-Expected-Account', account);
		init = { ...init, headers };
	}
	const response = await fetch(url, init);
	assertCurrent();
	if (account && (response.status === 412 || response.status === 401)) {
		retireAccount();
		unauthorizedHandler?.();
		assertCurrent();
	}
	return {
		ok: response.ok,
		status: response.status,
		statusText: response.statusText,
		async json() {
			const value = await response.json();
			assertCurrent();
			return value;
		},
		async text() {
			const value = await response.text();
			assertCurrent();
			return value;
		}
	};
}
