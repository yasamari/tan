<script lang="ts">
	import {
		AutoComplete,
		Button,
		ChipSet,
		InputChip,
		Ripple,
		Select,
	} from 'noph-ui';
	import { Icon } from 'noph-ui/icons';
	import type { AutoCompleteOption, SelectOption } from 'noph-ui/types';
	import { untrack } from 'svelte';
	import { ApiError } from '#lib/api/custom-fetch.ts';
	import {
		addImageTag,
		listTags,
		removeImageTag,
	} from '#lib/api/generated/endpoints.ts';
	import type {
		AddImageTagInputBodyCategory,
		ImageTagResponse,
	} from '#lib/api/generated/model/index.ts';
	import { auth } from '#lib/auth/auth.svelte.ts';
	import {
		buildLibrarySearchUrl,
		getTagCategoryMeta,
		getTagDisplay,
		normalizeTagInput,
		rememberTagCategories,
		TAG_CATEGORY_META,
		TAG_CATEGORY_ORDER,
		type TagCategory,
	} from '#lib/tags/tag-meta.ts';
	import { toast } from '#lib/ui/toast.svelte.ts';
	import { goto } from '$app/navigation';

	let {
		imageId,
		tags,
		hasEmbedding,
		onTagsUpdated,
	}: {
		imageId: string;
		tags: ImageTagResponse[];
		hasEmbedding: boolean;
		onTagsUpdated: (nextTags: ImageTagResponse[]) => void;
	} = $props();

	let editMode = $state(false);
	let newTagName = $state('');
	let newTagCategory = $state<string>('');
	let submitting = $state(false);
	let removingTagId = $state<number | null>(null);
	let autocompleteOpen = $state(false);
	let rawSuggestions = $state<AutoCompleteOption[]>([]);
	let suggestionSeq = 0;

	let attachedTagNames = $derived(
		new Set(tags.map((t) => t.name.toLowerCase())),
	);
	let suggestions = $derived(
		rawSuggestions.filter(
			(opt) => !attachedTagNames.has(String(opt.value ?? '').toLowerCase()),
		),
	);

	let prevImageId = untrack(() => imageId);
	$effect(() => {
		const nextId = imageId;
		if (nextId === prevImageId) return;
		prevImageId = nextId;
		newTagName = '';
		newTagCategory = '';
		autocompleteOpen = false;
		rawSuggestions = [];
		removingTagId = null;
	});

	const categorySelectOptions: SelectOption[] = [
		{ value: '', label: '自動（既存または一般）' },
		...TAG_CATEGORY_ORDER.map((cat) => ({
			value: cat,
			label: TAG_CATEGORY_META[cat].label,
		})),
	];

	let groupedTags = $derived.by(() => {
		const byCategory = new Map<TagCategory, ImageTagResponse[]>();
		for (const cat of TAG_CATEGORY_ORDER) {
			byCategory.set(cat, []);
		}
		for (const tag of tags) {
			const cat = getTagCategoryMeta(tag.category).id;
			byCategory.get(cat)?.push(tag);
		}
		return TAG_CATEGORY_ORDER.map((cat) => ({
			meta: TAG_CATEGORY_META[cat],
			items: byCategory.get(cat) ?? [],
		})).filter((group) => group.items.length > 0);
	});

	$effect(() => {
		rememberTagCategories(tags);
	});

	// Debounce tag suggestions when edit mode is active.
	$effect(() => {
		if (!editMode) return;
		const q = newTagName.trim();
		const seq = ++suggestionSeq;
		const timer = window.setTimeout(
			() => {
				void loadSuggestions(q, seq);
			},
			q ? 160 : 0,
		);
		return () => window.clearTimeout(timer);
	});

	async function loadSuggestions(q: string, seq: number) {
		try {
			const res = await listTags({
				q: q || undefined,
				only_used: false,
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

	async function handleAddTag(event: SubmitEvent) {
		event.preventDefault();
		const normalized = normalizeTagInput(newTagName);
		if (!normalized || submitting) return;

		submitting = true;
		try {
			const res = await addImageTag(imageId, {
				name: normalized,
				...(newTagCategory
					? { category: newTagCategory as AddImageTagInputBodyCategory }
					: {}),
			});
			onTagsUpdated(res.tags);
			newTagName = '';
			newTagCategory = '';
			autocompleteOpen = false;
			toast.show(`タグ「${getTagDisplay(normalized).label}」を追加しました`);
		} catch (err: unknown) {
			if (err instanceof ApiError && err.status === 401) {
				auth.clearSession();
				await goto('/login', { replaceState: true });
				return;
			}
			toast.show(
				err instanceof ApiError ? err.detail : 'タグの追加に失敗しました',
			);
		} finally {
			submitting = false;
		}
	}

	async function handleRemoveTag(tag: ImageTagResponse) {
		if (removingTagId !== null) return;
		removingTagId = tag.tag_id;
		try {
			const res = await removeImageTag(imageId, tag.tag_id);
			onTagsUpdated(res.tags);
			toast.show(
				`タグ「${getTagDisplay(tag.name, tag.translations).label}」を削除しました`,
			);
		} catch (err: unknown) {
			if (err instanceof ApiError && err.status === 401) {
				auth.clearSession();
				await goto('/login', { replaceState: true });
				return;
			}
			toast.show(
				err instanceof ApiError ? err.detail : 'タグの削除に失敗しました',
			);
		} finally {
			removingTagId = null;
		}
	}
</script>

<section class="tag-panel" aria-label="タグ">
	<div class="tag-panel-inner">
		<div class="tag-panel-header">
			<div class="header-title-group">
				<Icon>sell</Icon>
				<h2>タグ ({tags.length})</h2>
			</div>
			<Button
				variant={editMode ? 'tonal' : 'text'}
				size="xs"
				type="button"
				onclick={() => {
					editMode = !editMode;
				}}
			>
				{#snippet start()}
					<Icon>{editMode ? 'check' : 'edit'}</Icon>
				{/snippet}
				{editMode ? '完了' : '編集'}
			</Button>
		</div>

		{#if editMode}
			<form class="add-tag-form" onsubmit={handleAddTag}>
				<div class="add-tag-fields">
					<AutoComplete
						variant="outlined"
						label="タグを追加"
						placeholder="例: hatsune_miku"
						bind:value={newTagName}
						bind:open={autocompleteOpen}
						options={suggestions}
						optionsFilter={() => true}
						clampMenuWidth
						onoptionselect={(opt, menu) => {
							newTagName = String(opt.value ?? opt.label);
							menu.hidePopover();
						}}
						class="add-tag-input"
					/>
					<Select
						variant="outlined"
						label="カテゴリ"
						options={categorySelectOptions}
						bind:value={newTagCategory}
						class="add-tag-category"
					/>
				</div>
				<div class="add-tag-actions">
					<Button
						variant="filled"
						size="s"
						type="submit"
						loading={submitting}
						loadingAriaLabel="追加中"
						disabled={submitting || !normalizeTagInput(newTagName)}
					>
						{#snippet start()}
							<Icon>add</Icon>
						{/snippet}
						追加
					</Button>
				</div>
			</form>
		{/if}

		{#if groupedTags.length === 0}
			<div class="tags-empty">
				<p class="tags-empty-text">
					{hasEmbedding
						? 'アクティブなタグはありません。'
						: '自動タグ付けが待機中、またはタグがありません。'}
				</p>
			</div>
		{:else}
			<div class="tag-groups">
				{#each groupedTags as group (group.meta.id)}
					<div class="tag-group">
						<div class={['tag-group-heading', group.meta.toneClass]}>
							<Icon>{group.meta.icon}</Icon>
							<span>{group.meta.label}</span>
						</div>

						{#if editMode}
							<ChipSet>
								{#each group.items as tag (tag.tag_id)}
									{@const display = getTagDisplay(tag.name, tag.translations)}
									<InputChip
										class={['edit-tag-chip', group.meta.toneClass]}
										selected
										disabled={removingTagId === tag.tag_id}
										label={display.label}
										title={display.hasTranslation ? tag.name : undefined}
										removeAriaLabel={`${display.label} を削除`}
										onremove={() => void handleRemoveTag(tag)}
									>
										{#snippet icon()}
											<Icon>{group.meta.icon}</Icon>
										{/snippet}
									</InputChip>
								{/each}
							</ChipSet>
						{:else}
							<div class="tag-pill-list">
								{#each group.items as tag (tag.tag_id)}
									{@const display = getTagDisplay(tag.name, tag.translations)}
									{@const sourceLabel =
										tag.source === 'auto' && tag.confidence != null
											? `自動付与 (${Math.round(tag.confidence * 100)}%)`
											: '手動追加'}
									<a
										href={buildLibrarySearchUrl({ tags: [tag.name] })}
										class={['tag-pill', group.meta.toneClass]}
										title={display.hasTranslation
											? `${tag.name} · ${sourceLabel}`
											: sourceLabel}
									>
										<span class="tag-pill-name">
											{display.label}
										</span>
										{#if tag.source === 'auto' && tag.confidence != null}
											<span class="tag-confidence">
												{Math.round(tag.confidence * 100)}%
											</span>
										{:else if tag.source === 'manual_added'}
											<span class="tag-manual-dot" aria-hidden="true">
												<Icon>person</Icon>
											</span>
										{/if}
										<Ripple />
									</a>
								{/each}
							</div>
						{/if}
					</div>
				{/each}
			</div>
		{/if}
	</div>
</section>

<style>
	.tag-panel-inner {
		display: flex;
		flex-direction: column;
		gap: 1rem;
		padding: 1rem 1.125rem;
	}

	.tag-panel-header {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: 0.75rem;
	}

	.header-title-group {
		display: flex;
		align-items: center;
		gap: 0.5rem;
		color: var(--np-color-on-surface);
		--np-icon-size: 1.25rem;
	}

	.header-title-group h2 {
		margin: 0;
		font-size: 1rem;
		font-weight: 500;
	}

	.add-tag-form {
		display: flex;
		flex-direction: column;
		gap: 0.75rem;
		padding: 0.875rem;
		border-radius: var(--np-shape-corner-medium);
		background-color: var(--np-color-surface-container);
	}

	.add-tag-fields {
		display: flex;
		flex-direction: column;
		gap: 0.75rem;
	}

	.add-tag-fields :global(.add-tag-input),
	.add-tag-fields :global(.add-tag-category) {
		width: 100%;
	}

	.add-tag-actions {
		display: flex;
		justify-content: flex-end;
	}

	.tags-empty {
		padding: 0.75rem 0.25rem;
	}

	.tags-empty-text {
		margin: 0;
		font-size: 0.875rem;
		color: var(--np-color-on-surface-variant);
	}

	.tag-groups {
		display: flex;
		flex-direction: column;
		gap: 0.875rem;
	}

	.tag-group {
		display: flex;
		flex-direction: column;
		gap: 0.4375rem;
	}

	.tag-group-heading {
		display: inline-flex;
		align-items: center;
		gap: 0.375rem;
		font-size: 0.75rem;
		font-weight: 600;
		letter-spacing: 0.02rem;
		color: var(--tan-tag-fg, var(--np-color-on-surface-variant));
		--np-icon-size: 0.9375rem;
	}

	.tag-pill-list {
		display: flex;
		flex-wrap: wrap;
		gap: 0.375rem;
	}

	.tag-pill {
		position: relative;
		display: inline-flex;
		align-items: center;
		gap: 0.375rem;
		padding: 0.3125rem 0.6875rem;
		border-radius: var(--np-shape-corner-small);
		background-color: var(--tan-tag-bg, var(--np-color-secondary-container));
		color: var(--tan-tag-fg, var(--np-color-on-secondary-container));
		text-decoration: none;
		font-size: 0.8125rem;
		font-weight: 500;
		line-height: 1.25;
		overflow: hidden;
		transition:
			filter var(--np-motion-expressive-fast-effects),
			transform var(--np-motion-expressive-fast-spatial);
	}

	.tag-pill:hover {
		filter: brightness(0.96);
	}

	.tag-pill:focus-visible {
		outline: 3px solid var(--np-color-secondary);
		outline-offset: 2px;
	}

	.tag-confidence {
		font-size: 0.6875rem;
		opacity: 0.78;
		font-variant-numeric: tabular-nums;
	}

	.tag-manual-dot {
		display: inline-flex;
		opacity: 0.8;
		--np-icon-size: 0.8125rem;
	}

	.tag-group :global(.edit-tag-chip.np-input-chip-selected::before) {
		background-color: var(--tan-tag-bg, var(--np-color-secondary-container));
	}

	.tag-group
		:global(.edit-tag-chip.np-input-chip-selected .np-input-chip-label),
	.tag-group :global(.edit-tag-chip.np-input-chip-selected .np-chip-icon) {
		color: var(--tan-tag-fg, var(--np-color-on-secondary-container));
	}

	.tag-group :global(.edit-tag-chip.np-input-chip-selected) {
		--np-icon-button-icon-color: var(
			--tan-tag-fg,
			var(--np-color-on-secondary-container)
		);
	}
</style>
