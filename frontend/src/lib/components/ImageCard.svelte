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
	}: {
		item: ImageSummaryResponse;
		similarity?: number;
		fillHeight?: boolean;
		navContext?: LibraryNavContext;
		showStackBadge?: boolean;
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
		if (!navContext || !isPlainLeftClick(event)) return;
		event.preventDefault();
		void goto(`/artworks/${item.id}`, {
			state: { navContext: cloneNavContext(navContext) },
		});
	}
</script>

<a
	bind:this={cardElement}
	href={`/artworks/${item.id}`}
	onclick={handleClick}
	class={['image-card', fillHeight && 'image-card-fill']}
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

	.card-placeholder {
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

	.card-placeholder-hidden {
		opacity: 0;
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
