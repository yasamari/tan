<script lang="ts">
	import { IconButton } from 'noph-ui';
	import { Icon } from 'noph-ui/icons';
	import { untrack } from 'svelte';
	import { SvelteSet } from 'svelte/reactivity';
	import { imageFileUrl } from '#lib/api/media-url.ts';
	import StageNavButtons from '#lib/components/artwork/StageNavButtons.svelte';
	import { HorizontalSwipeController } from '#lib/components/artwork/swipe-controller.svelte.ts';
	import { libraryEvents } from '#lib/library/events.svelte.ts';
	import { goto } from '$app/navigation';

	interface LightboxSlideDims {
		width: number;
		height: number;
	}

	interface LightboxSwipeSnapshot {
		currentId: string;
		prevId?: string;
		nextId?: string;
		prevPlaceholderUrl?: string | null;
		nextPlaceholderUrl?: string | null;
		prevDims?: LightboxSlideDims;
		nextDims?: LightboxSlideDims;
		prevHiddenBySafeMode?: boolean;
		nextHiddenBySafeMode?: boolean;
	}

	let {
		open = $bindable(false),
		showOriginal = $bindable(false),
		imageId,
		title,
		pageCounter,
		placeholderUrl,
		activeDims,
		hiddenBySafeMode = false,
		currentImgLoaded = false,
		isFavorite = false,
		favoriteBusy = false,
		prevId,
		nextId,
		prevHref,
		nextHref,
		prevPlaceholderUrl,
		nextPlaceholderUrl,
		prevDims,
		nextDims,
		prevHiddenBySafeMode = false,
		nextHiddenBySafeMode = false,
		showNavButtons = true,
		enableSwipe = false,
		onNavigate,
		onImageLoad,
		onToggleFavorite,
	}: {
		open?: boolean;
		showOriginal?: boolean;
		imageId: string;
		title: string;
		pageCounter?: string;
		placeholderUrl?: string | null;
		activeDims?: LightboxSlideDims;
		hiddenBySafeMode?: boolean;
		currentImgLoaded?: boolean;
		isFavorite?: boolean;
		favoriteBusy?: boolean;
		prevId?: string;
		nextId?: string;
		prevHref?: string;
		nextHref?: string;
		prevPlaceholderUrl?: string | null;
		nextPlaceholderUrl?: string | null;
		prevDims?: LightboxSlideDims;
		nextDims?: LightboxSlideDims;
		prevHiddenBySafeMode?: boolean;
		nextHiddenBySafeMode?: boolean;
		showNavButtons?: boolean;
		enableSwipe?: boolean;
		onNavigate?: (href: string) => void;
		onImageLoad?: (url: string) => void;
		onToggleFavorite?: () => void;
	} = $props();

	const loadedUrls = new SvelteSet<string>();

	let dialogElement = $state<HTMLDialogElement | undefined>(undefined);
	let bodyElement = $state<HTMLDivElement | undefined>(undefined);
	let trackElement = $state<HTMLDivElement | undefined>(undefined);
	let currentSlideElement = $state<HTMLDivElement | undefined>(undefined);
	let lightboxImgElement = $state<HTMLImageElement | undefined>(undefined);
	let chromeHidden = $state(false);
	let prevOpen = untrack(() => open);

	function navigateTo(href: string) {
		if (onNavigate) {
			onNavigate(href);
			return;
		}
		void goto(href, { replace: true });
	}

	const swipe = new HorizontalSwipeController<LightboxSwipeSnapshot>({
		canSwipe: () => enableSwipe,
		getPrev: () => ({ id: prevId, href: prevHref }),
		getNext: () => ({ id: nextId, href: nextHref }),
		getViewportWidth: () =>
			bodyElement?.clientWidth ||
			(typeof window !== 'undefined' ? window.innerWidth : 360),
		createSnapshot: () => ({
			currentId: imageId,
			prevId,
			nextId,
			prevPlaceholderUrl,
			nextPlaceholderUrl,
			prevDims,
			nextDims,
			prevHiddenBySafeMode,
			nextHiddenBySafeMode,
		}),
		onNavigate: navigateTo,
		onTap: (event) => {
			if (event.pointerType === 'touch') {
				chromeHidden = !chromeHidden;
				return;
			}
			const target = event.target as Element | null;
			if (target?.closest('.lightbox-image')) {
				chromeHidden = !chromeHidden;
			}
		},
		ignoreSelector: 'button, a, .lightbox-header, .lightbox-nav-slot',
	});

	let activeVariant = $derived<'preview' | 'original'>(
		showOriginal ? 'original' : 'preview',
	);
	let displayPrevId = $derived(swipe.frozen ? swipe.frozen.prevId : prevId);
	let displayCurrentId = $derived(
		swipe.frozen ? swipe.frozen.currentId : imageId,
	);
	let displayNextId = $derived(swipe.frozen ? swipe.frozen.nextId : nextId);
	let displayPrevPlaceholderUrl = $derived(
		swipe.frozen ? swipe.frozen.prevPlaceholderUrl : prevPlaceholderUrl,
	);
	let displayNextPlaceholderUrl = $derived(
		swipe.frozen ? swipe.frozen.nextPlaceholderUrl : nextPlaceholderUrl,
	);
	let displayPrevDims = $derived(
		swipe.frozen ? swipe.frozen.prevDims : prevDims,
	);
	let displayNextDims = $derived(
		swipe.frozen ? swipe.frozen.nextDims : nextDims,
	);
	let displayPrevHiddenBySafeMode = $derived(
		swipe.frozen
			? Boolean(swipe.frozen.prevHiddenBySafeMode)
			: prevHiddenBySafeMode,
	);
	let displayNextHiddenBySafeMode = $derived(
		swipe.frozen
			? Boolean(swipe.frozen.nextHiddenBySafeMode)
			: nextHiddenBySafeMode,
	);

	function resolveCachedFallback(id: string | undefined): string | undefined {
		if (!id) return undefined;
		if (showOriginal) {
			const previewSrc = imageFileUrl(id, 'preview');
			if (libraryEvents.hasLoadedUrl(previewSrc)) {
				return previewSrc;
			}
		}
		const thumbSrc = imageFileUrl(id, 'thumbnail');
		if (libraryEvents.hasLoadedUrl(thumbSrc)) {
			return thumbSrc;
		}
		return undefined;
	}

	let prevSrc = $derived(
		enableSwipe && displayPrevId && !displayPrevHiddenBySafeMode
			? imageFileUrl(displayPrevId, activeVariant)
			: undefined,
	);
	let prevImgPreloaded = $derived(libraryEvents.hasLoadedUrl(prevSrc));
	let prevImgLoaded = $derived(
		Boolean(prevSrc && (prevImgPreloaded || loadedUrls.has(prevSrc))),
	);
	let prevCachedFallbackSrc = $derived(resolveCachedFallback(displayPrevId));
	let imageSrc = $derived(
		displayCurrentId ? imageFileUrl(displayCurrentId, activeVariant) : '',
	);
	let currentImgPreloaded = $derived(libraryEvents.hasLoadedUrl(imageSrc));
	let lightboxImgLoaded = $derived(
		currentImgPreloaded ||
			(displayCurrentId === imageId && currentImgLoaded) ||
			loadedUrls.has(imageSrc),
	);
	let cachedFallbackSrc = $derived(resolveCachedFallback(displayCurrentId));
	let nextSrc = $derived(
		enableSwipe && displayNextId && !displayNextHiddenBySafeMode
			? imageFileUrl(displayNextId, activeVariant)
			: undefined,
	);
	let nextImgPreloaded = $derived(libraryEvents.hasLoadedUrl(nextSrc));
	let nextImgLoaded = $derived(
		Boolean(nextSrc && (nextImgPreloaded || loadedUrls.has(nextSrc))),
	);
	let nextCachedFallbackSrc = $derived(resolveCachedFallback(displayNextId));

	function handleImageLoad(url: string) {
		loadedUrls.add(url);
		libraryEvents.markUrlLoaded(url);
		onImageLoad?.(url);
	}

	function syncCachedNeighbor(node: HTMLImageElement, src: string) {
		const check = (currentSrc: string) => {
			if (currentSrc && node.complete && node.naturalWidth > 0) {
				handleImageLoad(currentSrc);
			}
		};
		check(src);
		return {
			update(next: string) {
				check(next);
			},
		};
	}

	$effect(() => {
		const src = imageSrc;
		untrack(() => {
			if (
				src &&
				lightboxImgElement?.complete &&
				lightboxImgElement.naturalWidth > 0
			) {
				handleImageLoad(src);
			}
		});
	});

	$effect.pre(() => {
		const currentId = imageId;
		untrack(() => {
			swipe.notifyCurrentIdChanged(currentId);
		});
	});

	$effect(() => {
		const nextOpen = open;
		untrack(() => {
			if (nextOpen === prevOpen) return;
			prevOpen = nextOpen;
			chromeHidden = false;
			swipe.reset();
		});
	});

	$effect(() => {
		if (!dialogElement) return;
		if (open && !dialogElement.open) {
			dialogElement.showModal();
		} else if (!open && dialogElement.open) {
			dialogElement.close();
		}
	});

	$effect(() => {
		return () => {
			swipe.clearTimers();
		};
	});
</script>

<dialog
	bind:this={dialogElement}
	class="artwork-lightbox"
	aria-label={`${title || '作品'} 全画面表示`}
	onclose={() => {
		open = false;
	}}
	onclick={(event) => {
		if (swipe.isClickSuppressed) return;
		if (
			event.target === dialogElement ||
			event.target === bodyElement ||
			event.target === trackElement ||
			event.target === currentSlideElement
		) {
			if (
				typeof window !== 'undefined' &&
				window.matchMedia('(hover: none) and (pointer: coarse)').matches
			) {
				return;
			}
			open = false;
		}
	}}
	onkeydown={(event) => {
		if (event.key === 'Escape') {
			open = false;
			return;
		}
		if (event.metaKey || event.ctrlKey || event.altKey) return;
		if (event.key === 'ArrowLeft' && prevHref) {
			event.preventDefault();
			event.stopPropagation();
			navigateTo(prevHref);
			return;
		}
		if (event.key === 'ArrowRight' && nextHref) {
			event.preventDefault();
			event.stopPropagation();
			navigateTo(nextHref);
		}
	}}
>
	<div
		class={['lightbox-header', chromeHidden && 'lightbox-chrome-hidden']}
		inert={chromeHidden}
		aria-hidden={chromeHidden ? 'true' : undefined}
	>
		<div class="lightbox-leading">
			<IconButton
				type="button"
				aria-label="プレビューに戻る"
				title="戻る (Esc)"
				onclick={() => {
					open = false;
				}}
			>
				<Icon>arrow_back</Icon>
			</IconButton>
			<div class="lightbox-heading">
				{#if pageCounter}
					<span class="lightbox-counter">{pageCounter}</span>
				{/if}
				<span class="lightbox-title">{title}</span>
			</div>
		</div>
		<div class="lightbox-actions">
			{#if onToggleFavorite}
				<IconButton
					type="button"
					class={isFavorite ? 'lightbox-fav-active' : undefined}
					disabled={favoriteBusy}
					aria-pressed={isFavorite}
					aria-label={isFavorite ? 'お気に入りを解除' : 'お気に入りに追加'}
					title={isFavorite ? 'お気に入りを解除 (L)' : 'お気に入りに追加 (L)'}
					onclick={() => onToggleFavorite?.()}
				>
					<Icon>favorite</Icon>
				</IconButton>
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
					open = false;
				}}
			>
				<Icon>close</Icon>
			</IconButton>
		</div>
	</div>

	{#if showNavButtons && !chromeHidden}
		<StageNavButtons {prevHref} {nextHref} variant="lightbox" {onNavigate} />
	{/if}

	<!-- svelte-ignore a11y_no_static_element_interactions -->
	<div
		bind:this={bodyElement}
		class={['lightbox-body', swipe.dragging && 'swipe-dragging']}
		onpointerdown={(event) => swipe.onPointerDown(event)}
		onpointermove={(event) => swipe.onPointerMove(event)}
		onpointerup={(event) => swipe.onPointerEnd(event)}
		onpointercancel={(event) => swipe.onPointerEnd(event)}
	>
		<div
			bind:this={trackElement}
			class={[
				'swipe-track',
				swipe.transitioning && 'swipe-track-transitioning',
			]}
			style:transform={`translate3d(${swipe.offset}px, 0, 0)`}
			ontransitionend={(event) => swipe.onTransitionEnd(event)}
		>
			{#if enableSwipe && displayPrevId}
				<div
					class="swipe-slide swipe-slide-prev lightbox-slide"
					aria-hidden="true"
				>
					<div
						class={[
							'stage-media-frame',
							!displayPrevDims && 'stage-media-frame-unframed',
						]}
						style:width={displayPrevDims
							? `min(100%, calc(var(--stage-h) * ${displayPrevDims.width} / ${displayPrevDims.height}))`
							: undefined}
						style:aspect-ratio={displayPrevDims
							? `${displayPrevDims.width} / ${displayPrevDims.height}`
							: undefined}
					>
						{#if displayPrevHiddenBySafeMode}
							{#if displayPrevPlaceholderUrl}
								<img
									src={displayPrevPlaceholderUrl}
									alt=""
									decoding="sync"
									draggable="false"
									class="stage-placeholder"
								>
							{/if}
							<div class="stage-safe-badge">
								<Icon>shield</Icon>
								<span>セーフモードで非表示</span>
							</div>
						{:else if prevSrc}
							{#key displayPrevId}
								{#if displayPrevDims && !prevImgPreloaded}
									{#if displayPrevPlaceholderUrl}
										<img
											src={displayPrevPlaceholderUrl}
											alt=""
											decoding="sync"
											draggable="false"
											class={[
												'stage-placeholder',
												prevImgLoaded && 'stage-placeholder-hidden',
											]}
										>
									{/if}
									{#if prevCachedFallbackSrc}
										<img
											src={prevCachedFallbackSrc}
											alt=""
											decoding="sync"
											draggable="false"
											class={[
												'stage-placeholder',
												'stage-placeholder-fallback',
												prevImgLoaded && 'stage-placeholder-hidden',
											]}
										>
									{/if}
								{/if}
								<img
									use:syncCachedNeighbor={prevSrc}
									src={prevSrc}
									alt=""
									decoding={prevImgPreloaded ? 'sync' : 'async'}
									draggable="false"
									class={[
										'lightbox-image',
										displayPrevDims && 'lightbox-image-framed',
										prevImgPreloaded && 'lightbox-image-instant',
										prevImgLoaded && 'lightbox-image-loaded',
									]}
									onload={() => handleImageLoad(prevSrc)}
								>
							{/key}
						{/if}
					</div>
				</div>
			{/if}

			<div
				bind:this={currentSlideElement}
				class="swipe-slide swipe-slide-current lightbox-slide"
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
					{:else if imageSrc}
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
											lightboxImgLoaded && 'stage-placeholder-hidden',
										]}
									>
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
											lightboxImgLoaded && 'stage-placeholder-hidden',
										]}
									>
								{/if}
							{/if}
							<img
								bind:this={lightboxImgElement}
								src={imageSrc}
								alt={title}
								decoding={currentImgPreloaded ? 'sync' : 'async'}
								draggable="false"
								class={[
									'lightbox-image',
									activeDims && 'lightbox-image-framed',
									currentImgPreloaded && 'lightbox-image-instant',
									lightboxImgLoaded && 'lightbox-image-loaded',
								]}
								onload={() => handleImageLoad(imageSrc)}
							>
						{/key}
					{/if}
				</div>
			</div>

			{#if enableSwipe && displayNextId}
				<div
					class="swipe-slide swipe-slide-next lightbox-slide"
					aria-hidden="true"
				>
					<div
						class={[
							'stage-media-frame',
							!displayNextDims && 'stage-media-frame-unframed',
						]}
						style:width={displayNextDims
							? `min(100%, calc(var(--stage-h) * ${displayNextDims.width} / ${displayNextDims.height}))`
							: undefined}
						style:aspect-ratio={displayNextDims
							? `${displayNextDims.width} / ${displayNextDims.height}`
							: undefined}
					>
						{#if displayNextHiddenBySafeMode}
							{#if displayNextPlaceholderUrl}
								<img
									src={displayNextPlaceholderUrl}
									alt=""
									decoding="sync"
									draggable="false"
									class="stage-placeholder"
								>
							{/if}
							<div class="stage-safe-badge">
								<Icon>shield</Icon>
								<span>セーフモードで非表示</span>
							</div>
						{:else if nextSrc}
							{#key displayNextId}
								{#if displayNextDims && !nextImgPreloaded}
									{#if displayNextPlaceholderUrl}
										<img
											src={displayNextPlaceholderUrl}
											alt=""
											decoding="sync"
											draggable="false"
											class={[
												'stage-placeholder',
												nextImgLoaded && 'stage-placeholder-hidden',
											]}
										>
									{/if}
									{#if nextCachedFallbackSrc}
										<img
											src={nextCachedFallbackSrc}
											alt=""
											decoding="sync"
											draggable="false"
											class={[
												'stage-placeholder',
												'stage-placeholder-fallback',
												nextImgLoaded && 'stage-placeholder-hidden',
											]}
										>
									{/if}
								{/if}
								<img
									use:syncCachedNeighbor={nextSrc}
									src={nextSrc}
									alt=""
									decoding={nextImgPreloaded ? 'sync' : 'async'}
									draggable="false"
									class={[
										'lightbox-image',
										displayNextDims && 'lightbox-image-framed',
										nextImgPreloaded && 'lightbox-image-instant',
										nextImgLoaded && 'lightbox-image-loaded',
									]}
									onload={() => handleImageLoad(nextSrc)}
								>
							{/key}
						{/if}
					</div>
				</div>
			{/if}
		</div>
	</div>
</dialog>

<style>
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

	@media (prefers-reduced-motion: no-preference) {
		.artwork-lightbox[open] {
			animation: lightbox-enter 160ms cubic-bezier(0.22, 1, 0.36, 1);
		}
	}

	@keyframes lightbox-enter {
		from {
			opacity: 0;
		}
		to {
			opacity: 1;
		}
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
		gap: 0.75rem;
		padding: max(0.5rem, env(safe-area-inset-top)) 0.75rem 0.5rem;
		background: linear-gradient(
			to bottom,
			rgba(0, 0, 0, 0.58) 0%,
			rgba(0, 0, 0, 0) 100%
		);
		pointer-events: none;
		transform: translateY(0);
		opacity: 1;
		--np-icon-button-icon-color: #f7fafe;
	}

	.lightbox-chrome-hidden {
		transform: translateY(-100%);
		opacity: 0;
		pointer-events: none;
	}

	@media (prefers-reduced-motion: no-preference) {
		.lightbox-header {
			transition:
				transform var(--np-motion-expressive-default-effects),
				opacity var(--np-motion-expressive-default-effects);
		}
	}

	.lightbox-leading {
		display: flex;
		align-items: center;
		gap: 0.25rem;
		min-width: 0;
		pointer-events: auto;
	}

	.lightbox-heading {
		display: flex;
		align-items: center;
		gap: 0.5rem;
		min-width: 0;
	}

	.lightbox-counter {
		flex: none;
		padding: 0.125rem 0.5rem;
		border-radius: var(--np-shape-corner-full);
		background-color: rgba(255, 255, 255, 0.16);
		font-size: 0.75rem;
		font-weight: 600;
		font-variant-numeric: tabular-nums;
		color: #f7fafe;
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

	.lightbox-actions :global(.lightbox-fav-active) {
		--np-icon-button-icon-color: #ff859d;
		color: #ff859d;
	}

	.lightbox-actions :global(.lightbox-fav-active .np-icon) {
		font-variation-settings: "FILL" 1;
	}

	.lightbox-body {
		--stage-h: 100dvh;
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

	.swipe-slide-prev {
		position: absolute;
		inset: 0;
		transform: translateX(-100%);
	}

	.swipe-slide-next {
		position: absolute;
		inset: 0;
		transform: translateX(100%);
	}

	.lightbox-slide {
		height: 100%;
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

	.stage-placeholder-hidden {
		opacity: 0;
		transition: opacity var(--tan-image-reveal-transition);
		transition-delay: var(--tan-placeholder-fade-delay);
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

	.lightbox-image {
		position: relative;
		z-index: 1;
		display: block;
		height: 100%;
		width: auto;
		max-width: 100%;
		max-height: 100%;
		object-fit: contain;
		opacity: 0;
		transition: opacity var(--tan-image-reveal-transition);
		pointer-events: auto;
		user-select: none;
	}

	.lightbox-image-instant {
		transition: none;
	}

	.lightbox-image-loaded {
		opacity: 1;
	}

	.lightbox-image-framed {
		position: absolute;
		inset: 0;
		width: 100%;
		height: 100%;
	}
</style>
