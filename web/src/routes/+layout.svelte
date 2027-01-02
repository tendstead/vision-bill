<script lang="ts">
	import type { Snippet } from 'svelte';
	import { onMount } from 'svelte';
	import { QueryClientProvider, createQuery } from '@tanstack/svelte-query';
	import { page } from '$app/state';
	import { resolve } from '$app/paths';
	import { goto } from '$app/navigation';
	import '@tendstead/ui/theme.css';
	import '../app.css';
	import { AppShell, type Destination } from '@tendstead/ui';
	import {
		LayoutDashboard,
		Upload,
		Folder,
		ReceiptText,
		Search,
		ChartNoAxesCombined,
		Clock,
		FlaskConical,
		Settings
	} from '@lucide/svelte';
	import { bindAccount, retireAccount } from '#lib/api/account.ts';
	import { api } from '#lib/api/client.ts';
	import { initSession, session, signOut } from '#lib/auth.ts';
	import { LOCALES, locale, setLocale, t } from '#lib/i18n/index.ts';
	import { queryClient } from '#lib/query/client.ts';
	import { queryKeys } from '#lib/query/keys.ts';
	import { colorToStyle } from '#lib/collection-colors.ts';
	import Snackbar from '#lib/ui/Snackbar.svelte';
	import Icon from '#lib/ui/Icon.svelte';

	let { children }: { children: Snippet } = $props();

	let theme = $state<'light' | 'dark'>(
		document.documentElement.dataset.theme === 'dark' ? 'dark' : 'light'
	);
	function toggleTheme() {
		theme = theme === 'light' ? 'dark' : 'light';
		document.documentElement.dataset.theme = theme;
		localStorage.setItem('vb-theme', theme);
	}

	function onLocaleChange(event: Event) {
		const select = event.currentTarget as HTMLSelectElement;
		const value = select.value;
		if (value === 'en' || value === 'de') {
			void setLocale(value);
		}
	}

	async function handleSignOut() {
		await signOut();
	}

	// Resolved user for rendering; null while loading or signed out.
	let currentUser = $derived.by(() => {
		const s = $session;
		return s === 'loading' || s === null ? null : s;
	});

	let activePath = $derived(page.url.pathname);

	// Populate the session once on start (the HttpOnly cookie is the source of
	// truth; this is just the client's view of it).
	onMount(() => {
		let viewer: string | undefined;
		function scopeStorage(id: string) {
			try {
				if (!id || sessionStorage.getItem('vb-viewer') !== id) {
					sessionStorage.removeItem('benchmark-reuse-receipts');
					sessionStorage.removeItem('benchmark-reuse-scoring');
					sessionStorage.setItem('vb-viewer', id);
				}
			} catch {
				// Storage may be disabled.
			}
		}
		function reset() {
			retireAccount();
			session.set('loading');
			queryClient.clear();
			scopeStorage('');
			window.location.replace(resolve('/login'));
		}
		function changed(event: StorageEvent) {
			if (event.key === 'vb-session-change') reset();
		}
		function restored(event: PageTransitionEvent) {
			if (event.persisted) reset();
		}
		const unsubscribe = session.subscribe((user) => {
			if (user === 'loading') return;
			if (viewer && viewer !== user?.id) return reset();
			if (user) {
				viewer = user.id;
				scopeStorage(viewer);
				bindAccount(viewer);
			}
		});
		window.addEventListener('storage', changed);
		window.addEventListener('pageshow', restored);
		void initSession();
		return () => {
			unsubscribe();
			window.removeEventListener('storage', changed);
			window.removeEventListener('pageshow', restored);
		};
	});

	// Auth guard: signed out -> the login page; signed in on /login -> home.
	$effect(() => {
		if ($session === null && activePath !== '/login') void goto(resolve('/login'));
		if (currentUser !== null && activePath === '/login') void goto(resolve('/'));
	});

	const queue = createQuery(
		() => ({
			queryKey: queryKeys.images({
				status: ['pending', 'processing', 'failed', 'timed_out', 'unreadable']
			}),
			queryFn: () =>
				api.listImages({ status: ['pending', 'processing', 'failed', 'timed_out', 'unreadable'] }),
			staleTime: 30_000,
			refetchInterval: 30_000,
			enabled: currentUser !== null
		}),
		() => queryClient
	);

	let queueCount = $derived(queue.data?.length ?? 0);

	// The caller's active (auto-capturing) collection, if any — drives the
	// header status dot and is one of the three surfaces kept in sync by
	// invalidating collections()/collectionsActive() on activate/deactivate.
	const active = createQuery(
		() => ({
			queryKey: queryKeys.collectionsActive(),
			queryFn: () => api.getActiveCollection(),
			enabled: currentUser !== null
		}),
		() => queryClient
	);
	let activeCollection = $derived(active.data ?? null);

	let destinations: Destination[] = $derived([
		{
			id: 'dashboard',
			href: resolve('/'),
			label: $t('nav.dashboard'),
			icon: LayoutDashboard,
			match: 'exact'
		},
		{ id: 'upload', href: resolve('/upload'), label: $t('nav.upload'), icon: Upload },
		{
			id: 'collections',
			href: resolve('/collections'),
			label: $t('nav.collections'),
			icon: Folder
		},
		{ id: 'receipts', href: resolve('/receipts'), label: $t('nav.receipts'), icon: ReceiptText },
		{ id: 'search', href: resolve('/search'), label: $t('nav.search'), icon: Search },
		{
			id: 'statistics',
			href: resolve('/statistics'),
			label: $t('nav.statistics'),
			icon: ChartNoAxesCombined
		},
		{
			id: 'queue',
			href: resolve('/queue'),
			label: $t('nav.queue'),
			icon: Clock,
			badge: queueCount || undefined
		},
		{
			id: 'benchmarks',
			href: resolve('/benchmarks/results'),
			label: $t('nav.benchmarks'),
			icon: FlaskConical,
			permitted: currentUser?.is_admin === true
		},
		{
			id: 'settings',
			href: resolve('/settings'),
			label: $t('nav.settings'),
			icon: Settings
		}
	]);
</script>

<QueryClientProvider client={queryClient}>
	{#if $session === 'loading'}
		<div class="flex min-h-[calc(100vh-4rem)] items-center justify-center p-8">
			<p class="text-sm text-on-surface-variant">{$t('common.loading')}</p>
		</div>
	{:else if currentUser === null}
		{#if activePath === '/login'}
			<div class="flex min-h-[calc(100vh-4rem)] items-center justify-center p-4">
				{@render children()}
			</div>
		{/if}
	{:else}
		<AppShell
			brand={$t('app.name')}
			appLabel="Tendstead"
			pageTitle={$t('app.name')}
			pathname={activePath}
			{destinations}
			mobilePrimaryIds={['dashboard', 'upload', 'receipts']}
			locale={$locale ?? undefined}
		>
			{#snippet pageActions()}
				{#if activeCollection}
					<a
						href={resolve('/')}
						title={$t('collections.capturing')}
						aria-label={$t('collections.capturing')}
						class="flex size-8 shrink-0 items-center justify-center rounded-full hover:bg-surface-container-high"
					>
						<span class="size-2.5 rounded-full" style={colorToStyle(activeCollection.color)}></span>
					</a>
				{/if}
				{#if queueCount > 0}
					<a
						href={resolve('/queue')}
						title={$t('nav.queue')}
						class="flex items-center gap-1 rounded-full bg-tertiary-container px-3 py-1 text-sm font-medium text-on-tertiary-container"
					>
						<Icon icon="queue" />{queueCount}
					</a>
				{/if}
			{/snippet}
			{#snippet account()}
				<div class="flex flex-col gap-3 text-sm">
					<span class="break-words text-on-surface-variant">
						{$t('nav.signedInAs', { values: { name: currentUser.username } })}
					</span>
					<div class="flex flex-wrap items-center gap-2">
						<label class="sr-only" for="locale-select">{$t('language.label')}</label>
						<select
							id="locale-select"
							class="rounded-lg border border-outline-variant bg-surface px-2 py-2 text-sm"
							value={$locale}
							onchange={onLocaleChange}
						>
							{#each LOCALES as code (code)}<option value={code}>
									{code.toUpperCase()}
								</option>{/each}
						</select>
						<button
							type="button"
							class="rounded-lg p-2 hover:bg-surface-container-high"
							title={$t('theme.toggle')}
							aria-label={$t('theme.toggle')}
							onclick={toggleTheme}
						>
							<Icon icon={theme === 'dark' ? 'theme-light' : 'theme-dark'} />
						</button>
						<button
							type="button"
							class="rounded-lg border border-outline-variant px-3 py-2 text-sm font-medium hover:bg-surface-container-high"
							onclick={handleSignOut}
						>
							{$t('nav.signOut')}
						</button>
					</div>
				</div>
			{/snippet}
			{@render children()}
		</AppShell>
	{/if}

	<Snackbar />
</QueryClientProvider>
