<script lang="ts">
	import { IconButton } from 'noph-ui';
	import { Icon } from 'noph-ui/icons';
	import { tick, untrack } from 'svelte';
	import type { PostPageResponse } from '#lib/api/generated/model/index.ts';
	import { imageFileUrl } from '#lib/api/media-url.ts';
	import { computeMultiPageSwipePreview } from '#lib/components/artwork/multipage-preview.ts';
	import { thumbHashToDataUrl } from '#lib/imaging/thumbhash.ts';
	import {
		isPlainLeftClick,
		libraryEvents,
	} from '#lib/library/events.svelte.ts';
	import { isSafeRating, safeMode } from '#lib/settings/safe-mode.svelte.ts';
	import { goto } from '$app/navigation';

	const SWIPE_GAP = 16;
	const SWIPE_LOCK_PX = 6;
	const SWIPE_VELOCITY_THRESHOLD = 0.3;
	const SWIPE_TRANSITION_MS = 200;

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
		skipInitialScroll = false,
		restoreScrollY,
		onTapStage,
		onNavigate,
		onActivePageChange,
		showOriginal = $bindable(false),
		zoomActual = $bindable(false),
		lightboxOpen = $bindable(false),
	}: {
		pages: PostPageResponse[];
		initialPageId: string;
		activePageId: string;
		activeTitle?: string;
		prevId?: string;
		nextId?: string;
		prevPages?: PostPageResponse[];
		nextPages?: PostPageResponse[];
		prevHref?: string;
		nextHref?: string;
		sheetMode?: boolean;
		immersive?: boolean;
		showNavButtons?: boolean;
		skipInitialScroll?: boolean;
		restoreScrollY?: number;
		onTapStage?: () => void;
		onNavigate?: (href: string) => void;
		onActivePageChange?: (pageId: string) => void;
		showOriginal?: boolean;
		zoomActual?: boolean;
		lightboxOpen?: boolean;
	} = $props();

	let streamElement = $state<HTMLElement | undefined>(undefined);
	let trackElement = $state<HTMLDivElement | undefined>(undefined);
	let streamWidth = $state(0);
	let neighborsViewportHeight = $state(0);
	let viewportHeight = $state(
		typeof window !== 'undefined' ? window.innerHeight : 0,
	);
	let lightboxElement = $state<HTMLDialogElement | undefined>(undefined);
	let loadedUrls = $state<Record<string, boolean>>({});
	let failedUrls = $state<Record<string, boolean>>({});

	let swipeOffset = $state(0);
	let swipeDragging = $state(false);
	let swipeTransitioning = $state(false);
	let frozenSwipe = $state<{
		currentId: string;
		pages: PostPageResponse[];
		prevId?: string;
		nextId?: string;
		prevPages?: PostPageResponse[];
		nextPages?: PostPageResponse[];
	} | null>(null);

	let activePointerId: number | null = null;
	const activeTouchPointers = new Set<number>();
	let swipeAxis: 'pending' | 'horizontal' | 'vertical' = 'pending';
	let swipeStartX = 0;
	let swipeStartY = 0;
	let swipeLastX = 0;
	let swipeLastTime = 0;
	let swipeVelocityX = 0;
	let swipeSlideDone = false;
	let pendingSwipeHref: string | undefined;
	let swipeFallbackTimer: number | undefined;
	let swipeStallTimer: number | undefined;
	let tapCandidate = false;
	let tapPointerId: number | null = null;
	let tapStartX = 0;
	let tapStartY = 0;

	let variant = $derived<'preview' | 'original'>(
		showOriginal ? 'original' : 'preview',
	);
	let displayPages = $derived(frozenSwipe ? frozenSwipe.pages : pages);
	let displayPrevId = $derived(frozenSwipe ? frozenSwipe.prevId : prevId);
	let displayNextId = $derived(frozenSwipe ? frozenSwipe.nextId : nextId);
	let displayPrevPages = $derived(
		frozenSwipe ? frozenSwipe.prevPages : prevPages,
	);
	let displayNextPages = $derived(
		frozenSwipe ? frozenSwipe.nextPages : nextPages,
	);

	let previewViewportHeight = $derived(
		neighborsViewportHeight > 0
			? neighborsViewportHeight
			: viewportHeight > 0
				? Math.max(0, viewportHeight - (sheetMode ? 0 : 64))
				: 0,
	);
	let previewBottomPadding = $derived.by(() => {
		if (!sheetMode) return 0;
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
			displayPrevId,
			streamWidth,
			previewViewportHeight,
			sheetMode,
			previewBottomPadding,
			displayPrevId
				? libraryEvents.peekArtworkScroll(displayPrevId)?.scrollY
				: undefined,
		),
	);
	let nextPreview = $derived(
		computeMultiPageSwipePreview(
			displayNextPages,
			displayNextId,
			streamWidth,
			previewViewportHeight,
			sheetMode,
			previewBottomPadding,
			displayNextId
				? libraryEvents.peekArtworkScroll(displayNextId)?.scrollY
				: undefined,
		),
	);
	let prevPreviewPages = $derived(prevPreview.pages);
	let nextPreviewPages = $derived(nextPreview.pages);
	let prevSrc = $derived(
		displayPrevId ? imageFileUrl(displayPrevId, variant) : undefined,
	);
	let nextSrc = $derived(
		displayNextId ? imageFileUrl(displayNextId, variant) : undefined,
	);
	let showSwipeNeighbors = $derived(
		swipeDragging ||
			swipeTransitioning ||
			swipeOffset !== 0 ||
			Boolean(frozenSwipe),
	);
	let activePage = $derived(
		pages.find((p) => p.id === activePageId) ?? pages[0],
	);
	let activePageHiddenBySafeMode = $derived(
		safeMode.enabled && !isSafeRating(activePage?.rating),
	);
	let activePagePlaceholderUrl = $derived(
		thumbHashToDataUrl(activePage?.thumbhash),
	);
	let lightboxSrc = $derived(
		activePage && !activePageHiddenBySafeMode
			? imageFileUrl(activePage.id, variant)
			: '',
	);

	function prefersReducedMotion(): boolean {
		return (
			typeof window !== 'undefined' &&
			window.matchMedia('(prefers-reduced-motion: reduce)').matches
		);
	}

	function clearSwipeTimers() {
		if (swipeFallbackTimer !== undefined) {
			window.clearTimeout(swipeFallbackTimer);
			swipeFallbackTimer = undefined;
		}
		if (swipeStallTimer !== undefined) {
			window.clearTimeout(swipeStallTimer);
			swipeStallTimer = undefined;
		}
	}

	function resetSwipeState() {
		clearSwipeTimers();
		frozenSwipe = null;
		pendingSwipeHref = undefined;
		swipeSlideDone = false;
		swipeTransitioning = false;
		swipeDragging = false;
		swipeOffset = 0;
		swipeVelocityX = 0;
		activePointerId = null;
		swipeAxis = 'pending';
	}

	function tryFinishCommittedSwipe() {
		if (!frozenSwipe || !swipeSlideDone) return;
		if (initialPageId === frozenSwipe.currentId) return;
		const targetScrollY = restoreScrollY;
		const shouldScrollToTop =
			targetScrollY === undefined &&
			(!initialPageId || pages[0]?.id === initialPageId);
		resetSwipeState();
		if (typeof window === 'undefined') return;
		if (targetScrollY !== undefined || shouldScrollToTop) {
			void tick().then(() => {
				if (targetScrollY !== undefined) {
					const maxScroll = Math.max(
						0,
						document.documentElement.scrollHeight - window.innerHeight,
					);
					window.scrollTo({
						top: Math.max(0, Math.min(targetScrollY, maxScroll)),
						behavior: 'instant',
					});
				} else {
					window.scrollTo({ top: 0, behavior: 'instant' });
				}
			});
		}
	}

	function handleSwipeTrackTransitionEnd(event?: TransitionEvent) {
		if (
			event &&
			(event.target !== event.currentTarget ||
				event.propertyName !== 'transform')
		) {
			return;
		}
		if (swipeFallbackTimer !== undefined) {
			window.clearTimeout(swipeFallbackTimer);
			swipeFallbackTimer = undefined;
		}
		if (frozenSwipe) {
			swipeSlideDone = true;
			swipeTransitioning = false;
			if (pendingSwipeHref) {
				const href = pendingSwipeHref;
				pendingSwipeHref = undefined;
				navigateNeighbor(href);
			}
			tryFinishCommittedSwipe();
			if (frozenSwipe !== null && swipeStallTimer === undefined) {
				swipeStallTimer = window.setTimeout(resetSwipeState, 2000);
			}
		} else {
			swipeTransitioning = false;
		}
	}

	function commitSwipe(dir: 'prev' | 'next', targetHref: string) {
		clearSwipeTimers();
		const stride =
			(streamElement?.clientWidth || window.innerWidth || 360) + SWIPE_GAP;
		frozenSwipe = {
			currentId: initialPageId,
			pages,
			prevId,
			nextId,
			prevPages,
			nextPages,
		};
		pendingSwipeHref = targetHref;
		swipeSlideDone = false;

		if (prefersReducedMotion()) {
			swipeTransitioning = false;
			swipeOffset = dir === 'prev' ? stride : -stride;
			handleSwipeTrackTransitionEnd();
			return;
		}

		swipeTransitioning = true;
		swipeOffset = dir === 'prev' ? stride : -stride;
		swipeFallbackTimer = window.setTimeout(
			() => handleSwipeTrackTransitionEnd(),
			SWIPE_TRANSITION_MS + 60,
		);
	}

	$effect(() => {
		const _currentId = initialPageId;
		void _currentId;
		untrack(() => {
			if (frozenSwipe) {
				tryFinishCommittedSwipe();
			}
		});
	});

	$effect(() => {
		return () => {
			clearSwipeTimers();
		};
	});

	let lastScrolledKey = '';

	// Synchronously restore saved scroll position (or jump to initial non-first page) before first paint.
	$effect(() => {
		const targetId = initialPageId;
		const savedY = restoreScrollY;
		const postKey = `${pages[0]?.id ?? ''}:${pages.length}:${targetId}:${savedY ?? ''}`;
		if (frozenSwipe || postKey === lastScrolledKey) return;
		lastScrolledKey = postKey;

		if (typeof window === 'undefined' || typeof document === 'undefined') {
			return;
		}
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
		if (skipInitialScroll || !targetId || pages[0]?.id === targetId) return;
		const el = document.getElementById(`post-page-${targetId}`);
		if (el) {
			el.scrollIntoView({ behavior: 'instant', block: 'start' });
		}
	});

	// Track which page currently occupies the most viewport height.
	$effect(() => {
		const currentPages = pages;
		const root = streamElement;
		if (!root || currentPages.length <= 1 || typeof window === 'undefined') {
			return;
		}

		let rafId: number | null = null;

		const evaluateActivePage = () => {
			rafId = null;
			const nodes = root.querySelectorAll<HTMLElement>('[data-post-page-id]');
			if (nodes.length === 0) return;

			const topInset = sheetMode ? 0 : 64;
			const viewportH = window.innerHeight;
			const viewportMid = topInset + (viewportH - topInset) / 2;

			let bestId = '';
			let bestVisible = -1;
			let bestDist = Number.POSITIVE_INFINITY;

			for (const node of nodes) {
				const id = node.dataset.postPageId;
				if (!id) continue;
				const rect = node.getBoundingClientRect();
				const visTop = Math.max(rect.top, topInset);
				const visBottom = Math.min(rect.bottom, viewportH);
				const visHeight = Math.max(0, visBottom - visTop);
				const centerDist = Math.abs((rect.top + rect.bottom) / 2 - viewportMid);

				if (
					visHeight > bestVisible + 1 ||
					(Math.abs(visHeight - bestVisible) <= 1 && centerDist < bestDist)
				) {
					bestVisible = visHeight;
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

	// Sync native <dialog> lightbox state.
	$effect(() => {
		const el = lightboxElement;
		if (!el) return;
		if (lightboxOpen) {
			if (!el.open) el.showModal();
		} else if (el.open) {
			el.close();
		}
	});

	function navigateNeighbor(href: string) {
		if (onNavigate) {
			onNavigate(href);
			return;
		}
		void goto(href, { replace: true });
	}

	function handleNeighborLinkClick(
		event: MouseEvent,
		href: string | undefined,
	) {
		if (!href || !isPlainLeftClick(event)) return;
		event.preventDefault();
		navigateNeighbor(href);
	}

	function handlePointerDown(event: PointerEvent) {
		if (event.pointerType === 'mouse' && event.button !== 0) return;
		if (frozenSwipe) {
			const href = pendingSwipeHref;
			resetSwipeState();
			if (href) {
				navigateNeighbor(href);
			}
		} else if (swipeTransitioning) {
			clearSwipeTimers();
			swipeTransitioning = false;
			swipeOffset = 0;
		}
		if (event.pointerType === 'touch') {
			if (event.isPrimary) activeTouchPointers.clear();
			activeTouchPointers.add(event.pointerId);
			if (activeTouchPointers.size > 1) {
				tapCandidate = false;
				tapPointerId = null;
				activePointerId = null;
				swipeDragging = false;
				swipeOffset = 0;
				swipeAxis = 'pending';
				return;
			}
		}

		const target = event.target as Element | null;
		if (target?.closest('button, a')) return;

		if (onTapStage) {
			tapCandidate = true;
			tapPointerId = event.pointerId;
			tapStartX = event.clientX;
			tapStartY = event.clientY;
		}

		if (zoomActual || (!prevHref && !nextHref)) return;

		activePointerId = event.pointerId;
		swipeAxis = 'pending';
		swipeStartX = event.clientX;
		swipeStartY = event.clientY;
		swipeLastX = event.clientX;
		swipeLastTime = event.timeStamp;
		swipeVelocityX = 0;
		swipeTransitioning = false;
	}

	function handlePointerMove(event: PointerEvent) {
		if (
			tapCandidate &&
			event.pointerId === tapPointerId &&
			Math.hypot(event.clientX - tapStartX, event.clientY - tapStartY) >=
				SWIPE_LOCK_PX
		) {
			tapCandidate = false;
			tapPointerId = null;
		}

		if (event.pointerId !== activePointerId) return;
		if (event.pointerType === 'touch' && activeTouchPointers.size > 1) {
			activePointerId = null;
			swipeDragging = false;
			swipeOffset = 0;
			swipeAxis = 'pending';
			return;
		}

		const dx = event.clientX - swipeStartX;
		const dy = event.clientY - swipeStartY;

		if (swipeAxis === 'pending') {
			if (Math.hypot(dx, dy) < SWIPE_LOCK_PX) return;
			if (Math.abs(dx) > Math.abs(dy)) {
				swipeAxis = 'horizontal';
				swipeDragging = true;
				try {
					(event.currentTarget as HTMLElement).setPointerCapture(
						event.pointerId,
					);
				} catch {
					// Ignore capture errors.
				}
			} else {
				swipeAxis = 'vertical';
				activePointerId = null;
				return;
			}
		}

		if (swipeAxis === 'horizontal') {
			const dt = event.timeStamp - swipeLastTime;
			if (dt > 0) {
				const inst = (event.clientX - swipeLastX) / dt;
				swipeVelocityX = swipeVelocityX * 0.4 + inst * 0.6;
			}
			swipeLastX = event.clientX;
			swipeLastTime = event.timeStamp;

			const atStartEdge = dx > 0 && !prevHref;
			const atEndEdge = dx < 0 && !nextHref;
			swipeOffset = atStartEdge || atEndEdge ? dx * 0.25 : dx;
		}
	}

	function handlePointerEnd(event: PointerEvent) {
		if (event.pointerType === 'touch') {
			activeTouchPointers.delete(event.pointerId);
		}

		const wasTap =
			tapCandidate &&
			event.pointerId === tapPointerId &&
			event.type === 'pointerup';
		if (event.pointerId === tapPointerId) {
			tapCandidate = false;
			tapPointerId = null;
		}

		if (event.pointerId === activePointerId) {
			activePointerId = null;
			const wasHorizontal = swipeAxis === 'horizontal';
			const dx = swipeOffset;
			const vx = swipeVelocityX;
			swipeAxis = 'pending';
			swipeDragging = false;

			try {
				(event.currentTarget as HTMLElement).releasePointerCapture(
					event.pointerId,
				);
			} catch {
				// Ignore capture release errors.
			}

			if (wasHorizontal) {
				if (event.type === 'pointerup') {
					const width = streamElement?.clientWidth || window.innerWidth || 360;
					const threshold = Math.min(96, width * 0.18);
					if ((dx > threshold || vx > SWIPE_VELOCITY_THRESHOLD) && prevHref) {
						commitSwipe('prev', prevHref);
						return;
					}
					if ((dx < -threshold || vx < -SWIPE_VELOCITY_THRESHOLD) && nextHref) {
						commitSwipe('next', nextHref);
						return;
					}
				}

				if (Math.abs(swipeOffset) < 1 || prefersReducedMotion()) {
					swipeOffset = 0;
					swipeTransitioning = false;
				} else {
					swipeTransitioning = true;
					swipeOffset = 0;
					swipeFallbackTimer = window.setTimeout(
						() => handleSwipeTrackTransitionEnd(),
						SWIPE_TRANSITION_MS + 60,
					);
				}
				return;
			}
		}

		if (wasTap) {
			onTapStage?.();
		}
	}

	function handleWindowKeydown(event: KeyboardEvent) {
		if (event.metaKey || event.ctrlKey || event.altKey) return;
		const target = event.target as HTMLElement | null;
		if (
			target &&
			(target.tagName === 'INPUT' ||
				target.tagName === 'TEXTAREA' ||
				target.isContentEditable)
		) {
			return;
		}
		if (event.key === 'f' || event.key === 'F') {
			event.preventDefault();
			if (sheetMode) {
				onTapStage?.();
			} else {
				lightboxOpen = !lightboxOpen;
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
		swipeDragging && 'post-stage-dragging',
	]}
	aria-label="作品ビューア"
	onpointerdown={handlePointerDown}
	onpointermove={handlePointerMove}
	onpointerup={handlePointerEnd}
	onpointercancel={handlePointerEnd}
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
					swipeTransitioning && 'post-stage-track-transitioning',
				]}
				style:transform={swipeOffset !== 0
					? `translate3d(${swipeOffset}px, 0, 0)`
					: undefined}
			>
				{#if prevSrc}
					<div
						class={[
							'post-swipe-neighbor',
							'post-swipe-neighbor-prev',
							prevPreviewPages.length > 0 && 'post-swipe-neighbor-multipage',
						]}
					>
						{#if prevPreviewPages.length > 0}
							<div
								class="post-swipe-neighbor-stack"
								style:transform={prevPreview.offsetY !== 0
									? `translate3d(0, ${prevPreview.offsetY}px, 0)`
									: undefined}
							>
								{#each prevPreviewPages as p (p.id)}
									{@const hasDims = Boolean(
										p.width && p.height && p.width > 0 && p.height > 0,
									)}
									{@const pageBlocked =
										safeMode.enabled && !isSafeRating(p.rating)}
									{@const pPlaceholder = thumbHashToDataUrl(p.thumbhash)}
									<div
										class="post-swipe-neighbor-page"
										style:width={hasDims
											? `min(100%, calc(var(--page-max-h) * ${p.width} / ${p.height}))`
											: undefined}
										style:aspect-ratio={hasDims
											? `${p.width} / ${p.height}`
											: undefined}
									>
										{#if pageBlocked}
											{#if pPlaceholder}
												<div
													class="post-stage-placeholder"
													style:background-image={`url("${pPlaceholder}")`}
												></div>
											{/if}
											<div class="post-stage-safe-badge">
												<Icon>shield</Icon>
											</div>
										{:else}
											{@const pSrc = imageFileUrl(p.id, variant)}
											{#if pPlaceholder && !libraryEvents.hasLoadedUrl(pSrc)}
												<div
													class="post-stage-placeholder"
													style:background-image={`url("${pPlaceholder}")`}
												></div>
											{/if}
											<img
												src={pSrc}
												alt=""
												draggable="false"
												class={[
													'post-swipe-neighbor-stack-img',
													hasDims && 'post-swipe-neighbor-stack-img-framed',
												]}
												onload={() => libraryEvents.markUrlLoaded(pSrc)}
											>
										{/if}
									</div>
								{/each}
							</div>
						{:else}
							<img
								src={prevSrc}
								alt=""
								draggable="false"
								class="post-swipe-neighbor-img"
								onload={() => libraryEvents.markUrlLoaded(prevSrc)}
							>
						{/if}
					</div>
				{/if}
				{#if nextSrc}
					<div
						class={[
							'post-swipe-neighbor',
							'post-swipe-neighbor-next',
							nextPreviewPages.length > 0 && 'post-swipe-neighbor-multipage',
						]}
					>
						{#if nextPreviewPages.length > 0}
							<div
								class="post-swipe-neighbor-stack"
								style:transform={nextPreview.offsetY !== 0
									? `translate3d(0, ${nextPreview.offsetY}px, 0)`
									: undefined}
							>
								{#each nextPreviewPages as p (p.id)}
									{@const hasDims = Boolean(
										p.width && p.height && p.width > 0 && p.height > 0,
									)}
									{@const pageBlocked =
										safeMode.enabled && !isSafeRating(p.rating)}
									{@const pPlaceholder = thumbHashToDataUrl(p.thumbhash)}
									<div
										class="post-swipe-neighbor-page"
										style:width={hasDims
											? `min(100%, calc(var(--page-max-h) * ${p.width} / ${p.height}))`
											: undefined}
										style:aspect-ratio={hasDims
											? `${p.width} / ${p.height}`
											: undefined}
									>
										{#if pageBlocked}
											{#if pPlaceholder}
												<div
													class="post-stage-placeholder"
													style:background-image={`url("${pPlaceholder}")`}
												></div>
											{/if}
											<div class="post-stage-safe-badge">
												<Icon>shield</Icon>
											</div>
										{:else}
											{@const pSrc = imageFileUrl(p.id, variant)}
											{#if pPlaceholder && !libraryEvents.hasLoadedUrl(pSrc)}
												<div
													class="post-stage-placeholder"
													style:background-image={`url("${pPlaceholder}")`}
												></div>
											{/if}
											<img
												src={pSrc}
												alt=""
												draggable="false"
												class={[
													'post-swipe-neighbor-stack-img',
													hasDims && 'post-swipe-neighbor-stack-img-framed',
												]}
												onload={() => libraryEvents.markUrlLoaded(pSrc)}
											>
										{/if}
									</div>
								{/each}
							</div>
						{:else}
							<img
								src={nextSrc}
								alt=""
								draggable="false"
								class="post-swipe-neighbor-img"
								onload={() => libraryEvents.markUrlLoaded(nextSrc)}
							>
						{/if}
					</div>
				{/if}
			</div>
		</div>
	{/if}

	<div
		bind:this={trackElement}
		class={[
			'post-stage-track',
			swipeTransitioning && 'post-stage-track-transitioning',
		]}
		style:transform={swipeOffset !== 0
			? `translate3d(${swipeOffset}px, 0, 0)`
			: undefined}
		ontransitionend={handleSwipeTrackTransitionEnd}
	>
		{#each displayPages as page, idx (page.id)}
			{@const src = imageFileUrl(page.id, variant)}
			{@const placeholderUrl = thumbHashToDataUrl(page.thumbhash)}
			{@const hiddenBySafeMode = safeMode.enabled && !isSafeRating(page.rating)}
			{@const preloaded = !hiddenBySafeMode && libraryEvents.hasLoadedUrl(src)}
			{@const isLoaded =
				!hiddenBySafeMode && (preloaded || Boolean(loadedUrls[src]))}
			{@const isFailed = !hiddenBySafeMode && Boolean(failedUrls[src])}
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
						{#if placeholderUrl && !preloaded}
							<div
								class={[
									'post-stage-placeholder',
									isLoaded && 'post-stage-placeholder-hidden',
								]}
								aria-hidden="true"
								style:background-image={`url("${placeholderUrl}")`}
							></div>
						{/if}
						<img
							{src}
							alt={`${idx + 1} ページ目`}
							loading={idx <= 1 || page.id === initialPageId || preloaded
								? 'eager'
								: 'lazy'}
							decoding="async"
							draggable="false"
							class={[
								'post-stage-img',
								hasDims && !zoomActual && 'post-stage-img-framed',
								zoomActual && 'post-stage-img-actual',
								preloaded && 'post-stage-img-instant',
								isLoaded && 'post-stage-img-loaded',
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
						<div class="post-stage-fallback" aria-hidden="true">
							<Icon>broken_image</Icon>
						</div>
					{/if}
				</div>
			</figure>
		{/each}
	</div>

	{#if showOriginal && !immersive}
		<span class="variant-pill">オリジナル</span>
	{/if}

	{#if showNavButtons && !immersive && (prevHref || nextHref)}
		<div class="stage-nav-overlay">
			<div class="stage-nav-slot stage-nav-prev">
				<IconButton
					variant="tonal"
					size="m"
					class="stage-nav-btn"
					href={prevHref}
					disabled={!prevHref}
					title="前の作品 (←)"
					aria-label="前の作品"
					onclick={(event) => handleNeighborLinkClick(event, prevHref)}
				>
					<Icon>chevron_left</Icon>
				</IconButton>
			</div>

			<div class="stage-nav-slot stage-nav-next">
				<IconButton
					variant="tonal"
					size="m"
					class="stage-nav-btn"
					href={nextHref}
					disabled={!nextHref}
					title="次の作品 (→)"
					aria-label="次の作品"
					onclick={(event) => handleNeighborLinkClick(event, nextHref)}
				>
					<Icon>chevron_right</Icon>
				</IconButton>
			</div>
		</div>
	{/if}
</section>

<dialog
	bind:this={lightboxElement}
	class="post-lightbox"
	aria-label={`${activeTitle || '作品'} 全画面表示`}
	onclose={() => {
		lightboxOpen = false;
	}}
	onclick={(event) => {
		if (event.target === lightboxElement) {
			lightboxOpen = false;
		}
	}}
	onkeydown={(event) => {
		if (event.key === 'Escape') {
			lightboxOpen = false;
		}
	}}
>
	<div class="lightbox-header">
		<span class="lightbox-title">{activeTitle}</span>
		<div class="lightbox-actions">
			<IconButton
				type="button"
				toggle
				bind:selected={showOriginal}
				aria-label="オリジナル画像表示"
				title={showOriginal ? 'プレビュー表示へ' : 'オリジナル表示へ'}
			>
				<Icon>high_quality</Icon>
			</IconButton>
			<IconButton
				type="button"
				aria-label="全画面表示を閉じる"
				title="閉じる (Esc)"
				onclick={() => {
					lightboxOpen = false;
				}}
			>
				<Icon>close</Icon>
			</IconButton>
		</div>
	</div>
	{#if activePageHiddenBySafeMode}
		<div class="lightbox-body">
			<div class="lightbox-safe-cover">
				{#if activePagePlaceholderUrl}
					<img
						src={activePagePlaceholderUrl}
						alt=""
						aria-hidden="true"
						class="lightbox-image"
						draggable="false"
					>
				{/if}
				<div class="post-stage-safe-badge" role="status">
					<Icon>shield</Icon>
					<span>セーフモードで非表示</span>
				</div>
			</div>
		</div>
	{:else if lightboxSrc}
		<div class="lightbox-body">
			<img
				src={lightboxSrc}
				alt={activeTitle}
				class="lightbox-image"
				draggable="false"
			>
		</div>
	{/if}
</dialog>

<style>
	.post-stage {
		--page-max-h: calc(100dvh - 4rem);
		position: relative;
		width: 100%;
		min-height: calc(100dvh - 4rem);
		background-color: var(--np-color-surface-container-lowest);
		touch-action: pan-y pinch-zoom;
		user-select: none;
		overflow-x: clip;
	}

	.post-stage-sheet {
		--page-max-h: 100dvh;
		min-height: 100dvh;
	}

	.post-stage-dragging {
		cursor: grabbing;
	}

	.post-swipe-neighbors {
		position: sticky;
		inset-block-start: 4rem;
		z-index: 4;
		width: 100%;
		height: var(--page-max-h);
		margin-bottom: calc(-1 * var(--page-max-h));
		pointer-events: none;
		visibility: hidden;
	}

	.post-stage-sheet .post-swipe-neighbors {
		inset-block-start: 0;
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

	.post-swipe-neighbor {
		position: absolute;
		inset: 0;
		display: flex;
		align-items: center;
		justify-content: center;
		overflow: hidden;
		background-color: var(--np-color-surface-container-lowest);
	}

	.post-swipe-neighbor-multipage {
		align-items: flex-start;
	}

	.post-swipe-neighbor-stack {
		display: flex;
		flex-direction: column;
		align-items: center;
		gap: 0.25rem;
		width: 100%;
	}

	.post-swipe-neighbor-page {
		position: relative;
		max-width: 100%;
		overflow: hidden;
		background-color: var(--np-color-surface-container-low);
	}

	.post-swipe-neighbor-stack-img {
		position: relative;
		z-index: 1;
		display: block;
		width: 100%;
		max-height: var(--page-max-h);
		height: auto;
		object-fit: contain;
	}

	.post-swipe-neighbor-stack-img-framed {
		height: 100%;
	}

	.post-swipe-neighbor-prev {
		transform: translateX(calc(-100% - 1rem));
	}

	.post-swipe-neighbor-next {
		transform: translateX(calc(100% + 1rem));
	}

	.post-swipe-neighbor-img {
		display: block;
		max-width: 100%;
		max-height: 100%;
		width: auto;
		height: auto;
		object-fit: contain;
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
		padding-bottom: calc(5.5rem + env(safe-area-inset-bottom));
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

	.post-stage-sheet .post-stage-figure {
		scroll-margin-top: 0;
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
		transition: opacity var(--tan-image-reveal-transition);
		transition-delay: var(--tan-placeholder-fade-delay);
	}

	.post-stage-placeholder-hidden {
		opacity: 0;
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

	.lightbox-safe-cover {
		position: relative;
		width: 100%;
		height: 100%;
		display: flex;
		align-items: center;
		justify-content: center;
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

	.stage-nav-overlay {
		position: sticky;
		inset-block-end: 50dvh;
		height: 0;
		pointer-events: none;
		z-index: 5;
	}

	.stage-nav-slot {
		position: absolute;
		top: 0;
		transform: translateY(-50%);
		pointer-events: auto;
		opacity: 0.75;
		transition: opacity var(--np-motion-expressive-fast-effects);
	}

	.stage-nav-slot:hover,
	.stage-nav-slot:focus-within {
		opacity: 1;
	}

	.stage-nav-prev {
		inset-inline-start: 0.75rem;
	}

	.stage-nav-next {
		inset-inline-end: 0.75rem;
	}

	.post-lightbox {
		width: 100vw;
		height: 100dvh;
		max-width: none;
		max-height: none;
		margin: 0;
		padding: 0;
		border: none;
		background-color: rgba(8, 10, 12, 0.96);
		color: #f7fafe;
	}

	.post-lightbox::backdrop {
		background-color: rgba(8, 10, 12, 0.96);
	}

	.post-lightbox[open] {
		display: flex;
		flex-direction: column;
	}

	.lightbox-header {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: 1rem;
		padding: 0.75rem 1rem;
		flex-shrink: 0;
		--np-icon-button-icon-color: #f7fafe;
	}

	.lightbox-title {
		font-size: 0.9375rem;
		font-weight: 500;
		overflow: hidden;
		text-overflow: ellipsis;
		white-space: nowrap;
	}

	.lightbox-actions {
		display: flex;
		align-items: center;
		gap: 0.25rem;
	}

	.lightbox-body {
		flex: 1;
		min-height: 0;
		display: flex;
		align-items: center;
		justify-content: center;
		padding: 0 1rem 1rem;
	}

	.lightbox-image {
		max-width: 100%;
		max-height: 100%;
		object-fit: contain;
	}
</style>
