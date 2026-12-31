<script lang="ts">
	import { Icon } from 'noph-ui/icons';
	import { untrack } from 'svelte';
	import { SvelteSet } from 'svelte/reactivity';
	import type { ArtworkPageDetailResponse } from '#lib/api/generated/model/index.ts';
	import { imageFileUrl } from '#lib/api/media-url.ts';
	import ArtworkLightbox from '#lib/components/artwork/ArtworkLightbox.svelte';
	import { isTypingTarget } from '#lib/components/artwork/artwork-detail.ts';
	import {
		computeMultiPageSwipePreview,
		type SwipePreviewPage,
	} from '#lib/components/artwork/multipage-preview.ts';
	import StageNavButtons from '#lib/components/artwork/StageNavButtons.svelte';
	import SwipeNeighborSlide from '#lib/components/artwork/SwipeNeighborSlide.svelte';
	import { HorizontalSwipeController } from '#lib/components/artwork/swipe-controller.svelte.ts';
	import { thumbHashToDataUrl } from '#lib/imaging/thumbhash.ts';
	import { libraryEvents } from '#lib/library/events.svelte.ts';
	import { isSafeRating, safeMode } from '#lib/settings/safe-mode.svelte.ts';
	import { goto } from '$app/navigation';

	interface StageSwipeSnapshot {
		currentId: string;
		prevId?: string;
		nextId?: string;
		prevPages?: readonly SwipePreviewPage[];
		nextPages?: readonly SwipePreviewPage[];
	}

	let {
		page,
		prevId,
		nextId,
		prevPages,
		nextPages,
		prevHref,
		nextHref,
		sheetMode = false,
		immersive = false,
		showNavButtons = true,
		favoriteBusy = false,
		onTapStage,
		onNavigate,
		onToggleFavorite,
		showOriginal = $bindable(false),
		zoomActual = $bindable(false),
		lightboxOpen = $bindable(false),
	}: {
		page: ArtworkPageDetailResponse;
		prevId?: string;
		nextId?: string;
		prevPages?: readonly SwipePreviewPage[];
		nextPages?: readonly SwipePreviewPage[];
		prevHref?: string;
		nextHref?: string;
		sheetMode?: boolean;
		immersive?: boolean;
		showNavButtons?: boolean;
		favoriteBusy?: boolean;
		onTapStage?: () => void;
		onNavigate?: (href: string) => void;
		onToggleFavorite?: () => void;
		showOriginal?: boolean;
		zoomActual?: boolean;
		lightboxOpen?: boolean;
	} = $props();

	const loadedUrls = new SvelteSet<string>();

	let stageViewportElement = $state<HTMLDivElement | undefined>(undefined);
	let currentSlideElement = $state<HTMLDivElement | undefined>(undefined);
	let stageWidth = $state(0);
	let stageHeight = $state(0);
	let stageImgElement = $state<HTMLImageElement | undefined>(undefined);
	let prevLightboxOpen = untrack(() => lightboxOpen);

	function navigateNeighbor(href: string) {
		if (onNavigate) {
			onNavigate(href);
			return;
		}
		void goto(href, { replace: true });
	}

	const swipe = new HorizontalSwipeController<StageSwipeSnapshot>({
		canSwipe: () => !zoomActual,
		getPrev: () => ({ id: prevId, href: prevHref }),
		getNext: () => ({ id: nextId, href: nextHref }),
		getViewportWidth: () =>
			stageViewportElement?.clientWidth ||
			(typeof window !== 'undefined' ? window.innerWidth : 360),
		createSnapshot: () => ({
			currentId: page.id,
			prevId,
			nextId,
			prevPages,
			nextPages,
		}),
		onNavigate: navigateNeighbor,
		onTap: () => {
			if (sheetMode) {
				lightboxOpen = true;
				return;
			}
			onTapStage?.();
		},
		ignoreSelector: 'button, a, .stage-nav-slot',
		edgeResistance: 0.28,
	});

	let activeVariant = $derived<'preview' | 'original'>(
		showOriginal ? 'original' : 'preview',
	);
	let displayPrevId = $derived(swipe.frozen ? swipe.frozen.prevId : prevId);
	let displayCurrentId = $derived(
		swipe.frozen ? swipe.frozen.currentId : page.id,
	);
	let displayNextId = $derived(swipe.frozen ? swipe.frozen.nextId : nextId);
	let displayPrevPages = $derived(
		swipe.frozen ? swipe.frozen.prevPages : prevPages,
	);
	let displayNextPages = $derived(
		swipe.frozen ? swipe.frozen.nextPages : nextPages,
	);

	let previewTopPadding = $derived.by(() => {
		if (!sheetMode) return 0;
		void stageHeight;
		if (currentSlideElement && typeof getComputedStyle !== 'undefined') {
			const parsed = Number.parseFloat(
				getComputedStyle(currentSlideElement).paddingTop,
			);
			if (Number.isFinite(parsed) && parsed > 0) return parsed;
		}
		return 64;
	});
	let previewBottomPadding = $derived.by(() => {
		if (!sheetMode) return 0;
		void stageHeight;
		if (currentSlideElement && typeof getComputedStyle !== 'undefined') {
			const parsed = Number.parseFloat(
				getComputedStyle(currentSlideElement).paddingBottom,
			);
			if (Number.isFinite(parsed) && parsed > 0) return parsed;
		}
		return 88;
	});
	let prevPreview = $derived(
		computeMultiPageSwipePreview(
			displayPrevPages,
			stageWidth,
			stageHeight,
			sheetMode,
			previewBottomPadding,
			displayPrevId
				? libraryEvents.peekArtworkScroll(displayPrevId)?.scrollY
				: undefined,
			4,
			previewTopPadding,
		),
	);
	let nextPreview = $derived(
		computeMultiPageSwipePreview(
			displayNextPages,
			stageWidth,
			stageHeight,
			sheetMode,
			previewBottomPadding,
			displayNextId
				? libraryEvents.peekArtworkScroll(displayNextId)?.scrollY
				: undefined,
			4,
			previewTopPadding,
		),
	);

	let prevSrc = $derived(
		displayPrevId ? imageFileUrl(displayPrevId, activeVariant) : undefined,
	);
	let imageSrc = $derived(imageFileUrl(displayCurrentId, activeVariant));
	let cachedFallbackSrc = $derived.by(() => {
		if (showOriginal) {
			const previewSrc = imageFileUrl(displayCurrentId, 'preview');
			if (libraryEvents.hasLoadedUrl(previewSrc)) {
				return previewSrc;
			}
		}
		const thumbSrc = imageFileUrl(displayCurrentId, 'thumbnail');
		if (libraryEvents.hasLoadedUrl(thumbSrc)) {
			return thumbSrc;
		}
		return undefined;
	});
	let placeholderUrl = $derived(
		thumbHashToDataUrl(
			displayCurrentId === page.id ? page.thumbhash : undefined,
		),
	);
	let nextSrc = $derived(
		displayNextId ? imageFileUrl(displayNextId, activeVariant) : undefined,
	);
	let activeDims = $derived.by(() => {
		if (displayCurrentId !== page.id) return undefined;
		if (!showOriginal) {
			const preview = page.variants.find((v) => v.kind === 'preview');
			if (preview && preview.width > 0 && preview.height > 0) {
				return { width: preview.width, height: preview.height };
			}
		}
		if (page.width && page.height && page.width > 0 && page.height > 0) {
			return { width: page.width, height: page.height };
		}
		return undefined;
	});
	let currentImgPreloaded = $derived(libraryEvents.hasLoadedUrl(imageSrc));
	let currentImgLoaded = $derived(
		currentImgPreloaded || loadedUrls.has(imageSrc),
	);
	let lightboxDims = $derived.by(() => {
		if (page.width && page.height && page.width > 0 && page.height > 0) {
			return { width: page.width, height: page.height };
		}
		return activeDims;
	});

	let hiddenBySafeMode = $derived(
		safeMode.enabled && !isSafeRating(page.rating),
	);

	function markImageLoaded(url: string | undefined) {
		if (url) {
			loadedUrls.add(url);
			libraryEvents.markUrlLoaded(url);
		}
	}

	$effect(() => {
		const src = imageSrc;
		untrack(() => {
			if (stageImgElement?.complete && stageImgElement.naturalWidth > 0) {
				markImageLoaded(src);
			}
		});
	});

	$effect.pre(() => {
		const currentId = page.id;
		untrack(() => {
			swipe.notifyCurrentIdChanged(currentId);
		});
	});

	$effect(() => {
		const nextOpen = lightboxOpen;
		untrack(() => {
			if (nextOpen === prevLightboxOpen) return;
			prevLightboxOpen = nextOpen;
			swipe.reset();
		});
	});

	$effect(() => {
		if (!zoomActual) return;
		untrack(() => {
			swipe.reset();
		});
	});

	$effect(() => {
		return () => {
			swipe.clearTimers();
		};
	});

	function handleWindowKeydown(event: KeyboardEvent) {
		if (event.defaultPrevented) return;
		if (isTypingTarget(event.target)) return;
		if (event.metaKey || event.ctrlKey || event.altKey) return;

		if (event.key === 'f' || event.key === 'F') {
			event.preventDefault();
			lightboxOpen = !lightboxOpen;
			return;
		}
		if (lightboxOpen) return;
		if (event.key === 'ArrowLeft' && prevHref) {
			event.preventDefault();
			navigateNeighbor(prevHref);
			return;
		}
		if (event.key === 'ArrowRight' && nextHref) {
			event.preventDefault();
			navigateNeighbor(nextHref);
		}
	}
</script>

<svelte:window onkeydown={handleWindowKeydown} />

<section class="artwork-stage-card" aria-label="作品ビューア">
	<!-- svelte-ignore a11y_no_static_element_interactions -->
	<div
		bind:this={stageViewportElement}
		bind:clientWidth={stageWidth}
		bind:clientHeight={stageHeight}
		class={[
			'stage-viewport',
			sheetMode && 'stage-viewport-sheet-mode',
			swipe.dragging && 'swipe-dragging',
			zoomActual && 'stage-viewport-zoom',
		]}
		onpointerdown={(event) => swipe.onPointerDown(event)}
		onpointermove={(event) => swipe.onPointerMove(event)}
		onpointerup={(event) => swipe.onPointerEnd(event)}
		onpointercancel={(event) => swipe.onPointerEnd(event)}
	>
		{#if zoomActual && !hiddenBySafeMode}
			<img
				bind:this={stageImgElement}
				src={imageSrc}
				alt={page.original_filename}
				draggable="false"
				class={[
					'stage-image',
					'stage-image-actual',
					currentImgLoaded && 'stage-image-loaded',
				]}
				onload={() => markImageLoaded(imageSrc)}
			>
		{:else}
			<div
				class={[
					'swipe-track',
					swipe.transitioning && 'swipe-track-transitioning',
				]}
				style:transform={`translate3d(${swipe.offset}px, 0, 0)`}
				ontransitionend={(event) => swipe.onTransitionEnd(event)}
			>
				{#if prevSrc}
					<SwipeNeighborSlide
						direction="prev"
						mode="stage"
						imageSrc={prevSrc}
						preview={prevPreview}
						singlePage={displayPrevPages?.length === 1
							? displayPrevPages[0]
							: undefined}
						variant={activeVariant}
						{sheetMode}
						{immersive}
						onImageLoad={markImageLoaded}
					/>
				{/if}

				<div
					bind:this={currentSlideElement}
					class="swipe-slide swipe-slide-current"
				>
					<div
						class={[
							'stage-media-frame',
							!activeDims && 'stage-media-frame-unframed',
						]}
						style:width={activeDims
							? `min(100%, calc(var(--stage-h) * ${activeDims.width} / ${activeDims.height}))`
							: undefined}
						style:aspect-ratio={activeDims
							? `${activeDims.width} / ${activeDims.height}`
							: undefined}
					>
						{#if hiddenBySafeMode}
							{#if placeholderUrl}
								<img
									src={placeholderUrl}
									alt=""
									aria-hidden="true"
									draggable="false"
									class="stage-placeholder"
								>
							{/if}
							<div class="stage-safe-badge" role="status">
								<Icon>shield</Icon>
								<span>セーフモードで非表示</span>
							</div>
						{:else}
							{#key displayCurrentId}
								{#if activeDims && !currentImgPreloaded}
									{#if placeholderUrl}
										<img
											src={placeholderUrl}
											alt=""
											aria-hidden="true"
											decoding="sync"
											draggable="false"
											class={[
												'stage-placeholder',
												currentImgLoaded && 'stage-placeholder-hidden',
											]}
										>
									{:else if !cachedFallbackSrc}
										<div
											aria-hidden="true"
											class={[
												'stage-placeholder',
												'stage-placeholder-surface',
												currentImgLoaded && 'stage-placeholder-hidden',
											]}
										></div>
									{/if}
									{#if cachedFallbackSrc}
										<img
											src={cachedFallbackSrc}
											alt=""
											aria-hidden="true"
											decoding="sync"
											draggable="false"
											class={[
												'stage-placeholder',
												'stage-placeholder-fallback',
												currentImgLoaded && 'stage-placeholder-hidden',
											]}
										>
									{/if}
								{/if}
								<img
									bind:this={stageImgElement}
									src={imageSrc}
									alt={page.original_filename}
									decoding={currentImgPreloaded ? 'sync' : 'async'}
									draggable="false"
									class={[
										'stage-image',
										activeDims ? 'stage-image-framed' : 'stage-image-fit',
										currentImgPreloaded && 'stage-image-instant',
										currentImgLoaded && 'stage-image-loaded',
									]}
									onload={() => markImageLoaded(imageSrc)}
								>
							{/key}
						{/if}

						{#if sheetMode && !immersive && onToggleFavorite}
							<button
								type="button"
								class={[
									'stage-fav-btn',
									page.is_favorite && 'stage-fav-btn-active',
								]}
								disabled={favoriteBusy}
								aria-pressed={page.is_favorite}
								aria-label={page.is_favorite
									? 'お気に入りを解除'
									: 'お気に入りに追加'}
								title={page.is_favorite
									? 'お気に入りを解除'
									: 'お気に入りに追加'}
								onclick={(event) => {
									event.stopPropagation();
									onToggleFavorite?.();
								}}
							>
								<Icon>favorite</Icon>
							</button>
						{/if}
					</div>
				</div>

				{#if nextSrc}
					<SwipeNeighborSlide
						direction="next"
						mode="stage"
						imageSrc={nextSrc}
						preview={nextPreview}
						singlePage={displayNextPages?.length === 1
							? displayNextPages[0]
							: undefined}
						variant={activeVariant}
						{sheetMode}
						{immersive}
						onImageLoad={markImageLoaded}
					/>
				{/if}
			</div>
		{/if}

		{#if showOriginal && !immersive}
			<span class="variant-pill">オリジナル</span>
		{/if}
	</div>

	{#if showNavButtons && !immersive}
		<StageNavButtons
			{prevHref}
			{nextHref}
			variant="stage"
			onNavigate={navigateNeighbor}
		/>
	{/if}
</section>

<ArtworkLightbox
	bind:open={lightboxOpen}
	imageId={page.id}
	title={page.original_filename}
	{placeholderUrl}
	activeDims={lightboxDims}
	{hiddenBySafeMode}
	isFavorite={page.is_favorite}
	{favoriteBusy}
	showNavButtons={false}
	enableSwipe={false}
	onImageLoad={markImageLoaded}
	{onToggleFavorite}
/>

<style>
	.artwork-stage-card {
		position: relative;
		display: flex;
		flex-direction: column;
		background-color: transparent;
	}

	.stage-viewport {
		--stage-h: calc(100dvh - 4rem);
		position: relative;
		display: flex;
		align-items: center;
		justify-content: center;
		width: 100%;
		height: var(--stage-h);
		min-height: 0;
		max-height: none;
		padding: 0;
		margin: 0;
		overflow: hidden;
		background-color: var(--np-color-surface-container-lowest);
		touch-action: pan-y pinch-zoom;
		user-select: none;
	}

	.stage-viewport-sheet-mode {
		--stage-pad-top: 4rem;
		--stage-pad-bottom: calc(5.5rem + env(safe-area-inset-bottom));
		--stage-h: calc(100dvh - var(--stage-pad-top) - var(--stage-pad-bottom));
		height: 100dvh;
		padding: 0;
		touch-action: pinch-zoom;
	}

	.stage-viewport-sheet-mode .swipe-slide-current {
		padding-block-start: var(--stage-pad-top);
		padding-block-end: var(--stage-pad-bottom);
	}

	.stage-viewport-zoom {
		display: block;
		padding: 0;
		overflow: auto;
		text-align: center;
		touch-action: auto;
	}

	.swipe-dragging {
		cursor: grabbing;
	}

	.swipe-track {
		position: relative;
		width: 100%;
		height: 100%;
		display: flex;
		align-items: center;
		justify-content: center;
		will-change: transform;
	}

	@media (prefers-reduced-motion: no-preference) {
		.swipe-track-transitioning {
			transition: transform 200ms cubic-bezier(0.22, 1, 0.36, 1);
		}
	}

	.swipe-slide {
		position: relative;
		width: 100%;
		height: 100%;
		display: flex;
		align-items: center;
		justify-content: center;
	}

	.stage-media-frame {
		position: relative;
		display: flex;
		align-items: center;
		justify-content: center;
		max-width: 100%;
		max-height: 100%;
		overflow: hidden;
		pointer-events: none;
	}

	.stage-media-frame-unframed {
		width: 100%;
		height: 100%;
	}

	.stage-placeholder {
		position: absolute;
		inset: 0;
		z-index: 0;
		width: 100%;
		height: 100%;
		object-fit: fill;
		pointer-events: none;
		user-select: none;
		opacity: 1;
	}

	.stage-placeholder-fallback {
		object-fit: contain;
	}

	.stage-placeholder-surface {
		background-color: var(--np-color-surface-container-low);
	}

	.stage-placeholder-hidden {
		opacity: 0;
		transition: opacity var(--tan-image-reveal-transition);
		transition-delay: var(--tan-placeholder-fade-delay);
	}

	.stage-image {
		position: relative;
		z-index: 1;
		display: block;
		margin: 0;
		border-radius: 0;
		opacity: 0;
		transition: opacity var(--tan-image-reveal-transition);
		pointer-events: auto;
		user-select: none;
	}

	.stage-image-instant {
		transition: none;
	}

	.stage-image-loaded {
		opacity: 1;
	}

	.stage-safe-badge {
		position: absolute;
		inset: 0;
		z-index: 2;
		display: flex;
		align-items: center;
		justify-content: center;
		gap: 0.375rem;
		color: #f7fafe;
		font-size: 0.8125rem;
		font-weight: 500;
		text-shadow: 0 1px 4px rgba(0, 0, 0, 0.7);
		pointer-events: none;
		--np-icon-size: 1.25rem;
	}

	.stage-image-framed {
		position: absolute;
		inset: 0;
		width: 100%;
		height: 100%;
		object-fit: contain;
	}

	.stage-image-fit {
		max-width: 100%;
		max-height: 100%;
		width: auto;
		height: auto;
		object-fit: contain;
	}

	.stage-image-actual {
		max-width: none;
		max-height: none;
		width: auto;
		height: auto;
	}

	.stage-fav-btn {
		position: absolute;
		inset-inline-end: 0.625rem;
		inset-block-end: 0.625rem;
		z-index: 3;
		display: inline-flex;
		align-items: center;
		justify-content: center;
		width: 2.25rem;
		height: 2.25rem;
		padding: 0;
		border: none;
		border-radius: var(--np-shape-corner-full);
		background-color: rgba(11, 15, 18, 0.58);
		color: #f7fafe;
		cursor: pointer;
		pointer-events: auto;
		backdrop-filter: blur(6px);
		transition:
			transform var(--np-motion-expressive-fast-spatial),
			background-color var(--np-motion-expressive-fast-effects),
			color var(--np-motion-expressive-fast-effects);
		--np-icon-size: 1.25rem;
	}

	.stage-fav-btn:active {
		transform: scale(0.92);
	}

	.stage-fav-btn:disabled {
		opacity: 0.55;
		cursor: default;
	}

	.stage-fav-btn-active {
		background-color: rgba(111, 29, 53, 0.86);
		color: #ffb2c3;
	}

	.stage-fav-btn-active :global(.np-icon) {
		font-variation-settings: "FILL" 1;
	}

	.variant-pill {
		position: absolute;
		inset-block-start: 0.75rem;
		inset-inline-start: 0.75rem;
		padding: 0.25rem 0.625rem;
		border-radius: var(--np-shape-corner-full);
		background-color: var(--np-color-tertiary-container);
		color: var(--np-color-on-tertiary-container);
		font-size: 0.75rem;
		font-weight: 600;
		box-shadow: var(--np-elevation-1);
	}

	.stage-viewport-sheet-mode .variant-pill {
		inset-block-start: calc(4rem + 0.5rem);
	}
</style>
