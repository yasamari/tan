<script lang="ts">
	import {
		Button,
		ButtonGroup,
		Dialog,
		IconButton,
		LoadingIndicator,
		Toolbar,
	} from 'noph-ui';
	import { Icon } from 'noph-ui/icons';
	import { ApiError } from '#lib/api/custom-fetch.ts';
	import {
		batchPermanentlyDeleteImages,
		batchRestoreImages,
		emptyTrash,
		listTrashedImages,
		permanentlyDeleteImage,
		restoreImage,
	} from '#lib/api/generated/endpoints.ts';
	import type {
		ImageSummaryResponse,
		ListTrashedImagesReason,
		TrashedImageResponse,
	} from '#lib/api/generated/model/index.ts';
	import {
		formatDateTime,
		formatDimensions,
		imageFileUrl,
	} from '#lib/api/media-url.ts';
	import { auth } from '#lib/auth/auth.svelte.ts';
	import { isTypingTarget } from '#lib/components/artwork/artwork-detail.ts';
	import EmptyState from '#lib/components/EmptyState.svelte';
	import MasonryGrid from '#lib/components/MasonryGrid.svelte';
	import { thumbHashToDataUrl } from '#lib/imaging/thumbhash.ts';
	import { libraryEvents } from '#lib/library/events.svelte.ts';
	import {
		GridSelectionController,
		runChunkedBatch,
	} from '#lib/library/selection.svelte.ts';
	import { isSafeRating, safeMode } from '#lib/settings/safe-mode.svelte.ts';
	import { selectionMode } from '#lib/ui/selection-mode.svelte.ts';
	import { toast } from '#lib/ui/toast.svelte.ts';
	import { goto } from '$app/navigation';

	const PAGE_LIMIT = 60;
	const selection = new GridSelectionController();

	let reasonFilter = $state<ListTrashedImagesReason>('all');
	let items = $state<TrashedImageResponse[]>([]);
	let totalCount = $state(0);
	let nextCursor = $state<string | undefined>(undefined);
	let loading = $state(true);
	let loadingMore = $state(false);
	let errorMessage = $state('');

	let busyIds = $state<Record<string, boolean>>({});
	let failedIds = $state<Record<string, boolean>>({});
	let loadedIds = $state<Record<string, boolean>>({});
	let deleteTarget = $state<TrashedImageResponse | null>(null);
	let deleteDialogOpen = $state(false);
	let deletingSingle = $state(false);

	let emptyDialogOpen = $state(false);
	let emptying = $state(false);

	let batchDeleteDialogOpen = $state(false);
	let batchBusy = $state<'restore' | 'delete' | null>(null);

	let loadSeq = 0;

	let visibleIds = $derived(items.map((item) => item.id));
	let allVisibleSelected = $derived(
		items.length > 0 &&
			items.every((item) => selection.selectedSet.has(item.id)),
	);

	$effect(() => {
		selectionMode.active = selection.active;
		return () => {
			selectionMode.active = false;
		};
	});

	let itemById = $derived.by(() => {
		const map = new Map<string, TrashedImageResponse>();
		for (const item of items) {
			map.set(item.id, item);
		}
		return map;
	});

	async function handleError(err: unknown, fallback: string): Promise<string> {
		if (err instanceof ApiError && err.status === 401) {
			auth.clearSession();
			await goto('/login', { replaceState: true });
			return '';
		}
		return err instanceof ApiError ? err.detail : fallback;
	}

	async function loadInitial(seq: number) {
		loading = true;
		errorMessage = '';
		try {
			const res = await listTrashedImages({
				reason: reasonFilter,
				limit: PAGE_LIMIT,
			});
			if (seq !== loadSeq) return;
			items = res.items;
			totalCount = res.total_count;
			nextCursor = res.next_cursor;
			selection.pruneToVisible(res.items.map((i) => i.id));
		} catch (err: unknown) {
			if (seq !== loadSeq) return;
			errorMessage = await handleError(err, 'ゴミ箱の読み込みに失敗しました');
		} finally {
			if (seq === loadSeq) {
				loading = false;
			}
		}
	}

	async function loadMore() {
		if (!nextCursor || loadingMore) return;
		loadingMore = true;
		const seq = loadSeq;
		try {
			const res = await listTrashedImages({
				reason: reasonFilter,
				cursor: nextCursor,
				limit: PAGE_LIMIT,
			});
			if (seq !== loadSeq) return;
			const existing = new Set(items.map((item) => item.id));
			items = [...items, ...res.items.filter((item) => !existing.has(item.id))];
			totalCount = res.total_count;
			nextCursor = res.next_cursor;
		} catch (err: unknown) {
			const msg = await handleError(err, '追加読み込みに失敗しました');
			if (msg) toast.show(msg);
		} finally {
			loadingMore = false;
		}
	}

	$effect(() => {
		const _reason = reasonFilter;
		void _reason;
		selection.clear();
		const seq = ++loadSeq;
		void loadInitial(seq);
	});

	function reasonBadgeLabel(reason?: string): string | null {
		if (reason === 'validation_real') return '実写';
		if (reason === 'validation_not_painting') return '対象外';
		return null;
	}

	function setBusy(id: string, busy: boolean) {
		if (busy) {
			busyIds = { ...busyIds, [id]: true };
		} else {
			const next = { ...busyIds };
			delete next[id];
			busyIds = next;
		}
	}

	async function handleRestore(item: TrashedImageResponse) {
		if (busyIds[item.id] || emptying) return;
		setBusy(item.id, true);
		try {
			await restoreImage(item.id);
			items = items.filter((entry) => entry.id !== item.id);
			selection.removeIds([item.id]);
			totalCount = Math.max(0, totalCount - 1);
			libraryEvents.notifyChanged();
			toast.show('作品を復元しました');
		} catch (err: unknown) {
			const msg = await handleError(err, '作品の復元に失敗しました');
			if (msg) toast.show(msg);
		} finally {
			setBusy(item.id, false);
		}
	}

	function openDeleteDialog(item: TrashedImageResponse) {
		if (busyIds[item.id] || emptying) return;
		deleteTarget = item;
		deleteDialogOpen = true;
	}

	async function confirmPermanentDelete() {
		if (!deleteTarget || deletingSingle) return;
		const target = deleteTarget;
		deletingSingle = true;
		setBusy(target.id, true);
		try {
			await permanentlyDeleteImage(target.id);
			items = items.filter((entry) => entry.id !== target.id);
			selection.removeIds([target.id]);
			totalCount = Math.max(0, totalCount - 1);
			deleteDialogOpen = false;
			deleteTarget = null;
			toast.show('作品を完全に削除しました');
		} catch (err: unknown) {
			const msg = await handleError(err, '完全削除に失敗しました');
			if (msg) toast.show(msg);
		} finally {
			deletingSingle = false;
			setBusy(target.id, false);
		}
	}

	async function confirmEmptyTrash() {
		if (emptying) return;
		emptying = true;
		try {
			const res = await emptyTrash();
			items = [];
			totalCount = 0;
			nextCursor = undefined;
			selection.clear();
			emptyDialogOpen = false;
			toast.show(
				res.deleted_count > 0
					? `${res.deleted_count} 件の作品を完全に削除しました`
					: 'ゴミ箱はすでに空です',
			);
		} catch (err: unknown) {
			const msg = await handleError(err, 'ゴミ箱を空にできませんでした');
			if (msg) toast.show(msg);
		} finally {
			emptying = false;
		}
	}

	function markLoaded(id: string, src: string) {
		libraryEvents.markUrlLoaded(src);
		if (!loadedIds[id]) {
			loadedIds = { ...loadedIds, [id]: true };
		}
	}

	function markFailed(id: string) {
		if (!failedIds[id]) {
			failedIds = { ...failedIds, [id]: true };
		}
	}

	function handleWindowKeydown(event: KeyboardEvent) {
		if (!selection.active || isTypingTarget(event.target)) return;
		if (
			event.key === 'Escape' &&
			!batchDeleteDialogOpen &&
			!deleteDialogOpen &&
			!emptyDialogOpen
		) {
			event.preventDefault();
			selection.clear();
			return;
		}
		if ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === 'a') {
			event.preventDefault();
			selection.selectAll(visibleIds);
		}
	}

	async function handleBatchRestore() {
		if (batchBusy || emptying || selection.count === 0) return;
		const targets = [...selection.selectedIds];
		batchBusy = 'restore';
		try {
			const results = await runChunkedBatch(targets, (chunk) =>
				batchRestoreImages({ image_ids: chunk }),
			);
			const restored = results.reduce((sum, r) => sum + r.restored_count, 0);
			const dropSet = new Set(targets);
			items = items.filter((entry) => !dropSet.has(entry.id));
			totalCount = Math.max(0, totalCount - restored);
			selection.clear();
			libraryEvents.notifyChanged();
			toast.show(`${restored} 件の作品を復元しました`);
		} catch (err: unknown) {
			const msg = await handleError(err, '一括復元に失敗しました');
			if (msg) toast.show(msg);
		} finally {
			batchBusy = null;
		}
	}

	async function confirmBatchPermanentDelete() {
		if (batchBusy || emptying || selection.count === 0) return;
		const targets = [...selection.selectedIds];
		batchBusy = 'delete';
		try {
			const results = await runChunkedBatch(targets, (chunk) =>
				batchPermanentlyDeleteImages({ image_ids: chunk }),
			);
			const deleted = results.reduce((sum, r) => sum + r.deleted_count, 0);
			const dropSet = new Set(targets);
			items = items.filter((entry) => !dropSet.has(entry.id));
			totalCount = Math.max(0, totalCount - deleted);
			batchDeleteDialogOpen = false;
			selection.clear();
			toast.show(`${deleted} 件の作品を完全に削除しました`);
		} catch (err: unknown) {
			const msg = await handleError(err, '一括完全削除に失敗しました');
			if (msg) toast.show(msg);
		} finally {
			batchBusy = null;
		}
	}
</script>

{#snippet trashCard(summary: ImageSummaryResponse)}
	{@const item = itemById.get(summary.id)}
	{#if item}
		{@const src = imageFileUrl(item.id, 'thumbnail')}
		{@const placeholder = thumbHashToDataUrl(item.thumbhash)}
		{@const hiddenBySafeMode = safeMode.enabled && !isSafeRating(item.rating)}
		{@const isLoaded =
			!hiddenBySafeMode &&
			(Boolean(loadedIds[item.id]) || libraryEvents.hasLoadedUrl(src))}
		{@const isFailed = !hiddenBySafeMode && Boolean(failedIds[item.id])}
		{@const isBusy =
			Boolean(busyIds[item.id]) || emptying || batchBusy !== null}
		{@const isSelected = selection.selectedSet.has(item.id)}
		{@const reasonLabel = reasonBadgeLabel(item.deleted_reason)}
		<div
			class={[
				'trash-card',
				isBusy && 'trash-card-busy',
				isSelected && 'trash-card-selected',
			]}
		>
			{#if selection.active}
				<button
					type="button"
					class="trash-card-select-overlay"
					aria-pressed={isSelected}
					aria-label={isSelected
						? `${item.original_filename} の選択を解除`
						: `${item.original_filename} を選択`}
					onclick={(event) => {
						selection.toggle(item.id, visibleIds, {
							shiftKey: event.shiftKey,
						});
					}}
				></button>
			{/if}
			<button
				type="button"
				class={[
					'trash-select-btn',
					(selection.active || isSelected) && 'trash-select-btn-visible',
					isSelected && 'trash-select-btn-checked',
				]}
				aria-pressed={isSelected}
				aria-label={isSelected
					? `${item.original_filename} の選択を解除`
					: `${item.original_filename} を選択`}
				title={isSelected ? '選択解除' : '選択（Shift+クリックで範囲選択）'}
				onclick={(event) => {
					event.stopPropagation();
					selection.toggle(item.id, visibleIds, { shiftKey: event.shiftKey });
				}}
			>
				<Icon>{isSelected ? 'check_circle' : 'radio_button_unchecked'}</Icon>
			</button>
			{#if reasonLabel}
				<span class="reason-badge">{reasonLabel}</span>
			{/if}
			{#if hiddenBySafeMode}
				{#if placeholder}
					<div
						class="card-placeholder"
						aria-hidden="true"
						style:background-image={`url("${placeholder}")`}
					></div>
				{/if}
				<div class="card-safe-overlay" aria-hidden="true">
					<Icon>shield</Icon>
				</div>
			{:else if !isFailed}
				{#if placeholder}
					<div
						class={['card-placeholder', isLoaded && 'card-placeholder-hidden']}
						aria-hidden="true"
						style:background-image={`url("${placeholder}")`}
					></div>
				{/if}
				<img
					{src}
					alt={item.original_filename}
					loading="lazy"
					decoding="async"
					class={['card-img', isLoaded && 'card-img-loaded']}
					onload={() => markLoaded(item.id, src)}
					onerror={() => markFailed(item.id)}
				>
			{:else}
				<div class="card-fallback" aria-hidden="true">
					<Icon>broken_image</Icon>
				</div>
			{/if}

			{#if !selection.active}
				<div class="card-actions">
					<IconButton
						type="button"
						variant="filled"
						aria-label="復元"
						title="復元"
						disabled={isBusy}
						onclick={(event) => {
							event.stopPropagation();
							void handleRestore(item);
						}}
					>
						<Icon>restore_from_trash</Icon>
					</IconButton>
					<IconButton
						type="button"
						variant="filled"
						aria-label="完全削除"
						title="完全削除"
						disabled={isBusy}
						onclick={(event) => {
							event.stopPropagation();
							openDeleteDialog(item);
						}}
					>
						<Icon>delete_forever</Icon>
					</IconButton>
				</div>
			{/if}

			<div class="card-overlay">
				<span class="card-filename" title={item.original_filename}>
					{item.original_filename}
				</span>
				<div class="card-meta">
					<span>{formatDimensions(item.width, item.height)}</span>
					<span>{formatDateTime(item.deleted_at)}</span>
				</div>
			</div>
		</div>
	{/if}
{/snippet}

<svelte:window onkeydown={handleWindowKeydown} />

<div class={['trash-page', selection.active && 'has-selection-bar']}>
	<div class="trash-toolbar">
		<ButtonGroup
			variant="connected"
			selection="single"
			required
			size="xs"
			value={reasonFilter}
			aria-label="ゴミ箱フィルタ"
		>
			<Button
				variant="tonal"
				value="all"
				onclick={() => {
					reasonFilter = 'all';
				}}
			>
				すべて
			</Button>
			<Button
				variant="tonal"
				value="auto"
				onclick={() => {
					reasonFilter = 'auto';
				}}
			>
				自動除外
			</Button>
			<Button
				variant="tonal"
				value="manual"
				onclick={() => {
					reasonFilter = 'manual';
				}}
			>
				手動削除
			</Button>
		</ButtonGroup>

		<div class="trash-toolbar-right">
			{#if !loading && items.length > 0}
				<Button
					variant={selection.active ? 'filled' : 'tonal'}
					size="xs"
					type="button"
					aria-pressed={selection.active}
					onclick={() => selection.toggleMode()}
				>
					{#snippet start()}
						<Icon>{selection.active ? 'check_box' : 'checklist'}</Icon>
					{/snippet}
					{selection.active ? `${selection.count}件選択` : '選択'}
				</Button>
			{/if}

			{#if !loading && totalCount > 0}
				<Button
					variant="tonal"
					size="xs"
					type="button"
					disabled={emptying || batchBusy !== null}
					onclick={() => {
						emptyDialogOpen = true;
					}}
				>
					{#snippet start()}
						<Icon>delete_forever</Icon>
					{/snippet}
					ゴミ箱を空にする
				</Button>
			{/if}
		</div>
	</div>

	{#if loading}
		<div class="trash-loading">
			<LoadingIndicator contained aria-label="ゴミ箱を読み込み中" />
		</div>
	{:else if errorMessage}
		<div class="trash-error" role="alert">
			<p>{errorMessage}</p>
			<Button
				variant="tonal"
				type="button"
				onclick={() => void loadInitial(++loadSeq)}
			>
				再試行
			</Button>
		</div>
	{:else if items.length === 0}
		<EmptyState
			icon="delete"
			headline="ゴミ箱は空です"
			description="削除した作品はここに移動され、復元または完全削除できます。"
		>
			{#snippet action()}
				<Button variant="tonal" href="/">ライブラリへ戻る</Button>
			{/snippet}
		</EmptyState>
	{:else}
		<MasonryGrid
			{items}
			hasMore={Boolean(nextCursor)}
			{loadingMore}
			onLoadMore={() => void loadMore()}
			renderItem={trashCard}
		/>

		{#if loadingMore}
			<div class="trash-loading-more">
				<LoadingIndicator contained aria-label="追加読み込み中" />
			</div>
		{/if}
	{/if}
	{#if selection.active}
		<div class="trash-batch-toolbar-anchor">
			<Toolbar
				variant="floating"
				placement="bottom"
				aria-label="選択したゴミ箱作品の操作"
			>
				<IconButton
					type="button"
					aria-label="選択を解除"
					title="選択解除 (Esc)"
					disabled={batchBusy !== null}
					onclick={() => selection.clear()}
				>
					<Icon>close</Icon>
				</IconButton>

				<span class="trash-selection-count">{selection.count}件選択</span>

				<IconButton
					type="button"
					aria-label={allVisibleSelected
						? '選択をクリア'
						: '表示中をすべて選択'}
					title={allVisibleSelected ? '選択をクリア' : '表示中をすべて選択'}
					disabled={batchBusy !== null || items.length === 0}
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

				<Button
					variant="tonal"
					shape="round"
					size="xs"
					type="button"
					loading={batchBusy === 'restore'}
					disabled={batchBusy !== null || selection.count === 0}
					onclick={() => void handleBatchRestore()}
				>
					{#snippet start()}
						<Icon>restore_from_trash</Icon>
					{/snippet}
					復元
				</Button>

				<Button
					variant="filled"
					shape="round"
					size="xs"
					type="button"
					disabled={batchBusy !== null || selection.count === 0}
					onclick={() => {
						batchDeleteDialogOpen = true;
					}}
				>
					{#snippet start()}
						<Icon>delete_forever</Icon>
					{/snippet}
					削除
				</Button>
			</Toolbar>
		</div>
	{/if}
</div>

<Dialog
	bind:open={batchDeleteDialogOpen}
	headline={`${selection.count}件の作品を完全に削除しますか？`}
	supportingText="選択した作品およびストレージ上のファイル・バリアント・タグ情報を完全に削除します。この操作は取り消せません。"
	closedby={batchBusy === 'delete' ? 'none' : 'any'}
>
	{#snippet actions()}
		<Button
			variant="text"
			type="button"
			disabled={batchBusy === 'delete'}
			onclick={() => {
				batchDeleteDialogOpen = false;
			}}
		>
			キャンセル
		</Button>
		<Button
			variant="filled"
			type="button"
			loading={batchBusy === 'delete'}
			loadingAriaLabel="削除中"
			disabled={batchBusy === 'delete'}
			onclick={() => void confirmBatchPermanentDelete()}
		>
			完全削除する
		</Button>
	{/snippet}
</Dialog>

<Dialog
	bind:open={deleteDialogOpen}
	headline="完全に削除しますか？"
	supportingText={deleteTarget
		? `「${deleteTarget.original_filename}」およびストレージ上のファイル・バリアント・タグ情報を完全に削除します。この操作は取り消せません。`
		: ''}
	closedby={deletingSingle ? 'none' : 'any'}
>
	{#snippet actions()}
		<Button
			variant="text"
			type="button"
			disabled={deletingSingle}
			onclick={() => {
				deleteDialogOpen = false;
			}}
		>
			キャンセル
		</Button>
		<Button
			variant="filled"
			type="button"
			loading={deletingSingle}
			loadingAriaLabel="削除中"
			disabled={deletingSingle}
			onclick={() => void confirmPermanentDelete()}
		>
			完全削除する
		</Button>
	{/snippet}
</Dialog>

<Dialog
	bind:open={emptyDialogOpen}
	headline="ゴミ箱を空にしますか？"
	supportingText={`ゴミ箱内の ${totalCount} 件の作品およびストレージ上のファイル・バリアント・タグ情報をすべて完全に削除します。この操作は取り消せません。`}
	closedby={emptying ? 'none' : 'any'}
>
	{#snippet actions()}
		<Button
			variant="text"
			type="button"
			disabled={emptying}
			onclick={() => {
				emptyDialogOpen = false;
			}}
		>
			キャンセル
		</Button>
		<Button
			variant="filled"
			type="button"
			loading={emptying}
			loadingAriaLabel="削除中"
			disabled={emptying}
			onclick={() => void confirmEmptyTrash()}
		>
			空にする
		</Button>
	{/snippet}
</Dialog>

<style>
	.trash-page {
		display: flex;
		flex-direction: column;
		gap: 0.875rem;
	}

	.trash-page.has-selection-bar {
		padding-bottom: 6.5rem;
	}

	.trash-toolbar {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		justify-content: space-between;
		gap: 0.75rem;
	}

	.trash-toolbar-right {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 0.5rem;
	}

	.trash-card-selected {
		box-shadow: inset 0 0 0 3px var(--np-color-primary);
		background-color: var(--np-color-primary-container);
	}

	.trash-card-select-overlay {
		position: absolute;
		inset: 0;
		z-index: 3;
		margin: 0;
		padding: 0;
		border: none;
		background: transparent;
		cursor: pointer;
	}

	.trash-select-btn {
		position: absolute;
		inset-block-start: 0.4375rem;
		inset-inline-start: 0.4375rem;
		z-index: 4;
		display: inline-flex;
		align-items: center;
		justify-content: center;
		width: 2rem;
		height: 2rem;
		padding: 0;
		border: none;
		border-radius: var(--np-shape-corner-full);
		background-color: rgba(11, 15, 18, 0.62);
		color: #fff;
		cursor: pointer;
		opacity: 0;
		backdrop-filter: blur(4px);
		transition:
			opacity var(--np-motion-expressive-fast-effects),
			background-color var(--np-motion-expressive-fast-effects);
		--np-icon-size: 1.375rem;
	}

	.trash-card:hover .trash-select-btn,
	.trash-card:focus-within .trash-select-btn,
	.trash-select-btn-visible {
		opacity: 1;
	}

	.trash-select-btn-checked {
		background-color: var(--np-color-primary);
		color: var(--np-color-on-primary);
	}

	.trash-select-btn-checked :global(.np-icon) {
		font-variation-settings: "FILL" 1;
	}

	.trash-batch-toolbar-anchor {
		position: fixed;
		inset-inline: 0;
		inset-block-end: calc(1rem + env(safe-area-inset-bottom));
		z-index: 15;
		display: flex;
		justify-content: center;
		pointer-events: none;
	}

	.trash-batch-toolbar-anchor :global(.np-toolbar) {
		position: static;
		pointer-events: auto;
		max-width: calc(100vw - 1rem);
	}

	.trash-selection-count {
		padding-inline: 0.25rem 0.375rem;
		font-size: 0.875rem;
		font-weight: 600;
		white-space: nowrap;
		color: var(--np-color-on-surface);
	}

	.reason-badge {
		position: absolute;
		inset-block-start: 0.5rem;
		inset-inline-start: 0.5rem;
		z-index: 3;
		padding: 0.18rem 0.5rem;
		border-radius: var(--np-shape-corner-full);
		background-color: rgba(11, 15, 18, 0.78);
		color: #ffd9d9;
		font-size: 0.6875rem;
		font-weight: 600;
		pointer-events: none;
	}

	.trash-select-btn-visible + .reason-badge,
	.trash-card:hover .reason-badge {
		inset-inline-start: 2.75rem;
	}

	.trash-loading,
	.trash-loading-more {
		display: flex;
		justify-content: center;
		padding: 3rem 1rem;
	}

	.trash-loading-more {
		padding: 1.5rem 1rem;
	}

	.trash-error {
		display: flex;
		flex-direction: column;
		align-items: center;
		gap: 0.75rem;
		padding: 3rem 1rem;
		color: var(--np-color-on-surface-variant);
	}

	.trash-error p {
		margin: 0;
	}

	.trash-card {
		position: relative;
		width: 100%;
		height: 100%;
		overflow: hidden;
		border-radius: var(--np-shape-corner-medium);
		background-color: var(--np-color-surface-container-high);
		color: #fff;
		isolation: isolate;
		transition: box-shadow var(--np-motion-expressive-fast-effects);
	}

	.trash-card:hover {
		box-shadow: var(--np-elevation-1);
	}

	.trash-card-busy {
		opacity: 0.65;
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

	.card-img-loaded {
		opacity: 1;
	}

	.trash-card:hover .card-img-loaded,
	.trash-card:focus-within .card-img-loaded {
		transform: scale(1.025);
	}

	.trash-card-selected .card-img,
	.trash-card-selected .card-placeholder {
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

	.card-actions {
		position: absolute;
		inset-block-start: 0.5rem;
		inset-inline-end: 0.5rem;
		z-index: 3;
		display: flex;
		align-items: center;
		gap: 0.25rem;
		opacity: 0;
		transition: opacity var(--np-motion-expressive-fast-effects);
		--np-icon-button-container-color: rgba(11, 15, 18, 0.72);
		--np-icon-button-icon-color: #f7fafe;
	}

	.trash-card:hover .card-actions,
	.trash-card:focus-within .card-actions {
		opacity: 1;
	}

	@media (hover: none) {
		.card-actions {
			opacity: 1;
		}
	}

	.card-overlay {
		position: absolute;
		inset-inline: 0;
		inset-block-end: 0;
		z-index: 2;
		display: flex;
		flex-direction: column;
		gap: 0.2rem;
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

	.trash-card:hover .card-overlay,
	.trash-card:focus-within .card-overlay {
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
</style>
