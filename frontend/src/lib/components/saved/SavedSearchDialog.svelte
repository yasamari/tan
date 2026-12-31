<script lang="ts">
	import {
		AutoComplete,
		Button,
		ChipSet,
		Dialog,
		FilterChip,
		InputChip,
		Select,
		TextField,
	} from 'noph-ui';
	import { Icon } from 'noph-ui/icons';
	import type { AutoCompleteOption, SelectOption } from 'noph-ui/types';
	import { ApiError } from '#lib/api/custom-fetch.ts';
	import { listTags } from '#lib/api/generated/endpoints.ts';
	import type {
		SavedSearchBody,
		SavedSearchBodyGroupBy,
		SavedSearchBodySort,
		SavedSearchBodyTagged,
		SavedSearchResponse,
	} from '#lib/api/generated/model/index.ts';
	import { auth } from '#lib/auth/auth.svelte.ts';
	import {
		LIBRARY_SORT_LABELS,
		type LibraryGroupBy,
		type LibrarySortKey,
		type LibraryTaggedKey,
		suggestSavedSearchName,
		VALID_LIBRARY_SORTS,
	} from '#lib/library/search-url.ts';
	import { savedSearchesStore } from '#lib/saved/saved-searches.svelte.ts';
	import {
		getCachedTagCategory,
		getTagCategoryMeta,
		getTagDisplay,
		normalizeTagInput,
		rememberTagCategories,
		type SearchTagToken,
	} from '#lib/tags/tag-meta.ts';
	import { toast } from '#lib/ui/toast.svelte.ts';
	import { goto } from '$app/navigation';

	export interface SavedSearchInitialCriteria {
		tokens: SearchTagToken[];
		query: string;
		favoritesOnly: boolean;
		tagged?: LibraryTaggedKey;
		groupBy: LibraryGroupBy;
		sort: LibrarySortKey;
	}

	let {
		open = $bindable(false),
		editing = null,
		initialCriteria = null,
		onSaved,
	}: {
		open?: boolean;
		editing?: SavedSearchResponse | null;
		initialCriteria?: SavedSearchInitialCriteria | null;
		onSaved?: (saved: SavedSearchResponse) => void;
	} = $props();

	let name = $state('');
	let tokens = $state<SearchTagToken[]>([]);
	let query = $state('');
	let favoritesOnly = $state(false);
	let groupBy = $state<LibraryGroupBy>('none');
	let tagged = $state<LibraryTaggedKey>('all');
	let sort = $state<LibrarySortKey>('newest');

	let tagInput = $state('');
	let tagAutocompleteOpen = $state(false);
	let rawSuggestions = $state<AutoCompleteOption[]>([]);
	let suggestionSeq = 0;

	let saving = $state(false);
	let nameError = $state('');

	const sortOptions: SelectOption[] = (
		Object.entries(LIBRARY_SORT_LABELS) as [LibrarySortKey, string][]
	).map(([value, label]) => ({
		value,
		label,
	}));

	let wasOpen = false;
	$effect(() => {
		const isOpen = open;
		if (isOpen && !wasOpen) {
			hydrateForm();
		}
		wasOpen = isOpen;
	});

	function hydrateForm() {
		nameError = '';
		tagInput = '';
		tagAutocompleteOpen = false;

		if (editing) {
			name = editing.name;
			const hydratedTokens: SearchTagToken[] = [
				...editing.tags.map((t) => ({
					name: t,
					mode: 'include' as const,
					category: getCachedTagCategory(t),
				})),
				...editing.exclude_tags.map((t) => ({
					name: t,
					mode: 'exclude' as const,
					category: getCachedTagCategory(t),
				})),
			];
			tokens = hydratedTokens;
			query = editing.query;
			favoritesOnly = editing.favorites_only;
			groupBy = editing.group_by === 'post' ? 'post' : 'none';
			tagged =
				editing.tagged === 'tagged' || editing.tagged === 'untagged'
					? editing.tagged
					: 'all';
			sort = VALID_LIBRARY_SORTS.has(editing.sort as LibrarySortKey)
				? (editing.sort as LibrarySortKey)
				: 'newest';
			return;
		}

		if (initialCriteria) {
			tokens = initialCriteria.tokens.map((t) => ({ ...t }));
			query = initialCriteria.query;
			favoritesOnly = initialCriteria.favoritesOnly;
			groupBy = initialCriteria.groupBy;
			tagged = initialCriteria.tagged ?? 'all';
			sort = initialCriteria.sort;
			name = suggestSavedSearchName({
				tokens: initialCriteria.tokens,
				query: initialCriteria.query,
				favoritesOnly: initialCriteria.favoritesOnly,
				groupBy: initialCriteria.groupBy,
			});
			return;
		}

		name = '';
		tokens = [];
		query = '';
		favoritesOnly = false;
		groupBy = 'none';
		tagged = 'all';
		sort = 'newest';
	}

	let existingTokenNames = $derived(
		new Set(tokens.map((t) => normalizeTagInput(t.name))),
	);
	let trimmedTagInput = $derived(tagInput.trim());
	let isExcludeTagInput = $derived(trimmedTagInput.startsWith('-'));
	let lookupQuery = $derived(
		isExcludeTagInput
			? trimmedTagInput.replace(/^-+/, '').trim()
			: trimmedTagInput,
	);
	let filteredSuggestions = $derived(
		rawSuggestions.filter(
			(opt) => !existingTokenNames.has(String(opt.value ?? '').toLowerCase()),
		),
	);

	$effect(() => {
		if (!open) return;
		const q = lookupQuery;
		const seq = ++suggestionSeq;
		const timer = window.setTimeout(
			() => {
				void fetchTagSuggestions(q, seq);
			},
			q ? 160 : 0,
		);
		return () => window.clearTimeout(timer);
	});

	async function fetchTagSuggestions(q: string, seq: number) {
		try {
			const res = await listTags({
				q: q || undefined,
				only_used: true,
				sort: 'count',
				limit: 10,
			});
			if (seq !== suggestionSeq) return;
			rememberTagCategories(res.items);
			rawSuggestions = res.items.map((item) => {
				const d = getTagDisplay(item.name, item.translations);
				const catLabel = getTagCategoryMeta(item.category).label;
				return {
					label: d.label,
					value: item.name,
					supportingText: d.hasTranslation
						? `${d.original} ・ ${catLabel} ・ ${item.image_count} 件`
						: `${catLabel} ・ ${item.image_count} 件`,
				};
			});
		} catch {
			if (seq === suggestionSeq) {
				rawSuggestions = [];
			}
		}
	}

	function addTagToken(raw: string, explicitMode?: 'include' | 'exclude') {
		const trimmed = raw.trim();
		if (!trimmed) return;
		const exclude = explicitMode
			? explicitMode === 'exclude'
			: trimmed.startsWith('-');
		const cleaned = exclude ? trimmed.replace(/^-+/, '').trim() : trimmed;
		const norm = normalizeTagInput(cleaned);
		if (!norm) return;
		const mode: 'include' | 'exclude' = exclude ? 'exclude' : 'include';
		const category = getCachedTagCategory(norm);

		const existingIdx = tokens.findIndex(
			(t) => normalizeTagInput(t.name) === norm,
		);
		if (existingIdx >= 0) {
			tokens = tokens.map((t, i) =>
				i === existingIdx
					? { ...t, mode, category: category ?? t.category }
					: t,
			);
		} else {
			tokens = [...tokens, { name: norm, mode, category }];
		}
		tagInput = '';
		tagAutocompleteOpen = false;
	}

	function toggleTokenMode(index: number) {
		tokens = tokens.map((t, i) =>
			i === index
				? { ...t, mode: t.mode === 'include' ? 'exclude' : 'include' }
				: t,
		);
	}

	function removeToken(index: number) {
		tokens = tokens.filter((_, i) => i !== index);
	}

	async function handleSave(event?: SubmitEvent) {
		event?.preventDefault();
		if (saving) return;

		if (trimmedTagInput) {
			addTagToken(trimmedTagInput);
		}

		const trimmedName = name.trim();
		if (!trimmedName) {
			nameError = '名前を入力してください';
			return;
		}
		nameError = '';
		saving = true;

		const body: SavedSearchBody = {
			name: trimmedName,
			tags: tokens.filter((t) => t.mode === 'include').map((t) => t.name),
			exclude_tags: tokens
				.filter((t) => t.mode === 'exclude')
				.map((t) => t.name),
			query: query.trim() || undefined,
			tagged: tagged as SavedSearchBodyTagged,
			favorites_only: favoritesOnly,
			group_by: groupBy as SavedSearchBodyGroupBy,
			sort: sort as SavedSearchBodySort,
		};

		try {
			const saved = editing
				? await savedSearchesStore.update(editing.id, body)
				: await savedSearchesStore.create(body);
			open = false;
			toast.show(
				editing
					? `「${saved.name}」を更新しました`
					: `「${saved.name}」を保存しました`,
			);
			onSaved?.(saved);
		} catch (err: unknown) {
			if (err instanceof ApiError && err.status === 401) {
				auth.clearSession();
				await goto('/login', { replaceState: true });
				return;
			}
			if (err instanceof ApiError) {
				const fieldIssues = err.issuesFor('name');
				if (fieldIssues?.[0]) {
					nameError = fieldIssues[0].message;
					return;
				}
				toast.show(err.detail);
			} else {
				toast.show('検索条件の保存に失敗しました');
			}
		} finally {
			saving = false;
		}
	}
</script>

<Dialog
	bind:open
	headline={editing ? '保存した検索を編集' : '検索条件を保存'}
	supportingText="よく使うタグや絞り込み条件に名前をつけて、検索バーや「保存済み」タブからすぐに呼び出せます。"
	closedby={saving ? 'none' : 'any'}
>
	<form id="saved-search-form" class="saved-search-form" onsubmit={handleSave}>
		<TextField
			variant="outlined"
			label="名前"
			placeholder="例: 初音ミク お気に入り"
			maxlength={120}
			required
			bind:value={name}
			issues={nameError ? [{ message: nameError }] : undefined}
			oninput={() => {
				if (nameError) nameError = '';
			}}
		/>

		<div class="field-block">
			<div class="tag-add-row">
				<div class="tag-add-autocomplete">
					<AutoComplete
						variant="outlined"
						label="タグを追加（-で除外）"
						placeholder="例: hatsune_miku, -comic"
						bind:value={tagInput}
						bind:open={tagAutocompleteOpen}
						options={filteredSuggestions}
						optionsFilter={() => true}
						clampMenuWidth
						onoptionselect={(opt, menu) => {
							const mode = isExcludeTagInput ? 'exclude' : 'include';
							addTagToken(String(opt.value ?? opt.label), mode);
							menu.hidePopover();
						}}
						onkeydown={(e: KeyboardEvent) => {
							if (e.key === 'Enter' && trimmedTagInput) {
								e.preventDefault();
								addTagToken(trimmedTagInput);
							}
						}}
					/>
				</div>
				<Button
					variant="tonal"
					type="button"
					disabled={!trimmedTagInput}
					onclick={() => addTagToken(trimmedTagInput)}
				>
					追加
				</Button>
			</div>

			{#if tokens.length > 0}
				<ChipSet class="saved-token-chips" aria-label="設定中のタグ条件">
					{#each tokens as token, idx (token.name)}
						{@const meta = getTagCategoryMeta(token.category)}
						{@const display = getTagDisplay(token.name)}
						<InputChip
							class={[
								'saved-token-chip',
								token.mode === 'include'
									? meta.toneClass
									: 'saved-token-chip-exclude',
							]}
							selected
							label={`${token.mode === 'exclude' ? '-' : ''}${display.label}`}
							title="クリックで含む/除外を切替"
							removeAriaLabel={`${display.label} を削除`}
							onclick={() => toggleTokenMode(idx)}
							onremove={() => removeToken(idx)}
						>
							{#snippet icon()}
								<Icon>{token.mode === 'exclude' ? 'block' : meta.icon}</Icon>
							{/snippet}
						</InputChip>
					{/each}
				</ChipSet>
			{/if}
		</div>

		<TextField
			variant="outlined"
			label="キーワード（任意）"
			placeholder="ファイル名・投稿タイトル・作者名など"
			maxlength={200}
			bind:value={query}
		/>

		<Select
			variant="outlined"
			label="並び順"
			options={sortOptions}
			bind:value={sort}
			clampMenuWidth
		/>

		<div class="option-chips">
			<FilterChip
				label="お気に入りのみ"
				bind:selected={
					() => favoritesOnly,
					(next) => {
		favoritesOnly = Boolean(next);
	}
				}
			>
				{#snippet icon()}
					<Icon>favorite</Icon>
				{/snippet}
			</FilterChip>

			<FilterChip
				label="投稿まとめ表示"
				bind:selected={
					() => groupBy === 'post',
					(next) => {
		groupBy = next ? 'post' : 'none';
	}
				}
			>
				{#snippet icon()}
					<Icon>layers</Icon>
				{/snippet}
			</FilterChip>
		</div>
	</form>

	{#snippet actions()}
		<Button
			variant="text"
			type="button"
			disabled={saving}
			onclick={() => {
				open = false;
			}}
		>
			キャンセル
		</Button>
		<Button
			variant="filled"
			type="submit"
			form="saved-search-form"
			loading={saving}
			loadingAriaLabel="保存中"
			disabled={saving}
		>
			{editing ? '更新' : '保存'}
		</Button>
	{/snippet}
</Dialog>

<style>
	.saved-search-form {
		display: flex;
		flex-direction: column;
		gap: 1rem;
		min-width: min(26rem, 80vw);
		padding-top: 0.25rem;
	}

	.field-block {
		display: flex;
		flex-direction: column;
		gap: 0.5rem;
	}

	.tag-add-row {
		display: flex;
		align-items: flex-start;
		gap: 0.5rem;
	}

	.tag-add-autocomplete {
		flex: 1;
		min-width: 0;
	}

	.tag-add-row :global(.np-button) {
		margin-top: 0.375rem;
		flex: none;
	}

	.saved-search-form :global(.saved-token-chips) {
		display: flex;
		flex-wrap: wrap;
		gap: 0.375rem;
	}

	.saved-search-form :global(.saved-token-chip.np-input-chip-selected::before) {
		background-color: var(--tan-tag-bg, var(--np-color-secondary-container));
	}

	.saved-search-form
		:global(.saved-token-chip.np-input-chip-selected .np-input-chip-label),
	.saved-search-form
		:global(.saved-token-chip.np-input-chip-selected .np-chip-icon) {
		color: var(--tan-tag-fg, var(--np-color-on-secondary-container));
	}

	.saved-search-form :global(.saved-token-chip-exclude) {
		--tan-tag-bg: light-dark(#ffdad6, #690005);
		--tan-tag-fg: light-dark(#410002, #ffdad6);
	}

	.option-chips {
		display: flex;
		flex-wrap: wrap;
		gap: 0.5rem;
	}
</style>
