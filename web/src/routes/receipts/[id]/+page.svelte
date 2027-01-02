<script lang="ts">
	import { page } from '$app/state';
	import { session } from '#lib/auth.ts';
	import ReceiptDetail from './ReceiptDetail.svelte';

	let id = $derived(page.params.id ?? '');
	let viewerId = $derived($session && $session !== 'loading' ? $session.id : null);
</script>

{#if viewerId !== null}
	{#key JSON.stringify([viewerId, id])}
		<ReceiptDetail {id} {viewerId} />
	{/key}
{/if}
