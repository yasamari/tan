<script lang="ts">
	import { Icon } from 'noph-ui/icons';
	import { tick, untrack } from 'svelte';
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

	interface PostSwipeSnapshot {
		currentId: string;
		pages: ArtworkPageDetailResponse[];
		prevId?: string;
		nextId?: string;
		prevPages?: readonly SwipePreviewPage[];
		nextPages?: readonly SwipePreviewPage[];
	}

	let {
		pages,
		initialPageId,
		activePageId,
		activeTitle = '',
		prevId,
		nextId,
		prevPages,
		nextPages,
		prevHref,
		nextHref,
		sheetMode = false,
		immersive = false,
		showNavButtons = true,
		startAtTop = false,
		skipInitialScroll = false,
		restoreScrollY,
		favoriteBusyIds,
		onTapStage,
		onNavigate,
		onActivePageChange,
		onTogglePageFavorite,
		showOriginal = $bindable(false),
		zoomActual = $bindable(false),
		lightboxOpen = $bindable(false),
	}: {
		pages: ArtworkPageDetailResponse[];
		initialPageId: string;
		activePageId: string;
		activeTitle?: string;
		prevId?: string;
		nextId?: string;
		prevPages?: readonly SwipePreviewPage[];
		nextPages?: readonly SwipePreviewPage[];
		prevHref?: string;
		nextHref?: string;
		sheetMode?: boolean;
		immersive?: boolean;
		showNavButtons?: boolean;
		startAtTop?: boolean;
		skipInitialScroll?: boolean;
		restoreScrollY?: number;
		favoriteBusyIds?: ReadonlySet<string>;
		onTapStage?: () => void;
		onNavigate?: (href: string) => void;
		onActivePageChange?: (pageId: string) => void;
		onTogglePageFavorite?: (pageId: string) => void;
		showOriginal?: boolean;
		zoomActual?: boolean;
		lightboxOpen?: boolean;
	} = $props();

	const loadedUrls = new SvelteSet<string>();
	const failedUrls = new SvelteSet<string>();

	let streamElement = $state<HTMLElement | undefined>(undefined);
	let trackElement = $state<HTMLDivElement | undefined>(undefined);
	let streamWidth = $state(0);
	let neighborsViewportHeight = $state(0);
	let viewportHeight = $state(
		typeof window !== 'undefined' ? window.innerHeight : 0,
	);
	let prevLightboxOpen = untrack(() => lightboxOpen);
	let lightboxOpenedPageId: string | null = null;
	let lightboxOpenedScrollY: number | null = null;

	function navigateNeighbor(href: string) {
		if (onNavigate) {
			onNavigate(href);
			return;
		}
		void goto(href, { replace: true });
	}

	function handleStageTap(event: PointerEvent) {
		const target = event.target as Element | null;
		const tappedPageId = target?.closest<HTMLElement>('[data-post-page-id]')
			?.dataset.postPageId;
		if (tappedPageId) {
			onActivePageChange?.(tappedPageId);
			if (sheetMode) {
				lightboxOpen = true;
				return;
			}
		}
		onTapStage?.();
	}

	function handleLightboxNavigate(href: string) {
		const targetId = href.replace(/^#post-page-/, '');
		if (targetId && pages.some((p) => p.id === targetId)) {
			onActivePageChange?.(targetId);
		}
	}

	const swipe = new HorizontalSwipeController<PostSwipeSnapshot>({
		canSwipe: () => !zoomActual && !lightboxOpen,
		getPrev: () => ({ id: prevId, href: prevHref }),
		getNext: () => ({ id: nextId, href: nextHref }),
		getViewportWidth: () =>
			streamElement?.clientWidth ||
			(typeof window !== 'undefined' ? window.innerWidth : 360),
		createSnapshot: () => ({
			currentId: initialPageId,
			pages,
			prevId,
			nextId,
			prevPages,
			nextPages,
		}),
		onNavigate: navigateNeighbor,
		onTap: handleStageTap,
		onCommittedFinished: () => {
			if (typeof window === 'undefined') return;
			const targetScrollY = restoreScrollY ?? (startAtTop ? 0 : undefined);
			if (targetScrollY === undefined) return;
			void tick().then(() => {
				const maxScroll = Math.max(
					0,
					document.documentElement.scrollHeight - window.innerHeight,
				);
				window.scrollTo({
					top: Math.max(0, Math.min(targetScrollY, maxScroll)),
					behavior: 'instant',
				});
			});
		},
		ignoreSelector: 'button, a, .stage-nav-slot, .post-page-overlay',
		edgeResistance: 0.25,
	});

	let variant = $derived<'preview' | 'original'>(
		showOriginal ? 'original' : 'preview',
	);
	let displayPages = $derived(swipe.frozen ? swipe.frozen.pages : pages);
	let displayPrevId = $derived(swipe.frozen ? swipe.frozen.prevId : prevId);
	let displayNextId = $derived(swipe.frozen ? swipe.frozen.nextId : nextId);
	let displayPrevPages = $derived(
		swipe.frozen ? swipe.frozen.prevPages : prevPages,
	);
	let displayNextPages = $derived(
		swipe.frozen ? swipe.frozen.nextPages : nextPages,
	);

	let previewViewportHeight = $derived(
		neighborsViewportHeight > 0
			? neighborsViewportHeight
			: viewportHeight > 0
				? Math.max(0, viewportHeight - (sheetMode ? 0 : 64))
				: 0,
	);
	let previewTopPadding = $derived.by(() => {
		if (!sheetMode) return 0;
		void previewViewportHeight;
		const padTarget = trackElement ?? streamElement;
		if (padTarget && typeof getComputedStyle !== 'undefined') {
			const parsed = Number.parseFloat(getComputedStyle(padTarget).paddingTop);
			if (Number.isFinite(parsed) && parsed > 0) return parsed;
		}
		return 64;
	});
	let previewBottomPadding = $derived.by(() => {
		if (!sheetMode) return 0;
		void previewViewportHeight;
		const padTarget = trackElement ?? streamElement;
		if (padTarget && typeof getComputedStyle !== 'undefined') {
			const parsed = Number.parseFloat(
				getComputedStyle(padTarget).paddingBottom,
			);
			if (Number.isFinite(parsed) && parsed > 0) return parsed;
		}
		return 88;
	});

	let prevPreview = $derived(
		computeMultiPageSwipePreview(
			displayPrevPages,
			streamWidth,
			previewViewportHeight,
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
			streamWidth,
			previewViewportHeight,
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
		displayPrevId ? imageFileUrl(displayPrevId, variant) : undefined,
	);
	let nextSrc = $derived(
		displayNextId ? imageFileUrl(displayNextId, variant) : undefined,
	);
	let showSwipeNeighbors = $derived(
		swipe.dragging ||
			swipe.transitioning ||
			swipe.offset !== 0 ||
			Boolean(swipe.frozen),
	);
	let activePageIndex = $derived.by(() => {
		const idx = pages.findIndex((p) => p.id === activePageId);
		return Math.max(idx, 0);
	});
	let activePage = $derived(pages[activePageIndex] ?? pages[0]);
	let lightboxPrevPage = $derived(
		activePageIndex > 0 ? pages[activePageIndex - 1] : undefined,
	);
	let lightboxNextPage = $derived(
		activePageIndex < pages.length - 1 ? pages[activePageIndex + 1] : undefined,
	);
	let lightboxPageCounter = $derived(
		pages.length > 1 ? `${activePageIndex + 1} / ${pages.length}` : undefined,
	);
	let activePageHiddenBySafeMode = $derived(
		safeMode.enabled && !isSafeRating(activePage?.rating),
	);
	let activePagePlaceholderUrl = $derived(
		thumbHashToDataUrl(activePage?.thumbhash),
	);
	function resolveOriginalDims(
		target: ArtworkPageDetailResponse | undefined,
	): { width: number; height: number } | undefined {
		if (!target) return undefined;
		if (
			target.width &&
			target.height &&
			target.width > 0 &&
			target.height > 0
		) {
			return { width: target.width, height: target.height };
		}
		const preview = target.variants.find((v) => v.kind === 'preview');
		if (preview && preview.width > 0 && preview.height > 0) {
			return { width: preview.width, height: preview.height };
		}
		return undefined;
	}

	let activePageDims = $derived(resolveOriginalDims(activePage));
	let lightboxPrevPlaceholderUrl = $derived(
		thumbHashToDataUrl(lightboxPrevPage?.thumbhash),
	);
	let lightboxNextPlaceholderUrl = $derived(
		thumbHashToDataUrl(lightboxNextPage?.thumbhash),
	);
	let lightboxPrevDims = $derived(resolveOriginalDims(lightboxPrevPage));
	let lightboxNextDims = $derived(resolveOriginalDims(lightboxNextPage));

	function markImageLoaded(url: string) {
		loadedUrls.add(url);
		libraryEvents.markUrlLoaded(url);
	}

	function syncCachedImages(node: HTMLImageElement, src: string) {
		const check = (currentSrc: string) => {
			if (node.complete && node.naturalWidth > 0) {
				markImageLoaded(currentSrc);
			}
		};
		check(src);
		return {
			update(nextSrc: string) {
				check(nextSrc);
			},
		};
	}

	$effect.pre(() => {
		const currentId = initialPageId;
		untrack(() => {
			swipe.notifyCurrentIdChanged(currentId);
		});
	});

	$effect(() => {
		const nextOpen = lightboxOpen;
		untrack(() => {
			if (nextOpen === prevLightboxOpen) return;
			prevLightboxOpen = nextOpen;
			if (nextOpen) {
				swipe.reset();
				lightboxOpenedPageId = activePage?.id ?? null;
				lightboxOpenedScrollY =
					typeof window !== 'undefined' ? window.scrollY : null;
			} else {
				const restoreY = lightboxOpenedScrollY;
				const restorePageId = lightboxOpenedPageId;
				lightboxOpenedScrollY = null;
				lightboxOpenedPageId = null;
				if (
					restorePageId &&
					restorePageId !== activePage?.id &&
					pages.some((p) => p.id === restorePageId)
				) {
					onActivePageChange?.(restorePageId);
				}
				if (restoreY !== null && typeof window !== 'undefined') {
					window.scrollTo({ top: restoreY, behavior: 'instant' });
				}
			}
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

	let lastScrolledKey = '';

	// Synchronously restore saved scroll position (or jump to top / initial page) before first paint.
	$effect(() => {
		const targetId = initialPageId;
		const topMode = startAtTop;
		const postKey = `${pages[0]?.id ?? ''}:${pages.length}:${targetId}:${topMode ? 'top' : 'target'}`;
		if (swipe.frozen || postKey === lastScrolledKey) return;
		lastScrolledKey = postKey;

		if (typeof window === 'undefined' || typeof document === 'undefined') {
			return;
		}
		const savedY = untrack(() => restoreScrollY);
		if (savedY !== undefined) {
			const maxScroll = Math.max(
				0,
				document.documentElement.scrollHeight - window.innerHeight,
			);
			window.scrollTo({
				top: Math.max(0, Math.min(savedY, maxScroll)),
				behavior: 'instant',
			});
			return;
		}
		if (untrack(() => skipInitialScroll)) {
			return;
		}
		if (topMode || !targetId || pages[0]?.id === targetId) {
			window.scrollTo({ top: 0, behavior: 'instant' });
			return;
		}
		const el = document.getElementById(`post-page-${targetId}`);
		if (el) {
			el.scrollIntoView({ behavior: 'instant', block: 'start' });
		}
	});

	// Track which page currently occupies the most viewport fraction (respecting top/bottom extremes).
	$effect(() => {
		const currentPages = pages;
		const root = streamElement;
		if (!root || currentPages.length <= 1 || typeof window === 'undefined') {
			return;
		}

		let rafId: number | null = null;

		const evaluateActivePage = () => {
			rafId = null;
			if (untrack(() => lightboxOpen)) return;
			const nodes = root.querySelectorAll<HTMLElement>('[data-post-page-id]');
			if (nodes.length === 0) return;

			const topInset = 64;
			const bottomInset = sheetMode ? 88 : 0;
			const viewportH = window.innerHeight;
			const visibleBottom = Math.max(topInset + 1, viewportH - bottomInset);
			const viewportMid = topInset + (visibleBottom - topInset) / 2;
			const maxScroll = Math.max(
				0,
				document.documentElement.scrollHeight - viewportH,
			);

			if (maxScroll <= 4) {
				// All pages fit inside a single viewport; do not override explicit tap selection.
				return;
			}

			if (window.scrollY <= 4) {
				const firstId = nodes[0]?.dataset.postPageId;
				if (firstId && firstId !== untrack(() => activePageId)) {
					onActivePageChange?.(firstId);
				}
				return;
			}

			if (window.scrollY >= maxScroll - 4) {
				const lastId = nodes[nodes.length - 1]?.dataset.postPageId;
				if (lastId && lastId !== untrack(() => activePageId)) {
					onActivePageChange?.(lastId);
				}
				return;
			}

			let bestId = '';
			let bestScore = -1;
			let bestDist = Number.POSITIVE_INFINITY;

			for (const node of nodes) {
				const id = node.dataset.postPageId;
				if (!id) continue;
				const rect = node.getBoundingClientRect();
				const visTop = Math.max(rect.top, topInset);
				const visBottom = Math.min(rect.bottom, visibleBottom);
				const visHeight = Math.max(0, visBottom - visTop);
				const ratio =
					visHeight /
					Math.max(1, Math.min(rect.height, visibleBottom - topInset));
				const centerDist = Math.abs((rect.top + rect.bottom) / 2 - viewportMid);

				if (
					ratio > bestScore + 0.02 ||
					(Math.abs(ratio - bestScore) <= 0.02 && centerDist < bestDist)
				) {
					bestScore = ratio;
					bestDist = centerDist;
					bestId = id;
				}
			}

			if (bestId && bestId !== untrack(() => activePageId)) {
				onActivePageChange?.(bestId);
			}
		};

		const scheduleEvaluate = () => {
			if (rafId !== null) return;
			rafId = requestAnimationFrame(evaluateActivePage);
		};

		const handleResize = () => {
			viewportHeight = window.innerHeight;
			scheduleEvaluate();
		};

		scheduleEvaluate();
		window.addEventListener('scroll', scheduleEvaluate, { passive: true });
		window.addEventListener('resize', handleResize, { passive: true });
		return () => {
			if (rafId !== null) cancelAnimationFrame(rafId);
			window.removeEventListener('scroll', scheduleEvaluate);
			window.removeEventListener('resize', handleResize);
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
		if (lightboxOpen) {
			if (event.key === 'ArrowLeft' && lightboxPrevPage) {
				event.preventDefault();
				onActivePageChange?.(lightboxPrevPage.id);
				return;
			}
			if (event.key === 'ArrowRight' && lightboxNextPage) {
				event.preventDefault();
				onActivePageChange?.(lightboxNextPage.id);
			}
			return;
		}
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

<!-- svelte-ignore a11y_no_static_element_interactions -->
<section
	bind:this={streamElement}
	bind:clientWidth={streamWidth}
	class={[
		'post-stage',
		sheetMode && 'post-stage-sheet',
		swipe.dragging && 'post-stage-dragging',
	]}
	aria-label="作品ビューア"
	onpointerdown={(event) => swipe.onPointerDown(event)}
	onpointermove={(event) => swipe.onPointerMove(event)}
	onpointerup={(event) => swipe.onPointerEnd(event)}
	onpointercancel={(event) => swipe.onPointerEnd(event)}
>
	{#if prevSrc || nextSrc}
		<div
			bind:clientHeight={neighborsViewportHeight}
			class={[
				'post-swipe-neighbors',
				showSwipeNeighbors && 'post-swipe-neighbors-visible',
			]}
			aria-hidden="true"
		>
			<div
				class={[
					'post-swipe-neighbors-track',
					swipe.transitioning && 'post-stage-track-transitioning',
				]}
				style:transform={`translate3d(${swipe.offset}px, 0, 0)`}
			>
				{#if prevSrc}
					<SwipeNeighborSlide
						direction="prev"
						mode="post-stage"
						imageSrc={prevSrc}
						preview={prevPreview}
						singlePage={displayPrevPages?.length === 1
							? displayPrevPages[0]
							: undefined}
						{variant}
						{sheetMode}
						{immersive}
						onImageLoad={markImageLoaded}
					/>
				{/if}
				{#if nextSrc}
					<SwipeNeighborSlide
						direction="next"
						mode="post-stage"
						imageSrc={nextSrc}
						preview={nextPreview}
						singlePage={displayNextPages?.length === 1
							? displayNextPages[0]
							: undefined}
						{variant}
						{sheetMode}
						{immersive}
						onImageLoad={markImageLoaded}
					/>
				{/if}
			</div>
		</div>
	{/if}

	{#if showNavButtons && !immersive}
		<StageNavButtons
			{prevHref}
			{nextHref}
			variant="post-stage"
			onNavigate={navigateNeighbor}
		/>
	{/if}

	<div
		bind:this={trackElement}
		class={[
			'post-stage-track',
			swipe.transitioning && 'post-stage-track-transitioning',
		]}
		style:transform={`translate3d(${swipe.offset}px, 0, 0)`}
		ontransitionend={(event) => swipe.onTransitionEnd(event)}
	>
		{#each displayPages as page, idx (page.id)}
			{@const src = imageFileUrl(page.id, variant)}
			{@const cachedFallbackSrc = (() => {
				if (showOriginal) {
					const previewSrc = imageFileUrl(page.id, 'preview');
					if (libraryEvents.hasLoadedUrl(previewSrc)) return previewSrc;
				}
				const thumbSrc = imageFileUrl(page.id, 'thumbnail');
				return libraryEvents.hasLoadedUrl(thumbSrc) ? thumbSrc : undefined;
			})()}
			{@const placeholderUrl = thumbHashToDataUrl(page.thumbhash)}
			{@const hiddenBySafeMode = safeMode.enabled && !isSafeRating(page.rating)}
			{@const preloaded = !hiddenBySafeMode && libraryEvents.hasLoadedUrl(src)}
			{@const isLoaded =
				!hiddenBySafeMode && (preloaded || loadedUrls.has(src))}
			{@const isFailed = !hiddenBySafeMode && failedUrls.has(src)}
			{@const hasDims = Boolean(
				page.width && page.height && page.width > 0 && page.height > 0,
			)}
			<figure
				id={`post-page-${page.id}`}
				data-post-page-id={page.id}
				class="post-stage-figure"
			>
				<div
					class="post-stage-media"
					style:width={hasDims
						? zoomActual
							? `${page.width}px`
							: `min(100%, calc(var(--page-max-h) * ${page.width} / ${page.height}))`
						: undefined}
					style:aspect-ratio={hasDims
						? `${page.width} / ${page.height}`
						: undefined}
				>
					{#if hiddenBySafeMode}
						{#if placeholderUrl}
							<div
								class="post-stage-placeholder"
								aria-hidden="true"
								style:background-image={`url("${placeholderUrl}")`}
							></div>
						{/if}
						<div class="post-stage-safe-badge" role="status">
							<Icon>shield</Icon>
							<span>セーフモードで非表示</span>
						</div>
					{:else if !isFailed}
						{#if !preloaded}
							{#if placeholderUrl}
								<div
									class={[
										'post-stage-placeholder',
										isLoaded && 'post-stage-placeholder-hidden',
									]}
									aria-hidden="true"
									style:background-image={`url("${placeholderUrl}")`}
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
										'post-stage-placeholder',
										'post-stage-placeholder-fallback',
										isLoaded && 'post-stage-placeholder-hidden',
									]}
								>
							{/if}
						{/if}
						<img
							use:syncCachedImages={src}
							{src}
							alt={`${idx + 1} ページ目`}
							loading={idx <= 1 || page.id === initialPageId || preloaded
								? 'eager'
								: 'lazy'}
							decoding={preloaded ? 'sync' : 'async'}
							draggable="false"
							class={[
								'post-stage-img',
								hasDims && !zoomActual && 'post-stage-img-framed',
								zoomActual && 'post-stage-img-actual',
								preloaded && 'post-stage-img-instant',
								isLoaded && 'post-stage-img-loaded',
							]}
							onload={() => markImageLoaded(src)}
							onerror={() => {
								failedUrls.add(src);
							}}
						>
					{:else}
						<div class="post-stage-fallback" aria-hidden="true">
							<Icon>broken_image</Icon>
						</div>
					{/if}

					{#if displayPages.length > 1 && !immersive}
						<div class="post-page-overlay">
							<span class="post-page-index-pill">
								{idx + 1} / {displayPages.length}
							</span>
							{#if onTogglePageFavorite}
								<button
									type="button"
									class={[
										'post-page-fav-btn',
										page.is_favorite && 'post-page-fav-btn-active',
									]}
									disabled={favoriteBusyIds?.has(page.id) ?? false}
									aria-pressed={page.is_favorite}
									aria-label={page.is_favorite
										? `${idx + 1} ページ目のお気に入りを解除`
										: `${idx + 1} ページ目をお気に入りに追加`}
									title={page.is_favorite
										? 'お気に入りを解除'
										: 'お気に入りに追加'}
									onclick={(event) => {
										event.stopPropagation();
										onTogglePageFavorite?.(page.id);
									}}
								>
									<Icon>favorite</Icon>
								</button>
							{/if}
						</div>
					{/if}
				</div>
			</figure>
		{/each}
	</div>

	{#if showOriginal && !immersive}
		<span class="variant-pill">オリジナル</span>
	{/if}
</section>

{#if activePage}
	<ArtworkLightbox
		bind:open={lightboxOpen}
		imageId={activePage.id}
		title={activeTitle}
		pageCounter={lightboxPageCounter}
		placeholderUrl={activePagePlaceholderUrl}
		activeDims={activePageDims}
		hiddenBySafeMode={activePageHiddenBySafeMode}
		isFavorite={activePage.is_favorite}
		favoriteBusy={favoriteBusyIds?.has(activePage.id) ?? false}
		prevId={lightboxPrevPage?.id}
		nextId={lightboxNextPage?.id}
		prevHref={lightboxPrevPage
			? `#post-page-${lightboxPrevPage.id}`
			: undefined}
		nextHref={lightboxNextPage
			? `#post-page-${lightboxNextPage.id}`
			: undefined}
		prevPlaceholderUrl={lightboxPrevPlaceholderUrl}
		nextPlaceholderUrl={lightboxNextPlaceholderUrl}
		prevDims={lightboxPrevDims}
		nextDims={lightboxNextDims}
		prevHiddenBySafeMode={Boolean(
			lightboxPrevPage &&
				safeMode.enabled &&
				!isSafeRating(lightboxPrevPage.rating),
		)}
		nextHiddenBySafeMode={Boolean(
			lightboxNextPage &&
				safeMode.enabled &&
				!isSafeRating(lightboxNextPage.rating),
		)}
		{showNavButtons}
		enableSwipe
		onNavigate={handleLightboxNavigate}
		onImageLoad={markImageLoaded}
		onToggleFavorite={onTogglePageFavorite
			? () => onTogglePageFavorite?.(activePage.id)
			: undefined}
	/>
{/if}

<style>
	.post-stage {
		--page-max-h: calc(100dvh - 4rem);
		--post-nav-top: 4rem;
		position: relative;
		width: 100%;
		min-height: calc(100dvh - 4rem);
		background-color: var(--np-color-surface-container-lowest);
		touch-action: pan-y pinch-zoom;
		user-select: none;
		overflow-x: clip;
	}

	.post-stage-sheet {
		--post-pad-top: 4rem;
		--post-pad-bottom: calc(5.5rem + env(safe-area-inset-bottom));
		--page-max-h: calc(100dvh - var(--post-pad-top) - var(--post-pad-bottom));
		--post-nav-top: var(--post-pad-top);
		min-height: 100dvh;
	}

	.post-stage-dragging {
		cursor: grabbing;
	}

	.post-swipe-neighbors {
		position: sticky;
		inset-block-start: var(--post-nav-top, 4rem);
		z-index: 4;
		width: 100%;
		height: var(--page-max-h);
		margin-bottom: calc(-1 * var(--page-max-h));
		pointer-events: none;
		visibility: hidden;
	}

	.post-stage-sheet .post-swipe-neighbors {
		inset-block-start: 0;
		height: 100dvh;
		margin-bottom: -100dvh;
	}

	.post-swipe-neighbors-visible {
		visibility: visible;
	}

	.post-swipe-neighbors-track {
		position: relative;
		width: 100%;
		height: 100%;
		will-change: transform;
	}

	.post-stage-track {
		display: flex;
		flex-direction: column;
		align-items: center;
		gap: 0.25rem;
		width: 100%;
		will-change: transform;
	}

	.post-stage-sheet .post-stage-track {
		min-height: 100dvh;
		justify-content: safe center;
		padding-top: var(--post-pad-top);
		padding-bottom: var(--post-pad-bottom);
	}

	@media (prefers-reduced-motion: no-preference) {
		.post-stage-track-transitioning {
			transition: transform 200ms cubic-bezier(0.22, 1, 0.36, 1);
		}
	}

	.post-stage-figure {
		margin: 0;
		width: 100%;
		display: flex;
		justify-content: center;
		scroll-margin-top: 4rem;
	}

	.post-stage-media {
		position: relative;
		max-width: 100%;
		overflow: hidden;
		background-color: var(--np-color-surface-container-low);
	}

	.post-stage-placeholder {
		position: absolute;
		inset: 0;
		z-index: 0;
		background-size: cover;
		background-position: center;
		pointer-events: none;
		opacity: 1;
	}

	.post-stage-placeholder-fallback {
		width: 100%;
		height: 100%;
		object-fit: contain;
	}

	.post-stage-placeholder-hidden {
		opacity: 0;
		transition: opacity var(--tan-image-reveal-transition);
		transition-delay: var(--tan-placeholder-fade-delay);
	}

	.post-stage-img {
		position: relative;
		z-index: 1;
		display: block;
		width: 100%;
		max-height: var(--page-max-h);
		height: auto;
		object-fit: contain;
		opacity: 0;
		transition: opacity var(--tan-image-reveal-transition);
	}

	.post-stage-img-framed {
		height: 100%;
	}

	.post-stage-img-actual {
		max-height: none;
	}

	.post-stage-img-instant {
		transition: none;
	}

	.post-stage-img-loaded {
		opacity: 1;
	}

	.post-stage-fallback {
		display: flex;
		align-items: center;
		justify-content: center;
		min-height: 12rem;
		color: var(--np-color-on-surface-variant);
		--np-icon-size: 2rem;
	}

	.post-stage-safe-badge {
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

	.post-page-overlay {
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

	.post-page-index-pill {
		padding: 0.1875rem 0.5rem;
		border-radius: var(--np-shape-corner-full);
		background-color: rgba(11, 15, 18, 0.56);
		color: #f7fafe;
		font-size: 0.75rem;
		font-weight: 600;
		font-variant-numeric: tabular-nums;
		backdrop-filter: blur(6px);
	}

	.post-page-fav-btn {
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

	.post-page-fav-btn:active {
		transform: scale(0.92);
	}

	.post-page-fav-btn:disabled {
		opacity: 0.55;
		cursor: default;
	}

	.post-page-fav-btn-active {
		background-color: rgba(111, 29, 53, 0.86);
		color: #ffb2c3;
	}

	.post-page-fav-btn-active :global(.np-icon) {
		font-variation-settings: "FILL" 1;
	}

	.variant-pill {
		position: fixed;
		inset-block-start: 4.75rem;
		inset-inline-start: 1rem;
		z-index: 6;
		padding: 0.25rem 0.65rem;
		border-radius: var(--np-shape-corner-full);
		background-color: rgba(11, 15, 18, 0.72);
		color: #f7fafe;
		font-size: 0.75rem;
		font-weight: 500;
		backdrop-filter: blur(4px);
		pointer-events: none;
	}
</style>
