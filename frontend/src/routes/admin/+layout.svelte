<script lang="ts">
	import type { Snippet } from 'svelte';
	import { auth } from '#lib/auth/auth.svelte.ts';
	import { goto } from '$app/navigation';

	let { children }: { children: Snippet } = $props();

	$effect(() => {
		if (!auth.initialized) return;
		if (auth.isAuthenticated && !auth.isAdmin) {
			void goto('/', { replaceState: true });
		}
	});
</script>

{#if auth.isAdmin}
	{@render children()}
{/if}
