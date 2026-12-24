<script lang="ts">
	import {
		AppBar,
		Button,
		ChipSet,
		Dialog,
		FilterChip,
		IconButton,
		LoadingIndicator,
		Menu,
		MenuItem,
		Select,
		Toolbar,
	} from 'noph-ui';
	import { Icon } from 'noph-ui/icons';
	import type { SelectOption } from 'noph-ui/types';
	import { untrack } from 'svelte';
	import { ApiError } from '#lib/api/custom-fetch.ts';
	import { listTags, updateTag } from '#lib/api/generated/endpoints.ts';
	import type {
		ListTagsCategory,
		ListTagsSort,
		TagSummaryResponse,
		UpdateTagInputBodyCategory,
	} from '#lib/api/generated/model/index.ts';
	import { auth } from '#lib/auth/auth.svelte.ts';
	import EmptyState from '#lib/components/EmptyState.svelte';
	import TagList from '#lib/components/tags/TagList.svelte';
	import { libraryEvents } from '#lib/library/events.svelte.ts';
	import { safeMode } from '#lib/settings/safe-mode.svelte.ts';
	import {
		buildLibrarySearchUrl,
		getTagDisplay,
		isTagCategory,
		rememberTagCategories,
		TAG_CATEGORY_META,
		TAG_CATEGORY_ORDER,
		type TagCategory,
	} from '#lib/tags/tag-meta.ts';
	import { selectionMode } from '#lib/ui/selection-mode.svelte.ts';
	import { toast } from '#lib/ui/toast.svelte.ts';
	import { goto } from '$app/navigation';
	import { page } from '$app/state';

	const PAGE_SIZE = 48;
	const VALID_SORTS = new Set<ListTagsSort>(['count', 'name', 'recent']);
	const SORT_LABELS: Record<ListTagsSort, string> = {
		count: '多い順',
		name: '名前順',
		recent: '最近',
	};

	function parseUrl(searchParams: Pick<URLSearchParams, 'get'>): {
		q: string;
		category: TagCategory | '';
		sort: ListTagsSort;
	} {
		const q = (searchParams.get('q') ?? '').trim();
		const rawCategory = searchParams.get('category') ?? '';
		const category: TagCategory | '' = isTagCategory(rawCategory)
			? rawCategory
			: '';
		const rawSort = searchParams.get('sort') as ListTagsSort | null;
		const sort: ListTagsSort =
			rawSort && VALID_SORTS.has(rawSort) ? rawSort : 'count';
		return { q, category, sort };
	}

	const initial = parseUrl(untrack(() => page.url.searchParams));

	let searchQuery = $state(initial.q);
	let committedQuery = $state(initial.q);
	let category = $state<TagCategory | ''>(initial.category);
	let categoryGroup = $state<string[]>([initial.category || 'all']);
	let sort = $state<ListTagsSort>(initial.sort);
	let includeUnused = $state(false);

	let items = $state<TagSummaryResponse[]>([]);
	let totalCount = $state(0);
	let categoryCounts = $state<Record<string, number>>({});
	let hasMore = $state(false);
	let loading = $state(true);
	let loadingMore = $state(false);
	let resetting = $state(false);
	let errorMessage = $state('');

	let selectedTagNames = $state<string[]>([]);
	let sortMenuAnchor = $state<HTMLElement | undefined>(undefined);
	let sortMenuOpen = $state(false);

	let editDialogOpen = $state(false);
	let editingTag = $state<TagSummaryResponse | null>(null);
	let editCategory = $state<string>('general');
	let savingCategory = $state(false);

	let activeSeq = 0;
	let lastUrlSignature: string | null = null;
	let lastRevision = untrack(() => libraryEvents.revision);

	const categorySelectOptions: SelectOption[] = TAG_CATEGORY_ORDER.map(
		(cat) => ({
			value: cat,
			label: TAG_CATEGORY_META[cat].label,
		}),
	);

	let allCategoryTotal = $derived(
		Object.values(categoryCounts).reduce((sum, n) => sum + n, 0),
	);

	let selectedSet = $derived(new Set(selectedTagNames));

	// The mobile upload FAB gives the floating selection toolbar the bottom edge.
	$effect(() => {
		selectionMode.active = selectedTagNames.length > 0;
		return () => {
			selectionMode.active = false;
		};
	});

	function buildTagsUrl(): string {
		const params = new URLSearchParams();
		if (committedQuery) params.set('q', committedQuery);
		if (category) params.set('category', category);
		if (sort !== 'count') params.set('sort', sort);
		const qs = params.toString();
		return qs ? `/tags?${qs}` : '/tags';
	}

	// Sync when URL query params change externally.
	$effect(() => {
		const search = page.url.search;
		if (search === lastUrlSignature) return;
		lastUrlSignature = search;

		const parsed = parseUrl(page.url.searchParams);
		searchQuery = parsed.q;
		committedQuery = parsed.q;
		category = parsed.category;
		categoryGroup = [parsed.category || 'all'];
		sort = parsed.sort;
		void loadTags(true);
	});

	// Refresh when library uploads/deletions/tag edits happen elsewhere.
	$effect(() => {
		const rev = libraryEvents.revision;
		if (rev !== lastRevision) {
			lastRevision = rev;
			void loadTags(true);
		}
	});

	// Debounce text search input into committedQuery.
	$effect(() => {
		const next = searchQuery.trim();
		if (next === committedQuery) return;
		const timer = window.setTimeout(() => {
			committedQuery = next;
			syncUrlAndLoad();
		}, 200);
		return () => window.clearTimeout(timer);
	});

	async function loadTags(reset: boolean) {
		if (!reset && (loadingMore || resetting)) return;
		const seq = ++activeSeq;
		errorMessage = '';
		if (reset) {
			loading = items.length === 0;
			loadingMore = false;
			resetting = true;
		} else {
			loadingMore = true;
		}

		const offset = reset ? 0 : items.length;
		try {
			const res = await listTags({
				q: committedQuery || undefined,
				category: (category || undefined) as ListTagsCategory | undefined,
				sort,
				only_used: !includeUnused,
				include_samples: true,
				safe_mode: safeMode.enabled || undefined,
				limit: PAGE_SIZE,
				offset,
			});
			if (seq !== activeSeq) return;

			items = reset ? res.items : [...items, ...res.items];
			totalCount = res.total_count;
			categoryCounts = res.category_counts;
			hasMore = res.has_more;
			rememberTagCategories(res.items);
		} catch (err: unknown) {
			if (seq !== activeSeq) return;
			if (err instanceof ApiError && err.status === 401) {
				auth.clearSession();
				await goto('/login', { replaceState: true });
				return;
			}
			errorMessage =
				err instanceof ApiError
					? err.detail
					: 'タグ一覧の読み込みに失敗しました';
		} finally {
			if (seq === activeSeq) {
				loading = false;
				loadingMore = false;
				resetting = false;
			}
		}
	}

	function syncUrlAndLoad() {
		const target = buildTagsUrl();
		const qIdx = target.indexOf('?');
		lastUrlSignature = qIdx >= 0 ? target.slice(qIdx) : '';
		void goto(target, {
			replace: true,
			reset: false,
		});
		void loadTags(true);
	}

	function selectCategory(target: TagCategory | 'all') {
		const nextCat: TagCategory | '' =
			target === 'all' ? '' : target === category ? '' : target;
		category = nextCat;
		categoryGroup = [nextCat || 'all'];
		syncUrlAndLoad();
	}

	function handleSortChange(nextSort: ListTagsSort) {
		sortMenuOpen = false;
		if (sort === nextSort) return;
		sort = nextSort;
		syncUrlAndLoad();
	}

	function toggleTagSelection(tag: TagSummaryResponse) {
		if (selectedSet.has(tag.name)) {
			selectedTagNames = selectedTagNames.filter((n) => n !== tag.name);
		} else {
			selectedTagNames = [...selectedTagNames, tag.name];
		}
	}

	function openEditCategoryDialog(tag: TagSummaryResponse) {
		editingTag = tag;
		editCategory = tag.category;
		editDialogOpen = true;
	}

	async function saveCategoryChange() {
		if (!editingTag || savingCategory) return;
		savingCategory = true;
		try {
			const updated = await updateTag(editingTag.id, {
				category: editCategory as UpdateTagInputBodyCategory,
			});
			items = items.map((item) =>
				item.id === updated.id
					? {
							...item,
							category: updated.category,
							updated_at: updated.updated_at,
						}
					: item,
			);
			const updatedTag = editingTag;
			editDialogOpen = false;
			editingTag = null;
			toast.show(
				`「${getTagDisplay(updated.name, updatedTag.translations).label}」のカテゴリを更新しました`,
			);
			void loadTags(true);
		} catch (err: unknown) {
			if (err instanceof ApiError && err.status === 401) {
				auth.clearSession();
				await goto('/login', { replaceState: true });
				return;
			}
			toast.show(
				err instanceof ApiError ? err.detail : 'カテゴリの更新に失敗しました',
			);
		} finally {
			savingCategory = false;
		}
	}
</script>

<div class="tags-page">
	<AppBar variant="small" class="tags-app-bar">
		{#snippet leading()}
			<div class="tags-heading">
				<h1 class="tags-title">タグ</h1>
				<span class="tags-total">{totalCount.toLocaleString()}件</span>
			</div>
		{/snippet}
	</AppBar>

	<div
		class={['tags-body', selectedTagNames.length > 0 && 'has-selection-bar']}
	>
		<div class="tags-controls">
			<div class="tags-search-row">
				<search class="tags-search-bar">
					<span class="tags-search-leading" aria-hidden="true">
						<Icon>search</Icon>
					</span>
					<input
						class="tags-search-input"
						type="text"
						placeholder="例: hatsune miku, 1girl"
						aria-label="タグを検索"
						autocomplete="off"
						spellcheck="false"
						bind:value={searchQuery}
					>
					{#if searchQuery}
						<IconButton
							type="button"
							aria-label="検索をクリア"
							onclick={() => {
								searchQuery = '';
								committedQuery = '';
								syncUrlAndLoad();
							}}
						>
							<Icon>close</Icon>
						</IconButton>
					{/if}
				</search>

				<div class="tags-filter-row">
					<div class="sort-menu-wrap">
						<Button
							bind:element={sortMenuAnchor}
							variant="tonal"
							size="xs"
							type="button"
							aria-haspopup="menu"
							aria-expanded={sortMenuOpen}
							onclick={() => {
								sortMenuOpen = !sortMenuOpen;
							}}
						>
							{#snippet start()}
								<Icon>sort</Icon>
							{/snippet}
							{SORT_LABELS[sort]}
							{#snippet end()}
								<Icon>arrow_drop_down</Icon>
							{/snippet}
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
									onclick={() => handleSortChange(value as ListTagsSort)}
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

					<FilterChip
						label="未使用を含む"
						bind:selected={
							() => includeUnused,
							(next) => {
		includeUnused = Boolean(next);
		void loadTags(true);
	}
						}
					/>
				</div>
			</div>

			<ChipSet class="tags-category-chips" aria-label="カテゴリフィルター">
				<FilterChip
					value="all"
					label={`すべて (${allCategoryTotal})`}
					bind:group={categoryGroup}
					onchange={() => selectCategory('all')}
				/>
				{#each TAG_CATEGORY_ORDER as cat (cat)}
					{@const meta = TAG_CATEGORY_META[cat]}
					{@const count = categoryCounts[cat] ?? 0}
					<FilterChip
						value={cat}
						label={`${meta.label} (${count})`}
						bind:group={categoryGroup}
						onchange={() => selectCategory(cat)}
					>
						{#snippet icon()}
							<Icon>{meta.icon}</Icon>
						{/snippet}
					</FilterChip>
				{/each}
			</ChipSet>
		</div>

		{#if loading}
			<div class="tags-loading">
				<LoadingIndicator contained aria-label="タグを読み込み中" />
			</div>
		{:else if errorMessage}
			<div class="tags-error" role="alert">
				<p>{errorMessage}</p>
				<Button
					variant="tonal"
					type="button"
					onclick={() => void loadTags(true)}
				>
					再試行
				</Button>
			</div>
		{:else if items.length === 0}
			<EmptyState
				icon="sell"
				headline={committedQuery || category
					? '条件に一致するタグがありません'
					: 'タグはまだありません'}
				description={committedQuery || category
					? '検索キーワードやカテゴリフィルターを変更してください。'
					: '画像をアップロードすると、自動タグ付けによりタグが登録されます。'}
			>
				{#snippet action()}
					{#if committedQuery || category}
						<Button
							variant="tonal"
							type="button"
							onclick={() => {
								searchQuery = '';
								committedQuery = '';
								category = '';
								categoryGroup = ['all'];
								syncUrlAndLoad();
							}}
						>
							条件をリセット
						</Button>
					{/if}
				{/snippet}
			</EmptyState>
		{:else}
			<TagList
				{items}
				{selectedSet}
				hasMore={hasMore && !resetting}
				{loadingMore}
				onLoadMore={() => void loadTags(false)}
				onToggleSelect={toggleTagSelection}
				onEditCategory={openEditCategoryDialog}
			/>

			{#if loadingMore}
				<div class="tags-load-more">
					<LoadingIndicator aria-label="さらに読み込み中" />
				</div>
			{/if}
		{/if}
	</div>

	{#if selectedTagNames.length > 0}
		<div class="selection-toolbar-anchor">
			<Toolbar
				variant="floating"
				placement="bottom"
				aria-label="選択したタグの操作"
			>
				<IconButton
					type="button"
					aria-label="選択を解除"
					title="選択を解除"
					onclick={() => {
						selectedTagNames = [];
					}}
				>
					<Icon>close</Icon>
				</IconButton>
				<span class="selection-count">{selectedTagNames.length}件選択中</span>
				<Button
					variant="filled"
					shape="round"
					href={buildLibrarySearchUrl({ tags: selectedTagNames })}
				>
					{#snippet start()}
						<Icon>search</Icon>
					{/snippet}
					検索
				</Button>
			</Toolbar>
		</div>
	{/if}
</div>

<Dialog
	bind:open={editDialogOpen}
	headline="タグカテゴリを変更"
	supportingText={editingTag
		? `タグ「${getTagDisplay(editingTag.name, editingTag.translations).label}」の表示カテゴリを選択します。`
		: ''}
	closedby={savingCategory ? 'none' : 'any'}
>
	<div class="edit-dialog-body">
		<Select
			variant="outlined"
			label="カテゴリ"
			options={categorySelectOptions}
			bind:value={editCategory}
			class="edit-category-select"
		/>
	</div>

	{#snippet actions()}
		<Button
			variant="text"
			type="button"
			disabled={savingCategory}
			onclick={() => {
				editDialogOpen = false;
			}}
		>
			キャンセル
		</Button>
		<Button
			variant="filled"
			type="button"
			loading={savingCategory}
			loadingAriaLabel="保存中"
			disabled={savingCategory}
			onclick={() => void saveCategoryChange()}
		>
			保存
		</Button>
	{/snippet}
</Dialog>

<style>
	.tags-page {
		display: flex;
		flex-direction: column;
		min-height: 100%;
	}

	:global(.tags-app-bar .np-app-bar-row) {
		min-height: 3.5rem;
		padding-inline: 1.5rem;
	}

	.tags-heading {
		display: flex;
		align-items: baseline;
		gap: 0.5rem;
		min-width: 0;
	}

	.tags-title {
		margin: 0;
		font-size: 1.375rem;
		line-height: 1.75rem;
		font-weight: 400;
		color: var(--np-color-on-surface);
		white-space: nowrap;
	}

	.tags-total {
		font-size: 0.875rem;
		line-height: 1.25rem;
		font-weight: 500;
		color: var(--np-color-on-surface-variant);
		font-variant-numeric: tabular-nums;
		white-space: nowrap;
	}

	.tags-body {
		display: flex;
		flex-direction: column;
		gap: 1rem;
		width: 100%;
		max-width: 1120px;
		margin-inline: auto;
		padding: 0.75rem 1.5rem 2.5rem;
	}

	.tags-body.has-selection-bar {
		padding-bottom: 7rem;
	}

	@media (width < 600px) {
		:global(.tags-app-bar .np-app-bar-row) {
			padding-inline: 0.75rem;
		}

		.tags-body {
			padding: 0.5rem 0.75rem 2rem;
		}
	}

	.tags-controls {
		display: flex;
		flex-direction: column;
		gap: 0.5rem;
	}

	.tags-search-row {
		display: flex;
		flex-direction: column;
		gap: 0.5rem;
	}

	.tags-search-bar {
		display: flex;
		align-items: center;
		gap: 0.25rem;
		height: 3.5rem;
		padding-inline: 0.5rem 0.25rem;
		border: none;
		border-radius: var(--np-shape-corner-full);
		background-color: var(--np-color-surface-container-high);
		color: var(--np-color-on-surface-variant);
		transition: background-color var(--np-motion-expressive-fast-effects);
	}

	.tags-search-bar:focus-within {
		outline: 3px solid var(--np-color-secondary);
		outline-offset: 2px;
	}

	.tags-search-leading {
		display: flex;
		align-items: center;
		justify-content: center;
		flex: none;
		width: 3rem;
		height: 3rem;
	}

	.tags-search-input {
		flex: 1;
		min-width: 0;
		height: 100%;
		padding: 0;
		border: none;
		outline: none;
		background: transparent;
		font: inherit;
		font-size: 0.9375rem;
		line-height: 1.5rem;
		color: var(--np-color-on-surface);
	}

	.tags-search-input::placeholder {
		color: var(--np-color-on-surface-variant);
		opacity: 1;
	}

	.tags-filter-row {
		display: flex;
		align-items: center;
		flex-wrap: nowrap;
		gap: 0.5rem;
	}

	.sort-menu-wrap {
		position: relative;
		flex: none;
	}

	@media (min-width: 600px) {
		.tags-search-row {
			flex-direction: row;
			align-items: center;
			gap: 0.75rem;
		}

		.tags-search-bar {
			flex: 1 1 auto;
			max-width: 32rem;
		}

		.tags-filter-row {
			margin-inline-start: auto;
		}
	}

	:global(.tags-category-chips) {
		overflow-x: auto;
		overflow-y: hidden;
		scrollbar-width: none;
		-webkit-overflow-scrolling: touch;
	}

	:global(.tags-category-chips)::-webkit-scrollbar {
		display: none;
	}

	:global(.tags-category-chips .np-chip-set) {
		flex-wrap: nowrap;
		width: max-content;
	}

	.tags-loading {
		display: flex;
		justify-content: center;
		padding: 4rem 1rem;
	}

	.tags-error {
		display: flex;
		flex-direction: column;
		align-items: center;
		gap: 0.75rem;
		padding: 3rem 1rem;
		color: var(--np-color-error);
		text-align: center;
	}

	.tags-error p {
		margin: 0;
	}

	.tags-load-more {
		display: flex;
		justify-content: center;
		padding-block: 1rem;
	}

	.selection-toolbar-anchor {
		position: fixed;
		inset-inline: 0;
		inset-block-end: 1.25rem;
		z-index: 25;
		display: flex;
		justify-content: center;
		pointer-events: none;
		padding-inline: 1rem;
	}

	@media (width < 600px) {
		.selection-toolbar-anchor {
			inset-block-end: 5.5rem;
		}
	}

	.selection-toolbar-anchor > :global(.np-toolbar) {
		position: static;
		max-width: calc(100vw - 2rem);
		pointer-events: auto;
		gap: 0.5rem;
		padding: 0.375rem 0.5rem 0.375rem 0.75rem;
	}

	.selection-count {
		font-size: 0.875rem;
		font-weight: 500;
		white-space: nowrap;
		padding-inline: 0.25rem;
	}

	.edit-dialog-body {
		padding-top: 0.5rem;
		min-width: min(20rem, calc(100vw - 4rem));
	}

	.edit-dialog-body :global(.edit-category-select) {
		width: 100%;
	}
</style>
