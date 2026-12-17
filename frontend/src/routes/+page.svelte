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
	import { listImages } from '#lib/api/generated/endpoints.ts';
	import type {
		ImageSummaryResponse,
		ListImagesSort,
		ListImagesTagged,
	} from '#lib/api/generated/model/index.ts';
	import { auth } from '#lib/auth/auth.svelte.ts';
	import EmptyState from '#lib/components/EmptyState.svelte';
	import MasonryGrid, {
		type MasonryDensity,
	} from '#lib/components/MasonryGrid.svelte';
	import TagSearchBar from '#lib/components/TagSearchBar.svelte';
	import UploadDialog from '#lib/components/UploadDialog.svelte';
	import {
		libraryEvents,
		scheduleWindowScrollRestore,
	} from '#lib/library/events.svelte.ts';
	import {
		buildLibrarySearchUrl,
		getCachedTagCategory,
		normalizeTagInput,
		type SearchTagToken,
	} from '#lib/tags/tag-meta.ts';
	import { afterNavigate, beforeNavigate, goto } from '$app/navigation';
	import { page } from '$app/state';

	const SORT_LABELS: Record<ListImagesSort, string> = {
		newest: '新着順',
		oldest: '古い順',
		largest: 'サイズ順',
		filename: 'ファイル名順',
	};

	const VALID_SORTS = new Set<ListImagesSort>([
		'newest',
		'oldest',
		'largest',
		'filename',
	]);
	const VALID_TAGGED = new Set<ListImagesTagged>(['all', 'tagged', 'untagged']);

	function parseUrlState(
		searchParams: Pick<URLSearchParams, 'get' | 'getAll'>,
	): {
		tokens: SearchTagToken[];
		query: string;
		sort: ListImagesSort;
		tagged: ListImagesTagged;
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
		const rawTagged = searchParams.get('tagged') as ListImagesTagged | null;
		const tagged: ListImagesTagged =
			rawTagged && VALID_TAGGED.has(rawTagged) ? rawTagged : 'all';

		return { tokens, query, sort, tagged };
	}

	const initialSearch = untrack(() => page.url.search);
	const initialCachedView = libraryEvents.getLibraryView(initialSearch);
	const initialUrlState = parseUrlState(untrack(() => page.url.searchParams));

	let tokens = $state<SearchTagToken[]>(initialUrlState.tokens);
	let query = $state(initialUrlState.query);
	let sort = $state<ListImagesSort>(initialUrlState.sort);
	let tagged = $state<ListImagesTagged>(initialUrlState.tagged);
	let density = $state<MasonryDensity>(
		initialCachedView ? initialCachedView.density : 'comfortable',
	);

	let items = $state<ImageSummaryResponse[]>(
		initialCachedView ? [...initialCachedView.items] : [],
	);
	let nextCursor = $state<string | undefined>(
		initialCachedView ? initialCachedView.nextCursor : undefined,
	);
	let totalCount = $state(initialCachedView ? initialCachedView.totalCount : 0);
	let initialLoading = $state(!initialCachedView);
	let loadingMore = $state(false);
	let errorMessage = $state('');
	let pendingScrollRestoreY = $state<number | null>(null);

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
	let usedInitialCache = Boolean(initialCachedView);
	let lastGridWidth = initialCachedView?.containerWidth ?? 0;
	let lastGridMargin = initialCachedView?.scrollMargin ?? 0;

	let currentTargetUrl = $derived(
		buildLibrarySearchUrl({
			tags: tokens.filter((t) => t.mode === 'include').map((t) => t.name),
			exclude: tokens.filter((t) => t.mode === 'exclude').map((t) => t.name),
			q: query,
			sort,
			tagged,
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
		if (navigation.willUnload || initialLoading) return;
		libraryEvents.saveLibraryView({
			search: page.url.search,
			items,
			nextCursor,
			totalCount,
			density,
			scrollY: typeof window !== 'undefined' ? window.scrollY : 0,
			containerWidth: lastGridWidth > 0 ? lastGridWidth : undefined,
			scrollMargin: lastGridMargin > 0 ? lastGridMargin : undefined,
			revision: lastRevision,
		});
	});

	afterNavigate((navigation) => {
		const shouldRestore =
			navigation.type === 'popstate' ||
			libraryEvents.consumeLibraryScrollRestore();

		if (usedInitialCache && initialCachedView) {
			usedInitialCache = false;
			if (shouldRestore) {
				void restoreLibraryScrollImmediately(initialCachedView.scrollY);
			} else {
				void loadInitial(false);
			}
			return;
		}

		if (shouldRestore) {
			const cached = libraryEvents.getLibraryView(page.url.search);
			if (cached) {
				void restoreLibraryScrollImmediately(cached.scrollY);
			}
		}
	});

	// Sync when URL search params change (e.g. clicking a tag on /tags or /images/[id], or back/forward).
	$effect(() => {
		const search = page.url.search;
		if (search === lastUrlSignature) return;
		lastUrlSignature = search;

		const parsed = parseUrlState(page.url.searchParams);
		tokens = parsed.tokens;
		query = parsed.query;
		sort = parsed.sort;
		tagged = parsed.tagged;

		const cached = libraryEvents.getLibraryView(search);
		if (cached) {
			density = cached.density;
			items = [...cached.items];
			nextCursor = cached.nextCursor;
			totalCount = cached.totalCount;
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

		void loadInitial(false);
	});

	$effect(() => {
		const targetY = pendingScrollRestoreY;
		if (targetY === null || initialLoading) return;
		return scheduleWindowScrollRestore(targetY, () => {
			pendingScrollRestoreY = null;
		});
	});

	// Refresh when uploads or deletions increment libraryEvents.revision.
	$effect(() => {
		const rev = libraryEvents.revision;
		if (rev !== lastRevision) {
			lastRevision = rev;
			void loadInitial(true);
		}
	});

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
			sort,
			cursor,
			limit: 60,
		};
	}

	async function loadInitial(keepItemsWhileRefreshing: boolean) {
		const seq = ++activeFetchSeq;
		errorMessage = '';
		loadingMore = false;
		if (!keepItemsWhileRefreshing || items.length === 0) {
			initialLoading = true;
		}

		try {
			const res = await listImages(buildApiParams());
			if (seq !== activeFetchSeq) return;
			items = res.items;
			nextCursor = res.next_cursor;
			totalCount = res.total_count;
			libraryEvents.setNavContext(
				res.items.map((item) => item.id),
				currentTargetUrl,
			);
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
			const res = await listImages(buildApiParams(nextCursor));
			if (seq !== activeFetchSeq) return;

			const existingIds = new Set(items.map((item) => item.id));
			const appended = res.items.filter((item) => !existingIds.has(item.id));
			items = [...items, ...appended];
			nextCursor = res.next_cursor;
			totalCount = res.total_count;
			libraryEvents.setNavContext(
				items.map((item) => item.id),
				currentTargetUrl,
			);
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
		pendingScrollRestoreY = null;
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

	function handleSortSelect(next: ListImagesSort) {
		sortMenuOpen = false;
		if (sort === next) return;
		sort = next;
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
				<span class="result-count"> {totalCount.toLocaleString()} 件 </span>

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
							<Icon>sort</Icon>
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

	@media (width < 600px) {
		.library-page :global(.library-app-bar .np-app-bar-row) {
			padding-inline: 0.75rem;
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

	.result-count {
		font-size: 0.875rem;
		font-weight: 500;
		color: var(--np-color-on-surface-variant);
		padding-inline: 0.25rem;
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
