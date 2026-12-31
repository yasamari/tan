<script lang="ts">
	import {
		AppBar,
		Button,
		ButtonGroup,
		IconButton,
		InputChip,
		LoadingIndicator,
		Menu,
		MenuItem,
	} from 'noph-ui';
	import { Icon } from 'noph-ui/icons';
	import { tick, untrack } from 'svelte';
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
		ListImagesTagged,
	} from '#lib/api/generated/model/index.ts';
	import { auth } from '#lib/auth/auth.svelte.ts';
	import { artworkSummaryToImageSummary } from '#lib/components/artwork/artwork-detail.ts';
	import LibraryBatchToolbar from '#lib/components/batch/LibraryBatchToolbar.svelte';
	import EmptyState from '#lib/components/EmptyState.svelte';
	import MasonryGrid, {
		type MasonryDensity,
	} from '#lib/components/MasonryGrid.svelte';
	import SavedSearchDialog from '#lib/components/saved/SavedSearchDialog.svelte';
	import TagSearchBar from '#lib/components/TagSearchBar.svelte';
	import UploadDialog from '#lib/components/UploadDialog.svelte';
	import {
		animateWindowScrollTo,
		libraryEvents,
		scheduleWindowScrollRestore,
	} from '#lib/library/events.svelte.ts';
	import {
		generateShuffleSeed,
		LIBRARY_SORT_LABELS,
		type LibraryGroupBy,
		type LibrarySortKey,
		type LibraryTaggedKey,
		parseLibraryUrlState,
	} from '#lib/library/search-url.ts';
	import { GridSelectionController } from '#lib/library/selection.svelte.ts';
	import { safeMode } from '#lib/settings/safe-mode.svelte.ts';
	import {
		buildLibrarySearchUrl,
		type SearchTagToken,
	} from '#lib/tags/tag-meta.ts';
	import { toast } from '#lib/ui/toast.svelte.ts';
	import { afterNavigate, beforeNavigate, goto } from '$app/navigation';
	import { page } from '$app/state';

	const selection = new GridSelectionController();

	const initialSearch = untrack(() => page.url.search);
	const initialCachedView = libraryEvents.getLibraryView(initialSearch);
	const initialUrlState = parseLibraryUrlState(
		untrack(() => page.url.searchParams),
	);

	let tokens = $state<SearchTagToken[]>(initialUrlState.tokens);
	let query = $state(initialUrlState.query);
	let favoritesOnly = $state(initialUrlState.favoritesOnly);
	let sort = $state<ListImagesSort>(initialUrlState.sort);
	let seed = $state(initialUrlState.seed);
	let tagged = $state<ListImagesTagged>(initialUrlState.tagged);
	let groupBy = $state<LibraryGroupBy>(initialUrlState.groupBy);
	let density = $state<MasonryDensity>(
		initialCachedView ? initialCachedView.density : 'comfortable',
	);

	let items = $state<ImageSummaryResponse[]>(
		initialCachedView ? [...initialCachedView.items] : [],
	);
	let nextCursor = $state<string | undefined>(
		initialCachedView ? initialCachedView.nextCursor : undefined,
	);
	let initialLoading = $state(!initialCachedView);
	let loadingMore = $state(false);
	let errorMessage = $state('');
	let pendingScrollRestoreY = $state<number | null>(null);
	let pendingFocusImageId = $state<string | null>(null);
	let masonryGrid = $state<MasonryGrid | undefined>(undefined);
	let cancelFocusScroll: (() => void) | null = null;

	let sortMenuAnchor = $state<HTMLElement | undefined>(undefined);
	let sortMenuOpen = $state(false);
	let uploadDialogOpen = $state(false);
	let saveSearchDialogOpen = $state(false);

	let activeFetchSeq = 0;
	let lastUrlSignature: string | null = initialCachedView
		? initialSearch
		: null;
	let lastRevision = initialCachedView
		? initialCachedView.revision
		: untrack(() => libraryEvents.revision);
	let lastBackgroundRevision = untrack(() => libraryEvents.backgroundRevision);
	let lastRemovedSeq = untrack(() => libraryEvents.lastRemovedImage?.seq ?? 0);
	let lastSafeMode = untrack(() => safeMode.enabled);
	let hasPendingUpdates = $state(false);
	let usedInitialCache = Boolean(initialCachedView);
	let lastGridWidth = initialCachedView?.containerWidth ?? 0;
	let lastGridMargin = initialCachedView?.scrollMargin ?? 0;

	let currentTargetUrl = $derived(
		buildLibrarySearchUrl({
			tags: tokens.filter((t) => t.mode === 'include').map((t) => t.name),
			exclude: tokens.filter((t) => t.mode === 'exclude').map((t) => t.name),
			q: query,
			favoritesOnly,
			sort,
			seed: sort === 'shuffle' ? seed : undefined,
			tagged,
			groupBy,
		}),
	);

	let hasActiveFilters = $derived(
		tokens.length > 0 || query.length > 0 || tagged !== 'all' || favoritesOnly,
	);

	let canSaveCurrentSearch = $derived(
		hasActiveFilters || groupBy !== 'none' || sort !== 'newest',
	);

	let visibleItemIds = $derived(items.map((item) => item.id));

	if (initialCachedView) {
		libraryEvents.setNavContext(
			initialCachedView.items.map((item) => item.id),
			untrack(() => currentTargetUrl),
		);
	}

	async function restoreLibraryScrollImmediately(targetY: number) {
		await tick();
		if (typeof window === 'undefined') return;
		const maxScroll = Math.max(
			0,
			document.documentElement.scrollHeight - window.innerHeight,
		);
		const clamped = Math.min(targetY, maxScroll);
		window.scrollTo({ top: clamped, behavior: 'instant' });
		if (Math.abs(window.scrollY - clamped) > 2 || maxScroll < targetY) {
			pendingScrollRestoreY = targetY;
		}
	}

	beforeNavigate((navigation) => {
		cancelFocusScroll?.();
		cancelFocusScroll = null;
		if (navigation.willUnload || initialLoading) return;
		libraryEvents.saveLibraryView({
			search: page.url.search,
			items,
			nextCursor,
			density,
			scrollY: typeof window !== 'undefined' ? window.scrollY : 0,
			containerWidth: lastGridWidth > 0 ? lastGridWidth : undefined,
			scrollMargin: lastGridMargin > 0 ? lastGridMargin : undefined,
			revision: lastRevision,
		});
	});

	afterNavigate((navigation) => {
		const focusImageId = libraryEvents.consumeLibraryFocusImage();
		const shouldRestore =
			navigation.type === 'popstate' ||
			libraryEvents.consumeLibraryScrollRestore() ||
			Boolean(focusImageId);

		if (usedInitialCache && initialCachedView) {
			usedInitialCache = false;
			if (shouldRestore) {
				libraryEvents.setNavPagination(
					page.url.search,
					groupBy === 'post' ? 'artworks' : 'images',
					buildApiParams(),
					nextCursor,
				);
				void restoreLibraryScrollImmediately(initialCachedView.scrollY).then(
					() => {
						if (focusImageId) {
							pendingFocusImageId = focusImageId;
						}
					},
				);
			} else {
				void loadInitial(false);
			}
			return;
		}

		if (shouldRestore) {
			const cached = libraryEvents.getLibraryView(page.url.search);
			if (cached) {
				libraryEvents.setNavPagination(
					page.url.search,
					groupBy === 'post' ? 'artworks' : 'images',
					buildApiParams(),
					cached.nextCursor,
				);
				void restoreLibraryScrollImmediately(cached.scrollY).then(() => {
					if (focusImageId) {
						pendingFocusImageId = focusImageId;
					}
				});
			} else if (focusImageId) {
				pendingFocusImageId = focusImageId;
			}
		}
	});

	// Sync when URL search params change (e.g. clicking a tag on /tags or /artworks/[id], or back/forward).
	$effect(() => {
		const search = page.url.search;
		if (search === lastUrlSignature) return;
		lastUrlSignature = search;

		const parsed = parseLibraryUrlState(page.url.searchParams);
		tokens = parsed.tokens;
		query = parsed.query;
		favoritesOnly = parsed.favoritesOnly;
		sort = parsed.sort;
		seed = parsed.seed;
		tagged = parsed.tagged;
		groupBy = parsed.groupBy;
		selection.clear();

		const cached = libraryEvents.getLibraryView(search);
		if (cached) {
			density = cached.density;
			items = [...cached.items];
			nextCursor = cached.nextCursor;
			initialLoading = false;
			libraryEvents.setNavContext(
				items.map((item) => item.id),
				untrack(() => currentTargetUrl),
			);
			if (cached.revision !== libraryEvents.revision) {
				void loadInitial(true);
			}
			return;
		}

		if (typeof window !== 'undefined') {
			window.scrollTo({ top: 0, behavior: 'auto' });
		}
		void loadInitial(false);
	});

	$effect(() => {
		const targetY = pendingScrollRestoreY;
		if (targetY === null || initialLoading) return;
		return scheduleWindowScrollRestore(targetY, () => {
			pendingScrollRestoreY = null;
		});
	});

	$effect(() => {
		const focusId = pendingFocusImageId;
		if (!focusId || initialLoading || pendingScrollRestoreY !== null) return;
		const grid = masonryGrid;
		if (!grid || items.length === 0) return;

		let cancelled = false;
		let rafId: number | null = null;

		void tick().then(() => {
			if (cancelled) return;
			rafId = requestAnimationFrame(() => {
				rafId = null;
				if (cancelled) return;
				const targetY = grid.getScrollOffsetForImage(focusId);
				pendingFocusImageId = null;
				if (targetY === null) return;
				cancelFocusScroll?.();
				cancelFocusScroll = animateWindowScrollTo(targetY, () => {
					cancelFocusScroll = null;
				});
			});
		});

		return () => {
			cancelled = true;
			if (rafId !== null) cancelAnimationFrame(rafId);
		};
	});

	// Refresh immediately when explicit user actions (upload, delete, restore) change the library.
	$effect(() => {
		const rev = libraryEvents.revision;
		if (rev !== lastRevision) {
			lastRevision = rev;
			void loadInitial(true);
		}
	});

	// Reload library when Safe Mode is toggled.
	$effect(() => {
		const currentSafe = safeMode.enabled;
		if (currentSafe === lastSafeMode) return;
		lastSafeMode = currentSafe;
		pendingScrollRestoreY = null;
		selection.clear();
		if (typeof window !== 'undefined') {
			window.scrollTo({ top: 0, behavior: 'auto' });
		}
		void loadInitial(false);
	});

	// Remove rejected/deleted images in-place without refetching or losing scroll position.
	$effect(() => {
		const removed = libraryEvents.lastRemovedImage;
		if (!removed || removed.seq === lastRemovedSeq) return;
		lastRemovedSeq = removed.seq;
		untrack(() => {
			if (items.some((item) => item.id === removed.id)) {
				items = items.filter((item) => item.id !== removed.id);
				selection.removeIds([removed.id]);
			}
		});
	});

	// Handle background SSE updates (imports, variant generation, tagging) without disrupting
	// active searches, custom sorts, loaded pages, or scroll position.
	$effect(() => {
		const bgRev = libraryEvents.backgroundRevision;
		if (bgRev === lastBackgroundRevision) return;
		lastBackgroundRevision = bgRev;

		const isSafeToAutoRefresh = untrack(
			() =>
				!hasActiveFilters &&
				sort === 'newest' &&
				items.length <= 60 &&
				(typeof window === 'undefined' || window.scrollY <= 120),
		);

		if (isSafeToAutoRefresh) {
			void loadInitial(true);
		} else {
			hasPendingUpdates = true;
		}
	});

	function handleManualRefresh() {
		hasPendingUpdates = false;
		if (typeof window !== 'undefined' && window.scrollY > 0) {
			window.scrollTo({ top: 0, behavior: 'smooth' });
		}
		void loadInitial(true);
	}

	function buildApiParams(cursor?: string) {
		const includeTags = tokens
			.filter((t) => t.mode === 'include')
			.map((t) => t.name);
		const excludeTags = tokens
			.filter((t) => t.mode === 'exclude')
			.map((t) => t.name);

		return {
			tags: includeTags.length > 0 ? includeTags : undefined,
			exclude_tags: excludeTags.length > 0 ? excludeTags : undefined,
			q: query || undefined,
			tagged,
			favorites_only: favoritesOnly || undefined,
			safe_mode: safeMode.enabled || undefined,
			sort,
			seed: sort === 'shuffle' && seed ? seed : undefined,
			cursor,
			limit: 60,
		};
	}

	async function fetchLibraryPage(
		mode: 'artworks' | 'images',
		params: ReturnType<typeof buildApiParams>,
	): Promise<{ items: ImageSummaryResponse[]; nextCursor?: string }> {
		if (mode === 'artworks') {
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

	async function loadInitial(keepItemsWhileRefreshing: boolean) {
		const seq = ++activeFetchSeq;
		errorMessage = '';
		loadingMore = false;
		hasPendingUpdates = false;
		if (!keepItemsWhileRefreshing || items.length === 0) {
			initialLoading = true;
		}

		try {
			const mode = groupBy === 'post' ? 'artworks' : 'images';
			const params = buildApiParams();
			const res = await fetchLibraryPage(mode, params);
			if (seq !== activeFetchSeq) return;
			items = res.items;
			nextCursor = res.nextCursor;
			selection.pruneToVisible(res.items.map((item) => item.id));
			const target = currentTargetUrl;
			const qIndex = target.indexOf('?');
			const searchKey = qIndex >= 0 ? target.slice(qIndex) : '';
			libraryEvents.setNavContext(
				res.items.map((item) => item.id),
				target,
			);
			libraryEvents.setNavPagination(searchKey, mode, params, res.nextCursor);
		} catch (err: unknown) {
			if (seq !== activeFetchSeq) return;
			if (err instanceof ApiError && err.status === 401) {
				auth.clearSession();
				await goto('/login', { replaceState: true });
				return;
			}
			errorMessage =
				err instanceof ApiError
					? err.detail
					: 'ライブラリの読み込みに失敗しました';
		} finally {
			if (seq === activeFetchSeq) {
				initialLoading = false;
			}
		}
	}

	async function loadMore() {
		if (loadingMore || initialLoading || !nextCursor) return;
		const seq = activeFetchSeq;
		loadingMore = true;

		try {
			const mode = groupBy === 'post' ? 'artworks' : 'images';
			const params = buildApiParams();
			const res = await fetchLibraryPage(mode, {
				...params,
				cursor: nextCursor,
			});
			if (seq !== activeFetchSeq) return;

			const existingIds = new Set(items.map((item) => item.id));
			const appended = res.items.filter((item) => !existingIds.has(item.id));
			items = [...items, ...appended];
			nextCursor = res.nextCursor;
			const target = currentTargetUrl;
			const qIndex = target.indexOf('?');
			const searchKey = qIndex >= 0 ? target.slice(qIndex) : '';
			libraryEvents.setNavContext(
				items.map((item) => item.id),
				target,
			);
			libraryEvents.setNavPagination(searchKey, mode, params, res.nextCursor);
		} catch (err: unknown) {
			if (seq !== activeFetchSeq) return;
			if (err instanceof ApiError && err.status === 401) {
				auth.clearSession();
				await goto('/login', { replaceState: true });
			}
		} finally {
			if (seq === activeFetchSeq) {
				loadingMore = false;
			}
		}
	}

	function syncUrlAndReload(scrollToTop = true) {
		cancelFocusScroll?.();
		cancelFocusScroll = null;
		pendingScrollRestoreY = null;
		pendingFocusImageId = null;
		selection.clear();
		const target = currentTargetUrl;
		const qIndex = target.indexOf('?');
		lastUrlSignature = qIndex >= 0 ? target.slice(qIndex) : '';
		void goto(target, {
			replace: true,
			reset: false,
		});
		if (scrollToTop && typeof window !== 'undefined') {
			window.scrollTo({ top: 0, behavior: 'auto' });
		}
		void loadInitial(false);
	}

	function toggleGroupByPost() {
		groupBy = groupBy === 'post' ? 'none' : 'post';
		syncUrlAndReload(true);
	}

	function handleShuffle() {
		sortMenuOpen = false;
		sort = 'shuffle';
		seed = generateShuffleSeed();
		syncUrlAndReload(true);
	}

	function handleSortSelect(next: ListImagesSort) {
		sortMenuOpen = false;
		if (next === 'shuffle') {
			handleShuffle();
			return;
		}
		if (sort === next) return;
		sort = next;
		seed = '';
		syncUrlAndReload(true);
	}

	function resetAllFilters() {
		tokens = [];
		query = '';
		favoritesOnly = false;
		tagged = 'all';
		syncUrlAndReload(true);
	}

	function toggleFavoritesOnly() {
		favoritesOnly = !favoritesOnly;
		syncUrlAndReload(true);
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
				items = items.map((entry) =>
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
				if (targetIds.length > 1) {
					await batchFavoriteImages({ image_ids: targetIds, favorite: false });
				} else {
					await unfavoriteImage(targetIds[0]);
				}
				for (const targetId of targetIds) {
					libraryEvents.updateImageFavorite(targetId, false);
				}
				if (favoritesOnly) {
					items = items.filter((entry) => entry.id !== item.id);
					selection.removeIds([item.id]);
				} else {
					items = items.map((entry) =>
						entry.id === item.id
							? {
									...entry,
									is_favorite: false,
									favorited_at: undefined,
								}
							: entry,
					);
				}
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

<div class="library-page">
	<AppBar variant="search" class="library-app-bar">
		{#snippet leading()}
			<h1 class="library-app-bar-title">ライブラリ</h1>
		{/snippet}
		{#snippet search()}
			<TagSearchBar
				bind:tokens
				bind:query
				onchange={() => syncUrlAndReload(true)}
			/>
		{/snippet}
	</AppBar>

	<div class={['library-body', selection.active && 'has-selection-bar']}>
		<div class="library-toolbar">
			<div class="toolbar-summary">
				{#if favoritesOnly}
					<InputChip
						selected
						label="お気に入りのみ"
						removeAriaLabel="お気に入り絞り込みを解除"
						onremove={() => {
							favoritesOnly = false;
							syncUrlAndReload(true);
						}}
					>
						{#snippet icon()}
							<Icon>favorite</Icon>
						{/snippet}
					</InputChip>
				{/if}

				{#if query}
					<InputChip
						selected
						label={`キーワード: ${query}`}
						removeAriaLabel="キーワードを解除"
						onremove={() => {
							query = '';
							syncUrlAndReload(true);
						}}
					>
						{#snippet icon()}
							<Icon>search</Icon>
						{/snippet}
					</InputChip>
				{/if}

				{#if canSaveCurrentSearch}
					<Button
						variant="tonal"
						size="xs"
						type="button"
						onclick={() => {
							saveSearchDialogOpen = true;
						}}
					>
						{#snippet start()}
							<Icon>bookmark_add</Icon>
						{/snippet}
						検索を保存
					</Button>
				{/if}

				{#if hasActiveFilters}
					<Button
						variant="text"
						size="xs"
						type="button"
						onclick={resetAllFilters}
					>
						条件をクリア
					</Button>
				{/if}
			</div>

			<div class="toolbar-controls">
				{#if hasPendingUpdates}
					<Button
						variant="tonal"
						size="xs"
						type="button"
						title="新しい更新を読み込む"
						onclick={handleManualRefresh}
					>
						{#snippet start()}
							<Icon>refresh</Icon>
						{/snippet}
						更新あり
					</Button>
				{/if}

				{#if items.length > 0}
					<Button
						variant={selection.active ? 'filled' : 'tonal'}
						size="xs"
						type="button"
						aria-pressed={selection.active}
						title="複数選択モード"
						onclick={() => selection.toggleMode()}
					>
						{#snippet start()}
							<Icon>{selection.active ? 'check_box' : 'checklist'}</Icon>
						{/snippet}
						{selection.active ? `${selection.count}件選択` : '選択'}
					</Button>
				{/if}

				<IconButton
					variant={favoritesOnly ? 'filled' : 'tonal'}
					size="xs"
					type="button"
					aria-pressed={favoritesOnly}
					title={favoritesOnly
						? 'お気に入りのみ表示中（クリックで解除）'
						: 'お気に入りのみ表示'}
					aria-label={favoritesOnly
						? 'お気に入り絞り込みを解除'
						: 'お気に入りのみ表示'}
					onclick={toggleFavoritesOnly}
				>
					<Icon>favorite</Icon>
				</IconButton>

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

				<Button
					variant={groupBy === 'post' ? 'filled' : 'tonal'}
					size="xs"
					type="button"
					title="同一投稿の複数画像をまとめて表示"
					onclick={toggleGroupByPost}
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
						{LIBRARY_SORT_LABELS[sort as LibrarySortKey]}
					</Button>
					<Menu
						anchor={sortMenuAnchor}
						bind:open={sortMenuOpen}
						aria-label="並び替え"
					>
						{#each Object.entries(
							LIBRARY_SORT_LABELS,
						) as [value, label] (value)}
							<MenuItem
								role="menuitemradio"
								selected={sort === value}
								aria-checked={sort === value}
								onclick={() => handleSortSelect(value as ListImagesSort)}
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

				<IconButton
					variant={sort === 'shuffle' ? 'filled' : 'tonal'}
					size="xs"
					type="button"
					title={sort === 'shuffle' ? '別の順番にシャッフル' : 'シャッフル'}
					aria-label={sort === 'shuffle'
						? '別の順番にシャッフル'
						: 'シャッフル'}
					onclick={handleShuffle}
				>
					<Icon>shuffle</Icon>
				</IconButton>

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

		{#if initialLoading}
			<div class="library-loading">
				<LoadingIndicator contained aria-label="ライブラリを読み込み中" />
			</div>
		{:else if errorMessage}
			<div class="library-error" role="alert">
				<p>{errorMessage}</p>
				<Button
					variant="tonal"
					type="button"
					onclick={() => void loadInitial(false)}
				>
					再試行
				</Button>
			</div>
		{:else if items.length === 0}
			{#if hasActiveFilters}
				<EmptyState
					icon="search_off"
					headline="一致する作品がありません"
					description="検索タグや除外タグ、キーワードの条件を変更して再度お試しください。"
				>
					{#snippet action()}
						<Button variant="tonal" type="button" onclick={resetAllFilters}>
							フィルターをリセット
						</Button>
					{/snippet}
				</EmptyState>
			{:else}
				<EmptyState
					icon="photo_library"
					headline="ライブラリは空です"
					description="右下のボタンまたはナビゲーションから画像をアップロードすると、自動でタグ付け・整理されます。"
				>
					{#snippet action()}
						<Button
							variant="filled"
							type="button"
							onclick={() => {
								uploadDialogOpen = true;
							}}
						>
							{#snippet start()}
								<Icon>upload</Icon>
							{/snippet}
							画像をアップロード
						</Button>
					{/snippet}
				</EmptyState>
			{/if}
		{:else}
			<MasonryGrid
				bind:this={masonryGrid}
				{items}
				{density}
				hasMore={Boolean(nextCursor)}
				{loadingMore}
				onLoadMore={() => void loadMore()}
				navContext={libraryEvents.navContext}
				initialContainerWidth={initialCachedView?.containerWidth ?? 0}
				initialScrollMargin={initialCachedView?.scrollMargin ?? 0}
				initialScrollY={initialCachedView?.scrollY}
				onLayoutMetrics={(width, margin) => {
					lastGridWidth = width;
					lastGridMargin = margin;
				}}
				showStackBadge={groupBy === 'post'}
				selectable={selection.active}
				selectedSet={selection.selectedSet}
				onToggleSelect={(item, opts) =>
					selection.toggle(item.id, visibleItemIds, opts)}
				onToggleFavorite={(item) => void handleCardToggleFavorite(item)}
			/>

			{#if loadingMore}
				<div class="library-loading-more">
					<LoadingIndicator aria-label="さらに読み込み中" />
				</div>
			{:else if nextCursor}
				<div class="library-load-more-row">
					<Button variant="tonal" type="button" onclick={() => void loadMore()}>
						さらに読み込む
					</Button>
				</div>
			{/if}
		{/if}
	</div>
</div>

<LibraryBatchToolbar
	{selection}
	{items}
	groupByPost={groupBy === 'post'}
	onItemsFavorited={(ids, favorite) => {
		const idSet = new Set(ids);
		if (!favorite && favoritesOnly) {
			items = items.filter((item) => !idSet.has(item.id));
			selection.removeIds(ids);
			return;
		}
		const nowIso = favorite ? new Date().toISOString() : undefined;
		items = items.map((item) =>
			idSet.has(item.id)
				? {
						...item,
						is_favorite: favorite,
						favorited_at: nowIso,
					}
				: item,
		);
	}}
	onItemsTrashed={(selectedIds, expandedIds) => {
		const dropSet = new Set([...selectedIds, ...expandedIds]);
		items = items.filter((item) => !dropSet.has(item.id));
	}}
/>

<SavedSearchDialog
	bind:open={saveSearchDialogOpen}
	initialCriteria={{
		tokens,
		query,
		favoritesOnly,
		tagged: tagged as LibraryTaggedKey,
		groupBy,
		sort: sort as LibrarySortKey,
	}}
/>

<UploadDialog bind:open={uploadDialogOpen} />

<style>
	.library-page {
		display: flex;
		flex-direction: column;
		min-height: 100%;
	}

	.library-page :global(.library-app-bar .np-app-bar-row) {
		padding-block: 0.5rem;
		padding-inline: 1.5rem;
		gap: 0;
	}

	.library-app-bar-title {
		margin: 0;
		padding-inline-end: 0.75rem;
		font-size: 1.375rem;
		line-height: 1.75rem;
		font-weight: 400;
		color: var(--np-color-on-surface);
		white-space: nowrap;
	}

	@media (width < 600px) {
		.library-page :global(.library-app-bar .np-app-bar-row) {
			padding-inline: 0.75rem;
		}

		.library-app-bar-title {
			display: none;
		}
	}

	.library-page :global(.library-app-bar .np-app-bar-search-field) {
		justify-content: center;
		padding-inline: 0;
	}

	.library-body {
		display: flex;
		flex-direction: column;
		gap: 0.875rem;
		padding: 0.5rem 1.5rem 2.5rem;
	}

	.library-body.has-selection-bar {
		padding-bottom: 6.5rem;
	}

	@media (width < 600px) {
		.library-body {
			padding: 0.375rem 0.75rem 1.5rem;
		}
	}

	.library-toolbar {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		justify-content: space-between;
		gap: 0.75rem;
	}

	.toolbar-summary {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 0.5rem;
	}

	.toolbar-controls {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 0.5rem;
	}

	.sort-menu-wrap {
		position: relative;
	}

	@media (width < 600px) {
		.toolbar-controls :global(.density-group) {
			display: none;
		}
	}

	.library-loading {
		display: flex;
		justify-content: center;
		padding: 4rem 1rem;
	}

	.library-loading-more,
	.library-load-more-row {
		display: flex;
		justify-content: center;
		padding-block: 1.5rem 0.5rem;
	}

	.library-error {
		display: flex;
		flex-direction: column;
		align-items: center;
		gap: 0.75rem;
		padding: 3rem 1rem;
		text-align: center;
		color: var(--np-color-error);
	}

	.library-error p {
		margin: 0;
		font-size: 0.9375rem;
	}
</style>
