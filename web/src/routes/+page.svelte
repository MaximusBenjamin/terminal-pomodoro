<script lang="ts">
	import { goto } from '$app/navigation';
	import { onMount } from 'svelte';
	import { DEFAULT_HANDLE } from '$lib/config';

	onMount(() => {
		goto(`/${DEFAULT_HANDLE}`, { replaceState: true });
	});
</script>

<p style="padding: 2rem" class="muted">Loading…</p>
