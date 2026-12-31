<script lang="ts">
	import {
		CircularProgress,
		Divider,
		IconButton,
		InputChip,
		List,
		ListItem,
	} from 'noph-ui';
	import { Icon } from 'noph-ui/icons';
	import type { Snippet } from 'svelte';
	import { flushSync, onMount, untrack } from 'svelte';
	import { listTags } from '#lib/api/generated/endpoints.ts';
	import type {
		SavedSearchResponse,
		TagSummaryResponse,
	} from '#lib/api/generated/model/index.ts';
	import {
		buildSavedSearchHref,
		summarizeSavedSearch,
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
	import { goto } from '$app/navigation';

	interface SuggestionRow {
		kind: 'saved' | 'tag' | 'keyword';
		key: string;
		saved?: SavedSearchResponse;
		tag?: TagSummaryResponse;
		keyword?: string;
		mode: 'include' | 'exclude';
	}

	let {
		tokens = $bindable<SearchTagToken[]>([]),
		query = $bindable(''),
		placeholder = 'タグやキーワードで検索（-タグで除外）',
		onchange,
		trailing,
	}: {
		tokens?: SearchTagToken[];
		query?: string;
		placeholder?: string;
		onchange?: () => void;
		trailing?: Snippet;
	} = $props();

	const uid = $props.id();
	const inputId = `tag-search-input-${uid}`;
	const resultsId = `tag-search-results-${uid}`;

	let rootElement = $state<HTMLDivElement | undefined>(undefined);
	let containerElement = $state<HTMLDivElement | undefined>(undefined);
	let flowElement = $state<HTMLDivElement | undefined>(undefined);
	let inputElement = $state<HTMLInputElement | undefined>(undefined);
	let resultsElement = $state<HTMLDivElement | undefined>(undefined);
	let resultsInnerElement = $state<HTMLDivElement | undefined>(undefined);

	let expanded = $state(false);
	let leaving = $state(false);
	let fullScreen = $state(false);
	let focused = $state(false);
	let pointerFocus = $state(false);
	let pointerInside = false;

	let wasExpandedPre = untrack(() => expanded);
	let wasExpanded = untrack(() => expanded);
	let transitionFromHeight = 0;
	let heightAnimation: Animation | undefined;
	let lastTargetHeight = 0;
	let fullScreenAnimation: Animation | undefined;
	let fullScreenFromRect: DOMRect | undefined;
	let fullScreenFromRadius = '';

	let inputText = $state(untrack(() => query));
	let suggestions = $state<TagSummaryResponse[]>([]);
	let loadingSuggestions = $state(false);
	let activeIndex = $state(-1);
	let requestSeq = 0;

	const attemptedCategoryLookup = new Set<string>();
	let activeCategoryLookupKey = '';

	onMount(() => {
		if (typeof window === 'undefined') return;
		const mq = window.matchMedia('(max-width: 599px)');
		fullScreen = mq.matches;
		const handleChange = (e: MediaQueryListEvent) => {
			fullScreen = e.matches;
		};
		mq.addEventListener('change', handleChange);
		return () => mq.removeEventListener('change', handleChange);
	});

	// Keep inputText aligned when query changes via URL navigation while unfocused.
	$effect(() => {
		const external = query;
		if (!focused) {
			inputText = external;
		}
	});

	// Hydrate missing tag categories (e.g. after browser reload on /?tags=...) from cache or API.
	$effect(() => {
		const currentTokens = tokens;
		let updatedFromCache = false;
		const withCached = currentTokens.map((t) => {
			if (t.category) return t;
			const cached = getCachedTagCategory(t.name);
			if (!cached) return t;
			updatedFromCache = true;
			return { ...t, category: cached };
		});
		if (updatedFromCache) {
			tokens = withCached;
			return;
		}

		const unresolved = withCached
			.filter((t) => !t.category && !attemptedCategoryLookup.has(t.name))
			.map((t) => t.name);
		if (unresolved.length === 0) return;

		const key = unresolved.join(',');
		if (key === activeCategoryLookupKey) return;
		activeCategoryLookupKey = key;
		void hydrateTokenCategories(unresolved, key);
	});

	async function hydrateTokenCategories(names: string[], key: string) {
		try {
			const res = await listTags({
				names,
				only_used: false,
				limit: Math.min(100, names.length),
			});
			rememberTagCategories(res.items);
			for (const name of names) {
				attemptedCategoryLookup.add(name);
			}
			let changed = false;
			const next = tokens.map((t) => {
				if (t.category) return t;
				const cached = getCachedTagCategory(t.name);
				if (!cached) return t;
				changed = true;
				return { ...t, category: cached };
			});
			if (changed) {
				tokens = next;
			}
		} catch {
			// Ignore transient lookup failures; chips keep default styling.
		} finally {
			if (activeCategoryLookupKey === key) {
				activeCategoryLookupKey = '';
			}
		}
	}

	let trimmedInput = $derived(inputText.trim());
	let isExcludePrefix = $derived(trimmedInput.startsWith('-'));
	let rawLookup = $derived(
		isExcludePrefix ? trimmedInput.replace(/^-+/, '').trim() : trimmedInput,
	);
	let normalizedLookup = $derived(normalizeTagInput(rawLookup));

	let existingTokenNames = $derived(
		new Set(tokens.map((t) => normalizeTagInput(t.name))),
	);

	let filteredTagSuggestions = $derived(
		suggestions.filter(
			(tag) => !existingTokenNames.has(tag.name.toLowerCase()),
		),
	);

	let suggestionRows = $derived.by<SuggestionRow[]>(() => {
		const rows: SuggestionRow[] = [];
		if (!trimmedInput) {
			for (const saved of savedSearchesStore.items.slice(0, 6)) {
				rows.push({
					kind: 'saved',
					key: `saved:${saved.id}`,
					saved,
					mode: 'include',
				});
			}
		}
		for (const tag of filteredTagSuggestions) {
			rows.push({
				kind: 'tag',
				key: `tag:${tag.id}`,
				tag,
				mode: isExcludePrefix ? 'exclude' : 'include',
			});
		}
		if (trimmedInput && !isExcludePrefix) {
			rows.push({
				kind: 'keyword',
				key: `kw:${trimmedInput}`,
				keyword: trimmedInput,
				mode: 'include',
			});
		}
		return rows;
	});

	$effect(() => {
		if (activeIndex >= suggestionRows.length) {
			activeIndex = suggestionRows.length > 0 ? 0 : -1;
		}
	});

	function prefersReducedMotion(): boolean {
		return (
			typeof window !== 'undefined' &&
			window.matchMedia('(prefers-reduced-motion: reduce)').matches
		);
	}

	function parseMotion(token: string): KeyframeAnimationOptions {
		const [time = '', ...rest] = token.trim().split(/\s+/);
		const value = Number.parseFloat(time);
		const easing = rest.join(' ');
		return {
			duration: Number.isNaN(value)
				? 0
				: time.endsWith('ms')
					? value
					: value * 1000,
			easing: easing || 'linear',
		};
	}

	function afterExit(
		element: HTMLElement | undefined,
		fn: () => void,
		{ subtree = false } = {},
	): () => void {
		if (!element) {
			fn();
			return () => {};
		}
		let cancelled = false;
		const finish = () => {
			if (!cancelled) fn();
		};
		let inner = 0;
		const outer = requestAnimationFrame(() => {
			inner = requestAnimationFrame(() => {
				const animations = element
					.getAnimations({ subtree })
					.filter(
						(animation) =>
							animation.effect?.getTiming().iterations !==
							Number.POSITIVE_INFINITY,
					);
				if (animations.length === 0) {
					finish();
					return;
				}
				Promise.allSettled(animations.map(({ finished }) => finished)).then(
					finish,
				);
			});
		});
		return () => {
			cancelled = true;
			cancelAnimationFrame(outer);
			cancelAnimationFrame(inner);
		};
	}

	function measureDockedTargetHeight(): number {
		if (!resultsElement || !resultsInnerElement) return 0;
		const contentHeight = resultsInnerElement.offsetHeight;
		const maxHeight = Number.parseFloat(
			getComputedStyle(resultsElement).maxHeight,
		);
		return Number.isFinite(maxHeight)
			? Math.min(contentHeight, maxHeight)
			: contentHeight;
	}

	function animateDockedHeight(targetHeight: number, fromOverride?: number) {
		if (!resultsElement || fullScreen || prefersReducedMotion()) return;
		if (Math.abs(targetHeight - lastTargetHeight) < 1) return;

		const from = fromOverride ?? resultsElement.getBoundingClientRect().height;
		lastTargetHeight = targetHeight;
		heightAnimation?.cancel();
		heightAnimation = undefined;

		if (Math.abs(targetHeight - from) < 1) return;

		const motionToken = getComputedStyle(resultsElement).getPropertyValue(
			targetHeight > 0
				? '--np-motion-standard-fast-spatial'
				: '--np-motion-expressive-default-effects',
		);
		const anim = resultsElement.animate(
			[
				{ height: `${from}px`, minHeight: '0px', overflow: 'hidden' },
				{ height: `${targetHeight}px`, minHeight: '0px', overflow: 'hidden' },
			],
			parseMotion(motionToken),
		);
		heightAnimation = anim;
		const clear = () => {
			if (heightAnimation === anim) {
				heightAnimation = undefined;
			}
		};
		anim.onfinish = clear;
		anim.oncancel = clear;
	}

	function animateFullScreenContainer(
		direction: 'open' | 'close',
		fromRect: DOMRect,
		fromRadius: string,
		toRect: DOMRect,
		toRadius: string,
	) {
		if (!containerElement || !fullScreen || prefersReducedMotion()) return;
		fullScreenAnimation?.cancel();
		fullScreenAnimation = undefined;

		const motionToken = getComputedStyle(containerElement).getPropertyValue(
			direction === 'open'
				? '--np-motion-expressive-slow-effects'
				: '--np-motion-expressive-default-effects',
		);
		const timing = parseMotion(motionToken);
		const anim = containerElement.animate(
			[
				{
					top: `${fromRect.top}px`,
					left: `${fromRect.left}px`,
					right: 'auto',
					bottom: 'auto',
					width: `${fromRect.width}px`,
					height: `${fromRect.height}px`,
					borderRadius: fromRadius,
					overflow: 'hidden',
				},
				{
					top: `${toRect.top}px`,
					left: `${toRect.left}px`,
					right: 'auto',
					bottom: 'auto',
					width: `${toRect.width}px`,
					height: `${toRect.height}px`,
					borderRadius: toRadius,
					overflow: 'hidden',
				},
			],
			direction === 'close' ? { ...timing, fill: 'forwards' } : timing,
		);
		fullScreenAnimation = anim;
		if (direction === 'open') {
			const clear = () => {
				if (fullScreenAnimation === anim) {
					fullScreenAnimation = undefined;
				}
			};
			anim.onfinish = clear;
			anim.oncancel = clear;
		} else {
			anim.oncancel = () => {
				if (fullScreenAnimation === anim) {
					fullScreenAnimation = undefined;
				}
			};
		}
	}

	// Capture open height/rect and keep results rendered before DOM updates on close.
	$effect.pre(() => {
		const next = expanded;
		untrack(() => {
			if (next === wasExpandedPre) return;
			wasExpandedPre = next;

			if (next) {
				if (fullScreen && containerElement) {
					fullScreenFromRect = containerElement.getBoundingClientRect();
					fullScreenFromRadius =
						getComputedStyle(containerElement).borderRadius ||
						`${fullScreenFromRect.height / 2}px`;
					transitionFromHeight = 0;
				} else {
					transitionFromHeight =
						leaving && !fullScreen && resultsElement
							? resultsElement.getBoundingClientRect().height
							: 0;
					fullScreenFromRect = undefined;
				}
				leaving = false;
				return;
			}

			if (prefersReducedMotion() || !resultsElement || !containerElement) {
				transitionFromHeight = 0;
				fullScreenFromRect = undefined;
				leaving = false;
				return;
			}

			if (fullScreen) {
				fullScreenFromRect = containerElement.getBoundingClientRect();
				fullScreenFromRadius =
					getComputedStyle(containerElement).borderRadius || '0px';
				transitionFromHeight = 0;
			} else {
				transitionFromHeight = resultsElement.getBoundingClientRect().height;
				fullScreenFromRect = undefined;
			}
			leaving = true;
		});
	});

	// Run open/close WAAPI transition and wait for exit animations to settle.
	$effect(() => {
		const next = expanded;
		return untrack(() => {
			if (next === wasExpanded) return;
			wasExpanded = next;

			if (next) {
				if (fullScreen) {
					if (containerElement && fullScreenFromRect) {
						const targetRect = containerElement.getBoundingClientRect();
						animateFullScreenContainer(
							'open',
							fullScreenFromRect,
							fullScreenFromRadius,
							targetRect,
							'0px',
						);
					}
					fullScreenFromRect = undefined;
				} else if (resultsElement && resultsInnerElement) {
					animateDockedHeight(
						measureDockedTargetHeight(),
						transitionFromHeight,
					);
				}
				return;
			}

			if (prefersReducedMotion() || !resultsElement || !containerElement) {
				heightAnimation?.cancel();
				heightAnimation = undefined;
				fullScreenAnimation?.cancel();
				fullScreenAnimation = undefined;
				lastTargetHeight = 0;
				return;
			}

			if (fullScreen) {
				if (rootElement && fullScreenFromRect) {
					const pillRect = rootElement.getBoundingClientRect();
					animateFullScreenContainer(
						'close',
						fullScreenFromRect,
						fullScreenFromRadius,
						pillRect,
						`${pillRect.height / 2}px`,
					);
				}
				fullScreenFromRect = undefined;
			} else {
				animateDockedHeight(0, transitionFromHeight);
			}

			return afterExit(
				fullScreen ? containerElement : resultsElement,
				() => {
					flushSync(() => {
						leaving = false;
						lastTargetHeight = 0;
					});
					fullScreenAnimation?.cancel();
					fullScreenAnimation = undefined;
				},
				{ subtree: true },
			);
		});
	});

	// Cancel active animations if viewport crosses breakpoint or component unmounts.
	$effect(() => {
		void fullScreen;
		return () => {
			heightAnimation?.cancel();
			heightAnimation = undefined;
			fullScreenAnimation?.cancel();
			fullScreenAnimation = undefined;
			lastTargetHeight = 0;
		};
	});

	// Animate docked results pane height when suggestion content loads or filters change.
	$effect(() => {
		const inner = resultsInnerElement;
		if (!inner) return;
		const observer = new ResizeObserver(() => {
			if (!expanded || leaving || fullScreen) return;
			animateDockedHeight(measureDockedTargetHeight());
		});
		observer.observe(inner);
		return () => observer.disconnect();
	});

	// Scroll keyboard-highlighted option into view inside the suggestion list.
	$effect(() => {
		if (!expanded || activeIndex < 0) return;
		const optEl = document.getElementById(`${uid}-opt-${activeIndex}`);
		optEl?.scrollIntoView({ block: 'nearest' });
	});

	// Debounced tag autocomplete query whenever the search view is expanded.
	$effect(() => {
		if (!expanded) return;
		void savedSearchesStore.ensureLoaded();
		const lookup = rawLookup;
		const seq = ++requestSeq;
		const delay = lookup === '' ? 0 : 160;

		loadingSuggestions = true;
		const timer = window.setTimeout(() => {
			void fetchSuggestions(lookup, seq);
		}, delay);

		return () => window.clearTimeout(timer);
	});

	async function fetchSuggestions(lookup: string, seq: number) {
		try {
			const res = await listTags({
				q: lookup || undefined,
				only_used: true,
				sort: 'count',
				limit: 12,
			});
			if (seq !== requestSeq) return;
			rememberTagCategories(res.items);
			suggestions = res.items;
		} catch {
			if (seq !== requestSeq) return;
			suggestions = [];
		} finally {
			if (seq === requestSeq) {
				loadingSuggestions = false;
			}
		}
	}

	function scrollFlowToEnd() {
		if (typeof window === 'undefined' || !flowElement) return;
		window.requestAnimationFrame(() => {
			flowElement?.scrollTo({
				left: flowElement.scrollWidth,
				behavior: 'smooth',
			});
		});
	}

	function commitTag(
		name: string,
		mode: 'include' | 'exclude',
		category?: string,
	) {
		const norm = normalizeTagInput(name);
		if (!norm) return;
		const resolvedCategory = category ?? getCachedTagCategory(norm);

		const existingIdx = tokens.findIndex(
			(t) => normalizeTagInput(t.name) === norm,
		);
		if (existingIdx >= 0) {
			tokens = tokens.map((t, idx) =>
				idx === existingIdx
					? { ...t, mode, category: resolvedCategory ?? t.category }
					: t,
			);
		} else {
			tokens = [...tokens, { name: norm, mode, category: resolvedCategory }];
		}

		inputText = '';
		query = '';
		activeIndex = -1;
		onchange?.();
		inputElement?.focus();
		scrollFlowToEnd();
	}

	function commitKeyword(keyword: string) {
		const trimmed = keyword.trim();
		query = trimmed;
		inputText = trimmed;
		expanded = false;
		activeIndex = -1;
		onchange?.();
		inputElement?.blur();
	}

	function toggleChipMode(index: number) {
		tokens = tokens.map((t, idx) =>
			idx === index
				? { ...t, mode: t.mode === 'include' ? 'exclude' : 'include' }
				: t,
		);
		onchange?.();
	}

	function removeChip(index: number, { focusInput = false } = {}) {
		tokens = tokens.filter((_, idx) => idx !== index);
		onchange?.();
		if (focusInput && document.activeElement !== inputElement) {
			inputElement?.focus();
		}
	}

	function clearAll() {
		const hadState =
			tokens.length > 0 || inputText.length > 0 || query.length > 0;
		tokens = [];
		inputText = '';
		query = '';
		activeIndex = -1;
		if (hadState) {
			onchange?.();
		}
		if (expanded) {
			pointerFocus = true;
			inputElement?.focus();
		}
	}

	function closeSearch() {
		expanded = false;
		activeIndex = -1;
		inputElement?.blur();
	}

	function selectRow(row: SuggestionRow) {
		if (row.kind === 'saved' && row.saved) {
			const href = buildSavedSearchHref(row.saved);
			closeSearch();
			void goto(href);
		} else if (row.kind === 'tag' && row.tag) {
			commitTag(row.tag.name, row.mode, row.tag.category);
		} else if (row.kind === 'keyword' && row.keyword !== undefined) {
			commitKeyword(row.keyword);
		}
	}

	function handleInputKeydown(event: KeyboardEvent) {
		pointerFocus = false;

		if (event.key === 'Escape') {
			if (expanded) {
				event.preventDefault();
				closeSearch();
			}
			return;
		}

		if (event.key === 'ArrowDown') {
			event.preventDefault();
			if (!expanded) expanded = true;
			if (suggestionRows.length > 0) {
				activeIndex =
					activeIndex < 0 ? 0 : (activeIndex + 1) % suggestionRows.length;
			}
			return;
		}

		if (event.key === 'ArrowUp') {
			event.preventDefault();
			if (!expanded) expanded = true;
			if (suggestionRows.length > 0) {
				activeIndex =
					activeIndex <= 0 ? suggestionRows.length - 1 : activeIndex - 1;
			}
			return;
		}

		if (event.key === 'Tab' && expanded && activeIndex >= 0) {
			const row = suggestionRows[activeIndex];
			if (row) {
				event.preventDefault();
				selectRow(row);
			}
			return;
		}

		if (
			event.key === 'Backspace' &&
			inputText === '' &&
			tokens.length > 0 &&
			inputElement?.selectionStart === 0 &&
			inputElement?.selectionEnd === 0
		) {
			event.preventDefault();
			removeChip(tokens.length - 1);
			return;
		}

		if (event.key === 'Enter') {
			event.preventDefault();
			if (activeIndex >= 0 && suggestionRows[activeIndex]) {
				selectRow(suggestionRows[activeIndex]);
				return;
			}

			if (isExcludePrefix && normalizedLookup) {
				const exact = filteredTagSuggestions.find(
					(t) => t.name.toLowerCase() === normalizedLookup,
				);
				commitTag(exact?.name ?? normalizedLookup, 'exclude', exact?.category);
				return;
			}

			if (trimmedInput) {
				const exact = filteredTagSuggestions.find(
					(t) => t.name.toLowerCase() === normalizedLookup,
				);
				if (exact) {
					commitTag(exact.name, 'include', exact.category);
					return;
				}
				commitKeyword(trimmedInput);
				return;
			}

			if (query !== '') {
				commitKeyword('');
			} else {
				expanded = false;
				onchange?.();
			}
		}
	}

	function handleBarPointerDown(event: PointerEvent) {
		pointerInside = true;
		pointerFocus = true;
		const target = event.target as Element | null;
		if (!target) return;
		if (
			target.closest(
				'button, a, input, .np-input-chip, .tag-search-trailing, .tag-search-leading',
			)
		) {
			return;
		}
		event.preventDefault();
		inputElement?.focus();
	}

	function handleFocusOut(event: FocusEvent) {
		const next = event.relatedTarget;
		if (next instanceof Node && rootElement?.contains(next)) {
			return;
		}
		if (pointerInside) {
			return;
		}
		focused = false;
		expanded = false;
		activeIndex = -1;
	}

	let hasAnyContent = $derived(
		tokens.length > 0 || inputText.length > 0 || query.length > 0,
	);
	let showClearButton = $derived(hasAnyContent);
	let activeDescendant = $derived(
		expanded && activeIndex >= 0 && suggestionRows[activeIndex]
			? `${uid}-opt-${activeIndex}`
			: undefined,
	);
</script>

<svelte:window
	onpointerdown={(event) => {
		pointerInside =
			event.target instanceof Node &&
			rootElement?.contains(event.target) === true;
	}}
	onpointercancel={() => {
		pointerInside = false;
	}}
	onclick={() => {
		pointerInside = false;
	}}
/>

<div
	bind:this={rootElement}
	class={[
		'tag-search',
		fullScreen ? 'tag-search-full-screen' : 'tag-search-docked',
		expanded && 'tag-search-expanded',
		(expanded || leaving) && 'np-search-expanded tag-search-open',
		leaving && 'tag-search-leaving',
	]}
	onfocusout={handleFocusOut}
>
	<div
		bind:this={containerElement}
		class={[
			'tag-search-container',
			focused && !pointerFocus && 'tag-search-focus-ring',
		]}
	>
		<!-- svelte-ignore a11y_no_static_element_interactions -->
		<div class="tag-search-bar" onpointerdown={handleBarPointerDown}>
			<div class="tag-search-leading">
				{#if expanded}
					<IconButton
						type="button"
						class="tag-search-swap"
						aria-label="検索候補を閉じる"
						onclick={(event) => {
							event.stopPropagation();
							closeSearch();
						}}
					>
						<Icon>arrow_back</Icon>
					</IconButton>
				{:else}
					<span
						class="tag-search-leading-icon tag-search-swap"
						aria-hidden="true"
					>
						<Icon>search</Icon>
					</span>
				{/if}
			</div>

			<div bind:this={flowElement} class="tag-search-input-flow">
				{#each tokens as token, idx (token.name)}
					{@const meta = getTagCategoryMeta(token.category)}
					{@const display = getTagDisplay(token.name)}
					<InputChip
						class={[
							'tag-search-chip',
							token.mode === 'include'
								? meta.toneClass
								: 'tag-search-chip-exclude',
						]}
						selected
						label={`${token.mode === 'exclude' ? '-' : ''}${display.label}`}
						title={token.mode === 'include'
							? `${display.hasTranslation ? `${display.label} (${token.name})` : display.label} を含む（クリックで除外に切替）`
							: `${display.hasTranslation ? `${display.label} (${token.name})` : display.label} を除外（クリックで含むに切替）`}
						removeAriaLabel={`${display.label} を削除`}
						onclick={() => toggleChipMode(idx)}
						onremove={() => removeChip(idx, { focusInput: expanded })}
					>
						{#snippet icon()}
							<Icon>
								{token.mode === 'exclude' ? 'block' : meta.icon}
							</Icon>
						{/snippet}
					</InputChip>
				{/each}

				<input
					id={inputId}
					bind:this={inputElement}
					bind:value={inputText}
					type="text"
					class="tag-search-input"
					placeholder={tokens.length === 0
						? placeholder
						: 'タグを追加（-で除外）...'}
					aria-label="タグおよびキーワード検索"
					role="combobox"
					aria-expanded={expanded}
					aria-controls={resultsId}
					aria-autocomplete="list"
					aria-activedescendant={activeDescendant}
					autocomplete="off"
					spellcheck="false"
					onpointerdown={() => {
						pointerFocus = true;
					}}
					onfocus={() => {
						focused = true;
						expanded = true;
						scrollFlowToEnd();
					}}
					onblur={() => {
						focused = false;
					}}
					oninput={() => {
						expanded = true;
						activeIndex = -1;
						if (inputText.trim() === '' && query !== '') {
							query = '';
							onchange?.();
						}
					}}
					onkeydown={handleInputKeydown}
				>
			</div>

			<div class="tag-search-trailing">
				{#if showClearButton}
					<IconButton
						type="button"
						aria-label="検索条件をクリア"
						onclick={clearAll}
					>
						<Icon>close</Icon>
					</IconButton>
				{/if}
				{#if trailing}
					{@render trailing()}
				{/if}
			</div>
		</div>

		<div
			bind:this={resultsElement}
			id={resultsId}
			class="tag-search-results"
			role="listbox"
			aria-label="タグ検索候補"
		>
			{#if expanded || leaving}
				<div bind:this={resultsInnerElement} class="tag-search-results-inner">
					<div class="results-header">
						<span class="results-heading">
							{#if isExcludePrefix}
								除外するタグ候補
							{:else if trimmedInput}
								タグ候補
							{:else if savedSearchesStore.items.length > 0}
								保存した検索
							{:else}
								人気のタグ
							{/if}
						</span>
						{#if !trimmedInput && savedSearchesStore.items.length > 0}
							<a
								href="/saved"
								class="results-manage-link"
								onclick={() => closeSearch()}
							>
								すべて管理
							</a>
						{:else}
							<span class="results-hint">
								Enter で決定 ・ -タグ で除外 ・ チップクリックで反転
							</span>
						{/if}
					</div>

					{#if loadingSuggestions && suggestionRows.length === 0}
						<div class="results-loading">
							<CircularProgress
								indeterminate
								aria-label="タグ候補を読み込み中"
							/>
						</div>
					{:else if suggestionRows.length === 0}
						<div class="results-empty">
							{#if isExcludePrefix}
								一致する除外タグ候補がありません
							{:else if trimmedInput}
								一致するタグはありません（Enter でキーワード検索）
							{:else}
								登録されているタグがまだありません
							{/if}
						</div>
					{:else}
						<List>
							{#each suggestionRows as row, idx (row.key)}
								{#if row.kind === 'tag' &&
									idx > 0 &&
									suggestionRows[idx - 1]?.kind === 'saved'}
									<Divider />
									<div class="results-header results-subheader">
										<span class="results-heading">人気のタグ</span>
										<span class="results-hint">
											Enter で決定 ・ -タグ で除外 ・ チップクリックで反転
										</span>
									</div>
								{/if}
								{#if row.kind === 'keyword' && idx > 0}
									<Divider />
								{/if}
								{#if row.kind === 'saved' && row.saved}
									{@const saved = row.saved}
									<ListItem
										id={`${uid}-opt-${idx}`}
										type="button"
										role="option"
										aria-selected={idx === activeIndex}
										softFocus={idx === activeIndex}
										supportingText={summarizeSavedSearch(saved)}
										onpointerdown={(event) => {
											event.preventDefault();
										}}
										onmouseenter={() => {
											activeIndex = idx;
										}}
										onclick={() => selectRow(row)}
									>
										{#snippet start()}
											<span class="suggestion-cat-icon suggestion-saved-icon">
												<Icon>
													{saved.favorites_only ? 'favorite' : 'bookmark'}
												</Icon>
											</span>
										{/snippet}
										<span class="suggestion-label">{saved.name}</span>
									</ListItem>
								{:else if row.kind === 'tag' && row.tag}
									{@const meta = getTagCategoryMeta(row.tag.category)}
									{@const display = getTagDisplay(
										row.tag.name,
										row.tag.translations,
									)}
									<ListItem
										id={`${uid}-opt-${idx}`}
										type="button"
										role="option"
										aria-selected={idx === activeIndex}
										softFocus={idx === activeIndex}
										supportingText={row.mode === 'exclude'
											? display.hasTranslation
												? `${display.original} ・ ${meta.label} ・ 検索から除外`
												: `${meta.label} ・ 検索から除外`
											: display.hasTranslation
												? `${display.original} ・ ${meta.label}`
												: meta.label}
										end={`${row.tag.image_count} 件`}
										onpointerdown={(event) => {
											event.preventDefault();
										}}
										onmouseenter={() => {
											activeIndex = idx;
										}}
										onclick={() => selectRow(row)}
									>
										{#snippet start()}
											<span class={['suggestion-cat-icon', meta.toneClass]}>
												<Icon>
													{row.mode === 'exclude' ? 'block' : meta.icon}
												</Icon>
											</span>
										{/snippet}
										<span class="suggestion-label">
											{#if row.mode === 'exclude'}
												<span class="exclude-prefix">-</span>
											{/if}
											{display.label}
										</span>
									</ListItem>
								{:else if row.kind === 'keyword' && row.keyword}
									<ListItem
										id={`${uid}-opt-${idx}`}
										type="button"
										role="option"
										aria-selected={idx === activeIndex}
										softFocus={idx === activeIndex}
										supportingText="ファイル名またはタグ名（翻訳・別名を含む）で検索"
										onpointerdown={(event) => {
											event.preventDefault();
										}}
										onmouseenter={() => {
											activeIndex = idx;
										}}
										onclick={() => selectRow(row)}
									>
										{#snippet start()}
											<Icon>search</Icon>
										{/snippet}
										「{row.keyword}」をキーワード検索
									</ListItem>
								{/if}
							{/each}
						</List>
					{/if}
				</div>
			{/if}
		</div>
	</div>
</div>

<style>
	.tag-search {
		--_bar-height: 3.5rem;
		--_corner-radius: var(--np-shape-corner-extra-large);
		position: relative;
		block-size: var(--_bar-height);
		width: 100%;
		max-width: 45rem;
		margin-inline: auto;
		min-width: 0;
	}

	.tag-search-container {
		position: relative;
		display: flex;
		flex-direction: column;
		box-sizing: border-box;
		width: 100%;
		border-radius: var(--_corner-radius);
		background-color: var(--np-color-surface-container-high);
		color: var(--np-color-on-surface);
		transition:
			background-color var(--np-motion-expressive-fast-effects),
			box-shadow var(--np-motion-expressive-fast-effects);
	}

	.tag-search-docked .tag-search-container {
		position: absolute;
		inset-block-start: 0;
		inset-inline: 0;
		z-index: 1;
	}

	.tag-search-docked.tag-search-open .tag-search-container {
		z-index: 30;
		max-height: min(32rem, 66.6667dvh);
	}

	.tag-search-docked.tag-search-expanded .tag-search-container {
		box-shadow: var(--np-elevation-2);
	}

	.tag-search-container.tag-search-focus-ring {
		outline: 3px solid var(--np-color-secondary);
		outline-offset: 2px;
	}

	.tag-search-full-screen.tag-search-open
		.tag-search-container.tag-search-focus-ring {
		outline: none;
	}

	.tag-search-bar {
		display: flex;
		align-items: center;
		flex: none;
		box-sizing: border-box;
		gap: 0.375rem;
		height: var(--_bar-height);
		padding: 0 0.5rem;
		border-radius: 0;
		background-color: transparent;
		box-shadow: inset 0 -1px transparent;
		cursor: text;
		transition: box-shadow var(--np-motion-expressive-fast-effects);
	}

	.tag-search-expanded .tag-search-bar {
		box-shadow: inset 0 -1px var(--np-color-outline-variant);
	}

	.tag-search-leading,
	.tag-search-trailing {
		display: flex;
		align-items: center;
		flex: none;
		color: var(--np-color-on-surface-variant);
		--np-icon-button-icon-color: var(--np-color-on-surface-variant);
	}

	.tag-search-leading-icon {
		display: inline-flex;
		align-items: center;
		justify-content: center;
		width: 2.5rem;
		height: 2.5rem;
	}

	.tag-search-input-flow {
		flex: 1;
		min-width: 0;
		display: flex;
		flex-wrap: nowrap;
		align-items: center;
		gap: 0.375rem;
		overflow-x: auto;
		overflow-y: hidden;
		scrollbar-width: none;
		-webkit-overflow-scrolling: touch;
	}

	.tag-search-input-flow::-webkit-scrollbar {
		display: none;
	}

	.tag-search-input-flow :global(.tag-search-chip) {
		flex: none;
	}

	.tag-search-input-flow
		:global(.tag-search-chip.np-input-chip-selected::before) {
		background-color: var(--tan-tag-bg, var(--np-color-secondary-container));
	}

	.tag-search-input-flow
		:global(.tag-search-chip.np-input-chip-selected .np-input-chip-label),
	.tag-search-input-flow
		:global(.tag-search-chip.np-input-chip-selected .np-chip-icon) {
		color: var(--tan-tag-fg, var(--np-color-on-secondary-container));
	}

	.tag-search-input-flow :global(.tag-search-chip.np-input-chip-selected) {
		--np-icon-button-icon-color: var(
			--tan-tag-fg,
			var(--np-color-on-secondary-container)
		);
	}

	.tag-search-input-flow :global(.tag-search-chip-exclude) {
		--tan-tag-bg: light-dark(#ffdad6, #690005);
		--tan-tag-fg: light-dark(#410002, #ffdad6);
	}

	.tag-search-input {
		flex: 1 0 6.5rem;
		min-width: 6.5rem;
		height: 2rem;
		border: none;
		outline: none;
		background: transparent;
		font: inherit;
		font-size: 0.9375rem;
		line-height: 1.5rem;
		color: var(--np-color-on-surface);
		padding-inline: 0.25rem;
	}

	.tag-search-input::placeholder {
		color: var(--np-color-on-surface-variant);
		opacity: 1;
	}

	.tag-search-results {
		display: none;
		box-sizing: border-box;
		overflow-y: auto;
		overscroll-behavior: contain;
		scroll-padding-block: 0.5rem;
	}

	.tag-search-open .tag-search-results {
		display: block;
	}

	.tag-search-results-inner {
		padding-bottom: 0.5rem;
	}

	.tag-search-docked .tag-search-results {
		flex: 0 1 auto;
		min-height: 0;
		max-height: min(28.5rem, calc(66.6667dvh - var(--_bar-height)));
		border-end-start-radius: inherit;
		border-end-end-radius: inherit;
	}

	.tag-search-docked.tag-search-leaving .tag-search-results {
		height: 0;
		min-height: 0;
		overflow: hidden;
		pointer-events: none;
	}

	.tag-search-full-screen.tag-search-open .tag-search-container {
		position: fixed;
		inset: 0;
		z-index: 40;
		width: auto;
		max-width: none;
		border-radius: 0;
		background-color: var(--np-color-surface-container-high);
		box-shadow: none;
	}

	.tag-search-full-screen.tag-search-leaving .tag-search-container {
		pointer-events: none;
	}

	.tag-search-full-screen.tag-search-expanded .tag-search-bar {
		height: 4.5rem;
	}

	.tag-search-full-screen.tag-search-open .tag-search-results {
		flex: 1;
		min-height: 0;
		max-height: none;
		border-radius: 0;
	}

	.tag-search-full-screen.tag-search-open .tag-search-results-inner {
		padding-bottom: max(0.5rem, env(safe-area-inset-bottom));
	}

	@media (prefers-reduced-motion: no-preference) {
		.tag-search-bar {
			transition:
				height var(--np-motion-expressive-default-effects),
				box-shadow var(--np-motion-expressive-fast-effects);
		}

		.tag-search-expanded .tag-search-results-inner {
			animation: tagSearchFadeIn var(--np-motion-expressive-default-effects);
		}

		.tag-search-leaving .tag-search-results-inner {
			animation: tagSearchFadeOut var(--np-motion-expressive-fast-effects)
				forwards;
		}

		.tag-search-expanded :global(.tag-search-swap),
		.tag-search-leaving :global(.tag-search-swap) {
			animation: tagSearchSwapIn var(--np-motion-expressive-fast-effects);
		}
	}

	@keyframes tagSearchFadeIn {
		from {
			opacity: 0;
		}
	}

	@keyframes tagSearchFadeOut {
		to {
			opacity: 0;
		}
	}

	@keyframes tagSearchSwapIn {
		from {
			opacity: 0;
			scale: 0.6;
		}
	}

	.results-header {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		justify-content: space-between;
		gap: 0.5rem;
		padding: 0.75rem 1.25rem 0.25rem;
	}

	.results-heading {
		font-size: 0.75rem;
		font-weight: 500;
		letter-spacing: 0.025rem;
		color: var(--np-color-primary);
	}

	.results-hint {
		font-size: 0.75rem;
		color: var(--np-color-on-surface-variant);
	}

	.results-subheader {
		padding-top: 0.625rem;
	}

	.results-manage-link {
		font-size: 0.75rem;
		font-weight: 500;
		color: var(--np-color-primary);
		text-decoration: none;
	}

	.results-manage-link:hover {
		text-decoration: underline;
	}

	.suggestion-saved-icon {
		background-color: var(--np-color-primary-container);
		color: var(--np-color-on-primary-container);
	}

	.results-loading {
		display: flex;
		justify-content: center;
		padding: 1.5rem;
	}

	.results-empty {
		padding: 1.25rem;
		text-align: center;
		font-size: 0.875rem;
		color: var(--np-color-on-surface-variant);
	}

	.suggestion-cat-icon {
		display: inline-flex;
		align-items: center;
		justify-content: center;
		width: 2rem;
		height: 2rem;
		border-radius: var(--np-shape-corner-full);
		background-color: var(--tan-tag-bg, var(--np-color-secondary-container));
		color: var(--tan-tag-fg, var(--np-color-on-secondary-container));
		--np-icon-size: 1.125rem;
	}

	.suggestion-label {
		display: inline-flex;
		align-items: center;
		gap: 0.125rem;
		font-weight: 500;
	}

	.exclude-prefix {
		color: var(--np-color-error);
		font-weight: 700;
	}
</style>
