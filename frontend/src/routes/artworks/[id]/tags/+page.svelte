<script lang="ts">
	import ArtworkSubPageShell from '#lib/components/artwork/ArtworkSubPageShell.svelte';
	import ArtworkTagPanel from '#lib/components/artwork/ArtworkTagPanel.svelte';
	import { page } from '$app/state';

	let imageId = $derived(page.params.id ?? '');
</script>

<ArtworkSubPageShell {imageId} title="タグ">
	{#snippet children(_detail, activePage, onTagsUpdated)}
		<ArtworkTagPanel
			imageId={activePage.id}
			tags={activePage.tags}
			hasEmbedding={activePage.has_embedding}
			{onTagsUpdated}
		/>
	{/snippet}
</ArtworkSubPageShell>
