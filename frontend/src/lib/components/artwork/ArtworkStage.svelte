<script lang="ts">
	import { IconButton } from 'noph-ui';
	import { Icon } from 'noph-ui/icons';
	import { untrack } from 'svelte';
	import { SvelteSet } from 'svelte/reactivity';
	import type {
		ImageDetailResponse,
		PostPageResponse,
	} from '#lib/api/generated/model/index.ts';
	import { imageFileUrl } from '#lib/api/media-url.ts';
	import { computeMultiPageSwipePreview } from '#lib/components/artwork/multipage-preview.ts';
	import { thumbHashToDataUrl } from '#lib/imaging/thumbhash.ts';
	import {
		isPlainLeftClick,
		libraryEvents,
	} from '#lib/library/events.svelte.ts';
	import {
		isDetailSafe,
		isSafeRating,
		safeMode,
	} from '#lib/settings/safe-mode.svelte.ts';
	import { goto } from '$app/navigation';

	const SWIPE_GAP = 16;
	const SWIPE_LOCK_PX = 6;
	const SWIPE_VELOCITY_THRESHOLD = 0.3;
	const SWIPE_TRANSITION_MS = 200;

	let {
		detail,
		prevId,
		nextId,
		prevPages,
		nextPages,
		prevHref,
		nextHref,
		sheetMode = false,
		immersive = false,
		showNavButtons = true,
		disableShortcuts = false,
		onSwipeUp,
		onTapStage,
		onNavigate,
		showOriginal = $bindable(false),
		zoomActual = $bindable(false),
		lightboxOpen = $bindable(false),
	}: {
		detail: ImageDetailResponse;
		prevId?: string;
		nextId?: string;
		prevPages?: PostPageResponse[];
		nextPages?: PostPageResponse[];
		prevHref?: string;
		nextHref?: string;
		sheetMode?: boolean;
		immersive?: boolean;
		showNavButtons?: boolean;
		disableShortcuts?: boolean;
		onSwipeUp?: () => void;
		onTapStage?: () => void;
		onNavigate?: (href: string) => void;
		showOriginal?: boolean;
		zoomActual?: boolean;
		lightboxOpen?: boolean;
	} = $props();

	const loadedUrls = new SvelteSet<string>();

	let stageViewportElement = $state<HTMLDivElement | undefined>(undefined);
	let stageWidth = $state(0);
	let stageHeight = $state(0);
	let stageImgElement = $state<HTMLImageElement | undefined>(undefined);
	let lightboxElement = $state<HTMLDialogElement | undefined>(undefined);
	let lightboxBodyElement = $state<HTMLDivElement | undefined>(undefined);
	let lightboxTrackElement = $state<HTMLDivElement | undefined>(undefined);
	let lightboxCurrentSlideElement = $state<HTMLDivElement | undefined>(
		undefined,
	);

	let frozenSlides = $state<{
		prevId?: string;
		currentId: string;
		nextId?: string;
		prevPages?: PostPageResponse[];
		nextPages?: PostPageResponse[];
	} | null>(null);

	let swipeOffset = $state(0);
	let swipeTransitioning = $state(false);
	let swipeDragging = $state(false);
	let activeSwipeSurface = $state<'stage' | 'lightbox' | null>(null);

	let activePointerId: number | null = null;
	const activeTouchPointers = new Set<number>();
	let swipeAxis: 'pending' | 'horizontal' | 'vertical' | 'vertical-up' =
		'pending';
	let swipeStartX = 0;
	let swipeStartY = 0;
	let swipeLastX = 0;
	let swipeLastY = 0;
	let swipeLastTime = 0;
	let swipeVelocityX = 0;
	let swipeVelocityY = 0;
	let swipeDeltaY = 0;
	let swipeStride = 0;
	let swipeSlideDone = false;
	let swipeTargetId: string | undefined;
	let pendingSwipeHref: string | undefined;
	let swipeFallbackTimer: number | undefined;
	let swipeStallTimer: number | undefined;
	let suppressClickUntil = 0;
	let stageTapCandidate = false;
	let tapPointerId: number | null = null;
	let tapStartX = 0;
	let tapStartY = 0;
	let prevLightboxOpen = untrack(() => lightboxOpen);

	let activeVariant = $derived<'preview' | 'original'>(
		showOriginal ? 'original' : 'preview',
	);
	let displayPrevId = $derived(frozenSlides ? frozenSlides.prevId : prevId);
	let displayCurrentId = $derived(
		frozenSlides ? frozenSlides.currentId : detail.id,
	);
	let displayNextId = $derived(frozenSlides ? frozenSlides.nextId : nextId);
	let displayPrevPages = $derived(
		frozenSlides ? frozenSlides.prevPages : prevPages,
	);
	let displayNextPages = $derived(
		frozenSlides ? frozenSlides.nextPages : nextPages,
	);

	let prevPreview = $derived(
		computeMultiPageSwipePreview(
			displayPrevPages,
			displayPrevId,
			stageWidth,
			stageHeight,
			sheetMode,
			sheetMode ? 88 : 0,
			displayPrevId
				? libraryEvents.peekArtworkScroll(displayPrevId)?.scrollY
				: undefined,
		),
	);
	let nextPreview = $derived(
		computeMultiPageSwipePreview(
			displayNextPages,
			displayNextId,
			stageWidth,
			stageHeight,
			sheetMode,
			sheetMode ? 88 : 0,
			displayNextId
				? libraryEvents.peekArtworkScroll(displayNextId)?.scrollY
				: undefined,
		),
	);
	let prevPreviewPages = $derived(prevPreview.pages);
	let nextPreviewPages = $derived(nextPreview.pages);

	let prevSrc = $derived(
		displayPrevId ? imageFileUrl(displayPrevId, activeVariant) : undefined,
	);
	let imageSrc = $derived(imageFileUrl(displayCurrentId, activeVariant));
	let placeholderUrl = $derived(
		thumbHashToDataUrl(
			displayCurrentId === detail.id ? detail.thumbhash : undefined,
		),
	);
	let nextSrc = $derived(
		displayNextId ? imageFileUrl(displayNextId, activeVariant) : undefined,
	);
	let activeDims = $derived.by(() => {
		if (displayCurrentId !== detail.id) return undefined;
		if (!showOriginal) {
			const preview = detail.variants.find((v) => v.kind === 'preview');
			if (preview && preview.width > 0 && preview.height > 0) {
				return { width: preview.width, height: preview.height };
			}
		}
		if (
			detail.width &&
			detail.height &&
			detail.width > 0 &&
			detail.height > 0
		) {
			return { width: detail.width, height: detail.height };
		}
		return undefined;
	});
	let currentImgPreloaded = $derived(libraryEvents.hasLoadedUrl(imageSrc));
	let currentImgLoaded = $derived(
		currentImgPreloaded || loadedUrls.has(imageSrc),
	);
	let hiddenBySafeMode = $derived(safeMode.enabled && !isDetailSafe(detail));

	function markImageLoaded(url: string | undefined) {
		if (url) {
			loadedUrls.add(url);
			libraryEvents.markUrlLoaded(url);
		}
	}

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
		frozenSlides = null;
		swipeTargetId = undefined;
		pendingSwipeHref = undefined;
		swipeSlideDone = false;
		swipeTransitioning = false;
		swipeDragging = false;
		swipeOffset = 0;
		swipeVelocityX = 0;
		swipeVelocityY = 0;
		swipeDeltaY = 0;
		activeSwipeSurface = null;
		activePointerId = null;
		swipeAxis = 'pending';
		stageTapCandidate = false;
		tapPointerId = null;
	}

	function tryFinishCommittedSwipe() {
		if (!frozenSlides || !swipeSlideDone) return;
		if (detail.id === frozenSlides.currentId) return;
		resetSwipeState();
	}

	function animateSwipeSnapBack() {
		if (swipeFallbackTimer !== undefined) {
			window.clearTimeout(swipeFallbackTimer);
			swipeFallbackTimer = undefined;
		}
		if (Math.abs(swipeOffset) < 1 || prefersReducedMotion()) {
			swipeOffset = 0;
			swipeTransitioning = false;
			activeSwipeSurface = null;
			return;
		}
		swipeTransitioning = true;
		swipeOffset = 0;
		swipeFallbackTimer = window.setTimeout(
			() => handleSwipeTrackTransitionEnd(),
			SWIPE_TRANSITION_MS + 60,
		);
	}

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

	function commitSwipe(
		dir: 'prev' | 'next',
		targetId: string,
		targetHref: string,
	) {
		clearSwipeTimers();
		frozenSlides = {
			prevId,
			currentId: detail.id,
			nextId,
			prevPages,
			nextPages,
		};
		swipeTargetId = targetId;
		pendingSwipeHref = targetHref;
		swipeSlideDone = false;

		if (prefersReducedMotion()) {
			swipeTransitioning = false;
			swipeOffset = dir === 'prev' ? swipeStride : -swipeStride;
			handleSwipeTrackTransitionEnd();
			return;
		}

		swipeTransitioning = true;
		swipeOffset = dir === 'prev' ? swipeStride : -swipeStride;
		swipeFallbackTimer = window.setTimeout(
			() => handleSwipeTrackTransitionEnd(),
			SWIPE_TRANSITION_MS + 60,
		);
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
		if (frozenSlides) {
			swipeSlideDone = true;
			swipeTransitioning = false;
			if (pendingSwipeHref) {
				const href = pendingSwipeHref;
				pendingSwipeHref = undefined;
				navigateNeighbor(href);
			}
			tryFinishCommittedSwipe();
			if (frozenSlides !== null && swipeStallTimer === undefined) {
				swipeStallTimer = window.setTimeout(resetSwipeState, 2000);
			}
		} else {
			swipeTransitioning = false;
			activeSwipeSurface = null;
		}
	}

	function handleSwipePointerDown(
		event: PointerEvent,
		surface: 'stage' | 'lightbox',
	) {
		if (event.pointerType === 'mouse' && event.button !== 0) return;
		if (event.pointerType === 'touch') {
			if (event.isPrimary) {
				activeTouchPointers.clear();
			}
			activeTouchPointers.add(event.pointerId);
			if (activeTouchPointers.size > 1) {
				stageTapCandidate = false;
				tapPointerId = null;
				swipeDragging = false;
				if (swipeAxis === 'horizontal') {
					animateSwipeSnapBack();
				} else {
					activeSwipeSurface = null;
				}
				activePointerId = null;
				swipeAxis = 'pending';
				return;
			}
		}

		const target = event.target as Element | null;
		if (
			target?.closest(
				'button, a, .lightbox-header, .stage-nav-slot, .lightbox-nav-slot',
			)
		) {
			return;
		}

		if (frozenSlides !== null) {
			const href = pendingSwipeHref;
			resetSwipeState();
			if (href) {
				navigateNeighbor(href);
			}
		} else if (swipeTransitioning) {
			clearSwipeTimers();
			swipeTransitioning = false;
			swipeOffset = 0;
			activeSwipeSurface = null;
		}

		if (surface === 'stage' && onTapStage && activeTouchPointers.size <= 1) {
			stageTapCandidate = true;
			tapPointerId = event.pointerId;
			tapStartX = event.clientX;
			tapStartY = event.clientY;
		}

		if (surface === 'stage' && zoomActual) return;
		const canSwipeHorizontal = Boolean(prevHref || nextHref);
		const canSwipeUp = surface === 'stage' && Boolean(onSwipeUp) && !zoomActual;
		if (!canSwipeHorizontal && !canSwipeUp) return;

		if (event.pointerType === 'mouse') {
			event.preventDefault();
		}

		const container =
			surface === 'stage' ? stageViewportElement : lightboxBodyElement;
		swipeStartX = event.clientX;
		swipeStartY = event.clientY;
		swipeLastX = event.clientX;
		swipeLastY = event.clientY;
		swipeLastTime = event.timeStamp;
		swipeVelocityX = 0;
		swipeVelocityY = 0;
		swipeDeltaY = 0;
		swipeStride = (container?.clientWidth ?? window.innerWidth) + SWIPE_GAP;
		activePointerId = event.pointerId;
		activeSwipeSurface = surface;
		swipeAxis = 'pending';
	}

	function handleSwipePointerMove(
		event: PointerEvent,
		surface: 'stage' | 'lightbox',
	) {
		if (
			surface === 'stage' &&
			stageTapCandidate &&
			event.pointerId === tapPointerId &&
			Math.hypot(event.clientX - tapStartX, event.clientY - tapStartY) >=
				SWIPE_LOCK_PX
		) {
			stageTapCandidate = false;
			tapPointerId = null;
		}
		if (event.pointerId !== activePointerId || activeSwipeSurface !== surface) {
			return;
		}
		if (event.pointerType === 'touch' && activeTouchPointers.size > 1) {
			stageTapCandidate = false;
			tapPointerId = null;
			swipeDragging = false;
			if (swipeAxis === 'horizontal') {
				animateSwipeSnapBack();
			} else {
				activeSwipeSurface = null;
			}
			activePointerId = null;
			swipeAxis = 'pending';
			return;
		}

		const dx = event.clientX - swipeStartX;
		const dy = event.clientY - swipeStartY;

		if (swipeAxis === 'pending') {
			if (Math.hypot(dx, dy) < SWIPE_LOCK_PX) return;
			if (Math.abs(dx) > Math.abs(dy)) {
				if (prevHref || nextHref) {
					swipeAxis = 'horizontal';
					swipeDragging = true;
					try {
						(event.currentTarget as HTMLElement).setPointerCapture(
							event.pointerId,
						);
					} catch {
						// Ignore capture failures on detached or cancelled pointers.
					}
				} else {
					activePointerId = null;
					activeSwipeSurface = null;
					return;
				}
			} else if (surface === 'stage' && onSwipeUp && !zoomActual && dy < 0) {
				swipeAxis = 'vertical-up';
				try {
					(event.currentTarget as HTMLElement).setPointerCapture(
						event.pointerId,
					);
				} catch {
					// Ignore capture failures on detached or cancelled pointers.
				}
			} else {
				swipeAxis = 'vertical';
				activePointerId = null;
				activeSwipeSurface = null;
				return;
			}
		}

		if (swipeAxis === 'horizontal') {
			const dt = event.timeStamp - swipeLastTime;
			if (dt > 0) {
				const instVelocity = (event.clientX - swipeLastX) / dt;
				swipeVelocityX = swipeVelocityX * 0.4 + instVelocity * 0.6;
			}
			swipeLastX = event.clientX;
			swipeLastTime = event.timeStamp;

			const atStartEdge = dx > 0 && !prevHref;
			const atEndEdge = dx < 0 && !nextHref;
			swipeOffset = atStartEdge || atEndEdge ? dx * 0.28 : dx;
		} else if (swipeAxis === 'vertical-up') {
			const dt = event.timeStamp - swipeLastTime;
			if (dt > 0) {
				const instVelocityY = (event.clientY - swipeLastY) / dt;
				swipeVelocityY = swipeVelocityY * 0.4 + instVelocityY * 0.6;
			}
			swipeLastY = event.clientY;
			swipeLastTime = event.timeStamp;
			swipeDeltaY = dy;
		}
	}

	function handleSwipePointerEnd(
		event: PointerEvent,
		surface: 'stage' | 'lightbox',
	) {
		if (event.pointerType === 'touch') {
			activeTouchPointers.delete(event.pointerId);
		}
		const wasTapCandidate =
			surface === 'stage' &&
			stageTapCandidate &&
			event.pointerId === tapPointerId;
		if (wasTapCandidate) {
			stageTapCandidate = false;
			tapPointerId = null;
		}
		if (event.pointerId !== activePointerId || activeSwipeSurface !== surface) {
			if (
				wasTapCandidate &&
				event.type === 'pointerup' &&
				swipeAxis === 'pending' &&
				!swipeDragging
			) {
				onTapStage?.();
			}
			return;
		}
		swipeDragging = false;
		try {
			(event.currentTarget as HTMLElement).releasePointerCapture(
				event.pointerId,
			);
		} catch {
			// Ignore when pointer capture was never acquired.
		}
		activePointerId = null;

		if (swipeAxis === 'vertical-up') {
			swipeAxis = 'pending';
			activeSwipeSurface = null;
			if (
				event.type !== 'pointercancel' &&
				(swipeDeltaY < -56 || (swipeVelocityY < -0.45 && swipeDeltaY < -24))
			) {
				onSwipeUp?.();
			}
			return;
		}

		if (swipeAxis !== 'horizontal') {
			activeSwipeSurface = null;
			swipeAxis = 'pending';
			if (wasTapCandidate && event.type === 'pointerup') {
				onTapStage?.();
			}
			return;
		}

		swipeAxis = 'pending';
		suppressClickUntil = performance.now() + 350;

		if (event.type === 'pointercancel') {
			animateSwipeSnapBack();
			return;
		}

		const viewportWidth = Math.max(1, swipeStride - SWIPE_GAP);
		const distanceThreshold = Math.min(96, viewportWidth * 0.18);
		const goPrev =
			Boolean(prevHref && prevId) &&
			(swipeOffset > distanceThreshold ||
				(swipeVelocityX > SWIPE_VELOCITY_THRESHOLD && swipeOffset > 16));
		const goNext =
			Boolean(nextHref && nextId) &&
			(swipeOffset < -distanceThreshold ||
				(swipeVelocityX < -SWIPE_VELOCITY_THRESHOLD && swipeOffset < -16));

		if (goPrev && prevId && prevHref) {
			commitSwipe('prev', prevId, prevHref);
		} else if (goNext && nextId && nextHref) {
			commitSwipe('next', nextId, nextHref);
		} else {
			animateSwipeSnapBack();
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

	$effect(() => {
		const currentId = detail.id;
		untrack(() => {
			if (!frozenSlides) return;
			if (currentId !== frozenSlides.currentId) {
				if (swipeTargetId && currentId !== swipeTargetId) {
					resetSwipeState();
				} else if (swipeSlideDone) {
					tryFinishCommittedSwipe();
				}
			}
		});
	});

	$effect(() => {
		const nextOpen = lightboxOpen;
		untrack(() => {
			if (nextOpen === prevLightboxOpen) return;
			prevLightboxOpen = nextOpen;
			resetSwipeState();
		});
	});

	$effect(() => {
		if (!zoomActual) return;
		untrack(() => {
			if (activeSwipeSurface === 'stage') {
				resetSwipeState();
			}
		});
	});

	$effect(() => {
		return () => {
			clearSwipeTimers();
		};
	});

	$effect(() => {
		if (!lightboxElement) return;
		if (lightboxOpen && !lightboxElement.open) {
			lightboxElement.showModal();
		} else if (!lightboxOpen && lightboxElement.open) {
			lightboxElement.close();
		}
	});

	function isTypingTarget(target: EventTarget | null): boolean {
		if (!(target instanceof HTMLElement)) return false;
		const tag = target.tagName;
		return (
			tag === 'INPUT' ||
			tag === 'TEXTAREA' ||
			tag === 'SELECT' ||
			target.isContentEditable
		);
	}

	function handleWindowKeydown(event: KeyboardEvent) {
		if (disableShortcuts) return;
		if (event.defaultPrevented) return;
		if (isTypingTarget(event.target)) return;
		if (event.metaKey || event.ctrlKey || event.altKey) return;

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

<section class="artwork-stage-card" aria-label="作品ビューア">
	<!-- svelte-ignore a11y_no_static_element_interactions -->
	<div
		bind:this={stageViewportElement}
		bind:clientWidth={stageWidth}
		bind:clientHeight={stageHeight}
		class={[
			'stage-viewport',
			sheetMode && 'stage-viewport-sheet-mode',
			Boolean(onSwipeUp) && !zoomActual && 'stage-viewport-sheet',
			swipeDragging && activeSwipeSurface === 'stage' && 'swipe-dragging',
			zoomActual && 'stage-viewport-zoom',
		]}
		onpointerdown={(event) => handleSwipePointerDown(event, 'stage')}
		onpointermove={(event) => handleSwipePointerMove(event, 'stage')}
		onpointerup={(event) => handleSwipePointerEnd(event, 'stage')}
		onpointercancel={(event) => handleSwipePointerEnd(event, 'stage')}
	>
		{#if zoomActual && !hiddenBySafeMode}
			<img
				bind:this={stageImgElement}
				src={imageSrc}
				alt={detail.original_filename}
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
					activeSwipeSurface === 'stage' &&
						swipeTransitioning &&
						'swipe-track-transitioning',
				]}
				style:transform={activeSwipeSurface === 'stage'
					? `translate3d(${swipeOffset}px, 0, 0)`
					: undefined}
				ontransitionend={handleSwipeTrackTransitionEnd}
			>
				{#if prevSrc}
					<div
						class={[
							'swipe-slide',
							'swipe-slide-prev',
							prevPreviewPages.length > 0 && 'swipe-slide-multipage',
						]}
						aria-hidden="true"
					>
						{#if prevPreviewPages.length > 0}
							<div
								class="swipe-multipage-stack"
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
										class="swipe-multipage-page"
										style:width={hasDims
											? `min(100cqw, calc(100cqh * ${p.width} / ${p.height}))`
											: undefined}
										style:aspect-ratio={hasDims
											? `${p.width} / ${p.height}`
											: undefined}
									>
										{#if pageBlocked}
											{#if pPlaceholder}
												<img
													src={pPlaceholder}
													alt=""
													draggable="false"
													class="swipe-multipage-placeholder"
												>
											{/if}
											<div class="stage-safe-badge">
												<Icon>shield</Icon>
											</div>
										{:else}
											{@const pSrc = imageFileUrl(p.id, activeVariant)}
											{#if pPlaceholder && !libraryEvents.hasLoadedUrl(pSrc)}
												<img
													src={pPlaceholder}
													alt=""
													draggable="false"
													class="swipe-multipage-placeholder"
												>
											{/if}
											<img
												src={pSrc}
												alt=""
												draggable="false"
												class={[
													'swipe-multipage-img',
													hasDims && 'swipe-multipage-img-framed',
												]}
												onload={() => markImageLoaded(pSrc)}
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
								class="stage-image stage-image-fit stage-image-loaded"
								onload={() => markImageLoaded(prevSrc)}
							>
						{/if}
					</div>
				{/if}

				<div class="swipe-slide swipe-slide-current">
					<div
						class="stage-media-frame"
						style:width={activeDims
							? `min(100cqw, calc(100cqh * ${activeDims.width} / ${activeDims.height}))`
							: undefined}
						style:height={activeDims
							? `min(100cqh, calc(100cqw * ${activeDims.height} / ${activeDims.width}))`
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
							{#if placeholderUrl && activeDims && !currentImgPreloaded}
								<img
									src={placeholderUrl}
									alt=""
									aria-hidden="true"
									draggable="false"
									class={[
										'stage-placeholder',
										currentImgLoaded && 'stage-placeholder-hidden',
									]}
								>
							{/if}
							<img
								bind:this={stageImgElement}
								src={imageSrc}
								alt={detail.original_filename}
								draggable="false"
								class={[
									'stage-image',
									activeDims ? 'stage-image-framed' : 'stage-image-fit',
									currentImgPreloaded && 'stage-image-instant',
									currentImgLoaded && 'stage-image-loaded',
								]}
								onload={() => markImageLoaded(imageSrc)}
							>
						{/if}
					</div>
				</div>

				{#if nextSrc}
					<div
						class={[
							'swipe-slide',
							'swipe-slide-next',
							nextPreviewPages.length > 0 && 'swipe-slide-multipage',
						]}
						aria-hidden="true"
					>
						{#if nextPreviewPages.length > 0}
							<div
								class="swipe-multipage-stack"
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
										class="swipe-multipage-page"
										style:width={hasDims
											? `min(100cqw, calc(100cqh * ${p.width} / ${p.height}))`
											: undefined}
										style:aspect-ratio={hasDims
											? `${p.width} / ${p.height}`
											: undefined}
									>
										{#if pageBlocked}
											{#if pPlaceholder}
												<img
													src={pPlaceholder}
													alt=""
													draggable="false"
													class="swipe-multipage-placeholder"
												>
											{/if}
											<div class="stage-safe-badge">
												<Icon>shield</Icon>
											</div>
										{:else}
											{@const pSrc = imageFileUrl(p.id, activeVariant)}
											{#if pPlaceholder && !libraryEvents.hasLoadedUrl(pSrc)}
												<img
													src={pPlaceholder}
													alt=""
													draggable="false"
													class="swipe-multipage-placeholder"
												>
											{/if}
											<img
												src={pSrc}
												alt=""
												draggable="false"
												class={[
													'swipe-multipage-img',
													hasDims && 'swipe-multipage-img-framed',
												]}
												onload={() => markImageLoaded(pSrc)}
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
								class="stage-image stage-image-fit stage-image-loaded"
								onload={() => markImageLoaded(nextSrc)}
							>
						{/if}
					</div>
				{/if}
			</div>
		{/if}

		{#if showOriginal && !immersive}
			<span class="variant-pill">オリジナル</span>
		{/if}
	</div>

	{#if showNavButtons && !immersive && (prevHref || nextHref)}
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
	{/if}
</section>

<dialog
	bind:this={lightboxElement}
	class="artwork-lightbox"
	aria-label={`${detail.original_filename} 全画面表示`}
	onclose={() => {
		lightboxOpen = false;
	}}
	onclick={(event) => {
		if (performance.now() < suppressClickUntil) return;
		if (
			event.target === lightboxElement ||
			event.target === lightboxBodyElement ||
			event.target === lightboxTrackElement ||
			event.target === lightboxCurrentSlideElement
		) {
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
		<span class="lightbox-title">{detail.original_filename}</span>
		<div class="lightbox-actions">
			{#if showNavButtons}
				<div class="lightbox-header-nav">
					<IconButton
						href={prevHref}
						disabled={!prevHref}
						aria-label="前の作品"
						title="前の作品 (←)"
						onclick={(event) => handleNeighborLinkClick(event, prevHref)}
					>
						<Icon>arrow_back</Icon>
					</IconButton>
					<IconButton
						href={nextHref}
						disabled={!nextHref}
						aria-label="次の作品"
						title="次の作品 (→)"
						onclick={(event) => handleNeighborLinkClick(event, nextHref)}
					>
						<Icon>arrow_forward</Icon>
					</IconButton>
				</div>
			{/if}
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

	{#if showNavButtons && (prevHref || nextHref)}
		<div class="lightbox-nav-slot lightbox-nav-prev">
			<IconButton
				variant="tonal"
				size="m"
				class="lightbox-nav-btn"
				href={prevHref}
				disabled={!prevHref}
				title="前の作品 (←)"
				aria-label="前の作品"
				onclick={(event) => handleNeighborLinkClick(event, prevHref)}
			>
				<Icon>chevron_left</Icon>
			</IconButton>
		</div>

		<div class="lightbox-nav-slot lightbox-nav-next">
			<IconButton
				variant="tonal"
				size="m"
				class="lightbox-nav-btn"
				href={nextHref}
				disabled={!nextHref}
				title="次の作品 (→)"
				aria-label="次の作品"
				onclick={(event) => handleNeighborLinkClick(event, nextHref)}
			>
				<Icon>chevron_right</Icon>
			</IconButton>
		</div>
	{/if}

	<!-- svelte-ignore a11y_no_static_element_interactions -->
	<div
		bind:this={lightboxBodyElement}
		class={[
			'lightbox-body',
			swipeDragging && activeSwipeSurface === 'lightbox' && 'swipe-dragging',
		]}
		onpointerdown={(event) => handleSwipePointerDown(event, 'lightbox')}
		onpointermove={(event) => handleSwipePointerMove(event, 'lightbox')}
		onpointerup={(event) => handleSwipePointerEnd(event, 'lightbox')}
		onpointercancel={(event) => handleSwipePointerEnd(event, 'lightbox')}
	>
		<div
			bind:this={lightboxTrackElement}
			class={[
				'swipe-track',
				'lightbox-swipe-track',
				activeSwipeSurface === 'lightbox' &&
					swipeTransitioning &&
					'swipe-track-transitioning',
			]}
			style:transform={activeSwipeSurface === 'lightbox'
				? `translate3d(${swipeOffset}px, 0, 0)`
				: undefined}
			ontransitionend={handleSwipeTrackTransitionEnd}
		>
			{#if prevSrc}
				<div
					class="swipe-slide swipe-slide-prev lightbox-slide"
					aria-hidden="true"
				>
					<img
						src={prevSrc}
						alt=""
						draggable="false"
						class="lightbox-image"
						onload={() => markImageLoaded(prevSrc)}
					>
				</div>
			{/if}

			<div
				bind:this={lightboxCurrentSlideElement}
				class="swipe-slide swipe-slide-current lightbox-slide"
			>
				<div
					class="stage-media-frame"
					style:width={activeDims
						? `min(100cqw, calc(100cqh * ${activeDims.width} / ${activeDims.height}))`
						: undefined}
					style:height={activeDims
						? `min(100cqh, calc(100cqw * ${activeDims.height} / ${activeDims.width}))`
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
						{#if placeholderUrl && activeDims}
							<img
								src={placeholderUrl}
								alt=""
								aria-hidden="true"
								draggable="false"
								class={[
									'stage-placeholder',
									currentImgLoaded && 'stage-placeholder-hidden',
								]}
							>
						{/if}
						<img
							src={imageSrc}
							alt={detail.original_filename}
							draggable="false"
							class={['lightbox-image', activeDims && 'lightbox-image-framed']}
							onload={() => markImageLoaded(imageSrc)}
						>
					{/if}
				</div>
			</div>

			{#if nextSrc}
				<div
					class="swipe-slide swipe-slide-next lightbox-slide"
					aria-hidden="true"
				>
					<img
						src={nextSrc}
						alt=""
						draggable="false"
						class="lightbox-image"
						onload={() => markImageLoaded(nextSrc)}
					>
				</div>
			{/if}
		</div>
	</div>
</dialog>

<style>
	.artwork-stage-card {
		position: relative;
		display: flex;
		flex-direction: column;
		background-color: transparent;
	}

	.stage-viewport {
		--_swipe-gap: 1rem;
		position: relative;
		display: flex;
		align-items: center;
		justify-content: center;
		width: 100%;
		height: calc(100dvh - 4rem);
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
		height: 100dvh;
	}

	.stage-viewport-sheet {
		touch-action: none;
	}

	.stage-viewport-zoom {
		display: block;
		padding: 0;
		overflow: auto;
		text-align: center;
		touch-action: auto;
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

	.lightbox-swipe-track {
		height: 100%;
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
		container-type: size;
		display: flex;
		align-items: center;
		justify-content: center;
	}

	.swipe-slide-prev {
		position: absolute;
		inset: 0;
		transform: translateX(calc(-100% - var(--_swipe-gap, 1rem)));
	}

	.swipe-slide-next {
		position: absolute;
		inset: 0;
		transform: translateX(calc(100% + var(--_swipe-gap, 1rem)));
	}

	.swipe-slide-multipage {
		align-items: flex-start;
		overflow: hidden;
	}

	.swipe-multipage-stack {
		display: flex;
		flex-direction: column;
		align-items: center;
		gap: 0.25rem;
		width: 100%;
	}

	.swipe-multipage-page {
		position: relative;
		max-width: 100%;
		overflow: hidden;
		background-color: var(--np-color-surface-container-low);
	}

	.swipe-multipage-placeholder {
		position: absolute;
		inset: 0;
		z-index: 0;
		display: block;
		width: 100%;
		height: 100%;
		object-fit: cover;
		pointer-events: none;
	}

	.swipe-multipage-img {
		position: relative;
		z-index: 1;
		display: block;
		width: 100%;
		max-height: 100cqh;
		height: auto;
		object-fit: contain;
	}

	.swipe-multipage-img-framed {
		height: 100%;
	}

	.lightbox-slide {
		height: 100%;
	}

	.stage-nav-slot,
	.lightbox-nav-slot {
		display: none;
	}

	.lightbox-header-nav {
		display: flex;
		align-items: center;
		gap: 0.25rem;
	}

	@media (width >= 600px) {
		.stage-nav-slot {
			position: absolute;
			inset-block-start: 50%;
			transform: translateY(-50%);
			z-index: 4;
			display: flex;
			align-items: center;
			justify-content: center;
		}

		.stage-nav-prev {
			inset-inline-start: 1rem;
		}

		.stage-nav-next {
			inset-inline-end: 1rem;
		}

		.stage-nav-slot :global(.stage-nav-btn) {
			--np-tonal-icon-button-container-color: color-mix(
				in srgb,
				var(--np-color-surface-container-high) 82%,
				transparent
			);
			--np-tonal-icon-button-icon-color: var(--np-color-on-surface);
			backdrop-filter: blur(10px);
			box-shadow: var(--np-elevation-2);
		}

		.stage-nav-slot :global(.stage-nav-btn.disabled) {
			opacity: 0.32;
			box-shadow: none;
			backdrop-filter: none;
		}

		.lightbox-header-nav {
			display: none;
		}

		.lightbox-nav-slot {
			position: absolute;
			inset-block-start: 50%;
			transform: translateY(-50%);
			z-index: 3;
			display: flex;
			align-items: center;
			justify-content: center;
			pointer-events: auto;
		}

		.lightbox-nav-prev {
			inset-inline-start: 1rem;
		}

		.lightbox-nav-next {
			inset-inline-end: 1rem;
		}

		.lightbox-nav-slot :global(.lightbox-nav-btn) {
			--np-tonal-icon-button-container-color: rgba(28, 32, 35, 0.72);
			--np-tonal-icon-button-icon-color: #f7fafe;
			backdrop-filter: blur(10px);
			box-shadow: var(--np-elevation-2);
		}

		.lightbox-nav-slot :global(.lightbox-nav-btn.disabled) {
			opacity: 0.28;
			box-shadow: none;
			backdrop-filter: none;
		}
	}

	.stage-media-frame {
		position: relative;
		display: flex;
		align-items: center;
		justify-content: center;
		width: 100%;
		height: 100%;
		max-width: 100%;
		max-height: 100%;
		overflow: hidden;
		pointer-events: none;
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
		transition: opacity var(--tan-image-reveal-transition);
		transition-delay: var(--tan-placeholder-fade-delay);
	}

	.stage-placeholder-hidden {
		opacity: 0;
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

	.artwork-lightbox {
		position: fixed;
		inset: 0;
		width: 100%;
		height: 100%;
		max-width: none;
		max-height: none;
		margin: 0;
		padding: 0;
		border: none;
		overflow: hidden;
		background-color: rgba(11, 15, 18, 0.96);
		color: #f7fafe;
		display: none;
	}

	.artwork-lightbox[open] {
		display: block;
	}

	.artwork-lightbox::backdrop {
		background-color: rgba(0, 0, 0, 0.9);
	}

	.lightbox-header {
		position: absolute;
		inset-block-start: 0;
		inset-inline: 0;
		z-index: 2;
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: 1rem;
		padding: max(0.5rem, env(safe-area-inset-top)) 1rem 0.5rem;
		background-color: transparent;
		pointer-events: none;
		--np-icon-button-icon-color: #f7fafe;
	}

	.lightbox-title {
		font-size: 0.9375rem;
		font-weight: 500;
		color: #f7fafe;
		white-space: nowrap;
		overflow: hidden;
		text-overflow: ellipsis;
		text-shadow: 0 1px 3px rgba(0, 0, 0, 0.75);
	}

	.lightbox-actions {
		display: flex;
		align-items: center;
		gap: 0.25rem;
		flex: none;
		pointer-events: auto;
		filter: drop-shadow(0 1px 2px rgba(0, 0, 0, 0.7));
	}

	.lightbox-body {
		--_swipe-gap: 1rem;
		position: relative;
		width: 100%;
		height: 100%;
		padding: 0;
		margin: 0;
		display: flex;
		align-items: center;
		justify-content: center;
		overflow: hidden;
		touch-action: pan-y pinch-zoom;
		user-select: none;
	}

	.swipe-dragging {
		cursor: grabbing;
	}

	.lightbox-image {
		position: relative;
		z-index: 1;
		display: block;
		height: 100%;
		width: auto;
		max-width: 100%;
		max-height: 100%;
		object-fit: contain;
		pointer-events: auto;
		user-select: none;
	}

	.lightbox-image-framed {
		width: 100%;
		height: 100%;
	}
</style>
