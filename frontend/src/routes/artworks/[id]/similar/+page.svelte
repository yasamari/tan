<script lang="ts">
	import ArtworkSubPageShell from '#lib/components/artwork/ArtworkSubPageShell.svelte';
	import { artworkSubPageHref } from '#lib/components/artwork/artwork-detail.ts';
	import SimilarArtworksSection from '#lib/components/artwork/SimilarArtworksSection.svelte';
	import { page } from '$app/state';

	let imageId = $derived(page.params.id ?? '');
</script>

<ArtworkSubPageShell {imageId} title="関連画像">
	{#snippet children(_detail, activePage)}
		<SimilarArtworksSection
			imageId={activePage.id}
			detailHasEmbedding={activePage.has_embedding}
			returnUrl={artworkSubPageHref(activePage.id, 'similar')}
			eager
			compact
		/>
	{/snippet}
</ArtworkSubPageShell>
