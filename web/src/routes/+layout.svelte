<script lang="ts">
	import '../app.css';
	import { onMount } from 'svelte';
	let { children } = $props();

	onMount(() => {
		const p = new URLSearchParams(location.search);
		if (p.get('obs') === '1' || p.get('bg') === 'transparent') {
			document.body.classList.add('obs');
		}
	});
</script>

{@render children()}
