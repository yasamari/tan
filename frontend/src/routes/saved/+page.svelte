<script lang="ts">
	import {
		AppBar,
		Button,
		ButtonGroup,
		Dialog,
		IconButton,
		LoadingIndicator,
		Menu,
		MenuItem,
	} from 'noph-ui';
	import { Icon } from 'noph-ui/icons';
	import { untrack } from 'svelte';
	import { ApiError } from '#lib/api/custom-fetch.ts';
	import {
		batchFavoriteImages,
		favoriteImage,
		listArtworks,
		listImages,
		unfavoriteImage,
	} from '#lib/api/generated/endpoints.ts';
	import type {
		ImageSummaryResponse,
		ListImagesSort,
		SavedSearchResponse,
	} from '#lib/api/generated/model/index.ts';
	import { auth } from '#lib/auth/auth.svelte.ts';
	import { artworkSummaryToImageSummary } from '#lib/components/artwork/artwork-detail.ts';
	import LibraryBatchToolbar from '#lib/components/batch/LibraryBatchToolbar.svelte';
	import EmptyState from '#lib/components/EmptyState.svelte';
	import MasonryGrid, {
		type MasonryDensity,
	} from '#lib/components/MasonryGrid.svelte';
	import SavedSearchCard from '#lib/components/saved/SavedSearchCard.svelte';
	import SavedSearchDialog from '#lib/components/saved/SavedSearchDialog.svelte';
	import { libraryEvents } from '#lib/library/events.svelte.ts';
	import {
		generateShuffleSeed,
		LIBRARY_SORT_LABELS,
		type LibraryGroupBy,
		type LibrarySortKey,
		VALID_LIBRARY_SORTS,
	} from '#lib/library/search-url.ts';
	import { GridSelectionController } from '#lib/library/selection.svelte.ts';
	import { savedSearchesStore } from '#lib/saved/saved-searches.svelte.ts';
	import { safeMode } from '#lib/settings/safe-mode.svelte.ts';
	import { toast } from '#lib/ui/toast.svelte.ts';
	import { goto } from '$app/navigation';
	import { page } from '$app/state';

	type SavedTab = 'all' | 'searches' | 'favorites';

	const favSelection = new GridSelectionController();

	function parseTab(raw: string | null): SavedTab {
		if (raw === 'searches' || raw === 'favorites') return raw;
		return 'all';
	}

	let activeTab = $state<SavedTab>(
		parseTab(untrack(() => page.url.searchParams.get('tab'))),
	);
	let groupBy = $state<LibraryGroupBy>('none');
	let sort = $state<LibrarySortKey>('favorited_newest');
	let seed = $state('');
	let density = $state<MasonryDensity>('comfortable');

	let savedLoading = $state(true);
	let savedError = $state('');

	let favItems = $state<ImageSummaryResponse[]>([]);
	let favNextCursor = $state<string | undefined>(undefined);
	let favLoading = $state(true);
	let favLoadingMore = $state(false);
	let favError = $state('');

	let dialogOpen = $state(false);
	let editingSearch = $state<SavedSearchResponse | null>(null);
	let deleteTarget = $state<SavedSearchResponse | null>(null);
	let deleteDialogOpen = $state(false);
	let deletingSearch = $state(false);
	let reordering = $state(false);

	let sortMenuAnchor = $state<HTMLElement | undefined>(undefined);
	let sortMenuOpen = $state(false);

	let favSeq = 0;
	let lastSafeMode = untrack(() => safeMode.enabled);
	let lastRevision = untrack(() => libraryEvents.revision);

	let savedItems = $derived(savedSearchesStore.items);
	let favoritesCount = $derived(savedSearchesStore.favoritesCount);
	let showSearchesSection = $derived(
		activeTab === 'all' || activeTab === 'searches',
	);
	let showFavoritesSection = $derived(
		activeTab === 'all' || activeTab === 'favorites',
	);
	let visibleFavIds = $derived(favItems.map((item) => item.id));

	function buildSavedReturnUrl(tab: SavedTab): string {
		return tab === 'all' ? '/saved' : `/saved?tab=${tab}`;
	}

	function selectTab(next: SavedTab) {
		if (activeTab === next) return;
		activeTab = next;
		if (next === 'searches') {
			favSelection.clear();
		}
		void goto(buildSavedReturnUrl(next), { replace: true, reset: false });
	}

	$effect(() => {
		const tabFromUrl = parseTab(page.url.searchParams.get('tab'));
		if (tabFromUrl !== activeTab) {
			activeTab = tabFromUrl;
		}
	});

	async function loadSavedSearches() {
		savedLoading = !savedSearchesStore.loaded;
		savedError = '';
		try {
			await savedSearchesStore.refresh({
				includePreview: true,
				safeMode: safeMode.enabled,
			});
		} catch (err: unknown) {
			if (err instanceof ApiError && err.status === 401) {
				auth.clearSession();
				await goto('/login', { replaceState: true });
				return;
			}
			savedError =
				err instanceof ApiError
					? err.detail
					: '保存した検索の読み込みに失敗しました';
		} finally {
			savedLoading = false;
		}
	}

	function buildFavParams(cursor?: string) {
		return {
			favorites_only: true,
			safe_mode: safeMode.enabled || undefined,
			sort: sort as ListImagesSort,
			seed: sort === 'shuffle' && seed ? seed : undefined,
			cursor,
			limit: 60,
		};
	}

	async function fetchFavoritesPage(cursor?: string): Promise<{
		items: ImageSummaryResponse[];
		nextCursor?: string;
	}> {
		const params = buildFavParams(cursor);
		if (groupBy === 'post') {
			const res = await listArtworks(params);
			libraryEvents.rememberArtworkPages(res.items);
			return {
				items: res.items.map(artworkSummaryToImageSummary),
				nextCursor: res.next_cursor,
			};
		}
		const res = await listImages(params);
		return {
			items: res.items,
			nextCursor: res.next_cursor,
		};
	}

	async function loadFavorites(keepItems = false) {
		const seq = ++favSeq;
		favError = '';
		favLoadingMore = false;
		if (!keepItems || favItems.length === 0) {
			favLoading = true;
		}

		try {
			const res = await fetchFavoritesPage();
			if (seq !== favSeq) return;
			favItems = res.items;
			favNextCursor = res.nextCursor;
			favSelection.pruneToVisible(res.items.map((i) => i.id));
			const returnUrl = buildSavedReturnUrl(activeTab);
			libraryEvents.setNavContext(
				res.items.map((i) => i.id),
				returnUrl,
			);
			libraryEvents.setNavPagination(
				returnUrl,
				groupBy === 'post' ? 'artworks' : 'images',
				buildFavParams(),
				res.nextCursor,
			);
		} catch (err: unknown) {
			if (seq !== favSeq) return;
			if (err instanceof ApiError && err.status === 401) {
				auth.clearSession();
				await goto('/login', { replaceState: true });
				return;
			}
			favError =
				err instanceof ApiError
					? err.detail
					: 'お気に入りの読み込みに失敗しました';
		} finally {
			if (seq === favSeq) {
				favLoading = false;
			}
		}
	}

	async function loadMoreFavorites() {
		if (!favNextCursor || favLoadingMore || favLoading) return;
		const seq = favSeq;
		favLoadingMore = true;
		try {
			const res = await fetchFavoritesPage(favNextCursor);
			if (seq !== favSeq) return;
			const existing = new Set(favItems.map((i) => i.id));
			favItems = [...favItems, ...res.items.filter((i) => !existing.has(i.id))];
			favNextCursor = res.nextCursor;
			const returnUrl = buildSavedReturnUrl(activeTab);
			libraryEvents.setNavContext(
				favItems.map((i) => i.id),
				returnUrl,
			);
			libraryEvents.setNavPagination(
				returnUrl,
				groupBy === 'post' ? 'artworks' : 'images',
				buildFavParams(),
				res.nextCursor,
			);
		} catch (err: unknown) {
			if (err instanceof ApiError && err.status === 401) {
				auth.clearSession();
				await goto('/login', { replaceState: true });
			}
		} finally {
			if (seq === favSeq) {
				favLoadingMore = false;
			}
		}
	}

	// Initial load on mount.
	$effect(() => {
		untrack(() => {
			void loadSavedSearches();
			void loadFavorites(false);
		});
	});

	// Reload when Safe Mode changes.
	$effect(() => {
		const currentSafe = safeMode.enabled;
		if (currentSafe === lastSafeMode) return;
		lastSafeMode = currentSafe;
		favSelection.clear();
		void loadSavedSearches();
		void loadFavorites(false);
	});

	// Refresh when library mutations occur.
	$effect(() => {
		const rev = libraryEvents.revision;
		if (rev === lastRevision) return;
		lastRevision = rev;
		void loadSavedSearches();
		void loadFavorites(true);
	});

	function openCreateDialog() {
		editingSearch = null;
		dialogOpen = true;
	}

	function openEditDialog(item: SavedSearchResponse) {
		editingSearch = item;
		dialogOpen = true;
	}

	async function moveSearch(item: SavedSearchResponse, delta: -1 | 1) {
		if (reordering) return;
		const idx = savedItems.findIndex((s) => s.id === item.id);
		const targetIdx = idx + delta;
		if (idx < 0 || targetIdx < 0 || targetIdx >= savedItems.length) return;

		const nextOrder = savedItems.map((s) => s.id);
		const [moved] = nextOrder.splice(idx, 1);
		nextOrder.splice(targetIdx, 0, moved);

		reordering = true;
		try {
			await savedSearchesStore.reorder(nextOrder);
			void loadSavedSearches();
		} catch (err: unknown) {
			if (err instanceof ApiError && err.status === 401) {
				auth.clearSession();
				await goto('/login', { replaceState: true });
				return;
			}
			toast.show(
				err instanceof ApiError ? err.detail : '並び替えに失敗しました',
			);
		} finally {
			reordering = false;
		}
	}

	function requestDeleteSearch(item: SavedSearchResponse) {
		deleteTarget = item;
		deleteDialogOpen = true;
	}

	async function confirmDeleteSearch() {
		if (!deleteTarget || deletingSearch) return;
		const target = deleteTarget;
		deletingSearch = true;
		try {
			await savedSearchesStore.remove(target.id);
			deleteDialogOpen = false;
			deleteTarget = null;
			toast.show(`「${target.name}」を削除しました`);
		} catch (err: unknown) {
			if (err instanceof ApiError && err.status === 401) {
				auth.clearSession();
				await goto('/login', { replaceState: true });
				return;
			}
			toast.show(err instanceof ApiError ? err.detail : '削除に失敗しました');
		} finally {
			deletingSearch = false;
		}
	}

	function handleSortSelect(next: LibrarySortKey) {
		sortMenuOpen = false;
		if (!VALID_LIBRARY_SORTS.has(next)) return;
		if (next === 'shuffle') {
			sort = 'shuffle';
			seed = generateShuffleSeed();
			favSelection.clear();
			void loadFavorites(false);
			return;
		}
		if (sort === next) return;
		sort = next;
		seed = '';
		favSelection.clear();
		void loadFavorites(false);
	}

	function toggleGroupBy() {
		groupBy = groupBy === 'post' ? 'none' : 'post';
		favSelection.clear();
		void loadFavorites(false);
	}

	async function handleCardToggleFavorite(item: ImageSummaryResponse) {
		const nextFav = !item.is_favorite;
		try {
			if (nextFav) {
				const res = await favoriteImage(item.id);
				libraryEvents.updateImageFavorite(
					item.id,
					res.is_favorite,
					res.favorited_at,
				);
				favItems = favItems.map((entry) =>
					entry.id === item.id
						? {
								...entry,
								is_favorite: true,
								favorited_at: res.favorited_at,
							}
						: entry,
				);
			} else {
				const pages =
					groupBy === 'post'
						? libraryEvents.getArtworkPages(item.id)
						: undefined;
				const favPageIds =
					pages && pages.length > 1
						? pages.filter((p) => p.is_favorite).map((p) => p.id)
						: [];
				const targetIds = favPageIds.length > 0 ? favPageIds : [item.id];
				let removedCount = 1;
				if (targetIds.length > 1) {
					const res = await batchFavoriteImages({
						image_ids: targetIds,
						favorite: false,
					});
					removedCount = res.updated_count;
				} else {
					await unfavoriteImage(targetIds[0]);
				}
				for (const targetId of targetIds) {
					libraryEvents.updateImageFavorite(targetId, false);
				}
				favItems = favItems.filter((entry) => entry.id !== item.id);
				favSelection.removeIds([item.id]);
				savedSearchesStore.favoritesCount = Math.max(
					0,
					savedSearchesStore.favoritesCount - removedCount,
				);
				toast.show('お気に入りを解除しました');
			}
		} catch (err: unknown) {
			if (err instanceof ApiError && err.status === 401) {
				auth.clearSession();
				await goto('/login', { replaceState: true });
				return;
			}
			toast.show(
				err instanceof ApiError ? err.detail : 'お気に入りの更新に失敗しました',
			);
		}
	}
</script>

<div class="saved-page">
	<AppBar variant="small" class="saved-app-bar">
		{#snippet leading()}
			<div class="saved-heading">
				<h1 class="saved-title">保存済み</h1>
			</div>
		{/snippet}
		{#snippet trailing()}
			<Button
				variant="tonal"
				size="xs"
				type="button"
				onclick={openCreateDialog}
			>
				{#snippet start()}
					<Icon>bookmark_add</Icon>
				{/snippet}
				検索条件を作成
			</Button>
		{/snippet}
	</AppBar>

	<div class={['saved-body', favSelection.active && 'has-selection-bar']}>
		<div class="saved-top-bar">
			<ButtonGroup
				variant="connected"
				selection="single"
				required
				size="xs"
				value={activeTab}
				aria-label="表示セクション切替"
			>
				<Button variant="tonal" value="all" onclick={() => selectTab('all')}>
					すべて
				</Button>
				<Button
					variant="tonal"
					value="searches"
					onclick={() => selectTab('searches')}
				>
					保存した検索 ({savedItems.length})
				</Button>
				<Button
					variant="tonal"
					value="favorites"
					onclick={() => selectTab('favorites')}
				>
					お気に入り ({favoritesCount})
				</Button>
			</ButtonGroup>

			<div class="saved-top-controls">
				<IconButton
					variant={safeMode.enabled ? 'filled' : 'tonal'}
					size="xs"
					type="button"
					aria-pressed={safeMode.enabled}
					title={safeMode.enabled
						? 'セーフモード: オン（全年齢のみ表示）'
						: 'セーフモード: オフ'}
					aria-label={safeMode.enabled
						? 'セーフモードをオフにする'
						: 'セーフモードをオンにする'}
					onclick={() => safeMode.toggle()}
				>
					<Icon>shield</Icon>
				</IconButton>
			</div>
		</div>

		{#if showSearchesSection}
			<section class="saved-section" aria-labelledby="saved-searches-heading">
				<div class="section-header">
					<div class="section-title-group">
						<Icon>bookmarks</Icon>
						<h2 id="saved-searches-heading">保存した検索</h2>
						<span class="section-count">{savedItems.length}件</span>
					</div>
				</div>

				{#if savedLoading && savedItems.length === 0}
					<div class="section-loading">
						<LoadingIndicator contained aria-label="保存した検索を読み込み中" />
					</div>
				{:else if savedError}
					<div class="section-error" role="alert">
						<p>{savedError}</p>
						<Button
							variant="tonal"
							type="button"
							onclick={() => void loadSavedSearches()}
						>
							再試行
						</Button>
					</div>
				{:else if savedItems.length === 0}
					{#if activeTab === 'searches'}
						<EmptyState
							icon="bookmarks"
							headline="保存した検索はありません"
							description="ライブラリの検索条件を保存すると、ここからワンタップで作品を呼び出せます。"
						>
							{#snippet action()}
								<Button
									variant="filled"
									type="button"
									onclick={openCreateDialog}
								>
									{#snippet start()}
										<Icon>bookmark_add</Icon>
									{/snippet}
									検索条件を作成
								</Button>
							{/snippet}
						</EmptyState>
					{:else}
						<div class="saved-inline-empty">
							<p>
								よく使うタグやキーワード条件を保存しておくと、ここや検索バーからすぐに開けます。
							</p>
							<Button
								variant="tonal"
								size="xs"
								type="button"
								onclick={openCreateDialog}
							>
								{#snippet start()}
									<Icon>add</Icon>
								{/snippet}
								作成する
							</Button>
						</div>
					{/if}
				{:else}
					<div class="saved-cards-grid">
						{#each savedItems as item, idx (item.id)}
							<SavedSearchCard
								{item}
								canMoveUp={idx > 0}
								canMoveDown={idx < savedItems.length - 1}
								onEdit={openEditDialog}
								onMoveUp={(s) => void moveSearch(s, -1)}
								onMoveDown={(s) => void moveSearch(s, 1)}
								onDelete={requestDeleteSearch}
							/>
						{/each}
					</div>
				{/if}
			</section>
		{/if}

		{#if showFavoritesSection}
			<section class="saved-section" aria-labelledby="favorites-heading">
				<div class="section-header">
					<div class="section-title-group">
						<span class="fav-section-icon"><Icon>favorite</Icon></span>
						<h2 id="favorites-heading">お気に入り</h2>
						<span class="section-count"
							>{favoritesCount.toLocaleString()}件</span
						>
					</div>

					<div class="favorites-controls">
						{#if favItems.length > 0}
							<Button
								variant={favSelection.active ? 'filled' : 'tonal'}
								size="xs"
								type="button"
								aria-pressed={favSelection.active}
								title="複数選択モード"
								onclick={() => favSelection.toggleMode()}
							>
								{#snippet start()}
									<Icon>{favSelection.active ? 'check_box' : 'checklist'}</Icon>
								{/snippet}
								{favSelection.active ? `${favSelection.count}件選択` : '選択'}
							</Button>
						{/if}

						<Button
							variant={groupBy === 'post' ? 'filled' : 'tonal'}
							size="xs"
							type="button"
							title="同一投稿の複数画像をまとめて表示"
							onclick={toggleGroupBy}
						>
							{#snippet start()}
								<Icon>layers</Icon>
							{/snippet}
							投稿まとめ
						</Button>

						<div class="sort-menu-wrap">
							<Button
								bind:element={sortMenuAnchor}
								variant="tonal"
								size="xs"
								type="button"
								onclick={() => {
									sortMenuOpen = !sortMenuOpen;
								}}
							>
								{#snippet start()}
									<Icon>{sort === 'shuffle' ? 'shuffle' : 'sort'}</Icon>
								{/snippet}
								{LIBRARY_SORT_LABELS[sort]}
							</Button>
							<Menu
								anchor={sortMenuAnchor}
								bind:open={sortMenuOpen}
								aria-label="お気に入りの並び替え"
							>
								{#each Object.entries(
									LIBRARY_SORT_LABELS,
								) as [value, label] (value)}
									<MenuItem
										role="menuitemradio"
										selected={sort === value}
										aria-checked={sort === value}
										onclick={() => handleSortSelect(value as LibrarySortKey)}
									>
										{#snippet start()}
											{#if sort === value}
												<Icon>check</Icon>
											{/if}
										{/snippet}
										{label}
									</MenuItem>
								{/each}
							</Menu>
						</div>

						<ButtonGroup
							variant="connected"
							selection="single"
							required
							size="xs"
							bind:value={density}
							aria-label="表示密度"
							class="density-group"
						>
							<IconButton
								variant="tonal"
								value="compact"
								title="コンパクト"
								aria-label="コンパクト表示"
							>
								<Icon>grid_on</Icon>
							</IconButton>
							<IconButton
								variant="tonal"
								value="comfortable"
								title="標準"
								aria-label="標準表示"
							>
								<Icon>grid_view</Icon>
							</IconButton>
							<IconButton
								variant="tonal"
								value="large"
								title="大"
								aria-label="大きい表示"
							>
								<Icon>view_agenda</Icon>
							</IconButton>
						</ButtonGroup>
					</div>
				</div>

				{#if favLoading}
					<div class="section-loading">
						<LoadingIndicator contained aria-label="お気に入りを読み込み中" />
					</div>
				{:else if favError}
					<div class="section-error" role="alert">
						<p>{favError}</p>
						<Button
							variant="tonal"
							type="button"
							onclick={() => void loadFavorites(false)}
						>
							再試行
						</Button>
					</div>
				{:else if favItems.length === 0}
					<EmptyState
						icon="favorite"
						headline="お気に入りの作品はまだありません"
						description="作品詳細画面や一覧のハートアイコンからお気に入りに登録すると、ここに表示されます。"
					>
						{#snippet action()}
							<Button variant="tonal" href="/">ライブラリを見る</Button>
						{/snippet}
					</EmptyState>
				{:else}
					<MasonryGrid
						items={favItems}
						{density}
						hasMore={Boolean(favNextCursor)}
						loadingMore={favLoadingMore}
						onLoadMore={() => void loadMoreFavorites()}
						navContext={libraryEvents.navContext}
						showStackBadge={groupBy === 'post'}
						selectable={favSelection.active}
						selectedSet={favSelection.selectedSet}
						onToggleSelect={(item, opts) =>
							favSelection.toggle(item.id, visibleFavIds, opts)}
						onToggleFavorite={(item) => void handleCardToggleFavorite(item)}
					/>

					{#if favLoadingMore}
						<div class="section-loading-more">
							<LoadingIndicator aria-label="さらに読み込み中" />
						</div>
					{/if}
				{/if}
			</section>
		{/if}
	</div>
</div>

<LibraryBatchToolbar
	selection={favSelection}
	items={favItems}
	groupByPost={groupBy === 'post'}
	onItemsFavorited={(ids, favorite) => {
		if (!favorite) {
			const dropSet = new Set(ids);
			favItems = favItems.filter((item) => !dropSet.has(item.id));
			favSelection.removeIds(ids);
			void loadSavedSearches();
			return;
		}
		void loadSavedSearches();
	}}
	onItemsTrashed={(selectedIds, expandedIds) => {
		const dropSet = new Set([...selectedIds, ...expandedIds]);
		favItems = favItems.filter((item) => !dropSet.has(item.id));
		void loadSavedSearches();
	}}
	onTagsUpdated={() => {
		void loadSavedSearches();
	}}
/>

<SavedSearchDialog
	bind:open={dialogOpen}
	editing={editingSearch}
	onSaved={() => {
		void loadSavedSearches();
	}}
/>

<Dialog
	bind:open={deleteDialogOpen}
	headline="保存した検索を削除しますか？"
	supportingText={deleteTarget
		? `「${deleteTarget.name}」を削除します。ライブラリ内の画像自体は削除されません。`
		: ''}
	closedby={deletingSearch ? 'none' : 'any'}
>
	{#snippet actions()}
		<Button
			variant="text"
			type="button"
			disabled={deletingSearch}
			onclick={() => {
				deleteDialogOpen = false;
			}}
		>
			キャンセル
		</Button>
		<Button
			variant="filled"
			type="button"
			loading={deletingSearch}
			loadingAriaLabel="削除中"
			disabled={deletingSearch}
			onclick={() => void confirmDeleteSearch()}
		>
			削除する
		</Button>
	{/snippet}
</Dialog>

<style>
	.saved-page {
		display: flex;
		flex-direction: column;
		min-height: 100%;
	}

	.saved-page :global(.saved-app-bar .np-app-bar-row) {
		padding-inline: 1.5rem;
	}

	@media (width < 600px) {
		.saved-page :global(.saved-app-bar .np-app-bar-row) {
			padding-inline: 0.75rem;
		}
	}

	.saved-heading {
		display: flex;
		align-items: baseline;
		gap: 0.625rem;
	}

	.saved-title {
		margin: 0;
		font-size: 1.375rem;
		line-height: 1.75rem;
		font-weight: 400;
		color: var(--np-color-on-surface);
	}

	.saved-body {
		display: flex;
		flex-direction: column;
		gap: 1.5rem;
		padding: 0.5rem 1.5rem 2.5rem;
	}

	.saved-body.has-selection-bar {
		padding-bottom: 6.5rem;
	}

	@media (width < 600px) {
		.saved-body {
			padding: 0.375rem 0.75rem 1.5rem;
			gap: 1.25rem;
		}
	}

	.saved-top-bar {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		justify-content: space-between;
		gap: 0.75rem;
	}

	.saved-top-controls {
		display: flex;
		align-items: center;
		gap: 0.5rem;
	}

	.saved-section {
		display: flex;
		flex-direction: column;
		gap: 0.875rem;
	}

	.section-header {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		justify-content: space-between;
		gap: 0.75rem;
	}

	.section-title-group {
		display: flex;
		align-items: center;
		gap: 0.5rem;
		color: var(--np-color-on-surface);
	}

	.section-title-group h2 {
		margin: 0;
		font-size: 1.0625rem;
		font-weight: 600;
		line-height: 1.5rem;
	}

	.section-count {
		font-size: 0.8125rem;
		color: var(--np-color-on-surface-variant);
	}

	.fav-section-icon {
		display: inline-flex;
		color: light-dark(#d92954, #ff859d);
	}

	.fav-section-icon :global(.np-icon) {
		font-variation-settings: "FILL" 1;
	}

	.favorites-controls {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 0.5rem;
	}

	.sort-menu-wrap {
		position: relative;
	}

	@media (width < 600px) {
		.favorites-controls :global(.density-group) {
			display: none;
		}
	}

	.saved-cards-grid {
		display: grid;
		grid-template-columns: repeat(auto-fill, minmax(15.5rem, 1fr));
		gap: 0.875rem;
	}

	.saved-inline-empty {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		justify-content: space-between;
		gap: 0.75rem;
		padding: 0.875rem 1.125rem;
		border-radius: var(--np-shape-corner-large);
		background-color: var(--np-color-surface-container-low);
		border: 1px dashed var(--np-color-outline-variant);
		color: var(--np-color-on-surface-variant);
		font-size: 0.875rem;
	}

	.saved-inline-empty p {
		margin: 0;
	}

	.section-loading,
	.section-loading-more {
		display: flex;
		justify-content: center;
		padding: 3rem 1rem;
	}

	.section-loading-more {
		padding: 1.5rem 1rem;
	}

	.section-error {
		display: flex;
		flex-direction: column;
		align-items: center;
		gap: 0.75rem;
		padding: 2.5rem 1rem;
		color: var(--np-color-error);
		text-align: center;
	}

	.section-error p {
		margin: 0;
	}
</style>
