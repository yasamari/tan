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
	import { listArtworks, listImages } from '#lib/api/generated/endpoints.ts';
	import type {
		ImageSummaryResponse,
		ListImagesSort,
		ListImagesTagged,
	} from '#lib/api/generated/model/index.ts';
	import { auth } from '#lib/auth/auth.svelte.ts';
	import { artworkSummaryToImageSummary } from '#lib/components/artwork/artwork-detail.ts';
	import EmptyState from '#lib/components/EmptyState.svelte';
	import MasonryGrid, {
		type MasonryDensity,
	} from '#lib/components/MasonryGrid.svelte';
	import TagSearchBar from '#lib/components/TagSearchBar.svelte';
	import UploadDialog from '#lib/components/UploadDialog.svelte';
	import {
		animateWindowScrollTo,
		libraryEvents,
		scheduleWindowScrollRestore,
	} from '#lib/library/events.svelte.ts';
	import { safeMode } from '#lib/settings/safe-mode.svelte.ts';
	import {
		buildLibrarySearchUrl,
		getCachedTagCategory,
		normalizeTagInput,
		type SearchTagToken,
	} from '#lib/tags/tag-meta.ts';
	import { afterNavigate, beforeNavigate, goto } from '$app/navigation';
	import { page } from '$app/state';

	type LibraryGroupBy = 'none' | 'post';

	const SORT_LABELS: Record<ListImagesSort, string> = {
		newest: '追加日時の新しい順',
		oldest: '追加日時の古い順',
		posted_newest: '投稿日時の新しい順',
		posted_oldest: '投稿日時の古い順',
		largest: 'サイズ順',
		filename: 'ファイル名順',
		shuffle: 'シャッフル',
	};

	const VALID_SORTS = new Set<ListImagesSort>([
		'newest',
		'oldest',
		'posted_newest',
		'posted_oldest',
		'largest',
		'filename',
		'shuffle',
	]);
	const VALID_TAGGED = new Set<ListImagesTagged>(['all', 'tagged', 'untagged']);

	function generateShuffleSeed(): string {
		if (typeof crypto !== 'undefined' && 'getRandomValues' in crypto) {
			const bytes = new Uint8Array(4);
			crypto.getRandomValues(bytes);
			return Array.from(bytes, (b) => b.toString(16).padStart(2, '0')).join('');
		}
		return Math.random().toString(36).slice(2, 10);
	}

	function parseUrlState(
		searchParams: Pick<URLSearchParams, 'get' | 'getAll'>,
	): {
		tokens: SearchTagToken[];
		query: string;
		sort: ListImagesSort;
		seed: string;
		tagged: ListImagesTagged;
		groupBy: LibraryGroupBy;
	} {
		const seen = new Set<string>();
		const tokens: SearchTagToken[] = [];
		for (const raw of searchParams.getAll('tags')) {
			const norm = normalizeTagInput(raw);
			if (norm && !seen.has(norm)) {
				seen.add(norm);
				tokens.push({
					name: norm,
					mode: 'include',
					category: getCachedTagCategory(norm),
				});
			}
		}
		for (const raw of searchParams.getAll('exclude')) {
			const norm = normalizeTagInput(raw);
			if (norm && !seen.has(norm)) {
				seen.add(norm);
				tokens.push({
					name: norm,
					mode: 'exclude',
					category: getCachedTagCategory(norm),
				});
			}
		}
		const query = (searchParams.get('q') ?? '').trim();
		const rawSort = searchParams.get('sort') as ListImagesSort | null;
		const sort: ListImagesSort =
			rawSort && VALID_SORTS.has(rawSort) ? rawSort : 'newest';
		const rawSeed = (searchParams.get('seed') ?? '').trim().slice(0, 64);
		const seed = sort === 'shuffle' ? rawSeed : '';
		const rawTagged = searchParams.get('tagged') as ListImagesTagged | null;
		const tagged: ListImagesTagged =
			rawTagged && VALID_TAGGED.has(rawTagged) ? rawTagged : 'all';
		const rawGroupBy = searchParams.get('group_by');
		const groupBy: LibraryGroupBy = rawGroupBy === 'post' ? 'post' : 'none';

		return { tokens, query, sort, seed, tagged, groupBy };
	}

	const initialSearch = untrack(() => page.url.search);
	const initialCachedView = libraryEvents.getLibraryView(initialSearch);
	const initialUrlState = parseUrlState(untrack(() => page.url.searchParams));

	let tokens = $state<SearchTagToken[]>(initialUrlState.tokens);
	let query = $state(initialUrlState.query);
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
			sort,
			seed: sort === 'shuffle' ? seed : undefined,
			tagged,
			groupBy,
		}),
	);

	let hasActiveFilters = $derived(
		tokens.length > 0 || query.length > 0 || tagged !== 'all',
	);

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

		const parsed = parseUrlState(page.url.searchParams);
		tokens = parsed.tokens;
		query = parsed.query;
		sort = parsed.sort;
		seed = parsed.seed;
		tagged = parsed.tagged;
		groupBy = parsed.groupBy;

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

	function handleTaggedChange(next: ListImagesTagged) {
		if (tagged === next) return;
		tagged = next;
		syncUrlAndReload(true);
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
		tagged = 'all';
		syncUrlAndReload(true);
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

	<div class="library-body">
		<div class="library-toolbar">
			<div class="toolbar-summary">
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
				<ButtonGroup
					variant="connected"
					selection="single"
					required
					size="xs"
					value={tagged}
					aria-label="タグ状態フィルター"
				>
					<Button
						variant="tonal"
						value="all"
						onclick={() => handleTaggedChange('all')}
					>
						すべて
					</Button>
					<Button
						variant="tonal"
						value="tagged"
						onclick={() => handleTaggedChange('tagged')}
					>
						タグ済み
					</Button>
					<Button
						variant="tonal"
						value="untagged"
						onclick={() => handleTaggedChange('untagged')}
					>
						未タグ
					</Button>
				</ButtonGroup>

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
						{SORT_LABELS[sort]}
					</Button>
					<Menu
						anchor={sortMenuAnchor}
						bind:open={sortMenuOpen}
						aria-label="並び替え"
					>
						{#each Object.entries(SORT_LABELS) as [value, label] (value)}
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
