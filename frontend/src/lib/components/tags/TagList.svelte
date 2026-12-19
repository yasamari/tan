<script lang="ts">
	import { createWindowVirtualizer } from '@tanstack/svelte-virtual';
	import { onMount, untrack } from 'svelte';
	import type { TagSummaryResponse } from '#lib/api/generated/model/index.ts';
	import TagListItem from '#lib/components/tags/TagListItem.svelte';

	const MIN_COLUMN_WIDTH = 280;
	const MAX_COLUMNS = 3;
	const COLUMN_GAP = 24;
	const ROW_GAP = 12;
	const ROW_HEIGHT = 64;
	const PREFETCH_ROWS = 3;

	let {
		items,
		selectedSet,
		hasMore = false,
		loadingMore = false,
		onLoadMore,
		onToggleSelect,
		onEditCategory,
	}: {
		items: TagSummaryResponse[];
		selectedSet: ReadonlySet<string>;
		hasMore?: boolean;
		loadingMore?: boolean;
		onLoadMore?: () => void;
		onToggleSelect?: (tag: TagSummaryResponse) => void;
		onEditCategory?: (tag: TagSummaryResponse) => void;
	} = $props();

	let listElement = $state<HTMLUListElement | undefined>(undefined);
	let containerWidth = $state(0);
	let scrollMargin = $state(0);

	let columns = $derived.by(() => {
		if (containerWidth <= 0) return 1;
		return Math.min(
			MAX_COLUMNS,
			Math.max(
				1,
				Math.floor(
					(containerWidth + COLUMN_GAP) / (MIN_COLUMN_WIDTH + COLUMN_GAP),
				),
			),
		);
	});

	let columnWidth = $derived(
		containerWidth > 0
			? (containerWidth - COLUMN_GAP * (columns - 1)) / columns
			: MIN_COLUMN_WIDTH,
	);

	const virtualizer = createWindowVirtualizer<HTMLLIElement, string>({
		count: untrack(() => items.length),
		lanes: untrack(() => columns),
		gap: untrack(() => ROW_GAP),
		scrollMargin: untrack(() => scrollMargin),
		overscan: 3,
		estimateSize: () => ROW_HEIGHT,
		getItemKey: (index) => String(items[index]?.id ?? index),
	});

	function updateScrollMargin() {
		if (!listElement || typeof window === 'undefined') return;
		const next = Math.max(
			0,
			Math.round(listElement.getBoundingClientRect().top + window.scrollY),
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
		if (listElement?.parentElement) {
			observer.observe(listElement.parentElement);
		}
		window.addEventListener('resize', updateScrollMargin, { passive: true });
		return () => {
			observer.disconnect();
			window.removeEventListener('resize', updateScrollMargin);
		};
	});

	let prevLanes = untrack(() => columns);
	let prevScrollMargin = untrack(() => scrollMargin);
	let prevFirstId = untrack(() => items[0]?.id ?? '');
	let prevCount = untrack(() => items.length);

	$effect(() => {
		const currentCount = items.length;
		const currentLanes = columns;
		const currentMargin = scrollMargin;
		const currentFirstId = items[0]?.id ?? '';

		const layoutChanged =
			currentLanes !== prevLanes ||
			Math.abs(currentMargin - prevScrollMargin) >= 1;
		const datasetReplaced =
			currentFirstId !== prevFirstId || currentCount < prevCount;

		prevLanes = currentLanes;
		prevScrollMargin = currentMargin;
		prevFirstId = currentFirstId;
		prevCount = currentCount;

		untrack(() => {
			$virtualizer.setOptions({
				count: currentCount,
				lanes: currentLanes,
				gap: ROW_GAP,
				scrollMargin: currentMargin,
				estimateSize: () => ROW_HEIGHT,
				getItemKey: (index) => String(items[index]?.id ?? index),
			});
			if (layoutChanged || datasetReplaced) {
				$virtualizer.measure();
			}
		});
	});

	let virtualItems = $derived($virtualizer.getVirtualItems());
	let totalHeight = $derived(
		items.length === 0
			? 0
			: Math.max(0, $virtualizer.getTotalSize() - scrollMargin),
	);

	// Automatically load the next page as the user approaches the end of the list.
	$effect(() => {
		if (!hasMore || loadingMore || !onLoadMore || items.length === 0) return;
		const lastItem = virtualItems[virtualItems.length - 1];
		if (!lastItem) return;
		if (lastItem.index >= items.length - columns * PREFETCH_ROWS) {
			onLoadMore();
		}
	});
</script>

<ul
	bind:this={listElement}
	bind:clientWidth={containerWidth}
	class="tags-virtual-list"
	aria-label="タグ一覧"
	style={`height: ${totalHeight}px;`}
>
	{#each virtualItems as virtualItem (virtualItem.key)}
		{@const tag = items[virtualItem.index]}
		{#if tag}
			<TagListItem
				{tag}
				selected={selectedSet.has(tag.name)}
				{onToggleSelect}
				{onEditCategory}
				style={`width: ${columnWidth}px; transform: translate3d(${virtualItem.lane * (columnWidth + COLUMN_GAP)}px, ${virtualItem.start - scrollMargin}px, 0);`}
			/>
		{/if}
	{/each}
</ul>

<style>
	.tags-virtual-list {
		position: relative;
		width: 100%;
		min-width: 0;
		margin: 0;
		padding: 0;
		list-style: none;
	}

	.tags-virtual-list :global(.tag-item) {
		position: absolute;
		inset-block-start: 0;
		inset-inline-start: 0;
		will-change: transform;
	}
</style>
