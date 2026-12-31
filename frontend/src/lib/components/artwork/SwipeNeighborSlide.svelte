<script lang="ts">
	import { Icon } from 'noph-ui/icons';
	import { imageFileUrl } from '#lib/api/media-url.ts';
	import type {
		MultiPageSwipePreview,
		SwipePreviewPage,
	} from '#lib/components/artwork/multipage-preview.ts';
	import { thumbHashToDataUrl } from '#lib/imaging/thumbhash.ts';
	import { libraryEvents } from '#lib/library/events.svelte.ts';
	import { isSafeRating, safeMode } from '#lib/settings/safe-mode.svelte.ts';

	let {
		direction,
		mode,
		imageSrc,
		preview,
		singlePage,
		variant,
		sheetMode = false,
		immersive = false,
		onImageLoad,
	}: {
		direction: 'prev' | 'next';
		mode: 'stage' | 'post-stage';
		imageSrc: string;
		preview: MultiPageSwipePreview;
		singlePage?: SwipePreviewPage;
		variant: 'preview' | 'original';
		sheetMode?: boolean;
		immersive?: boolean;
		onImageLoad?: (url: string) => void;
	} = $props();

	let isMultiPagePreview = $derived(preview.pages.length > 0);
	let singleHasDims = $derived(
		Boolean(
			singlePage?.width &&
				singlePage.height &&
				singlePage.width > 0 &&
				singlePage.height > 0,
		),
	);
	let singleBlocked = $derived(
		Boolean(singlePage && safeMode.enabled && !isSafeRating(singlePage.rating)),
	);
	let singlePlaceholder = $derived(thumbHashToDataUrl(singlePage?.thumbhash));

	function handleLoad(url: string) {
		libraryEvents.markUrlLoaded(url);
		onImageLoad?.(url);
	}
</script>

<div
	class={[
		'neighbor-slide',
		mode === 'stage' ? 'neighbor-slide-stage' : 'neighbor-slide-post',
		direction === 'prev' ? 'neighbor-slide-prev' : 'neighbor-slide-next',
		isMultiPagePreview && 'neighbor-slide-multipage',
	]}
	aria-hidden="true"
>
	{#if isMultiPagePreview}
		<div
			class="neighbor-multipage-stack"
			style:transform={preview.offsetY !== 0
				? `translate3d(0, ${preview.offsetY}px, 0)`
				: undefined}
		>
			{#each preview.pages as p, i (p.id)}
				{@const hasDims = Boolean(
					p.width && p.height && p.width > 0 && p.height > 0,
				)}
				{@const pageBlocked = safeMode.enabled && !isSafeRating(p.rating)}
				{@const pPlaceholder = thumbHashToDataUrl(p.thumbhash)}
				<div
					class="neighbor-multipage-page"
					style:width={hasDims
						? `min(100%, calc(var(--stage-h, var(--page-max-h, 100dvh)) * ${p.width} / ${p.height}))`
						: undefined}
					style:aspect-ratio={hasDims ? `${p.width} / ${p.height}` : undefined}
				>
					{#if pageBlocked}
						{#if pPlaceholder}
							<img
								src={pPlaceholder}
								alt=""
								draggable="false"
								class="neighbor-multipage-placeholder"
							>
						{/if}
						<div class="neighbor-safe-badge">
							<Icon>shield</Icon>
						</div>
					{:else}
						{@const pSrc = imageFileUrl(p.id, variant)}
						{#if pPlaceholder && !libraryEvents.hasLoadedUrl(pSrc)}
							<img
								src={pPlaceholder}
								alt=""
								draggable="false"
								class="neighbor-multipage-placeholder"
							>
						{/if}
						<img
							src={pSrc}
							alt=""
							draggable="false"
							class={[
								'neighbor-multipage-img',
								mode === 'stage'
									? 'neighbor-multipage-img-stage'
									: 'neighbor-multipage-img-post',
								hasDims && 'neighbor-multipage-img-framed',
							]}
							onload={() => handleLoad(pSrc)}
						>
					{/if}

					{#if !immersive && preview.totalPages > 1}
						<div class="neighbor-page-overlay">
							<span class="neighbor-page-index-pill">
								{preview.startIndex + i + 1} / {preview.totalPages}
							</span>
							<span
								class={[
									'neighbor-fav-badge',
									p.is_favorite && 'neighbor-fav-badge-active',
								]}
							>
								<Icon>favorite</Icon>
							</span>
						</div>
					{/if}
				</div>
			{/each}
		</div>
	{:else}
		<div
			class={[
				'neighbor-single-frame',
				!singleHasDims && 'neighbor-single-frame-unframed',
			]}
			style:width={singleHasDims && singlePage
				? `min(100%, calc(var(--stage-h, var(--page-max-h, 100dvh)) * ${singlePage.width} / ${singlePage.height}))`
				: undefined}
			style:aspect-ratio={singleHasDims && singlePage
				? `${singlePage.width} / ${singlePage.height}`
				: undefined}
		>
			{#if singleBlocked}
				{#if singlePlaceholder}
					<img
						src={singlePlaceholder}
						alt=""
						draggable="false"
						class="neighbor-multipage-placeholder"
					>
				{/if}
				<div class="neighbor-safe-badge">
					<Icon>shield</Icon>
				</div>
			{:else}
				{#key imageSrc}
					{#if singleHasDims &&
						singlePlaceholder &&
						!libraryEvents.hasLoadedUrl(imageSrc)}
						<img
							src={singlePlaceholder}
							alt=""
							draggable="false"
							class="neighbor-multipage-placeholder"
						>
					{/if}
					<img
						src={imageSrc}
						alt=""
						draggable="false"
						class={[
							'neighbor-single-img',
							singleHasDims && 'neighbor-single-img-framed',
						]}
						onload={() => handleLoad(imageSrc)}
					>
				{/key}
			{/if}

			{#if sheetMode && !immersive && singlePage}
				<span
					class={[
						'neighbor-fav-badge',
						'neighbor-single-fav-badge',
						singlePage.is_favorite && 'neighbor-fav-badge-active',
					]}
				>
					<Icon>favorite</Icon>
				</span>
			{/if}
		</div>
	{/if}
</div>

<style>
	.neighbor-slide {
		position: absolute;
		inset: 0;
		display: flex;
		align-items: center;
		justify-content: center;
	}

	.neighbor-slide:not(.neighbor-slide-multipage) {
		padding-block-start: var(--stage-pad-top, var(--post-pad-top, 0px));
		padding-block-end: var(--stage-pad-bottom, var(--post-pad-bottom, 0px));
	}

	.neighbor-slide-stage {
		width: 100%;
		height: 100%;
	}

	.neighbor-slide-post {
		overflow: hidden;
		background-color: var(--np-color-surface-container-lowest);
	}

	.neighbor-slide-prev {
		transform: translateX(-100%);
	}

	.neighbor-slide-next {
		transform: translateX(100%);
	}

	.neighbor-slide-multipage {
		align-items: flex-start;
		overflow: hidden;
	}

	.neighbor-multipage-stack {
		display: flex;
		flex-direction: column;
		align-items: center;
		gap: 0.25rem;
		width: 100%;
	}

	.neighbor-multipage-page {
		position: relative;
		max-width: 100%;
		overflow: hidden;
		background-color: var(--np-color-surface-container-low);
	}

	.neighbor-multipage-placeholder {
		position: absolute;
		inset: 0;
		z-index: 0;
		display: block;
		width: 100%;
		height: 100%;
		object-fit: cover;
		pointer-events: none;
	}

	.neighbor-multipage-img {
		position: relative;
		z-index: 1;
		display: block;
		width: 100%;
		height: auto;
		object-fit: contain;
	}

	.neighbor-multipage-img-stage {
		max-height: var(--stage-h, 100dvh);
	}

	.neighbor-multipage-img-post {
		max-height: var(--page-max-h);
	}

	.neighbor-multipage-img-framed {
		position: absolute;
		inset: 0;
		width: 100%;
		height: 100%;
	}

	.neighbor-single-frame {
		position: relative;
		display: flex;
		align-items: center;
		justify-content: center;
		max-width: 100%;
		max-height: 100%;
		overflow: hidden;
		pointer-events: none;
	}

	.neighbor-single-frame-unframed {
		width: 100%;
		height: 100%;
	}

	.neighbor-single-img {
		position: relative;
		z-index: 1;
		display: block;
		max-width: 100%;
		max-height: 100%;
		width: auto;
		height: auto;
		object-fit: contain;
		user-select: none;
	}

	.neighbor-single-img-framed {
		position: absolute;
		inset: 0;
		width: 100%;
		height: 100%;
	}

	.neighbor-page-overlay {
		position: absolute;
		inset-inline: 0.625rem;
		inset-block-end: 0.625rem;
		z-index: 3;
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: 0.5rem;
		pointer-events: none;
	}

	.neighbor-page-index-pill {
		padding: 0.1875rem 0.5rem;
		border-radius: var(--np-shape-corner-full);
		background-color: rgba(11, 15, 18, 0.56);
		color: #f7fafe;
		font-size: 0.75rem;
		font-weight: 600;
		font-variant-numeric: tabular-nums;
		backdrop-filter: blur(6px);
	}

	.neighbor-fav-badge {
		display: inline-flex;
		align-items: center;
		justify-content: center;
		width: 2.25rem;
		height: 2.25rem;
		border-radius: var(--np-shape-corner-full);
		background-color: rgba(11, 15, 18, 0.58);
		color: #f7fafe;
		backdrop-filter: blur(6px);
		pointer-events: none;
		--np-icon-size: 1.25rem;
	}

	.neighbor-single-fav-badge {
		position: absolute;
		inset-inline-end: 0.625rem;
		inset-block-end: 0.625rem;
		z-index: 3;
	}

	.neighbor-fav-badge-active {
		background-color: rgba(111, 29, 53, 0.86);
		color: #ffb2c3;
	}

	.neighbor-fav-badge-active :global(.np-icon) {
		font-variation-settings: "FILL" 1;
	}

	.neighbor-safe-badge {
		position: absolute;
		inset: 0;
		z-index: 2;
		display: flex;
		align-items: center;
		justify-content: center;
		color: #f7fafe;
		text-shadow: 0 1px 4px rgba(0, 0, 0, 0.7);
		pointer-events: none;
		--np-icon-size: 1.25rem;
	}
</style>
