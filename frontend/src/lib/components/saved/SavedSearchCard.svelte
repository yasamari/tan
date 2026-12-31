<script lang="ts">
	import { IconButton, Menu, MenuItem, Ripple } from 'noph-ui';
	import { Icon } from 'noph-ui/icons';
	import type { SavedSearchResponse } from '#lib/api/generated/model/index.ts';
	import { imageFileUrl } from '#lib/api/media-url.ts';
	import { thumbHashToDataUrl } from '#lib/imaging/thumbhash.ts';
	import { libraryEvents } from '#lib/library/events.svelte.ts';
	import {
		buildSavedSearchHref,
		summarizeSavedSearch,
	} from '#lib/library/search-url.ts';
	import { isSafeRating, safeMode } from '#lib/settings/safe-mode.svelte.ts';

	let {
		item,
		canMoveUp = false,
		canMoveDown = false,
		onEdit,
		onMoveUp,
		onMoveDown,
		onDelete,
	}: {
		item: SavedSearchResponse;
		canMoveUp?: boolean;
		canMoveDown?: boolean;
		onEdit?: (item: SavedSearchResponse) => void;
		onMoveUp?: (item: SavedSearchResponse) => void;
		onMoveDown?: (item: SavedSearchResponse) => void;
		onDelete?: (item: SavedSearchResponse) => void;
	} = $props();

	let cardAnchor = $state<HTMLAnchorElement | undefined>(undefined);
	let menuAnchor = $state<HTMLElement | undefined>(undefined);
	let menuOpen = $state(false);
	let loadedMap = $state<Record<string, boolean>>({});

	let href = $derived(buildSavedSearchHref(item));
	let summary = $derived(summarizeSavedSearch(item));
	let samples = $derived((item.sample_images ?? []).slice(0, 4));
</script>

<div class="saved-card">
	<a
		bind:this={cardAnchor}
		{href}
		class="saved-card-link"
		aria-label={`${item.name} をライブラリで開く`}
	>
		<div
			class={['saved-card-collage', `collage-count-${samples.length}`]}
			aria-hidden="true"
		>
			{#if samples.length === 0}
				<div class="collage-empty">
					<Icon>{item.favorites_only ? 'favorite' : 'manage_search'}</Icon>
				</div>
			{:else}
				{#each samples as sample (sample.id)}
					{@const src = imageFileUrl(sample.id, 'thumbnail')}
					{@const placeholder = thumbHashToDataUrl(sample.thumbhash)}
					{@const hidden = safeMode.enabled && !isSafeRating(sample.rating)}
					{@const isReady =
						Boolean(loadedMap[sample.id]) || libraryEvents.hasLoadedUrl(src)}
					<div class="collage-cell">
						{#if placeholder}
							<div
								class={[
									'collage-placeholder',
									!hidden && isReady && 'is-hidden',
								]}
								style:background-image={`url("${placeholder}")`}
							></div>
						{/if}
						{#if hidden}
							<div class="collage-safe">
								<Icon>shield</Icon>
							</div>
						{:else}
							<img
								{src}
								alt=""
								loading="lazy"
								decoding="async"
								class={['collage-img', isReady && 'is-loaded']}
								onload={() => {
									libraryEvents.markUrlLoaded(src);
									loadedMap = { ...loadedMap, [sample.id]: true };
								}}
							>
						{/if}
					</div>
				{/each}
			{/if}

			{#if item.match_count !== undefined}
				<span class="saved-count-badge">
					{item.match_count.toLocaleString()} 件
				</span>
			{/if}
		</div>

		<div class="saved-card-body">
			<div class="saved-card-title-row">
				<span class="saved-card-title" title={item.name}>{item.name}</span>
			</div>
			<span class="saved-card-summary" title={summary}>{summary}</span>
		</div>

		<Ripple forElement={cardAnchor} />
	</a>

	<div class="saved-card-menu">
		<IconButton
			bind:element={menuAnchor}
			type="button"
			size="xs"
			aria-label={`${item.name} のメニュー`}
			title="メニュー"
			onclick={() => {
				menuOpen = !menuOpen;
			}}
		>
			<Icon>more_vert</Icon>
		</IconButton>
		<Menu
			anchor={menuAnchor}
			bind:open={menuOpen}
			aria-label="保存した検索の操作"
		>
			<MenuItem
				onclick={() => {
					menuOpen = false;
					onEdit?.(item);
				}}
			>
				{#snippet start()}
					<Icon>edit</Icon>
				{/snippet}
				条件を編集
			</MenuItem>
			{#if canMoveUp}
				<MenuItem
					onclick={() => {
						menuOpen = false;
						onMoveUp?.(item);
					}}
				>
					{#snippet start()}
						<Icon>arrow_upward</Icon>
					{/snippet}
					前へ移動
				</MenuItem>
			{/if}
			{#if canMoveDown}
				<MenuItem
					onclick={() => {
						menuOpen = false;
						onMoveDown?.(item);
					}}
				>
					{#snippet start()}
						<Icon>arrow_downward</Icon>
					{/snippet}
					後ろへ移動
				</MenuItem>
			{/if}
			<MenuItem
				onclick={() => {
					menuOpen = false;
					onDelete?.(item);
				}}
			>
				{#snippet start()}
					<Icon>delete</Icon>
				{/snippet}
				削除
			</MenuItem>
		</Menu>
	</div>
</div>

<style>
	.saved-card {
		position: relative;
		border-radius: var(--np-shape-corner-large);
		background-color: var(--np-color-surface-container-low);
		border: 1px solid var(--np-color-outline-variant);
		overflow: hidden;
		transition:
			background-color var(--np-motion-expressive-fast-effects),
			border-color var(--np-motion-expressive-fast-effects);
	}

	.saved-card:hover {
		background-color: var(--np-color-surface-container);
	}

	.saved-card-link {
		position: relative;
		display: flex;
		flex-direction: column;
		height: 100%;
		text-decoration: none;
		color: inherit;
	}

	.saved-card-collage {
		position: relative;
		display: grid;
		gap: 2px;
		width: 100%;
		aspect-ratio: 16 / 10;
		background-color: var(--np-color-surface-container-highest);
		overflow: hidden;
	}

	.collage-count-0,
	.collage-count-1 {
		grid-template-columns: 1fr;
		grid-template-rows: 1fr;
	}

	.collage-count-2 {
		grid-template-columns: 1fr 1fr;
		grid-template-rows: 1fr;
	}

	.collage-count-3 {
		grid-template-columns: 1.2fr 1fr;
		grid-template-rows: 1fr 1fr;
	}

	.collage-count-3 .collage-cell:first-child {
		grid-row: 1 / span 2;
	}

	.collage-count-4 {
		grid-template-columns: 1fr 1fr;
		grid-template-rows: 1fr 1fr;
	}

	.collage-empty {
		display: flex;
		align-items: center;
		justify-content: center;
		color: var(--np-color-on-surface-variant);
		--np-icon-size: 2rem;
	}

	.collage-cell {
		position: relative;
		width: 100%;
		height: 100%;
		overflow: hidden;
		background-color: var(--np-color-surface-container-high);
	}

	.collage-placeholder {
		position: absolute;
		inset: 0;
		background-size: cover;
		background-position: center;
		transition: opacity var(--tan-image-reveal-transition);
	}

	.collage-placeholder.is-hidden {
		opacity: 0;
	}

	.collage-safe {
		position: absolute;
		inset: 0;
		display: flex;
		align-items: center;
		justify-content: center;
		color: #fff;
		background-color: rgba(0, 0, 0, 0.28);
	}

	.collage-img {
		position: relative;
		display: block;
		width: 100%;
		height: 100%;
		object-fit: cover;
		opacity: 0;
		transition: opacity var(--tan-image-reveal-transition);
	}

	.collage-img.is-loaded {
		opacity: 1;
	}

	.saved-count-badge {
		position: absolute;
		inset-inline-start: 0.625rem;
		inset-block-end: 0.5rem;
		padding: 0.1875rem 0.5rem;
		border-radius: var(--np-shape-corner-full);
		background-color: rgba(0, 0, 0, 0.68);
		backdrop-filter: blur(6px);
		color: #fff;
		font-size: 0.75rem;
		font-weight: 600;
		line-height: 1.125rem;
	}

	.saved-card-body {
		display: flex;
		flex-direction: column;
		gap: 0.25rem;
		padding: 0.75rem 2.5rem 0.875rem 0.875rem;
	}

	.saved-card-title-row {
		display: flex;
		align-items: center;
		min-width: 0;
	}

	.saved-card-title {
		font-size: 0.9375rem;
		font-weight: 600;
		line-height: 1.35rem;
		color: var(--np-color-on-surface);
		overflow: hidden;
		text-overflow: ellipsis;
		white-space: nowrap;
	}

	.saved-card-summary {
		font-size: 0.78125rem;
		line-height: 1.15rem;
		color: var(--np-color-on-surface-variant);
		overflow: hidden;
		text-overflow: ellipsis;
		white-space: nowrap;
	}

	.saved-card-menu {
		position: absolute;
		inset-inline-end: 0.25rem;
		inset-block-end: 0.5rem;
		z-index: 2;
	}
</style>
