<script lang="ts">
	import DevicePreference from './DevicePreference.svelte';
	let { cpu }: { cpu: boolean } = $props();
</script>

<div id="photo-processing" class="space-y-4">
	{#if cpu}
		<DevicePreference name="autoRotate" />
		<DevicePreference name="deskew" />
		<DevicePreference name="unwarp" />
	{:else}
		<DevicePreference name="autoAdjustPhotos" />
	{/if}
</div>
