<script lang="ts">
	import { Icon } from 'noph-ui/icons';
	import { imageFileUrl } from '#lib/api/media-url.ts';
	import type { MultiPageSwipePreview } from '#lib/components/artwork/multipage-preview.ts';
	import { thumbHashToDataUrl } from '#lib/imaging/thumbhash.ts';
	import { libraryEvents } from '#lib/library/events.svelte.ts';
	import { isSafeRating, safeMode } from '#lib/settings/safe-mode.svelte.ts';

	let {
		direction,
		mode,
		imageSrc,
		preview,
		variant,
		onImageLoad,
	}: {
		direction: 'prev' | 'next';
		mode: 'stage' | 'post-stage';
		imageSrc: string;
		preview: MultiPageSwipePreview;
		variant: 'preview' | 'original';
		onImageLoad?: (url: string) => void;
	} = $props();

	let isMultiPagePreview = $derived(preview.pages.length > 0);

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
			{#each preview.pages as p (p.id)}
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
				</div>
			{/each}
		</div>
	{:else}
		{#key imageSrc}
			<img
				src={imageSrc}
				alt=""
				draggable="false"
				class="neighbor-single-img"
				onload={() => handleLoad(imageSrc)}
			>
		{/key}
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
