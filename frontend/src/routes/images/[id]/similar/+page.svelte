<script lang="ts">
	import ArtworkSubPageShell from '#lib/components/artwork/ArtworkSubPageShell.svelte';
	import SimilarArtworksSection from '#lib/components/artwork/SimilarArtworksSection.svelte';
	import { page } from '$app/state';

	let imageId = $derived(page.params.id ?? '');
</script>

<ArtworkSubPageShell {imageId} title="関連画像">
	{#snippet children(detail)}
		<SimilarArtworksSection
			imageId={detail.id}
			detailHasEmbedding={detail.has_embedding}
			returnUrl={`/images/${detail.id}/similar`}
			eager
			compact
		/>
	{/snippet}
</ArtworkSubPageShell>
