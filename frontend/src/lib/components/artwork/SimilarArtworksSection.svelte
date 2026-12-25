<script lang="ts">
	import { Card, LoadingIndicator } from 'noph-ui';
	import { Icon } from 'noph-ui/icons';
	import { ApiError } from '#lib/api/custom-fetch.ts';
	import { listSimilarImages } from '#lib/api/generated/endpoints.ts';
	import type { SimilarImageResponse } from '#lib/api/generated/model/index.ts';
	import { auth } from '#lib/auth/auth.svelte.ts';
	import { artworkHref } from '#lib/components/artwork/artwork-detail.ts';
	import ImageCard from '#lib/components/ImageCard.svelte';
	import {
		type LibraryNavContext,
		libraryEvents,
	} from '#lib/library/events.svelte.ts';
	import { safeMode } from '#lib/settings/safe-mode.svelte.ts';
	import { goto } from '$app/navigation';

	let {
		imageId,
		detailHasEmbedding,
		eager = false,
		compact = false,
		returnUrl,
		onLoaded,
	}: {
		imageId: string;
		detailHasEmbedding: boolean;
		eager?: boolean;
		compact?: boolean;
		returnUrl?: string;
		onLoaded?: (imageId: string) => void;
	} = $props();

	let items = $state<SimilarImageResponse[]>([]);
	let hasEmbedding = $state(false);
	let loading = $state(true);
	let errorMessage = $state('');
	let requestSeq = 0;
	let sectionElement = $state<HTMLElement | undefined>(undefined);
	let shouldLoad = $state(false);
	let trackedImageId = '';
	let gridWidth = $state(0);

	let minColumnWidth = $derived(compact ? 150 : 185);
	let columnGap = $derived(compact ? 12 : 14);
	let columnCount = $derived.by(() => {
		if (gridWidth <= 0) return compact ? 2 : 4;
		return Math.max(
			1,
			Math.floor((gridWidth + columnGap) / (minColumnWidth + columnGap)),
		);
	});
	let columns = $derived.by(() => {
		const cols: SimilarImageResponse[][] = Array.from(
			{ length: columnCount },
			() => [],
		);
		items.forEach((item, index) => {
			cols[index % columnCount]?.push(item);
		});
		return cols;
	});

	$effect(() => {
		const id = imageId;
		if (id === trackedImageId) return;
		trackedImageId = id;
		shouldLoad = false;
	});

	$effect(() => {
		if (shouldLoad) return;
		if (eager || typeof IntersectionObserver === 'undefined') {
			shouldLoad = true;
			return;
		}
		const target = sectionElement;
		if (!target) return;
		const observer = new IntersectionObserver((entries) => {
			if (entries.some((entry) => entry.isIntersecting)) {
				shouldLoad = true;
				observer.disconnect();
			}
		});
		observer.observe(target);
		return () => observer.disconnect();
	});

	let similarNavContext = $derived<LibraryNavContext>({
		imageIds: items.map((item) => item.id),
		returnUrl: returnUrl ?? artworkHref(imageId),
		fromSimilar: true,
	});

	$effect(() => {
		const id = imageId;
		const expectedEmbedding = detailHasEmbedding;
		const isSafe = safeMode.enabled;
		if (!shouldLoad) return;
		const seq = ++requestSeq;
		const cached = libraryEvents.getSimilarCache(id);
		if (cached) {
			items = cached.items;
			hasEmbedding = cached.hasEmbedding;
			loading = false;
			errorMessage = '';
			onLoaded?.(id);
			if (
				cached.revision === libraryEvents.revision &&
				cached.hasEmbedding === expectedEmbedding
			) {
				return;
			}
		} else {
			loading = true;
			errorMessage = '';
		}

		void (async () => {
			try {
				const res = await listSimilarImages(id, {
					limit: 48,
					safe_mode: isSafe || undefined,
				});
				if (seq !== requestSeq) return;
				items = res.items;
				hasEmbedding = res.has_embedding;
				libraryEvents.saveSimilarCache(id, res.items, res.has_embedding);
			} catch (err: unknown) {
				if (seq !== requestSeq) return;
				if (err instanceof ApiError && err.status === 401) {
					auth.clearSession();
					await goto('/login', { replaceState: true });
					return;
				}
				if (!cached) {
					items = [];
					errorMessage = '類似作品の読み込みに失敗しました';
				}
			} finally {
				if (seq === requestSeq) {
					loading = false;
					onLoaded?.(id);
				}
			}
		})();
	});
</script>

<section
	bind:this={sectionElement}
	class="similar-section"
	aria-labelledby="similar-heading"
>
	<div class="similar-header">
		<Icon>auto_awesome</Icon>
		<h2 id="similar-heading">類似する作品</h2>
	</div>

	{#if shouldLoad}
		{#if loading}
			<div class="similar-loading">
				<LoadingIndicator aria-label="類似作品を検索中" />
			</div>
		{:else if errorMessage}
			<p class="similar-muted">{errorMessage}</p>
		{:else if !hasEmbedding}
			<Card variant="filled" class="similar-status-card">
				<div class="similar-status-inner">
					<Icon>hourglass_top</Icon>
					<p>
						この作品の視覚特徴ベクトルはまだ生成されていません（タグ付けジョブ完了後に類似作品が表示されます）。
					</p>
				</div>
			</Card>
		{:else if items.length === 0}
			<Card variant="filled" class="similar-status-card">
				<div class="similar-status-inner">
					<Icon>image_search</Icon>
					<p>比較対象の類似作品がまだありません。</p>
				</div>
			</Card>
		{:else}
			<div
				bind:clientWidth={gridWidth}
				class="similar-masonry"
				style={`gap: ${columnGap}px;`}
			>
				{#each columns as column, colIndex (colIndex)}
					<div class="similar-column" style={`gap: ${columnGap}px;`}>
						{#each column as item (item.id)}
							<div class="similar-item">
								<ImageCard
									{item}
									similarity={item.similarity}
									navContext={similarNavContext}
								/>
							</div>
						{/each}
					</div>
				{/each}
			</div>
		{/if}
	{/if}
</section>

<style>
	.similar-section {
		display: flex;
		flex-direction: column;
		gap: 0.875rem;
	}

	.similar-header {
		display: flex;
		align-items: center;
		gap: 0.5rem;
		color: var(--np-color-on-surface);
		--np-icon-size: 1.375rem;
	}

	.similar-header h2 {
		margin: 0;
		font-size: 1.125rem;
		font-weight: 500;
	}

	.similar-loading {
		display: flex;
		justify-content: center;
		padding: 2rem;
	}

	.similar-muted {
		margin: 0;
		font-size: 0.875rem;
		color: var(--np-color-on-surface-variant);
	}

	:global(.similar-status-card) {
		border-radius: var(--np-shape-corner-large);
	}

	.similar-status-inner {
		display: flex;
		align-items: center;
		gap: 0.75rem;
		padding: 1rem 1.25rem;
		color: var(--np-color-on-surface-variant);
		--np-icon-size: 1.25rem;
	}

	.similar-status-inner p {
		margin: 0;
		font-size: 0.875rem;
		line-height: 1.43;
	}

	.similar-masonry {
		display: flex;
		align-items: flex-start;
		width: 100%;
		min-width: 0;
	}

	.similar-column {
		flex: 1 1 0;
		display: flex;
		flex-direction: column;
		min-width: 0;
	}

	.similar-item {
		min-width: 0;
	}
</style>
