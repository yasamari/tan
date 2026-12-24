<script lang="ts">
	import { IconButton } from 'noph-ui';
	import { Icon } from 'noph-ui/icons';
	import type { PostPageResponse } from '#lib/api/generated/model/index.ts';
	import { imageFileUrl } from '#lib/api/media-url.ts';
	import { thumbHashToDataUrl } from '#lib/imaging/thumbhash.ts';
	import { libraryEvents } from '#lib/library/events.svelte.ts';

	let {
		pages,
		currentImageId,
		showOriginal = false,
		zoomActual = false,
		sheetMode = false,
		onOpenPage,
	}: {
		pages: PostPageResponse[];
		currentImageId: string;
		showOriginal?: boolean;
		zoomActual?: boolean;
		sheetMode?: boolean;
		onOpenPage?: (imageId: string) => void;
	} = $props();

	let loadedUrls = $state<Record<string, boolean>>({});
	let failedUrls = $state<Record<string, boolean>>({});

	let variant = $derived<'preview' | 'original'>(
		showOriginal ? 'original' : 'preview',
	);

	let remainingPages = $derived(
		pages
			.map((page, index) => ({
				page,
				pageNumber: index + 1,
			}))
			.filter(({ page }) => page.id !== currentImageId),
	);
</script>

{#if remainingPages.length > 0}
	<section
		class={['post-pages-stream', sheetMode && 'post-pages-stream-sheet']}
		aria-label="投稿の続きのページ"
	>
		{#each remainingPages as { page, pageNumber } (page.id)}
			{@const src = imageFileUrl(page.id, variant)}
			{@const placeholderUrl = thumbHashToDataUrl(page.thumbhash)}
			{@const isLoaded = loadedUrls[src] || libraryEvents.hasLoadedUrl(src)}
			{@const isFailed = Boolean(failedUrls[src])}
			{@const hasDims = Boolean(
				page.width && page.height && page.width > 0 && page.height > 0,
			)}
			<figure
				id={`post-page-${page.id}`}
				class="post-page-figure"
				style:width={hasDims
					? zoomActual
						? `${page.width}px`
						: `min(100%, calc(var(--page-max-h) * ${page.width} / ${page.height}), ${page.width}px)`
					: undefined}
			>
				<div
					class="post-page-media"
					style:aspect-ratio={hasDims
						? `${page.width} / ${page.height}`
						: undefined}
				>
					{#if !isFailed}
						{#if placeholderUrl}
							<div
								class={[
									'post-page-placeholder',
									isLoaded && 'post-page-placeholder-hidden',
								]}
								aria-hidden="true"
								style:background-image={`url("${placeholderUrl}")`}
							></div>
						{/if}
						<img
							{src}
							alt={`${pageNumber} ページ目`}
							loading="lazy"
							decoding="async"
							class={[
								'post-page-img',
								zoomActual && 'post-page-img-actual',
								isLoaded && 'post-page-img-loaded',
							]}
							onload={() => {
								libraryEvents.markUrlLoaded(src);
								loadedUrls = { ...loadedUrls, [src]: true };
							}}
							onerror={() => {
								failedUrls = { ...failedUrls, [src]: true };
							}}
						>
					{:else}
						<div class="post-page-fallback" aria-hidden="true">
							<Icon>broken_image</Icon>
						</div>
					{/if}

					<span class="post-page-badge"> {pageNumber} / {pages.length} </span>

					{#if onOpenPage}
						<div class="post-page-action">
							<IconButton
								type="button"
								size="xs"
								variant="tonal"
								title={`${pageNumber} ページ目の詳細・タグを開く`}
								aria-label={`${pageNumber} ページ目の詳細・タグを開く`}
								onclick={() => onOpenPage(page.id)}
							>
								<Icon>open_in_new</Icon>
							</IconButton>
						</div>
					{/if}
				</div>
			</figure>
		{/each}
	</section>
{/if}

<style>
	.post-pages-stream {
		--page-max-h: calc(100dvh - 4rem);
		display: flex;
		flex-direction: column;
		align-items: center;
		gap: 0;
		padding: 0 0 1.5rem;
		background-color: var(--np-color-surface-container-lowest);
	}

	.post-pages-stream-sheet {
		--page-max-h: 100dvh;
		padding-bottom: 5.5rem;
	}

	.post-page-figure {
		margin: 0;
		max-width: 100%;
		scroll-margin-top: 4rem;
	}

	.post-page-media {
		position: relative;
		width: 100%;
		overflow: hidden;
		background-color: var(--np-color-surface-container-low);
	}

	.post-page-placeholder {
		position: absolute;
		inset: 0;
		z-index: 0;
		background-size: cover;
		background-position: center;
		pointer-events: none;
		opacity: 1;
		transition: opacity var(--np-motion-expressive-default-effects);
		transition-delay: 120ms;
	}

	.post-page-placeholder-hidden {
		opacity: 0;
	}

	.post-page-img {
		position: relative;
		z-index: 1;
		display: block;
		width: 100%;
		max-height: var(--page-max-h);
		height: auto;
		object-fit: contain;
		opacity: 0;
		transition: opacity var(--np-motion-expressive-default-effects);
	}

	.post-page-img-actual {
		max-height: none;
	}

	.post-page-img-loaded {
		opacity: 1;
	}

	.post-page-fallback {
		display: flex;
		align-items: center;
		justify-content: center;
		min-height: 12rem;
		color: var(--np-color-on-surface-variant);
		--np-icon-size: 2rem;
	}

	.post-page-badge {
		position: absolute;
		inset-block-start: 0.625rem;
		inset-inline-start: 0.625rem;
		z-index: 2;
		padding: 0.1875rem 0.55rem;
		border-radius: var(--np-shape-corner-full);
		background-color: rgba(11, 15, 18, 0.72);
		color: #f7fafe;
		font-size: 0.75rem;
		font-weight: 600;
		font-variant-numeric: tabular-nums;
		backdrop-filter: blur(4px);
		pointer-events: none;
	}

	.post-page-action {
		position: absolute;
		inset-block-start: 0.5rem;
		inset-inline-end: 0.5rem;
		z-index: 2;
		opacity: 0;
		transition: opacity var(--np-motion-expressive-fast-effects);
	}

	.post-page-media:hover .post-page-action,
	.post-page-media:focus-within .post-page-action {
		opacity: 1;
	}

	@media (hover: none) {
		.post-page-action {
			opacity: 0.9;
		}
	}
</style>
