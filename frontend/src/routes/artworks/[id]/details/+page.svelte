<script lang="ts">
	import ArtworkMetaPanel from '#lib/components/artwork/ArtworkMetaPanel.svelte';
	import ArtworkSubPageShell from '#lib/components/artwork/ArtworkSubPageShell.svelte';
	import { page } from '$app/state';

	let imageId = $derived(page.params.id ?? '');
</script>

<ArtworkSubPageShell {imageId} title="詳細">
	{#snippet children(detail, activePage)}
		<ArtworkMetaPanel page={activePage} posts={detail.posts} />
	{/snippet}
</ArtworkSubPageShell>
