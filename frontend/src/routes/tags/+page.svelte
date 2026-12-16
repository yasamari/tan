<script lang="ts">
	import {
		AppBar,
		Button,
		ButtonGroup,
		ChipSet,
		Dialog,
		FilterChip,
		IconButton,
		LoadingIndicator,
		Select,
		TextField,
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
	import TagCard from '#lib/components/tags/TagCard.svelte';
	import { libraryEvents } from '#lib/library/events.svelte.ts';
	import {
		buildLibrarySearchUrl,
		formatTagDisplay,
		isTagCategory,
		rememberTagCategories,
		TAG_CATEGORY_META,
		TAG_CATEGORY_ORDER,
		type TagCategory,
	} from '#lib/tags/tag-meta.ts';
	import { toast } from '#lib/ui/toast.svelte.ts';
	import { goto } from '$app/navigation';
	import { page } from '$app/state';

	const PAGE_SIZE = 48;
	const VALID_SORTS = new Set<ListTagsSort>(['count', 'name', 'recent']);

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
	let errorMessage = $state('');

	let selectedTagNames = $state<string[]>([]);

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
		const seq = ++activeSeq;
		errorMessage = '';
		if (reset) {
			loading = items.length === 0;
			loadingMore = false;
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
			editDialogOpen = false;
			editingTag = null;
			toast.show(
				`「${formatTagDisplay(updated.name)}」のカテゴリを更新しました`,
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
	<AppBar
		variant="small"
		headline="タグ"
		subtitle={`${totalCount.toLocaleString()} 件のタグ`}
		headlineLevel={1}
	/>

	<div
		class={['tags-body', selectedTagNames.length > 0 && 'has-selection-bar']}
	>
		<div class="tags-controls">
			<div class="tags-search-row">
				<TextField
					variant="outlined"
					label="タグを検索"
					placeholder="例: hatsune miku, 1girl"
					bind:value={searchQuery}
					class="tags-search-field"
				>
					{#snippet start()}
						<Icon>search</Icon>
					{/snippet}
					{#snippet end()}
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
					{/snippet}
				</TextField>

				<div class="tags-sort-row">
					<ButtonGroup
						variant="connected"
						selection="single"
						required
						size="xs"
						value={sort}
						aria-label="タグの並び替え"
					>
						<Button
							variant="tonal"
							value="count"
							onclick={() => handleSortChange('count')}
						>
							多い順
						</Button>
						<Button
							variant="tonal"
							value="name"
							onclick={() => handleSortChange('name')}
						>
							名前順
						</Button>
						<Button
							variant="tonal"
							value="recent"
							onclick={() => handleSortChange('recent')}
						>
							最近
						</Button>
					</ButtonGroup>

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

			<ChipSet aria-label="カテゴリフィルター">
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
			<div class="tags-grid">
				{#each items as tag (tag.id)}
					<TagCard
						{tag}
						selected={selectedSet.has(tag.name)}
						onToggleSelect={toggleTagSelection}
						onEditCategory={openEditCategoryDialog}
					/>
				{/each}
			</div>

			{#if hasMore}
				<div class="tags-load-more">
					<Button
						variant="tonal"
						type="button"
						loading={loadingMore}
						loadingAriaLabel="読み込み中"
						disabled={loadingMore}
						onclick={() => void loadTags(false)}
					>
						さらに読み込む
					</Button>
				</div>
			{/if}
		{/if}
	</div>

	{#if selectedTagNames.length > 0}
		<div class="selection-toolbar-anchor">
			<Toolbar
				variant="floating"
				placement="bottom"
				color="vibrant"
				aria-label="複数タグ検索アクション"
			>
				<span class="selection-count">
					{selectedTagNames.length} 件のタグを選択中
				</span>
				<IconButton
					type="button"
					aria-label="選択をクリア"
					title="選択をクリア"
					onclick={() => {
						selectedTagNames = [];
					}}
				>
					<Icon>close</Icon>
				</IconButton>
				<Button
					variant="filled"
					href={buildLibrarySearchUrl({ tags: selectedTagNames })}
				>
					{#snippet start()}
						<Icon>search</Icon>
					{/snippet}
					選択したタグで検索
				</Button>
			</Toolbar>
		</div>
	{/if}
</div>

<Dialog
	bind:open={editDialogOpen}
	headline="タグカテゴリを変更"
	supportingText={editingTag
		? `タグ「${formatTagDisplay(editingTag.name)}」の表示カテゴリを選択します。`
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

	.tags-body {
		display: flex;
		flex-direction: column;
		gap: 1.25rem;
		padding: 0.75rem 1.5rem 2.5rem;
	}

	.tags-body.has-selection-bar {
		padding-bottom: 6.5rem;
	}

	@media (width < 600px) {
		.tags-body {
			padding: 0.5rem 0.75rem 2rem;
		}
	}

	.tags-controls {
		display: flex;
		flex-direction: column;
		gap: 0.875rem;
	}

	.tags-search-row {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		justify-content: space-between;
		gap: 0.75rem;
	}

	.tags-search-row :global(.tags-search-field) {
		flex: 1 1 18rem;
		max-width: 28rem;
	}

	.tags-sort-row {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 0.625rem;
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

	.tags-grid {
		display: grid;
		grid-template-columns: repeat(auto-fill, minmax(240px, 1fr));
		gap: 1rem;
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
		pointer-events: auto;
		padding-inline: 1rem 0.625rem;
		gap: 0.625rem;
	}

	.selection-count {
		font-size: 0.875rem;
		font-weight: 500;
		white-space: nowrap;
	}

	.edit-dialog-body {
		padding-top: 0.5rem;
		min-width: min(20rem, calc(100vw - 4rem));
	}

	.edit-dialog-body :global(.edit-category-select) {
		width: 100%;
	}
</style>
