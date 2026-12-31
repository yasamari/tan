<script lang="ts">
	import { createWindowVirtualizer } from '@tanstack/svelte-virtual';
	import { onMount, type Snippet, untrack } from 'svelte';
	import type { ImageSummaryResponse } from '#lib/api/generated/model/index.ts';
	import ImageCard from '#lib/components/ImageCard.svelte';
	import type {
		LibraryDensity,
		LibraryNavContext,
	} from '#lib/library/events.svelte.ts';

	export type MasonryDensity = LibraryDensity;

	const TARGET_COLUMN_WIDTH: Record<MasonryDensity, number> = {
		compact: 200,
		comfortable: 264,
		large: 344,
	};

	let {
		items,
		density = 'comfortable',
		hasMore = false,
		loadingMore = false,
		onLoadMore,
		navContext,
		initialContainerWidth = 0,
		initialScrollMargin = 0,
		initialScrollY,
		onLayoutMetrics,
		showStackBadge = false,
		selectable = false,
		selectedSet,
		onToggleSelect,
		onToggleFavorite,
		renderItem,
	}: {
		items: ImageSummaryResponse[];
		density?: MasonryDensity;
		hasMore?: boolean;
		loadingMore?: boolean;
		onLoadMore?: () => void;
		navContext?: LibraryNavContext;
		initialContainerWidth?: number;
		initialScrollMargin?: number;
		initialScrollY?: number;
		onLayoutMetrics?: (containerWidth: number, scrollMargin: number) => void;
		showStackBadge?: boolean;
		selectable?: boolean;
		selectedSet?: ReadonlySet<string>;
		onToggleSelect?: (
			item: ImageSummaryResponse,
			options: { shiftKey: boolean },
		) => void;
		onToggleFavorite?: (item: ImageSummaryResponse) => void;
		renderItem?: Snippet<[ImageSummaryResponse]>;
	} = $props();

	let gridElement = $state<HTMLDivElement | undefined>(undefined);
	let containerWidth = $state(untrack(() => initialContainerWidth));
	let scrollMargin = $state(untrack(() => initialScrollMargin));

	let gap = $derived(containerWidth > 0 && containerWidth < 600 ? 10 : 14);

	let lanes = $derived.by(() => {
		if (containerWidth <= 0) return 2;
		const target = TARGET_COLUMN_WIDTH[density];
		const raw = Math.round((containerWidth + gap) / (target + gap));
		return Math.min(7, Math.max(2, raw));
	});

	let columnWidth = $derived(
		containerWidth > 0
			? Math.max(80, (containerWidth - gap * (lanes - 1)) / lanes)
			: 240,
	);

	function estimateItemHeight(index: number, colWidth: number): number {
		const item = items[index];
		if (!item) return Math.round(colWidth);
		const w = item.thumbnail_width ?? item.width;
		const h = item.thumbnail_height ?? item.height;
		if (!w || !h || w <= 0 || h <= 0) return Math.round(colWidth);
		const clampedRatio = Math.min(2.6, Math.max(0.38, h / w));
		return Math.max(84, Math.round(colWidth * clampedRatio));
	}

	const virtualizer = createWindowVirtualizer<HTMLDivElement, string>({
		count: untrack(() => items.length),
		lanes: untrack(() => lanes),
		gap: untrack(() => gap),
		scrollMargin: untrack(() => scrollMargin),
		overscan: 6,
		...(untrack(() => initialScrollY) !== undefined
			? { initialOffset: untrack(() => initialScrollY) }
			: {}),
		getItemKey: (index) => items[index]?.id ?? index,
		estimateSize: (index) => estimateItemHeight(index, columnWidth),
	});

	function updateScrollMargin() {
		if (!gridElement || typeof window === 'undefined') return;
		const next = Math.max(
			0,
			Math.round(gridElement.getBoundingClientRect().top + window.scrollY),
		);
		if (Math.abs(next - scrollMargin) >= 1) {
			scrollMargin = next;
		}
	}

	onMount(() => {
		updateScrollMargin();
		if (typeof window === 'undefined') return;

		const observer = new ResizeObserver(() => {
			updateScrollMargin();
		});
		if (gridElement?.parentElement) {
			observer.observe(gridElement.parentElement);
		}
		window.addEventListener('resize', updateScrollMargin, { passive: true });
		return () => {
			observer.disconnect();
			window.removeEventListener('resize', updateScrollMargin);
		};
	});

	let prevLanes = untrack(() => lanes);
	let prevColWidth = untrack(() => columnWidth);
	let prevGap = untrack(() => gap);
	let prevScrollMargin = untrack(() => scrollMargin);
	let prevFirstId = untrack(() => items[0]?.id ?? '');
	let prevCount = untrack(() => items.length);

	$effect(() => {
		const count = items.length;
		const currentLanes = lanes;
		const currentGap = gap;
		const currentColWidth = columnWidth;
		const currentMargin = scrollMargin;
		const currentFirstId = items[0]?.id ?? '';

		const layoutChanged =
			currentLanes !== prevLanes ||
			currentGap !== prevGap ||
			Math.abs(currentColWidth - prevColWidth) >= 0.5;
		const marginChanged = Math.abs(currentMargin - prevScrollMargin) >= 1;
		const datasetReplaced = currentFirstId !== prevFirstId || count < prevCount;

		prevLanes = currentLanes;
		prevGap = currentGap;
		prevColWidth = currentColWidth;
		prevScrollMargin = currentMargin;
		prevFirstId = currentFirstId;
		prevCount = count;

		untrack(() => {
			if (currentColWidth > 0 && containerWidth > 0) {
				onLayoutMetrics?.(containerWidth, currentMargin);
			}
			$virtualizer.setOptions({
				count,
				lanes: currentLanes,
				gap: currentGap,
				scrollMargin: currentMargin,
				getItemKey: (index) => items[index]?.id ?? index,
				estimateSize: (index) => estimateItemHeight(index, currentColWidth),
			});
			if (layoutChanged || marginChanged || datasetReplaced) {
				$virtualizer.measure();
			}
		});
	});

	let virtualItems = $derived($virtualizer.getVirtualItems());
	let maxVisibleEnd = $derived.by(() => {
		let max = 0;
		for (const virtualItem of virtualItems) {
			const end = virtualItem.start - scrollMargin + virtualItem.size;
			if (end > max) max = end;
		}
		return max;
	});
	let totalHeight = $derived(
		items.length === 0
			? 0
			: Math.max(0, $virtualizer.getTotalSize() - scrollMargin, maxVisibleEnd),
	);

	export function getScrollOffsetForImage(imageId: string): number | null {
		const index = items.findIndex((item) => item.id === imageId);
		if (index < 0) return null;
		const offset = $virtualizer.getOffsetForIndex(index, 'center');
		return offset ? offset[0] : null;
	}

	// Prefetch the next page as the user approaches the end of the virtualized masonry list.
	$effect(() => {
		if (!hasMore || loadingMore || !onLoadMore || items.length === 0) return;
		const lastItem = virtualItems[virtualItems.length - 1];
		if (!lastItem) return;
		if (lastItem.index >= items.length - lanes * 3) {
			onLoadMore();
		}
	});
</script>

<div
	bind:this={gridElement}
	bind:clientWidth={containerWidth}
	class="masonry-grid"
	style={`height: ${totalHeight}px;`}
>
	{#each virtualItems as virtualItem (virtualItem.key)}
		{@const item = items[virtualItem.index]}
		{#if item}
			{@const left = virtualItem.lane * (columnWidth + gap)}
			{@const top = virtualItem.start - scrollMargin}
			<div
				class="masonry-item"
				style={`width: ${columnWidth}px; height: ${virtualItem.size}px; transform: translate3d(${left}px, ${top}px, 0);`}
			>
				{#if renderItem}
					{@render renderItem(item)}
				{:else}
					<ImageCard
						{item}
						fillHeight
						{navContext}
						{showStackBadge}
						{selectable}
						selected={selectedSet?.has(item.id) ?? false}
						{onToggleSelect}
						{onToggleFavorite}
					/>
				{/if}
			</div>
		{/if}
	{/each}
</div>

<style>
	.masonry-grid {
		position: relative;
		width: 100%;
		min-width: 0;
	}

	.masonry-item {
		position: absolute;
		inset-block-start: 0;
		inset-inline-start: 0;
		will-change: transform;
	}
</style>
