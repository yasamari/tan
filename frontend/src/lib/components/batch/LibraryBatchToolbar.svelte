<script lang="ts">
	import { Button, Dialog, IconButton, Menu, MenuItem, Toolbar } from 'noph-ui';
	import { Icon } from 'noph-ui/icons';
	import { ApiError } from '#lib/api/custom-fetch.ts';
	import {
		batchFavoriteImages,
		batchRetagImages,
		batchTrashImages,
	} from '#lib/api/generated/endpoints.ts';
	import type { ImageSummaryResponse } from '#lib/api/generated/model/index.ts';
	import { downloadBatchArchive } from '#lib/api/media-url.ts';
	import { auth } from '#lib/auth/auth.svelte.ts';
	import { isTypingTarget } from '#lib/components/artwork/artwork-detail.ts';
	import BatchTagDialog from '#lib/components/batch/BatchTagDialog.svelte';
	import { libraryEvents } from '#lib/library/events.svelte.ts';
	import {
		expandSelectedImageIds,
		type GridSelectionController,
		runChunkedBatch,
	} from '#lib/library/selection.svelte.ts';
	import { selectionMode } from '#lib/ui/selection-mode.svelte.ts';
	import { toast } from '#lib/ui/toast.svelte.ts';
	import { goto } from '$app/navigation';

	let {
		selection,
		items,
		groupByPost = false,
		onItemsFavorited,
		onItemsTrashed,
		onTagsUpdated,
	}: {
		selection: GridSelectionController;
		items: readonly ImageSummaryResponse[];
		groupByPost?: boolean;
		onItemsFavorited?: (ids: string[], favorite: boolean) => void;
		onItemsTrashed?: (
			trashedSelectedIds: string[],
			expandedIds: string[],
		) => void;
		onTagsUpdated?: () => void;
	} = $props();

	let tagDialogOpen = $state(false);
	let trashDialogOpen = $state(false);
	let moreMenuAnchor = $state<HTMLElement | undefined>(undefined);
	let moreMenuOpen = $state(false);

	let busyAction = $state<'favorite' | 'zip' | 'retag' | 'trash' | null>(null);

	let visibleIds = $derived(items.map((item) => item.id));
	let allVisibleSelected = $derived(
		items.length > 0 &&
			items.every((item) => selection.selectedSet.has(item.id)),
	);

	let selectedItems = $derived(
		items.filter((item) => selection.selectedSet.has(item.id)),
	);
	let shouldFavorite = $derived(
		selectedItems.some((item) => !item.is_favorite),
	);
	let targetImageIds = $derived(
		expandSelectedImageIds(selection.selectedIds, groupByPost, (id) =>
			libraryEvents.getArtworkPages(id),
		),
	);

	// Hide mobile Upload FAB when selection mode owns the bottom edge.
	$effect(() => {
		selectionMode.active = selection.active;
		return () => {
			selectionMode.active = false;
		};
	});

	function handleWindowKeydown(event: KeyboardEvent) {
		if (!selection.active || isTypingTarget(event.target)) return;
		if (event.key === 'Escape' && !tagDialogOpen && !trashDialogOpen) {
			event.preventDefault();
			selection.clear();
			return;
		}
		if ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === 'a') {
			event.preventDefault();
			selection.selectAll(visibleIds);
		}
	}

	async function handleError(err: unknown, fallback: string) {
		if (err instanceof ApiError && err.status === 401) {
			auth.clearSession();
			await goto('/login', { replaceState: true });
			return;
		}
		toast.show(err instanceof ApiError ? err.detail : fallback);
	}

	async function handleBatchFavorite() {
		if (busyAction || targetImageIds.length === 0) return;
		const nextFavorite = shouldFavorite;
		const selectedSnapshot = [...selection.selectedIds];
		const expandedSnapshot = [...targetImageIds];
		busyAction = 'favorite';
		try {
			const results = await runChunkedBatch(expandedSnapshot, (chunk) =>
				batchFavoriteImages({
					image_ids: chunk,
					favorite: nextFavorite,
				}),
			);
			const updated = results.reduce((sum, r) => sum + r.updated_count, 0);
			const nowIso = nextFavorite ? new Date().toISOString() : undefined;
			for (const id of expandedSnapshot) {
				libraryEvents.updateImageFavorite(id, nextFavorite, nowIso);
			}
			onItemsFavorited?.(selectedSnapshot, nextFavorite);
			toast.show(
				nextFavorite
					? `${updated} 枚をお気に入りに追加しました`
					: `${updated} 枚のお気に入りを解除しました`,
			);
		} catch (err: unknown) {
			await handleError(err, '一括お気に入り更新に失敗しました');
		} finally {
			busyAction = null;
		}
	}

	async function handleBatchZipDownload() {
		if (busyAction || targetImageIds.length === 0) return;
		moreMenuOpen = false;
		if (targetImageIds.length > 500) {
			toast.show('ZIP一括ダウンロードは一度に最大500枚まで選択できます');
			return;
		}
		busyAction = 'zip';
		toast.show(`${targetImageIds.length} 枚のZIPアーカイブを準備しています...`);
		try {
			await downloadBatchArchive(targetImageIds);
			toast.show('ZIPダウンロードを開始しました');
		} catch (err: unknown) {
			await handleError(err, 'ZIPダウンロードに失敗しました');
		} finally {
			busyAction = null;
		}
	}

	async function handleBatchRetag() {
		if (busyAction || targetImageIds.length === 0) return;
		moreMenuOpen = false;
		busyAction = 'retag';
		try {
			const results = await runChunkedBatch(targetImageIds, (chunk) =>
				batchRetagImages({ image_ids: chunk }),
			);
			const enqueued = results.reduce((sum, r) => sum + r.enqueued_count, 0);
			toast.show(`${enqueued} 枚の再タグ付けジョブをキューに追加しました`);
		} catch (err: unknown) {
			await handleError(err, '再タグ付けジョブの投入に失敗しました');
		} finally {
			busyAction = null;
		}
	}

	async function confirmBatchTrash() {
		if (busyAction || targetImageIds.length === 0) return;
		const selectedSnapshot = [...selection.selectedIds];
		const expandedSnapshot = [...targetImageIds];
		busyAction = 'trash';
		try {
			const results = await runChunkedBatch(expandedSnapshot, (chunk) =>
				batchTrashImages({ image_ids: chunk }),
			);
			const trashedCount = results.reduce((sum, r) => sum + r.trashed_count, 0);
			trashDialogOpen = false;
			for (const id of expandedSnapshot) {
				libraryEvents.removeImageId(id);
			}
			selection.clear();
			onItemsTrashed?.(selectedSnapshot, expandedSnapshot);
			toast.show(`${trashedCount} 枚をゴミ箱に移動しました`);
		} catch (err: unknown) {
			await handleError(err, '一括ゴミ箱移動に失敗しました');
		} finally {
			busyAction = null;
		}
	}
</script>

<svelte:window onkeydown={handleWindowKeydown} />

{#if selection.active}
	<div class="batch-toolbar-anchor">
		<Toolbar
			variant="floating"
			placement="bottom"
			aria-label="選択した作品の操作"
		>
			<IconButton
				type="button"
				aria-label="選択モードを終了"
				title="選択解除 (Esc)"
				disabled={busyAction !== null}
				onclick={() => selection.clear()}
			>
				<Icon>close</Icon>
			</IconButton>

			<span class="batch-selection-count">{selection.count}件選択</span>

			<IconButton
				type="button"
				aria-label={allVisibleSelected ? '選択をクリア' : '表示中をすべて選択'}
				title={allVisibleSelected ? '選択をクリア' : '表示中をすべて選択'}
				disabled={busyAction !== null || items.length === 0}
				onclick={() => {
					if (allVisibleSelected) {
						selection.deselectAll();
					} else {
						selection.selectAll(visibleIds);
					}
				}}
			>
				<Icon>{allVisibleSelected ? 'deselect' : 'select_all'}</Icon>
			</IconButton>

			<IconButton
				type="button"
				aria-label={shouldFavorite
					? 'お気に入りに一括追加'
					: 'お気に入りを一括解除'}
				title={shouldFavorite ? 'お気に入りに一括追加' : 'お気に入りを一括解除'}
				disabled={busyAction !== null || selection.count === 0}
				onclick={() => void handleBatchFavorite()}
			>
				<Icon>{shouldFavorite ? 'favorite' : 'heart_broken'}</Icon>
			</IconButton>

			<IconButton
				type="button"
				aria-label="タグを一括編集"
				title="タグを一括編集"
				disabled={busyAction !== null || selection.count === 0}
				onclick={() => {
					tagDialogOpen = true;
				}}
			>
				<Icon>sell</Icon>
			</IconButton>

			<span class="batch-inline-zip">
				<IconButton
					type="button"
					aria-label="ZIPでダウンロード"
					title="ZIP一括ダウンロード"
					disabled={busyAction !== null || selection.count === 0}
					onclick={() => void handleBatchZipDownload()}
				>
					<Icon>folder_zip</Icon>
				</IconButton>
			</span>

			<IconButton
				type="button"
				aria-label="ゴミ箱へ移動"
				title="ゴミ箱へ一括移動"
				disabled={busyAction !== null || selection.count === 0}
				onclick={() => {
					trashDialogOpen = true;
				}}
			>
				<Icon>delete</Icon>
			</IconButton>

			<div class="batch-more-wrap">
				<IconButton
					bind:element={moreMenuAnchor}
					type="button"
					aria-label="その他の操作"
					title="その他の操作"
					disabled={busyAction !== null || selection.count === 0}
					onclick={() => {
						moreMenuOpen = !moreMenuOpen;
					}}
				>
					<Icon>more_vert</Icon>
				</IconButton>
				<Menu
					anchor={moreMenuAnchor}
					bind:open={moreMenuOpen}
					aria-label="その他の一括操作"
				>
					<MenuItem onclick={() => void handleBatchRetag()}>
						{#snippet start()}
							<Icon>auto_awesome</Icon>
						{/snippet}
						再タグ付けジョブを投入
					</MenuItem>
					<MenuItem onclick={() => void handleBatchZipDownload()}>
						{#snippet start()}
							<Icon>download</Icon>
						{/snippet}
						オリジナルをZIPダウンロード
					</MenuItem>
				</Menu>
			</div>
		</Toolbar>
	</div>
{/if}

<BatchTagDialog
	bind:open={tagDialogOpen}
	{targetImageIds}
	selectedDisplayCount={selection.count}
	onUpdated={() => {
		libraryEvents.notifyChanged();
		onTagsUpdated?.();
	}}
/>

<Dialog
	bind:open={trashDialogOpen}
	headline={`${selection.count}件の作品をゴミ箱に移動しますか？`}
	supportingText={targetImageIds.length !== selection.count
		? `選択中の投稿に含まれる合計 ${targetImageIds.length} 枚の画像をゴミ箱に移動します。ゴミ箱から復元できます。`
		: '選択した作品をゴミ箱に移動します。ゴミ箱からいつでも復元できます。'}
	closedby={busyAction === 'trash' ? 'none' : 'any'}
>
	{#snippet actions()}
		<Button
			variant="text"
			type="button"
			disabled={busyAction === 'trash'}
			onclick={() => {
				trashDialogOpen = false;
			}}
		>
			キャンセル
		</Button>
		<Button
			variant="filled"
			type="button"
			loading={busyAction === 'trash'}
			loadingAriaLabel="移動中"
			disabled={busyAction === 'trash'}
			onclick={() => void confirmBatchTrash()}
		>
			ゴミ箱に移動
		</Button>
	{/snippet}
</Dialog>

<style>
	.batch-toolbar-anchor {
		position: fixed;
		inset-inline: 0;
		inset-block-end: calc(1rem + env(safe-area-inset-bottom));
		z-index: 15;
		display: flex;
		justify-content: center;
		pointer-events: none;
	}

	@media (width < 600px) {
		.batch-toolbar-anchor {
			inset-block-end: calc(5.25rem + env(safe-area-inset-bottom));
		}
	}

	.batch-toolbar-anchor :global(.np-toolbar) {
		position: static;
		pointer-events: auto;
		max-width: calc(100vw - 1rem);
	}

	.batch-selection-count {
		padding-inline: 0.25rem 0.375rem;
		font-size: 0.875rem;
		font-weight: 600;
		white-space: nowrap;
		color: var(--np-color-on-surface);
	}

	.batch-more-wrap {
		position: relative;
		display: inline-flex;
	}

	.batch-inline-zip {
		display: inline-flex;
	}

	@media (width < 440px) {
		.batch-inline-zip {
			display: none;
		}
	}
</style>
