<script lang="ts">
	import { IconButton } from 'noph-ui';
	import { Icon } from 'noph-ui/icons';
	import { tick, untrack } from 'svelte';
	import type { PostPageResponse } from '#lib/api/generated/model/index.ts';
	import { imageFileUrl } from '#lib/api/media-url.ts';
	import { thumbHashToDataUrl } from '#lib/imaging/thumbhash.ts';
	import {
		isPlainLeftClick,
		libraryEvents,
	} from '#lib/library/events.svelte.ts';
	import { goto } from '$app/navigation';

	const SWIPE_LOCK_PX = 10;
	const SWIPE_VELOCITY_THRESHOLD = 0.45;

	let {
		pages,
		initialPageId,
		activePageId,
		activeTitle = '',
		prevHref,
		nextHref,
		sheetMode = false,
		immersive = false,
		showNavButtons = true,
		skipInitialScroll = false,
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
		prevHref?: string;
		nextHref?: string;
		sheetMode?: boolean;
		immersive?: boolean;
		showNavButtons?: boolean;
		skipInitialScroll?: boolean;
		onTapStage?: () => void;
		onNavigate?: (href: string) => void;
		onActivePageChange?: (pageId: string) => void;
		showOriginal?: boolean;
		zoomActual?: boolean;
		lightboxOpen?: boolean;
	} = $props();

	let streamElement = $state<HTMLElement | undefined>(undefined);
	let lightboxElement = $state<HTMLDialogElement | undefined>(undefined);
	let loadedUrls = $state<Record<string, boolean>>({});
	let failedUrls = $state<Record<string, boolean>>({});

	let swipeOffset = $state(0);
	let swipeDragging = $state(false);
	let swipeTransitioning = $state(false);

	let activePointerId: number | null = null;
	const activeTouchPointers = new Set<number>();
	let swipeAxis: 'pending' | 'horizontal' | 'vertical' = 'pending';
	let swipeStartX = 0;
	let swipeStartY = 0;
	let swipeLastX = 0;
	let swipeLastTime = 0;
	let swipeVelocityX = 0;
	let tapCandidate = false;
	let tapPointerId: number | null = null;
	let tapStartX = 0;
	let tapStartY = 0;

	let variant = $derived<'preview' | 'original'>(
		showOriginal ? 'original' : 'preview',
	);
	let activePage = $derived(
		pages.find((p) => p.id === activePageId) ?? pages[0],
	);
	let lightboxSrc = $derived(
		activePage ? imageFileUrl(activePage.id, variant) : '',
	);

	let lastScrolledKey = '';

	// Scroll to the initially opened page when entering a post from a non-first page.
	$effect(() => {
		const targetId = initialPageId;
		const postKey = `${pages[0]?.id ?? ''}:${pages.length}:${targetId}`;
		if (postKey === lastScrolledKey) return;
		lastScrolledKey = postKey;

		if (skipInitialScroll || !targetId || pages[0]?.id === targetId) return;
		void (async () => {
			await tick();
			if (typeof document === 'undefined') return;
			const el = document.getElementById(`post-page-${targetId}`);
			if (el) {
				el.scrollIntoView({ behavior: 'instant', block: 'start' });
			}
		})();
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

		scheduleEvaluate();
		window.addEventListener('scroll', scheduleEvaluate, { passive: true });
		window.addEventListener('resize', scheduleEvaluate, { passive: true });
		return () => {
			if (rafId !== null) cancelAnimationFrame(rafId);
			window.removeEventListener('scroll', scheduleEvaluate);
			window.removeEventListener('resize', scheduleEvaluate);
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
			if (Math.abs(dx) > Math.abs(dy) * 1.25) {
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

			if (wasHorizontal && event.type === 'pointerup') {
				const width = streamElement?.clientWidth || window.innerWidth || 360;
				const threshold = Math.min(120, width * 0.24);
				if ((dx > threshold || vx > SWIPE_VELOCITY_THRESHOLD) && prevHref) {
					swipeOffset = 0;
					navigateNeighbor(prevHref);
					return;
				}
				if ((dx < -threshold || vx < -SWIPE_VELOCITY_THRESHOLD) && nextHref) {
					swipeOffset = 0;
					navigateNeighbor(nextHref);
					return;
				}
			}

			swipeTransitioning = true;
			swipeOffset = 0;
			return;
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
	<div
		class={[
			'post-stage-track',
			swipeTransitioning && 'post-stage-track-transitioning',
		]}
		style:transform={swipeOffset !== 0
			? `translate3d(${swipeOffset}px, 0, 0)`
			: undefined}
		ontransitionend={() => {
			swipeTransitioning = false;
		}}
	>
		{#each pages as page, idx (page.id)}
			{@const src = imageFileUrl(page.id, variant)}
			{@const placeholderUrl = thumbHashToDataUrl(page.thumbhash)}
			{@const isLoaded = loadedUrls[src] || libraryEvents.hasLoadedUrl(src)}
			{@const isFailed = Boolean(failedUrls[src])}
			{@const hasDims = Boolean(
				page.width && page.height && page.width > 0 && page.height > 0,
			)}
			<figure
				id={`post-page-${page.id}`}
				data-post-page-id={page.id}
				class={['post-stage-figure', zoomActual && 'post-stage-figure-actual']}
			>
				<div
					class="post-stage-media"
					style:width={hasDims
						? zoomActual
							? `${page.width}px`
							: `min(100%, calc(var(--page-max-h) * ${page.width} / ${page.height}), ${page.width}px)`
						: undefined}
					style:aspect-ratio={hasDims
						? `${page.width} / ${page.height}`
						: undefined}
				>
					{#if !isFailed}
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
						{#if !isLoaded}
							<div
								class={[
									'post-stage-skeleton',
									placeholderUrl && 'post-stage-skeleton-over-thumb',
								]}
								aria-hidden="true"
							></div>
						{/if}
						<img
							{src}
							alt={`${idx + 1} ページ目`}
							loading={idx <= 1 || page.id === initialPageId ? 'eager' : 'lazy'}
							decoding="async"
							draggable="false"
							class={[
								'post-stage-img',
								zoomActual && 'post-stage-img-actual',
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
	{#if lightboxSrc}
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
		padding-bottom: calc(5.5rem + env(safe-area-inset-bottom));
	}

	.post-stage-dragging {
		cursor: grabbing;
	}

	.post-stage-track {
		display: flex;
		flex-direction: column;
		align-items: center;
		gap: 0;
		width: 100%;
		will-change: transform;
	}

	@media (prefers-reduced-motion: no-preference) {
		.post-stage-track-transitioning {
			transition: transform 220ms cubic-bezier(0.22, 1, 0.36, 1);
		}
	}

	.post-stage-figure {
		margin: 0;
		width: 100%;
		min-height: var(--page-max-h);
		display: flex;
		align-items: center;
		justify-content: center;
		scroll-margin-top: 4rem;
	}

	.post-stage-figure-actual {
		min-height: 0;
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
		transition: opacity var(--np-motion-expressive-default-effects);
		transition-delay: 120ms;
	}

	.post-stage-placeholder-hidden {
		opacity: 0;
	}

	.post-stage-skeleton {
		position: absolute;
		inset: 0;
		z-index: 1;
		pointer-events: none;
		background: linear-gradient(
			110deg,
			var(--np-color-surface-container-low) 25%,
			var(--np-color-surface-container-high) 45%,
			var(--np-color-surface-container-low) 65%
		);
		background-size: 220% 100%;
	}

	.post-stage-skeleton-over-thumb {
		background: linear-gradient(
			110deg,
			transparent 25%,
			rgba(255, 255, 255, 0.18) 45%,
			transparent 65%
		);
		background-size: 220% 100%;
	}

	@media (prefers-reduced-motion: no-preference) {
		.post-stage-skeleton {
			animation: post-stage-shimmer 1.4s ease-in-out infinite;
		}
	}

	@keyframes post-stage-shimmer {
		0% {
			background-position: 100% 0;
		}
		100% {
			background-position: -100% 0;
		}
	}

	.post-stage-img {
		position: relative;
		z-index: 2;
		display: block;
		width: 100%;
		max-height: var(--page-max-h);
		height: auto;
		object-fit: contain;
		opacity: 0;
		transition: opacity var(--np-motion-expressive-default-effects);
	}

	.post-stage-img-actual {
		max-height: none;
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
