<script lang="ts">
	import { resolve } from '$app/paths';
	import { createQuery } from '@tanstack/svelte-query';
	import { session } from '#lib/auth.ts';
	import { api, ApiError } from '#lib/api/client.ts';
	import { t } from '#lib/i18n/index.ts';
	import { queryClient } from '#lib/query/client.ts';
	import { queryKeys } from '#lib/query/keys.ts';
	import PhotoPreferences from '#lib/ui/PhotoPreferences.svelte';
	import DevicePreference from '#lib/ui/DevicePreference.svelte';
	import PhotoWorker from './PhotoWorker.svelte';
	import ReceiptTour from './ReceiptTour.svelte';
	import { RECOMMENDED_CONTEXT } from '#lib/model-context.ts';
	import type { EditableLlmSettings, LlmCatalogResult, SettingsUpdate } from '#lib/types.ts';

	const personalOnly = $derived($session !== 'loading' && $session !== null && !$session.is_admin);

	const uiConfig = createQuery(
		() => ({
			queryKey: queryKeys.uiConfig(),
			queryFn: () => api.getUiConfig(),
			staleTime: 0,
			refetchInterval: 30000
		}),
		() => queryClient
	);
	const settings = createQuery(
		() => ({
			queryKey: queryKeys.settings(),
			queryFn: () => api.getSettings(),
			enabled: !personalOnly
		}),
		() => queryClient
	);

	let form = $state<SettingsUpdate>({
		llm: { provider: 'ollama', host: '', model_name: '', temperature: 0, context_size: 0 },
		allow_registration: true,
		test_mode: false
	});
	let initialized = $state(false);
	let saving = $state(false);
	let saved = $state(false);
	let error = $state('');
	let testing = $state(false);
	let catalogError = $state(false);
	let catalog = $state<LlmCatalogResult>();
	let testedConnection = $state<Pick<EditableLlmSettings, 'provider' | 'host'>>();

	function sameConnection(
		a: Pick<EditableLlmSettings, 'provider' | 'host'> | undefined,
		b: Pick<EditableLlmSettings, 'provider' | 'host'> | undefined
	): boolean {
		return a !== undefined && b !== undefined && a.provider === b.provider && a.host === b.host;
	}

	const matchesTestedConnection = $derived(sameConnection(testedConnection, form.llm));
	const currentCatalog = $derived(matchesTestedConnection ? catalog : undefined);
	const hasEndpointEdits = $derived(!sameConnection(form.llm, settings.data?.llm));

	const modelContext = createQuery(
		() => ({
			queryKey: queryKeys.modelContext(),
			queryFn: () => api.getModelContext(),
			enabled: !personalOnly,
			retry: false
		}),
		() => queryClient
	);

	const contextWarning = $derived.by(() => {
		const { provider, model_name, context_size } = form.llm;
		const stored = settings.data?.llm;
		const unchanged = !hasEndpointEdits && model_name === stored?.model_name;
		const active = unchanged ? modelContext.data?.context_size : undefined;
		if (provider === 'ollama') {
			if (context_size === 0) return { key: 'contextServer', size: 0 };
			if (context_size && context_size < RECOMMENDED_CONTEXT)
				return { key: 'contextLow', size: context_size };
			// Ollama gets the stored size; a smaller window is the model's own limit.
			if (active && stored && active < stored.context_size && active < RECOMMENDED_CONTEXT)
				return { key: 'contextModelLimit', size: active };
			return undefined;
		}
		const size =
			currentCatalog?.models.find((model) => model.id === model_name)?.context_size ?? active;
		return size && size < RECOMMENDED_CONTEXT ? { key: 'contextLowServer', size } : undefined;
	});

	async function testConnection() {
		if (testing || saving || !settings.data) return;
		const { provider, host } = form.llm;
		const connection = { provider, host };
		testing = true;
		catalog = undefined;
		catalogError = false;
		testedConnection = connection;
		try {
			catalog = await api.testLlmConnection(connection);
		} catch {
			catalogError = true;
		} finally {
			testing = false;
		}
	}

	$effect(() => {
		if (!initialized && settings.data) {
			form = {
				llm: { ...settings.data.llm },
				allow_registration: settings.data.allow_registration,
				test_mode: settings.data.test_mode
			};
			initialized = true;
		}
	});

	function source(field: string): string {
		return settings.data?.sources[field] ?? 'default';
	}

	function isLocked(field: string): boolean {
		return source(field) === 'environment';
	}

	function sourceLabel(field: string): string {
		return $t(`settings.source${source(field)[0].toUpperCase()}${source(field).slice(1)}`);
	}

	async function save() {
		if (saving || testing) return;
		saving = true;
		saved = false;
		error = '';
		try {
			const result = await api.updateSettings(form);
			form = {
				llm: { ...result.llm },
				allow_registration: result.allow_registration,
				test_mode: result.test_mode
			};
			queryClient.setQueryData(queryKeys.settings(), result);
			await queryClient.invalidateQueries({ queryKey: queryKeys.uiConfig() });
			await queryClient.invalidateQueries({ queryKey: queryKeys.modelContext() });
			await queryClient.invalidateQueries({ queryKey: queryKeys.readingQuality() });
			saved = true;
		} catch (cause) {
			error = cause instanceof ApiError ? cause.detail : $t('settings.saveError');
		} finally {
			saving = false;
		}
	}
</script>

<svelte:head>
	<title>{$t('pages.settings.title')} – {$t('app.name')}</title>
</svelte:head>

<section>
	<h1 class="text-2xl font-semibold">{$t('pages.settings.title')}</h1>
	<p class="mt-2 text-on-surface-variant">{$t('settings.description')}</p>

	<fieldset
		class="mt-6 max-w-2xl rounded-xl border border-outline-variant bg-surface-container-low p-5"
	>
		<legend class="px-1 font-semibold">{$t('settings.device.title')}</legend>
		<div class="mt-2 space-y-4">
			<DevicePreference name="autoLineTotals" />
			{#if uiConfig.data?.photo_worker_paused}<p class="text-sm">
					{$t('photoWorker.paused')}
				</p>{:else if uiConfig.data}<PhotoPreferences cpu={!!uiConfig.data.photo_worker} />{/if}
		</div>
	</fieldset>

	{#if !personalOnly && settings.isLoading}
		<p class="mt-6 text-sm text-on-surface-variant">{$t('common.loading')}</p>
	{:else if !personalOnly && settings.error}
		<p class="mt-6 text-sm text-error" role="alert">{$t('settings.loadError')}</p>
	{:else if !personalOnly && settings.data}
		<PhotoWorker locked={isLocked('images.photo_worker')} />
		<form
			class="mt-6 max-w-2xl space-y-6"
			onsubmit={(event) => {
				event.preventDefault();
				void save();
			}}
		>
			<fieldset class="rounded-xl border border-outline-variant bg-surface-container-low p-5">
				<legend class="px-1 font-semibold">{$t('settings.llm')}</legend>
				<div class="mt-2 space-y-4">
					<label class="block text-sm">
						<span class="flex items-center justify-between gap-2">
							<span>{$t('settings.provider')}</span><span class="text-xs text-on-surface-variant">
								{sourceLabel('llm.provider')}
							</span>
						</span>
						<select
							class="mt-1 block w-full rounded-lg border border-outline-variant bg-surface p-2.5"
							bind:value={form.llm.provider}
							disabled={isLocked('llm.provider')}
						>
							<option value="ollama">Ollama</option><option value="anthropic">
								Anthropic
							</option><option value="openai">OpenAI</option>
						</select>
					</label>
					<label class="block text-sm">
						<span class="flex items-center justify-between gap-2">
							<span>{$t('settings.host')}</span><span class="text-xs text-on-surface-variant">
								{sourceLabel('llm.host')}
							</span>
						</span>
						<input
							class="mt-1 block w-full rounded-lg border border-outline-variant bg-surface p-2.5"
							bind:value={form.llm.host}
							disabled={isLocked('llm.host')}
						/>
					</label>
					<div class="space-y-2 text-sm">
						<div class="flex flex-col items-start gap-3 sm:flex-row sm:items-center">
							<button
								type="button"
								class="shrink-0 rounded-lg border border-outline px-3 py-2 font-medium disabled:opacity-50"
								disabled={testing || saving}
								onclick={testConnection}
							>
								{testing ? $t('common.loading') : $t('settings.catalog.test')}
							</button>
							<p class="rounded-lg bg-warning-container p-3 text-on-warning-container">
								{$t('settings.providerWarning')}
							</p>
						</div>
						{#if catalogError && matchesTestedConnection}
							<p class="text-error" role="alert">{$t('settings.catalog.error')}</p>
						{:else if currentCatalog}
							<div role="status" class="space-y-1">
								<p>{$t(`settings.catalog.outcome.${currentCatalog.outcome}`)}</p>
								<p class="text-on-surface-variant">
									{$t(
										currentCatalog.reached
											? 'settings.catalog.reached'
											: 'settings.catalog.notReached'
									)}
									{#if currentCatalog.reached}
										{$t(
											currentCatalog.authentication === 'restart_required' && hasEndpointEdits
												? 'settings.catalog.draftCredentials'
												: `settings.catalog.auth.${currentCatalog.authentication}`
										)}
									{/if}
								</p>
							</div>
							{#if currentCatalog.models.length > 0}
								<label class="block">
									{$t('settings.catalog.choose')}
									<select
										class="mt-1 block w-full rounded-lg border border-outline-variant bg-surface p-2.5"
										value={currentCatalog.models.some((model) => model.id === form.llm.model_name)
											? form.llm.model_name
											: ''}
										disabled={saving || isLocked('llm.model_name')}
										onchange={(event) => {
											form.llm.model_name = event.currentTarget.value;
										}}
									>
										<option value="" disabled>{$t('settings.catalog.placeholder')}</option>
										{#each currentCatalog.models as model (model.id)}
											<option value={model.id}>
												{model.id} — {$t(`settings.catalog.image.${model.image_input}`)}
											</option>
										{/each}
									</select>
								</label>
							{/if}
						{/if}
					</div>
					<label class="block text-sm">
						<span class="flex items-center justify-between gap-2">
							<span>{$t('settings.model')}</span><span class="text-xs text-on-surface-variant">
								{sourceLabel('llm.model_name')}
							</span>
						</span>
						<input
							class="mt-1 block w-full rounded-lg border border-outline-variant bg-surface p-2.5"
							bind:value={form.llm.model_name}
							disabled={isLocked('llm.model_name')}
						/>
					</label>
					<label class="block text-sm">
						<span class="flex items-center justify-between gap-2">
							<span>{$t('settings.temperature')}</span><span
								class="text-xs text-on-surface-variant"
							>
								{sourceLabel('llm.temperature')}
							</span>
						</span>
						<input
							class="mt-1 block w-full rounded-lg border border-outline-variant bg-surface p-2.5"
							type="number"
							min="0"
							max="2"
							step="0.1"
							bind:value={form.llm.temperature}
							disabled={isLocked('llm.temperature')}
						/>
					</label>
					{#if form.llm.provider === 'ollama'}
						<label class="block text-sm">
							<span class="flex items-center justify-between gap-2">
								<span>{$t('settings.contextSize')}</span><span
									class="text-xs text-on-surface-variant"
								>
									{sourceLabel('llm.context_size')}
								</span>
							</span>
							<input
								class="mt-1 block w-full rounded-lg border border-outline-variant bg-surface p-2.5"
								type="number"
								min="0"
								max="1048576"
								step="1"
								required
								bind:value={form.llm.context_size}
								disabled={isLocked('llm.context_size')}
							/>
							<span class="mt-1 block text-xs text-on-surface-variant">
								{$t('settings.contextSizeHint')}
							</span>
						</label>
					{/if}
					{#if contextWarning}
						<p
							class="rounded-lg bg-warning-container p-3 text-sm text-on-warning-container"
							role="status"
						>
							{$t(`settings.${contextWarning.key}`, {
								values: {
									size: String(contextWarning.size),
									recommended: String(RECOMMENDED_CONTEXT)
								}
							})}
						</p>
					{/if}
					<a class="inline-block text-sm text-primary underline" href={resolve('/help')}>
						{$t('settings.readingTips')}
					</a>
				</div>
			</fieldset>

			<ReceiptTour />

			<fieldset class="rounded-xl border border-outline-variant bg-surface-container-low p-5">
				<legend class="px-1 font-semibold">{$t('settings.registration')}</legend>
				<label class="mt-2 flex items-center justify-between gap-3 text-sm">
					<span>
						<span class="block">{$t('settings.allowRegistration')}</span><span
							class="text-xs text-on-surface-variant"
						>
							{sourceLabel('auth.allow_registration')}
						</span>
					</span>
					<input
						type="checkbox"
						class="size-4"
						bind:checked={form.allow_registration}
						disabled={isLocked('auth.allow_registration')}
					/>
				</label>
			</fieldset>

			<fieldset class="rounded-xl border border-outline-variant bg-surface-container-low p-5">
				<legend class="px-1 font-semibold">{$t('settings.testMode')}</legend>
				<label class="mt-2 flex items-center justify-between gap-3 text-sm">
					<span>
						<span class="block">{$t('settings.recordSteps')}</span><span
							class="block text-xs text-on-surface-variant"
						>
							{$t('settings.recordStepsHint')}
						</span><span class="text-xs text-on-surface-variant">
							{sourceLabel('llm.test_mode')}
						</span>
					</span>
					<input
						type="checkbox"
						class="size-4 shrink-0"
						bind:checked={form.test_mode}
						disabled={isLocked('llm.test_mode')}
					/>
				</label>
			</fieldset>

			{#if settings.data.restart_required}
				<p class="rounded-lg bg-warning-container p-3 text-sm text-on-warning-container">
					{$t('settings.restartRequired')}
				</p>
			{/if}
			{#if error}<p class="text-sm text-error" role="alert">{error}</p>{/if}
			{#if saved}<p class="text-sm text-primary" role="status">{$t('settings.saved')}</p>{/if}
			<button
				type="submit"
				class="rounded-lg bg-primary px-4 py-2.5 text-sm font-medium text-on-primary disabled:opacity-50"
				disabled={saving || testing}
			>
				{saving ? $t('common.loading') : $t('common.save')}
			</button>
		</form>
	{/if}
</section>
