<script lang="ts">
	import ArtworkSubPageShell from '#lib/components/artwork/ArtworkSubPageShell.svelte';
	import ArtworkTagPanel from '#lib/components/artwork/ArtworkTagPanel.svelte';
	import { page } from '$app/state';

	let imageId = $derived(page.params.id ?? '');
</script>

<ArtworkSubPageShell {imageId} title="タグ">
	{#snippet children(detail, onTagsUpdated)}
		<ArtworkTagPanel
			imageId={detail.id}
			tags={detail.tags}
			hasEmbedding={detail.has_embedding}
			{onTagsUpdated}
		/>
	{/snippet}
</ArtworkSubPageShell>
