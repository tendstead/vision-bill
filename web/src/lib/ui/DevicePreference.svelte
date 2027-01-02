<script lang="ts">
	import { t } from '#lib/i18n/index.ts';
	import { getPreference, setPreference, type Preference } from '#lib/preferences.ts';

	let { name }: { name: Preference } = $props();
	let enabled = $derived(getPreference(name));
</script>

<svelte:window onstorage={() => (enabled = getPreference(name))} />

<label id={name} class="flex min-h-11 cursor-pointer items-center justify-between gap-3 text-sm">
	<span>
		<span class="block">{$t(`settings.device.${name}`)}</span>
		<span class="block text-xs text-on-surface-variant">{$t(`settings.device.${name}Hint`)}</span>
	</span>
	<input
		type="checkbox"
		class="size-5 shrink-0 accent-primary"
		checked={enabled}
		onchange={(event) => {
			enabled = event.currentTarget.checked;
			setPreference(name, enabled);
		}}
	/>
</label>
