<script lang="ts">
	import {
		AutoComplete,
		Button,
		ChipSet,
		Dialog,
		InputChip,
		Select,
	} from 'noph-ui';
	import { Icon } from 'noph-ui/icons';
	import type { AutoCompleteOption, SelectOption } from 'noph-ui/types';
	import { ApiError } from '#lib/api/custom-fetch.ts';
	import {
		batchUpdateImageTags,
		listTags,
	} from '#lib/api/generated/endpoints.ts';
	import type {
		BatchAddTagItem,
		BatchAddTagItemCategory,
	} from '#lib/api/generated/model/index.ts';
	import { auth } from '#lib/auth/auth.svelte.ts';
	import { runChunkedBatch } from '#lib/library/selection.svelte.ts';
	import {
		getCachedTagCategory,
		getTagCategoryMeta,
		getTagDisplay,
		normalizeTagInput,
		rememberTagCategories,
		TAG_CATEGORY_META,
		TAG_CATEGORY_ORDER,
	} from '#lib/tags/tag-meta.ts';
	import { toast } from '#lib/ui/toast.svelte.ts';
	import { goto } from '$app/navigation';

	interface PendingAddTag {
		name: string;
		category?: string;
	}

	let {
		open = $bindable(false),
		targetImageIds,
		selectedDisplayCount,
		onUpdated,
	}: {
		open?: boolean;
		targetImageIds: string[];
		selectedDisplayCount: number;
		onUpdated?: () => void;
	} = $props();

	let addInput = $state('');
	let addCategory = $state('');
	let addOpen = $state(false);
	let addSuggestionsRaw = $state<AutoCompleteOption[]>([]);
	let addSeq = 0;

	let removeInput = $state('');
	let removeOpen = $state(false);
	let removeSuggestionsRaw = $state<AutoCompleteOption[]>([]);
	let removeSeq = 0;

	let pendingAdds = $state<PendingAddTag[]>([]);
	let pendingRemoves = $state<string[]>([]);
	let submitting = $state(false);

	const categoryOptions: SelectOption[] = [
		{ value: '', label: '自動（既存または一般）' },
		...TAG_CATEGORY_ORDER.map((cat) => ({
			value: cat,
			label: TAG_CATEGORY_META[cat].label,
		})),
	];

	let wasOpen = false;
	$effect(() => {
		const isOpen = open;
		if (isOpen && !wasOpen) {
			addInput = '';
			addCategory = '';
			addOpen = false;
			removeInput = '';
			removeOpen = false;
			pendingAdds = [];
			pendingRemoves = [];
		}
		wasOpen = isOpen;
	});

	let usedTagNames = $derived(
		new Set([
			...pendingAdds.map((t) => t.name),
			...pendingRemoves.map((n) => n),
		]),
	);

	let addSuggestions = $derived(
		addSuggestionsRaw.filter(
			(opt) => !usedTagNames.has(String(opt.value ?? '').toLowerCase()),
		),
	);

	let removeSuggestions = $derived(
		removeSuggestionsRaw.filter(
			(opt) => !usedTagNames.has(String(opt.value ?? '').toLowerCase()),
		),
	);

	$effect(() => {
		if (!open) return;
		const q = addInput.trim();
		const seq = ++addSeq;
		const timer = window.setTimeout(
			() => {
				void fetchSuggestions(q, false, (opts) => {
					if (seq === addSeq) addSuggestionsRaw = opts;
				});
			},
			q ? 160 : 0,
		);
		return () => window.clearTimeout(timer);
	});

	$effect(() => {
		if (!open) return;
		const q = removeInput.trim();
		const seq = ++removeSeq;
		const timer = window.setTimeout(
			() => {
				void fetchSuggestions(q, true, (opts) => {
					if (seq === removeSeq) removeSuggestionsRaw = opts;
				});
			},
			q ? 160 : 0,
		);
		return () => window.clearTimeout(timer);
	});

	async function fetchSuggestions(
		q: string,
		onlyUsed: boolean,
		apply: (opts: AutoCompleteOption[]) => void,
	) {
		try {
			const res = await listTags({
				q: q || undefined,
				only_used: onlyUsed,
				sort: 'count',
				limit: 10,
			});
			rememberTagCategories(res.items);
			apply(
				res.items.map((item) => {
					const d = getTagDisplay(item.name, item.translations);
					const catLabel = getTagCategoryMeta(item.category).label;
					return {
						label: d.label,
						value: item.name,
						supportingText: d.hasTranslation
							? `${d.original} ・ ${catLabel} ・ ${item.image_count} 件`
							: `${catLabel} ・ ${item.image_count} 件`,
					};
				}),
			);
		} catch {
			apply([]);
		}
	}

	function commitAddTag(raw: string) {
		const norm = normalizeTagInput(raw);
		if (!norm) return;
		pendingRemoves = pendingRemoves.filter((n) => n !== norm);
		const cat = addCategory || undefined;
		const existingIdx = pendingAdds.findIndex((t) => t.name === norm);
		if (existingIdx >= 0) {
			pendingAdds = pendingAdds.map((t, i) =>
				i === existingIdx ? { name: norm, category: cat ?? t.category } : t,
			);
		} else {
			pendingAdds = [...pendingAdds, { name: norm, category: cat }];
		}
		addInput = '';
		addOpen = false;
	}

	function commitRemoveTag(raw: string) {
		const cleaned = raw.trim().replace(/^-+/, '');
		const norm = normalizeTagInput(cleaned);
		if (!norm) return;
		pendingAdds = pendingAdds.filter((t) => t.name !== norm);
		if (!pendingRemoves.includes(norm)) {
			pendingRemoves = [...pendingRemoves, norm];
		}
		removeInput = '';
		removeOpen = false;
	}

	let canSubmit = $derived(
		targetImageIds.length > 0 &&
			(pendingAdds.length > 0 ||
				pendingRemoves.length > 0 ||
				normalizeTagInput(addInput).length > 0 ||
				normalizeTagInput(removeInput).length > 0),
	);

	async function handleSubmit(event?: SubmitEvent) {
		event?.preventDefault();
		if (submitting || targetImageIds.length === 0) return;

		if (addInput.trim()) commitAddTag(addInput);
		if (removeInput.trim()) commitRemoveTag(removeInput);

		if (pendingAdds.length === 0 && pendingRemoves.length === 0) {
			return;
		}

		submitting = true;
		const addPayload: BatchAddTagItem[] = pendingAdds.map((item) => ({
			name: item.name,
			...(item.category
				? { category: item.category as BatchAddTagItemCategory }
				: {}),
		}));
		const removePayload = [...pendingRemoves];

		try {
			const results = await runChunkedBatch(targetImageIds, (chunk) =>
				batchUpdateImageTags({
					image_ids: chunk,
					add_tags: addPayload.length > 0 ? addPayload : undefined,
					remove_tags: removePayload.length > 0 ? removePayload : undefined,
				}),
			);
			const totalUpdated = results.reduce((sum, r) => sum + r.updated_count, 0);
			open = false;
			toast.show(`${totalUpdated} 枚の画像タグを一括更新しました`);
			onUpdated?.();
		} catch (err: unknown) {
			if (err instanceof ApiError && err.status === 401) {
				auth.clearSession();
				await goto('/login', { replaceState: true });
				return;
			}
			toast.show(
				err instanceof ApiError ? err.detail : '一括タグ更新に失敗しました',
			);
		} finally {
			submitting = false;
		}
	}
</script>

<Dialog
	bind:open
	headline={`タグを一括編集（${selectedDisplayCount}件）`}
	supportingText={targetImageIds.length !== selectedDisplayCount
		? `選択中の投稿に含まれる合計 ${targetImageIds.length} 枚の画像に対して、タグの追加・削除（自動タグ再付与の抑止を含む）を適用します。`
		: '選択したすべての作品にタグを追加、または削除（自動タグ再付与の抑止を含む）します。'}
	closedby={submitting ? 'none' : 'any'}
>
	<form id="batch-tag-form" class="batch-tag-form" onsubmit={handleSubmit}>
		<div class="tag-section">
			<span class="section-label">追加するタグ</span>
			<div class="input-row">
				<div class="input-main">
					<AutoComplete
						variant="outlined"
						label="追加タグ名"
						placeholder="例: wallpaper, hatsune_miku"
						bind:value={addInput}
						bind:open={addOpen}
						options={addSuggestions}
						optionsFilter={() => true}
						clampMenuWidth
						onoptionselect={(opt, menu) => {
							commitAddTag(String(opt.value ?? opt.label));
							menu.hidePopover();
						}}
						onkeydown={(e: KeyboardEvent) => {
							if (e.key === 'Enter' && addInput.trim()) {
								e.preventDefault();
								commitAddTag(addInput);
							}
						}}
					/>
				</div>
				<div class="input-cat">
					<Select
						variant="outlined"
						label="カテゴリ"
						options={categoryOptions}
						bind:value={addCategory}
						clampMenuWidth
					/>
				</div>
				<Button
					variant="tonal"
					type="button"
					disabled={!addInput.trim()}
					onclick={() => commitAddTag(addInput)}
				>
					追加
				</Button>
			</div>

			{#if pendingAdds.length > 0}
				<ChipSet class="batch-chips" aria-label="追加予定のタグ">
					{#each pendingAdds as item (item.name)}
						{@const resolvedCat =
							item.category ?? getCachedTagCategory(item.name)}
						{@const meta = getTagCategoryMeta(resolvedCat)}
						{@const display = getTagDisplay(item.name)}
						<InputChip
							class={['batch-chip', meta.toneClass]}
							selected
							label={`+${display.label}`}
							removeAriaLabel={`${display.label} を取り消す`}
							onremove={() => {
								pendingAdds = pendingAdds.filter((t) => t.name !== item.name);
							}}
						>
							{#snippet icon()}
								<Icon>{meta.icon}</Icon>
							{/snippet}
						</InputChip>
					{/each}
				</ChipSet>
			{/if}
		</div>

		<div class="tag-section">
			<span class="section-label">削除するタグ（自動再付与も抑止）</span>
			<div class="input-row">
				<div class="input-main">
					<AutoComplete
						variant="outlined"
						label="削除タグ名"
						placeholder="削除したいタグを検索・入力"
						bind:value={removeInput}
						bind:open={removeOpen}
						options={removeSuggestions}
						optionsFilter={() => true}
						clampMenuWidth
						onoptionselect={(opt, menu) => {
							commitRemoveTag(String(opt.value ?? opt.label));
							menu.hidePopover();
						}}
						onkeydown={(e: KeyboardEvent) => {
							if (e.key === 'Enter' && removeInput.trim()) {
								e.preventDefault();
								commitRemoveTag(removeInput);
							}
						}}
					/>
				</div>
				<Button
					variant="tonal"
					type="button"
					disabled={!removeInput.trim()}
					onclick={() => commitRemoveTag(removeInput)}
				>
					削除指定
				</Button>
			</div>

			{#if pendingRemoves.length > 0}
				<ChipSet class="batch-chips" aria-label="削除予定のタグ">
					{#each pendingRemoves as tagName (tagName)}
						{@const display = getTagDisplay(tagName)}
						<InputChip
							class="batch-chip batch-chip-remove"
							selected
							label={`-${display.label}`}
							removeAriaLabel={`${display.label} の削除指定を取り消す`}
							onremove={() => {
								pendingRemoves = pendingRemoves.filter((n) => n !== tagName);
							}}
						>
							{#snippet icon()}
								<Icon>block</Icon>
							{/snippet}
						</InputChip>
					{/each}
				</ChipSet>
			{/if}
		</div>
	</form>

	{#snippet actions()}
		<Button
			variant="text"
			type="button"
			disabled={submitting}
			onclick={() => {
				open = false;
			}}
		>
			キャンセル
		</Button>
		<Button
			variant="filled"
			type="submit"
			form="batch-tag-form"
			loading={submitting}
			loadingAriaLabel="適用中"
			disabled={submitting || !canSubmit}
		>
			一括適用
		</Button>
	{/snippet}
</Dialog>

<style>
	.batch-tag-form {
		display: flex;
		flex-direction: column;
		gap: 1.25rem;
		min-width: min(30rem, 82vw);
		padding-top: 0.25rem;
	}

	.tag-section {
		display: flex;
		flex-direction: column;
		gap: 0.5rem;
	}

	.section-label {
		font-size: 0.8125rem;
		font-weight: 600;
		color: var(--np-color-on-surface-variant);
	}

	.input-row {
		display: flex;
		flex-wrap: wrap;
		align-items: flex-start;
		gap: 0.5rem;
	}

	.input-main {
		flex: 1 1 12rem;
		min-width: 0;
	}

	.input-cat {
		flex: 0 1 10.5rem;
		min-width: 9rem;
	}

	.input-row :global(.np-button) {
		margin-top: 0.375rem;
		flex: none;
	}

	.batch-tag-form :global(.batch-chips) {
		display: flex;
		flex-wrap: wrap;
		gap: 0.375rem;
	}

	.batch-tag-form :global(.batch-chip.np-input-chip-selected::before) {
		background-color: var(--tan-tag-bg, var(--np-color-secondary-container));
	}

	.batch-tag-form
		:global(.batch-chip.np-input-chip-selected .np-input-chip-label),
	.batch-tag-form :global(.batch-chip.np-input-chip-selected .np-chip-icon) {
		color: var(--tan-tag-fg, var(--np-color-on-secondary-container));
	}

	.batch-tag-form :global(.batch-chip-remove) {
		--tan-tag-bg: light-dark(#ffdad6, #690005);
		--tan-tag-fg: light-dark(#410002, #ffdad6);
	}
</style>
