<script lang="ts">
	import { tick, type Snippet } from 'svelte';
	import { t } from '$lib/i18n';

	let { edit, photos }: { edit: Snippet; photos?: Snippet } = $props();
	type View = 'edit' | 'photos';
	const uid = $props.id();
	const views: View[] = ['edit', 'photos'];
	const scroll: Record<View, number> = { edit: 0, photos: 0 };
	let active = $state<View>('edit');
	let tabs = $state<HTMLDivElement>();

	async function select(view: View) {
		if (active === view) return;
		scroll[active] = window.scrollY;
		active = view;
		await tick();
		if (tabs?.isConnected && active === view) {
			window.scrollTo({ top: scroll[view], behavior: 'instant' });
		}
	}

	function onTabKey(event: KeyboardEvent) {
		if (!['ArrowLeft', 'ArrowRight', 'Home', 'End'].includes(event.key)) return;
		event.preventDefault();
		const view =
			event.key === 'Home' || (event.key !== 'End' && active === 'photos') ? 'edit' : 'photos';
		tabs?.querySelector<HTMLButtonElement>(`[id="${uid}-${view}"]`)?.focus({ preventScroll: true });
		void select(view);
	}
</script>

<div class="mt-6 min-w-0">
	{#if photos}
		<div
			bind:this={tabs}
			role="tablist"
			aria-label={$t('receipt.reviewWorkspace')}
			class="sticky top-0 z-20 mb-4 grid h-12 grid-cols-2 rounded-lg border border-outline-variant bg-surface p-0.5 lg:hidden"
		>
			{#each views as view (view)}
				<button
					type="button"
					role="tab"
					id={`${uid}-${view}`}
					aria-controls={`${uid}-${view}-panel`}
					aria-selected={active === view}
					tabindex={active === view ? 0 : -1}
					class="rounded-md text-sm font-medium"
					class:bg-primary-container={active === view}
					class:text-on-primary-container={active === view}
					onclick={() => select(view)}
					onkeydown={onTabKey}
				>
					{$t(view === 'edit' ? 'receipt.editTab' : 'receipt.photosTab')}
				</button>
			{/each}
		</div>
		<div class="min-w-0 lg:grid lg:grid-cols-[minmax(20rem,0.8fr)_minmax(0,1.2fr)] lg:gap-8">
			<div
				id={`${uid}-photos-panel`}
				role="tabpanel"
				aria-labelledby={`${uid}-photos`}
				class="min-w-0 lg:block"
				class:hidden={active !== 'photos'}
			>
				<div class="min-w-0 lg:sticky lg:top-20">
					{@render photos()}
				</div>
			</div>
			<div
				id={`${uid}-edit-panel`}
				role="tabpanel"
				aria-labelledby={`${uid}-edit`}
				class="min-w-0 lg:block"
				class:hidden={active !== 'edit'}
			>
				{@render edit()}
			</div>
		</div>
	{:else}
		{@render edit()}
	{/if}
</div>
