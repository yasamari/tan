<script lang="ts">
	import { IconButton } from 'noph-ui';
	import { Icon } from 'noph-ui/icons';
	import type { TagSummaryResponse } from '#lib/api/generated/model/index.ts';
	import { imageFileUrl } from '#lib/api/media-url.ts';
	import { thumbHashToDataUrl } from '#lib/imaging/thumbhash.ts';
	import { libraryEvents } from '#lib/library/events.svelte.ts';
	import {
		buildLibrarySearchUrl,
		getTagCategoryMeta,
		getTagDisplay,
	} from '#lib/tags/tag-meta.ts';

	let {
		tag,
		selected = false,
		style,
		onToggleSelect,
		onEditCategory,
	}: {
		tag: TagSummaryResponse;
		selected?: boolean;
		style?: string;
		onToggleSelect?: (tag: TagSummaryResponse) => void;
		onEditCategory?: (tag: TagSummaryResponse) => void;
	} = $props();

	let loaded = $state(false);

	let meta = $derived(getTagCategoryMeta(tag.category));
	let sample = $derived(
		tag.sample_images[0] ??
			(tag.sample_image_ids[0]
				? { id: tag.sample_image_ids[0], thumbhash: undefined }
				: undefined),
	);
	let src = $derived(sample ? imageFileUrl(sample.id, 'thumbnail') : '');
	let placeholderUrl = $derived(thumbHashToDataUrl(sample?.thumbhash));
	let preloaded = $derived(libraryEvents.hasLoadedUrl(src));
	let searchHref = $derived(buildLibrarySearchUrl({ tags: [tag.name] }));
	let display = $derived(getTagDisplay(tag.name, tag.translations));
	let displayName = $derived(display.label);
</script>

<li class={['tag-item', selected && 'tag-item-selected']} {style}>
	<a
		href={searchHref}
		class="tag-item-main"
		aria-label={`${displayName}（${tag.image_count} 件）を検索`}
	>
		<span
			class={['tag-item-thumb', !sample && meta.toneClass]}
			aria-hidden="true"
		>
			{#if sample}
				{#if placeholderUrl && !preloaded}
					<span
						class={[
							'tag-item-placeholder',
							(loaded || preloaded) && 'is-hidden',
						]}
						style:background-image={`url("${placeholderUrl}")`}
					></span>
				{/if}
				<img
					{src}
					alt=""
					loading="lazy"
					decoding="async"
					class={[
						'tag-item-img',
						preloaded && 'is-instant',
						(loaded || preloaded) && 'is-loaded',
					]}
					onload={() => {
						libraryEvents.markUrlLoaded(src);
						loaded = true;
					}}
				>
			{:else}
				<Icon>{meta.icon}</Icon>
			{/if}
		</span>

		<span class="tag-item-text">
			<span class="tag-item-name" title={tag.name}>{displayName}</span>
			<span class="tag-item-meta">
				{#if display.hasTranslation}
					{display.original} · {meta.label} · {tag.image_count.toLocaleString()} 件
				{:else}
					{meta.label} · {tag.image_count.toLocaleString()} 件
				{/if}
			</span>
		</span>
	</a>

	<div class="tag-item-actions">
		<IconButton
			type="button"
			size="xs"
			class="tag-item-edit"
			aria-label={`${displayName} のカテゴリを編集`}
			title="カテゴリを変更"
			onclick={() => onEditCategory?.(tag)}
		>
			<Icon>edit</Icon>
		</IconButton>

		<button
			type="button"
			class="tag-item-select"
			aria-pressed={selected}
			aria-label={selected
				? `${displayName} を複数選択から解除`
				: `${displayName} を複数選択に追加`}
			title={selected ? '選択解除' : '複数タグ検索に追加'}
			onclick={() => onToggleSelect?.(tag)}
		>
			<span class={['tag-item-select-mark', selected && 'is-selected']}>
				{#if selected}
					<Icon>check</Icon>
				{/if}
			</span>
		</button>
	</div>
</li>

<style>
	.tag-item {
		position: relative;
		display: flex;
		align-items: center;
		gap: 0.25rem;
		min-height: 4rem;
		padding: 0.5rem 0.5rem 0.5rem 0.75rem;
		border: none;
		border-radius: var(--np-shape-corner-large);
		background-color: transparent;
		transition:
			background-color var(--np-motion-expressive-fast-effects),
			color var(--np-motion-expressive-fast-effects);
	}

	.tag-item:hover {
		background-color: var(--np-color-surface-container-high);
	}

	.tag-item-selected {
		background-color: var(--np-color-primary-container);
		color: var(--np-color-on-primary-container);
	}

	.tag-item-selected:hover {
		background-color: color-mix(
			in srgb,
			var(--np-color-primary-container) 86%,
			var(--np-color-on-primary-container)
		);
	}

	.tag-item-main {
		position: relative;
		display: flex;
		align-items: center;
		gap: 0.75rem;
		flex: 1;
		min-width: 0;
		text-decoration: none;
		color: inherit;
		border-radius: calc(var(--np-shape-corner-large) - 0.25rem);
	}

	.tag-item-main:focus-visible {
		outline: 3px solid var(--np-color-secondary);
		outline-offset: 2px;
	}

	.tag-item-thumb {
		position: relative;
		display: flex;
		align-items: center;
		justify-content: center;
		flex: none;
		width: 3rem;
		height: 3rem;
		border-radius: 0.75rem;
		overflow: hidden;
		background-color: var(--np-color-surface-container-highest);
		color: var(--tan-tag-fg, var(--np-color-on-surface-variant));
		--np-icon-size: 1.5rem;
	}

	.tag-item-placeholder {
		position: absolute;
		inset: 0;
		background-position: center;
		background-size: cover;
		opacity: 1;
		transition: opacity var(--tan-image-reveal-transition);
		transition-delay: var(--tan-placeholder-fade-delay);
	}

	.tag-item-placeholder.is-hidden {
		opacity: 0;
	}

	.tag-item-img {
		position: relative;
		z-index: 1;
		display: block;
		width: 100%;
		height: 100%;
		object-fit: cover;
		opacity: 0;
		transition: opacity var(--tan-image-reveal-transition);
	}

	.tag-item-img.is-instant {
		transition: none;
	}

	.tag-item-img.is-loaded {
		opacity: 1;
	}

	.tag-item-text {
		display: flex;
		flex-direction: column;
		gap: 0.125rem;
		min-width: 0;
	}

	.tag-item-name {
		font-size: 0.9375rem;
		line-height: 1.3;
		font-weight: 700;
		color: var(--np-color-on-surface);
		overflow: hidden;
		text-overflow: ellipsis;
		white-space: nowrap;
	}

	.tag-item-selected .tag-item-name {
		color: var(--np-color-on-primary-container);
	}

	.tag-item-meta {
		font-size: 0.75rem;
		line-height: 1rem;
		color: var(--np-color-on-surface-variant);
		overflow: hidden;
		text-overflow: ellipsis;
		white-space: nowrap;
	}

	.tag-item-selected .tag-item-meta {
		color: color-mix(
			in srgb,
			var(--np-color-on-primary-container) 72%,
			transparent
		);
	}

	.tag-item-actions {
		display: flex;
		align-items: center;
		flex: none;
		gap: 0.125rem;
	}

	.tag-item-edit {
		opacity: 0.65;
		--np-icon-button-icon-color: var(--np-color-on-surface-variant);
		transition: opacity var(--np-motion-expressive-fast-effects);
	}

	.tag-item-selected .tag-item-edit {
		--np-icon-button-icon-color: var(--np-color-on-primary-container);
	}

	.tag-item:hover .tag-item-edit,
	.tag-item:focus-within .tag-item-edit {
		opacity: 1;
	}

	/* On desktop widths the edit action stays hidden until the row is hovered or focused. */
	@media (width >= 600px) {
		.tag-item-edit {
			opacity: 0;
		}
	}

	.tag-item-select {
		display: grid;
		place-items: center;
		width: 2.5rem;
		height: 2.5rem;
		padding: 0;
		border: none;
		border-radius: var(--np-shape-corner-full);
		background-color: transparent;
		color: var(--np-color-on-surface-variant);
		cursor: pointer;
		transition: background-color var(--np-motion-expressive-fast-effects);
	}

	.tag-item-select:hover {
		background-color: color-mix(
			in srgb,
			var(--np-color-on-surface) 8%,
			transparent
		);
	}

	.tag-item-select:focus-visible {
		outline: 3px solid var(--np-color-secondary);
		outline-offset: 1px;
	}

	.tag-item-select-mark {
		display: grid;
		place-items: center;
		width: 1.5rem;
		height: 1.5rem;
		border: 2px solid var(--np-color-outline-variant);
		border-radius: var(--np-shape-corner-full);
		transition:
			background-color var(--np-motion-expressive-fast-effects),
			border-color var(--np-motion-expressive-fast-effects);
		--np-icon-size: 1rem;
	}

	.tag-item:hover .tag-item-select-mark {
		border-color: var(--np-color-outline);
	}

	.tag-item-select-mark.is-selected {
		border-color: var(--np-color-primary);
		background-color: var(--np-color-primary);
		color: var(--np-color-on-primary);
	}
</style>
