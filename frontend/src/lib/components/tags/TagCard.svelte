<script lang="ts">
	import { Card, IconButton, Ripple } from 'noph-ui';
	import { Icon } from 'noph-ui/icons';
	import { SvelteSet } from 'svelte/reactivity';
	import type { TagSummaryResponse } from '#lib/api/generated/model/index.ts';
	import { imageFileUrl } from '#lib/api/media-url.ts';
	import { thumbHashToDataUrl } from '#lib/imaging/thumbhash.ts';
	import { libraryEvents } from '#lib/library/events.svelte.ts';
	import {
		buildLibrarySearchUrl,
		formatTagDisplay,
		getTagCategoryMeta,
	} from '#lib/tags/tag-meta.ts';

	let {
		tag,
		selected = false,
		onToggleSelect,
		onEditCategory,
	}: {
		tag: TagSummaryResponse;
		selected?: boolean;
		onToggleSelect?: (tag: TagSummaryResponse) => void;
		onEditCategory?: (tag: TagSummaryResponse) => void;
	} = $props();

	let linkElement = $state<HTMLAnchorElement | undefined>(undefined);
	const loadedSampleUrls = new SvelteSet<string>();
	let meta = $derived(getTagCategoryMeta(tag.category));
	let samples = $derived(
		(tag.sample_images.length > 0
			? tag.sample_images
			: tag.sample_image_ids.map((id) => ({ id, thumbhash: undefined }))
		).slice(0, 4),
	);
	let searchHref = $derived(buildLibrarySearchUrl({ tags: [tag.name] }));
</script>

<Card variant="filled" class={['tag-card', selected && 'tag-card-selected']}>
	<div class="tag-card-frame">
		<a
			bind:this={linkElement}
			href={searchHref}
			class="tag-card-link"
			aria-label={`${formatTagDisplay(tag.name)}（${tag.image_count} 件）を検索`}
		>
			<div
				class={[
					'tag-mosaic',
					`mosaic-${samples.length}`,
					samples.length === 0 && meta.toneClass,
				]}
			>
				{#if samples.length === 0}
					<div class="mosaic-empty" aria-hidden="true">
						<Icon>{meta.icon}</Icon>
					</div>
				{:else}
					{#each samples as sample, idx (sample.id)}
						{@const src = imageFileUrl(sample.id, 'thumbnail')}
						{@const placeholderUrl = thumbHashToDataUrl(sample.thumbhash)}
						{@const isLoaded =
							loadedSampleUrls.has(src) || libraryEvents.hasLoadedUrl(src)}
						<div
							class={[
								'mosaic-cell',
								samples.length === 3 && idx === 0 && 'mosaic-cell-tall',
							]}
						>
							{#if placeholderUrl}
								<div
									class={[
										'mosaic-placeholder',
										isLoaded && 'mosaic-placeholder-hidden',
									]}
									aria-hidden="true"
									style:background-image={`url("${placeholderUrl}")`}
								></div>
							{/if}
							<img
								{src}
								alt=""
								loading="lazy"
								decoding="async"
								class={['mosaic-img', isLoaded && 'mosaic-img-loaded']}
								onload={() => {
									loadedSampleUrls.add(src);
									libraryEvents.markUrlLoaded(src);
								}}
							>
						</div>
					{/each}
				{/if}
			</div>

			<div class="tag-card-info">
				<div class="tag-card-badges">
					<span class={['tag-cat-pill', meta.toneClass]}>
						<Icon>{meta.icon}</Icon>
						<span>{meta.label}</span>
					</span>
					<span class="tag-count-text">
						{tag.image_count.toLocaleString()} 件
					</span>
				</div>

				<h3 class="tag-card-name" title={tag.name}>
					{formatTagDisplay(tag.name)}
				</h3>
			</div>

			<Ripple forElement={linkElement} />
		</a>

		<div class="tag-card-actions">
			<IconButton
				type="button"
				size="xs"
				toggle
				{selected}
				aria-label={selected
					? `${formatTagDisplay(tag.name)} を複数選択から解除`
					: `${formatTagDisplay(tag.name)} を複数選択に追加`}
				title={selected ? '選択解除' : '複数タグ検索に追加'}
				onclick={() => onToggleSelect?.(tag)}
			>
				<Icon>{selected ? 'check_circle' : 'add_circle_outline'}</Icon>
			</IconButton>

			<IconButton
				type="button"
				size="xs"
				aria-label={`${formatTagDisplay(tag.name)} のカテゴリを編集`}
				title="カテゴリを変更"
				onclick={() => onEditCategory?.(tag)}
			>
				<Icon>edit</Icon>
			</IconButton>
		</div>
	</div>
</Card>

<style>
	:global(.tag-card) {
		border-radius: var(--np-shape-corner-large);
		overflow: hidden;
		transition:
			box-shadow var(--np-motion-expressive-fast-effects),
			background-color var(--np-motion-expressive-fast-effects);
	}

	:global(.tag-card:hover) {
		box-shadow: var(--np-elevation-1);
	}

	:global(.tag-card-selected) {
		background-color: color-mix(
			in srgb,
			var(--np-color-primary-container) 38%,
			var(--np-color-surface-container-high)
		);
		box-shadow: var(--np-elevation-1);
	}

	.tag-card-frame {
		display: flex;
		flex-direction: column;
		height: 100%;
	}

	.tag-card-link {
		position: relative;
		display: flex;
		flex-direction: column;
		flex: 1;
		text-decoration: none;
		color: inherit;
		overflow: hidden;
	}

	.tag-card-link:focus-visible {
		outline: 3px solid var(--np-color-secondary);
		outline-offset: -3px;
	}

	.tag-mosaic {
		display: grid;
		gap: 2px;
		height: 8.75rem;
		width: 100%;
		background-color: var(--np-color-surface-container-highest);
		overflow: hidden;
	}

	.mosaic-0 {
		display: flex;
		align-items: center;
		justify-content: center;
		background-color: color-mix(
			in srgb,
			var(--tan-tag-bg, var(--np-color-surface-container-high)) 60%,
			var(--np-color-surface-container)
		);
	}

	.mosaic-empty {
		color: var(--tan-tag-fg, var(--np-color-on-surface-variant));
		opacity: 0.72;
		--np-icon-size: 2.25rem;
	}

	.mosaic-1 {
		grid-template-columns: 1fr;
	}

	.mosaic-2 {
		grid-template-columns: 1fr 1fr;
	}

	.mosaic-3 {
		grid-template-columns: 1.35fr 1fr;
		grid-template-rows: 1fr 1fr;
	}

	.mosaic-4 {
		grid-template-columns: 1fr 1fr;
		grid-template-rows: 1fr 1fr;
	}

	.mosaic-cell {
		position: relative;
		min-width: 0;
		min-height: 0;
		overflow: hidden;
		background-color: var(--np-color-surface-container-high);
	}

	.mosaic-cell-tall {
		grid-row: 1 / span 2;
	}

	.mosaic-placeholder {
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

	.mosaic-placeholder-hidden {
		opacity: 0;
	}

	.mosaic-cell .mosaic-img {
		position: relative;
		z-index: 1;
		display: block;
		width: 100%;
		height: 100%;
		object-fit: cover;
		opacity: 0;
		transition:
			opacity var(--np-motion-expressive-default-effects),
			transform var(--np-motion-expressive-fast-spatial);
	}

	.mosaic-cell .mosaic-img-loaded {
		opacity: 1;
	}

	.tag-card-link:hover .mosaic-cell img {
		transform: scale(1.03);
	}

	.tag-card-info {
		display: flex;
		flex-direction: column;
		gap: 0.5rem;
		padding: 0.875rem 0.875rem 0.375rem;
	}

	.tag-card-badges {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: 0.5rem;
	}

	.tag-cat-pill {
		display: inline-flex;
		align-items: center;
		gap: 0.25rem;
		padding: 0.125rem 0.5rem;
		border-radius: var(--np-shape-corner-full);
		background-color: var(--tan-tag-bg, var(--np-color-secondary-container));
		color: var(--tan-tag-fg, var(--np-color-on-secondary-container));
		font-size: 0.6875rem;
		font-weight: 600;
		--np-icon-size: 0.8125rem;
	}

	.tag-count-text {
		font-size: 0.75rem;
		font-weight: 500;
		color: var(--np-color-on-surface-variant);
		font-variant-numeric: tabular-nums;
	}

	.tag-card-name {
		margin: 0;
		font-size: 0.9375rem;
		font-weight: 500;
		line-height: 1.35;
		color: var(--np-color-on-surface);
		overflow: hidden;
		text-overflow: ellipsis;
		display: -webkit-box;
		-webkit-line-clamp: 2;
		line-clamp: 2;
		-webkit-box-orient: vertical;
		overflow-wrap: anywhere;
	}

	.tag-card-actions {
		display: flex;
		align-items: center;
		justify-content: flex-end;
		gap: 0.125rem;
		padding: 0.125rem 0.375rem 0.375rem;
		--np-icon-button-icon-color: var(--np-color-on-surface-variant);
	}
</style>
