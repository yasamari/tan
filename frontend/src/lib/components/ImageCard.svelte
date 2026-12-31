<script lang="ts">
	import { Ripple } from 'noph-ui';
	import { Icon } from 'noph-ui/icons';
	import { untrack } from 'svelte';
	import type { ImageSummaryResponse } from '#lib/api/generated/model/index.ts';
	import { formatDimensions, imageFileUrl } from '#lib/api/media-url.ts';
	import { thumbHashToDataUrl } from '#lib/imaging/thumbhash.ts';
	import {
		cloneNavContext,
		isPlainLeftClick,
		type LibraryNavContext,
		libraryEvents,
	} from '#lib/library/events.svelte.ts';
	import { isSafeRating, safeMode } from '#lib/settings/safe-mode.svelte.ts';
	import { goto } from '$app/navigation';

	let {
		item,
		similarity,
		fillHeight = false,
		navContext,
		showStackBadge = false,
		selectable = false,
		selected = false,
		onToggleSelect,
		onToggleFavorite,
	}: {
		item: ImageSummaryResponse;
		similarity?: number;
		fillHeight?: boolean;
		navContext?: LibraryNavContext;
		showStackBadge?: boolean;
		selectable?: boolean;
		selected?: boolean;
		onToggleSelect?: (
			item: ImageSummaryResponse,
			options: { shiftKey: boolean },
		) => void;
		onToggleFavorite?: (item: ImageSummaryResponse) => void;
	} = $props();

	let cardElement = $state<HTMLAnchorElement | undefined>(undefined);
	let imgElement = $state<HTMLImageElement | undefined>(undefined);
	let src = $derived(imageFileUrl(item.id, 'thumbnail'));
	let placeholderUrl = $derived(thumbHashToDataUrl(item.thumbhash));
	let hiddenBySafeMode = $derived(
		safeMode.enabled && !isSafeRating(item.rating),
	);
	let loaded = $state(untrack(() => libraryEvents.hasLoadedUrl(src)));
	let skipReveal = $state(untrack(() => libraryEvents.hasLoadedUrl(src)));
	let failed = $state(false);
	let ratio = $derived.by(() => {
		const w = item.thumbnail_width ?? item.width;
		const h = item.thumbnail_height ?? item.height;
		if (!w || !h || w <= 0 || h <= 0) return '1 / 1';
		const clamped = Math.min(2.6, Math.max(0.38, h / w));
		return `1 / ${clamped.toFixed(4)}`;
	});

	$effect(() => {
		// Reset load state whenever the item ID changes across recycled virtual nodes.
		const currentSrc = src;
		failed = false;
		const alreadyReady =
			libraryEvents.hasLoadedUrl(currentSrc) ||
			Boolean(imgElement?.complete && imgElement.naturalWidth > 0);
		loaded = alreadyReady;
		skipReveal = alreadyReady;
	});

	function handleClick(event: MouseEvent) {
		if (suppressNextClick) {
			suppressNextClick = false;
			event.preventDefault();
			event.stopPropagation();
			return;
		}
		if (onToggleSelect && (selectable || event.shiftKey)) {
			event.preventDefault();
			onToggleSelect(item, { shiftKey: event.shiftKey });
			return;
		}
		if (!navContext || !isPlainLeftClick(event)) return;
		event.preventDefault();
		void goto(`/artworks/${item.id}`, {
			state: { navContext: cloneNavContext(navContext) },
		});
	}

	let longPressTimer: number | null = null;
	let pressStartX = 0;
	let pressStartY = 0;
	let suppressNextClick = false;

	function clearLongPress() {
		if (longPressTimer !== null) {
			window.clearTimeout(longPressTimer);
			longPressTimer = null;
		}
	}

	$effect(() => () => {
		clearLongPress();
	});

	function handlePointerDown(event: PointerEvent) {
		suppressNextClick = false;
		if (!onToggleSelect || selectable || event.pointerType === 'mouse') return;
		if ((event.target as Element | null)?.closest('button')) return;
		pressStartX = event.clientX;
		pressStartY = event.clientY;
		clearLongPress();
		longPressTimer = window.setTimeout(() => {
			longPressTimer = null;
			suppressNextClick = true;
			navigator.vibrate?.(12);
			onToggleSelect(item, { shiftKey: false });
		}, 420);
	}

	function handlePointerMove(event: PointerEvent) {
		if (longPressTimer === null) return;
		if (
			Math.hypot(event.clientX - pressStartX, event.clientY - pressStartY) > 10
		) {
			clearLongPress();
		}
	}

	function handleSelectButtonClick(event: MouseEvent) {
		event.preventDefault();
		event.stopPropagation();
		onToggleSelect?.(item, { shiftKey: event.shiftKey });
	}

	function handleFavoriteButtonClick(event: MouseEvent) {
		event.preventDefault();
		event.stopPropagation();
		onToggleFavorite?.(item);
	}
</script>

<a
	bind:this={cardElement}
	href={`/artworks/${item.id}`}
	onclick={handleClick}
	onpointerdown={handlePointerDown}
	onpointermove={handlePointerMove}
	onpointerup={clearLongPress}
	onpointercancel={() => {
		clearLongPress();
		suppressNextClick = false;
	}}
	oncontextmenu={(event) => {
		if (suppressNextClick) event.preventDefault();
	}}
	class={[
		'image-card',
		fillHeight && 'image-card-fill',
		selectable && 'image-card-selectable',
		selected && 'image-card-selected',
	]}
	style={!fillHeight ? `aspect-ratio: ${ratio};` : undefined}
	aria-label={item.original_filename}
>
	{#if hiddenBySafeMode}
		{#if placeholderUrl}
			<div
				class="card-placeholder"
				aria-hidden="true"
				style:background-image={`url("${placeholderUrl}")`}
			></div>
		{/if}
		<div class="card-safe-overlay" aria-hidden="true">
			<Icon>shield</Icon>
		</div>
	{:else if !failed}
		{#if placeholderUrl && !skipReveal}
			<div
				class={['card-placeholder', loaded && 'card-placeholder-hidden']}
				aria-hidden="true"
				style:background-image={`url("${placeholderUrl}")`}
			></div>
		{/if}
		<img
			bind:this={imgElement}
			{src}
			alt={item.original_filename}
			loading="lazy"
			decoding="async"
			class={[
				'card-img',
				skipReveal && 'card-img-instant',
				loaded && 'card-img-loaded',
			]}
			onload={() => {
				libraryEvents.markUrlLoaded(src);
				loaded = true;
			}}
			onerror={() => {
				failed = true;
			}}
		>
	{:else}
		<div class="card-fallback" aria-hidden="true">
			<Icon>broken_image</Icon>
		</div>
	{/if}

	{#if showStackBadge && item.post_image_count > 1}
		<span class="stack-badge" title={`${item.post_image_count} 枚の投稿`}>
			<Icon>layers</Icon>
			<span>{item.post_image_count}</span>
		</span>
	{/if}

	{#if onToggleSelect}
		<button
			type="button"
			class={[
				'card-select-btn',
				(selectable || selected) && 'card-select-btn-visible',
				selected && 'card-select-btn-checked',
			]}
			aria-pressed={selected}
			aria-label={selected
				? `${item.original_filename} の選択を解除`
				: `${item.original_filename} を選択`}
			title={selected ? '選択解除' : '選択（Shift+クリックで範囲選択）'}
			onclick={handleSelectButtonClick}
		>
			<Icon>{selected ? 'check_circle' : 'radio_button_unchecked'}</Icon>
		</button>
	{/if}

	{#if !selectable &&
		similarity === undefined &&
		(item.is_favorite || onToggleFavorite)}
		{#if onToggleFavorite}
			<button
				type="button"
				class={['card-fav-btn', item.is_favorite && 'card-fav-btn-active']}
				aria-pressed={item.is_favorite}
				aria-label={item.is_favorite ? 'お気に入りを解除' : 'お気に入りに追加'}
				title={item.is_favorite ? 'お気に入りを解除' : 'お気に入りに追加'}
				onclick={handleFavoriteButtonClick}
			>
				<Icon>favorite</Icon>
			</button>
		{:else if item.is_favorite}
			<span class="card-fav-indicator" title="お気に入り" aria-hidden="true">
				<Icon>favorite</Icon>
			</span>
		{/if}
	{/if}

	{#if similarity !== undefined}
		<span class="similarity-badge"> {Math.round(similarity * 100)}% </span>
	{/if}

	<div class="card-overlay">
		<span class="card-filename">{item.original_filename}</span>
		<div class="card-meta">
			<span class="card-dims">{formatDimensions(item.width, item.height)}</span>
			<span class="card-tags-pill">
				<Icon>sell</Icon>
				<span>{item.tag_count > 0 ? item.tag_count : '未タグ'}</span>
			</span>
		</div>
	</div>

	<Ripple forElement={cardElement} />
</a>

<style>
	.image-card {
		position: relative;
		display: block;
		width: 100%;
		overflow: hidden;
		border-radius: var(--np-shape-corner-medium);
		background-color: var(--np-color-surface-container-high);
		color: #fff;
		text-decoration: none;
		isolation: isolate;
		transition:
			box-shadow var(--np-motion-expressive-fast-effects),
			border-radius var(--np-motion-expressive-fast-spatial);
	}

	.image-card-fill {
		height: 100%;
	}

	.image-card:hover {
		box-shadow: var(--np-elevation-1);
	}

	.image-card:focus-visible {
		outline: 3px solid var(--np-color-secondary);
		outline-offset: 2px;
	}

	.image-card-selected {
		box-shadow: inset 0 0 0 3px var(--np-color-primary);
		background-color: var(--np-color-primary-container);
	}

	.card-select-btn {
		position: absolute;
		inset-block-start: 0.4375rem;
		inset-inline-end: 0.4375rem;
		z-index: 4;
		display: inline-flex;
		align-items: center;
		justify-content: center;
		width: 2rem;
		height: 2rem;
		padding: 0;
		border: none;
		border-radius: var(--np-shape-corner-full);
		background-color: rgba(11, 15, 18, 0.56);
		color: #fff;
		cursor: pointer;
		opacity: 0;
		backdrop-filter: blur(4px);
		transition:
			opacity var(--np-motion-expressive-fast-effects),
			transform var(--np-motion-expressive-fast-spatial),
			background-color var(--np-motion-expressive-fast-effects);
		--np-icon-size: 1.375rem;
	}

	.image-card:hover .card-select-btn,
	.image-card:focus-within .card-select-btn,
	.card-select-btn-visible {
		opacity: 1;
	}

	.card-select-btn-checked {
		background-color: var(--np-color-primary);
		color: var(--np-color-on-primary);
	}

	.card-select-btn-checked :global(.np-icon) {
		font-variation-settings: "FILL" 1;
	}

	.card-fav-btn,
	.card-fav-indicator {
		position: absolute;
		inset-block-end: 2.625rem;
		inset-inline-end: 0.4375rem;
		z-index: 3;
		display: inline-flex;
		align-items: center;
		justify-content: center;
		width: 1.875rem;
		height: 1.875rem;
		padding: 0;
		border: none;
		border-radius: var(--np-shape-corner-full);
		background-color: rgba(11, 15, 18, 0.56);
		color: #fff;
		backdrop-filter: blur(4px);
		--np-icon-size: 1.125rem;
	}

	.card-fav-btn {
		cursor: pointer;
		opacity: 0;
		transition:
			opacity var(--np-motion-expressive-fast-effects),
			color var(--np-motion-expressive-fast-effects);
	}

	.image-card:hover .card-fav-btn,
	.image-card:focus-within .card-fav-btn {
		opacity: 1;
	}

	.card-fav-btn-active,
	.card-fav-indicator {
		opacity: 1;
		color: #ff6b8b;
	}

	.card-fav-btn-active :global(.np-icon),
	.card-fav-indicator :global(.np-icon) {
		font-variation-settings: "FILL" 1;
	}

	@media (hover: none) {
		.card-select-btn:not(.card-select-btn-visible) {
			display: none;
		}

		.card-fav-btn:not(.card-fav-btn-active) {
			display: none;
		}
	}

	.card-placeholder {
		position: absolute;
		inset: 0;
		z-index: 0;
		background-size: cover;
		background-position: center;
		pointer-events: none;
		opacity: 1;
	}

	.card-placeholder-hidden {
		opacity: 0;
		transition: opacity var(--tan-image-reveal-transition);
		transition-delay: var(--tan-placeholder-fade-delay);
	}

	.card-img {
		position: relative;
		z-index: 1;
		display: block;
		width: 100%;
		height: 100%;
		object-fit: cover;
		opacity: 0;
		transform: scale(1);
		transition:
			opacity var(--tan-image-reveal-transition),
			transform var(--np-motion-expressive-fast-spatial);
	}

	.card-img-instant {
		transition: transform var(--np-motion-expressive-fast-spatial);
	}

	.card-img-loaded {
		opacity: 1;
	}

	.image-card:hover .card-img-loaded,
	.image-card:focus-visible .card-img-loaded {
		transform: scale(1.025);
	}

	.image-card-selected .card-img,
	.image-card-selected .card-placeholder {
		transform: scale(0.93);
		border-radius: var(--np-shape-corner-small);
	}

	.card-fallback {
		width: 100%;
		height: 100%;
		display: flex;
		align-items: center;
		justify-content: center;
		color: var(--np-color-on-surface-variant);
		--np-icon-size: 2rem;
	}

	.card-safe-overlay {
		position: absolute;
		inset: 0;
		z-index: 1;
		display: flex;
		align-items: center;
		justify-content: center;
		color: #f7fafe;
		text-shadow: 0 1px 4px rgba(0, 0, 0, 0.7);
		pointer-events: none;
		--np-icon-size: 1.5rem;
	}

	.stack-badge {
		position: absolute;
		inset-block-start: 0.5rem;
		inset-inline-start: 0.5rem;
		z-index: 2;
		display: inline-flex;
		align-items: center;
		gap: 0.2rem;
		padding: 0.15rem 0.45rem;
		border-radius: var(--np-shape-corner-full);
		background-color: rgba(11, 15, 18, 0.72);
		color: #f7fafe;
		font-size: 0.75rem;
		font-weight: 600;
		backdrop-filter: blur(4px);
		--np-icon-size: 0.875rem;
	}

	.similarity-badge {
		position: absolute;
		inset-block-start: 0.5rem;
		inset-inline-end: 0.5rem;
		z-index: 2;
		padding: 0.1875rem 0.5rem;
		border-radius: var(--np-shape-corner-full);
		background-color: color-mix(
			in srgb,
			var(--np-color-primary-container) 92%,
			transparent
		);
		color: var(--np-color-on-primary-container);
		font-size: 0.75rem;
		font-weight: 600;
		letter-spacing: 0.015rem;
		box-shadow: var(--np-elevation-1);
	}

	.card-overlay {
		position: absolute;
		inset-inline: 0;
		inset-block-end: 0;
		z-index: 2;
		display: flex;
		flex-direction: column;
		gap: 0.25rem;
		padding: 1.75rem 0.75rem 0.625rem;
		background: linear-gradient(
			to top,
			rgba(11, 15, 18, 0.82) 0%,
			rgba(11, 15, 18, 0.42) 55%,
			transparent 100%
		);
		opacity: 0;
		transition: opacity var(--np-motion-expressive-fast-effects);
		pointer-events: none;
	}

	.image-card:hover .card-overlay,
	.image-card:focus-visible .card-overlay {
		opacity: 1;
	}

	@media (hover: none) {
		.card-overlay {
			opacity: 1;
			padding-top: 1.25rem;
		}
	}

	.card-filename {
		font-size: 0.8125rem;
		font-weight: 500;
		line-height: 1.2;
		white-space: nowrap;
		overflow: hidden;
		text-overflow: ellipsis;
		color: #f7fafe;
	}

	.card-meta {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: 0.5rem;
		font-size: 0.6875rem;
		color: rgba(247, 250, 254, 0.85);
	}

	.card-dims {
		white-space: nowrap;
	}

	.card-tags-pill {
		display: inline-flex;
		align-items: center;
		gap: 0.2rem;
		padding: 0.125rem 0.4375rem;
		border-radius: var(--np-shape-corner-full);
		background-color: rgba(255, 255, 255, 0.16);
		backdrop-filter: blur(4px);
		--np-icon-size: 0.75rem;
	}
</style>
