<script lang="ts">
	import { Button, Dialog, Divider, LoadingIndicator } from 'noph-ui';
	import { tick, untrack } from 'svelte';
	import { SvelteSet } from 'svelte/reactivity';
	import { ApiError } from '#lib/api/custom-fetch.ts';
	import {
		deleteImage,
		favoriteImage,
		getArtwork,
		unfavoriteImage,
	} from '#lib/api/generated/endpoints.ts';
	import type {
		ArtworkPageSummaryResponse,
		ImageTagResponse,
	} from '#lib/api/generated/model/index.ts';
	import { formatBytes, formatDimensions } from '#lib/api/media-url.ts';
	import { auth } from '#lib/auth/auth.svelte.ts';
	import ArtworkHeaderBar from '#lib/components/artwork/ArtworkHeaderBar.svelte';
	import ArtworkMetaPanel from '#lib/components/artwork/ArtworkMetaPanel.svelte';
	import ArtworkMobileToolbar from '#lib/components/artwork/ArtworkMobileToolbar.svelte';
	import ArtworkPostStage from '#lib/components/artwork/ArtworkPostStage.svelte';
	import ArtworkStage from '#lib/components/artwork/ArtworkStage.svelte';
	import ArtworkTagPanel from '#lib/components/artwork/ArtworkTagPanel.svelte';
	import {
		ARTWORK_ROUTE_PREFIX,
		extractArtworkIdFromHref,
		extractSourceUrl,
		findArtworkPage,
		isTypingTarget,
		resolveNavBounds,
	} from '#lib/components/artwork/artwork-detail.ts';
	import { ArtworkDetailLoader } from '#lib/components/artwork/artwork-detail-loader.svelte.ts';
	import { ArtworkViewportState } from '#lib/components/artwork/artwork-viewport.svelte.ts';
	import SimilarArtworksSection from '#lib/components/artwork/SimilarArtworksSection.svelte';
	import EmptyState from '#lib/components/EmptyState.svelte';
	import {
		type ArtworkScrollSnapshot,
		cloneNavContext,
		isPlainLeftClick,
		libraryEvents,
		scheduleWindowScrollRestore,
	} from '#lib/library/events.svelte.ts';
	import { toast } from '#lib/ui/toast.svelte.ts';
	import { afterNavigate, beforeNavigate, goto } from '$app/navigation';
	import { page } from '$app/state';

	const loader = new ArtworkDetailLoader();
	const viewport = new ArtworkViewportState();

	let imageId = $derived(page.params.id ?? '');
	let activeNavContext = $derived.by(() => {
		const stateCtx = page.state.navContext;
		const storeCtx = libraryEvents.navContext;
		if (!stateCtx) return storeCtx;
		if (
			!stateCtx.fromSimilar &&
			storeCtx.returnUrl === stateCtx.returnUrl &&
			storeCtx.imageIds.length >= stateCtx.imageIds.length
		) {
			return storeCtx;
		}
		return stateCtx;
	});
	let backHref = $derived(activeNavContext.returnUrl || '/');
	let isSimilarContext = $derived(Boolean(activeNavContext.fromSimilar));

	let activePageId = $state('');
	let neighborPagesById = $state<Record<string, ArtworkPageSummaryResponse[]>>(
		{},
	);

	let showOriginal = $state(false);
	let zoomActual = $state(false);
	let lightboxOpen = $state(false);
	let deleteDialogOpen = $state(false);
	let deleting = $state(false);
	const favoriteBusyIds = new SvelteSet<string>();
	let similarLoadedId = $state('');
	let navigatingNeighbor = false;
	let keepPreviousForId: string | null = null;
	let neighborStartTopId = $state<string | null>(null);
	let appliedStartTopKey = '';
	let resetScrollOnSingleId = $state<string | null>(null);
	let pendingScrollRestore = $state<
		({ imageId: string } & ArtworkScrollSnapshot) | null
	>(null);

	let detail = $derived(loader.detail);
	let detailMatchesCurrent = $derived(
		Boolean(detail?.pages.some((p) => p.id === imageId)),
	);
	let loadedPageId = $derived(
		detailMatchesCurrent ? imageId : (detail?.id ?? imageId),
	);
	let pages = $derived(detail?.pages ?? []);
	let isMultiPage = $derived(pages.length > 1);
	let activePage = $derived(findArtworkPage(detail, activePageId || imageId));
	let activeFavoriteBusy = $derived(
		Boolean(activePage && favoriteBusyIds.has(activePage.id)),
	);
	let effectiveImageId = $derived(activePage?.id ?? imageId);
	let activePageIndex = $derived(
		isMultiPage
			? Math.max(
					0,
					pages.findIndex((p) => p.id === effectiveImageId),
				)
			: 0,
	);
	let pageTitle = $derived(
		activePage ? activePage.original_filename : '作品詳細',
	);
	let pageSubtitle = $derived.by(() => {
		if (!activePage) return undefined;
		const base = `${formatDimensions(activePage.width, activePage.height)} ・ ${formatBytes(activePage.size_bytes)}`;
		if (isMultiPage) {
			return `${activePageIndex + 1} / ${pages.length} ・ ${base}`;
		}
		return base;
	});
	let sourceUrl = $derived(extractSourceUrl(detail?.posts));
	let overlayHeader = $derived(viewport.useBottomSheet && Boolean(detail));

	let currentPagesForNav = $derived(
		detailMatchesCurrent
			? pages
			: (libraryEvents.getArtworkPages(imageId) ?? []),
	);
	let targetNavBounds = $derived(
		resolveNavBounds(activeNavContext.imageIds, imageId, currentPagesForNav),
	);
	let stageNavBounds = $derived(
		resolveNavBounds(activeNavContext.imageIds, loadedPageId, pages),
	);
	let prevNeighborPages = $derived(
		stageNavBounds.prevId
			? (neighborPagesById[stageNavBounds.prevId] ??
					libraryEvents.getArtworkPages(stageNavBounds.prevId))
			: undefined,
	);
	let nextNeighborPages = $derived(
		stageNavBounds.nextId
			? (neighborPagesById[stageNavBounds.nextId] ??
					libraryEvents.getArtworkPages(stageNavBounds.nextId))
			: undefined,
	);

	function saveCurrentArtworkScroll() {
		if (!loadedPageId || !detailMatchesCurrent || typeof window === 'undefined')
			return;
		const snapshot: ArtworkScrollSnapshot = { scrollY: window.scrollY };
		libraryEvents.saveArtworkScroll(loadedPageId, snapshot);
		if (pages.length > 1) {
			for (const p of pages) {
				libraryEvents.saveArtworkScroll(p.id, snapshot);
			}
		}
	}

	beforeNavigate((navigation) => {
		if (navigation.willUnload || !imageId) return;
		if (
			!navigatingNeighbor &&
			!navigation.to?.url.pathname.startsWith(`${ARTWORK_ROUTE_PREFIX}/`)
		) {
			if (!isSimilarContext && navigation.to?.url.pathname === '/') {
				libraryEvents.requestLibraryFocusImage(imageId);
			}
			return;
		}
		saveCurrentArtworkScroll();
	});

	afterNavigate((navigation) => {
		const wasNeighborNav = navigatingNeighbor;
		navigatingNeighbor = false;
		if (navigation.type !== 'popstate' && !wasNeighborNav) {
			pendingScrollRestore = null;
			neighborStartTopId = null;
			appliedStartTopKey = '';
			if (
				typeof window !== 'undefined' &&
				detailMatchesCurrent &&
				isMultiPage &&
				imageId &&
				pages[0]?.id !== imageId
			) {
				document
					.getElementById(`post-page-${imageId}`)
					?.scrollIntoView({ behavior: 'instant', block: 'start' });
			}
			return;
		}
		const saved =
			pendingScrollRestore?.imageId === imageId
				? (() => {
						libraryEvents.consumeArtworkScroll(imageId);
						return { scrollY: pendingScrollRestore.scrollY };
					})()
				: libraryEvents.consumeArtworkScroll(imageId);
		if (
			!saved ||
			(detailMatchesCurrent && !isMultiPage && saved.scrollY <= 0)
		) {
			pendingScrollRestore = null;
			if (wasNeighborNav && typeof window !== 'undefined') {
				neighborStartTopId = imageId;
				if (detailMatchesCurrent) {
					resetScrollOnSingleId = null;
					if (isMultiPage && pages[0]) {
						activePageId = pages[0].id;
					} else {
						window.scrollTo({ top: 0, behavior: 'instant' });
					}
				} else {
					resetScrollOnSingleId = imageId;
				}
			} else {
				neighborStartTopId = null;
			}
			return;
		}
		neighborStartTopId = null;
		resetScrollOnSingleId = null;
		if (saved.scrollY <= 0 && detailMatchesCurrent && isMultiPage && pages[0]) {
			activePageId = pages[0].id;
		}
		pendingScrollRestore = { imageId, ...saved };
		void (async () => {
			await tick();
			if (
				!pendingScrollRestore ||
				pendingScrollRestore.imageId !== imageId ||
				loader.loading ||
				!detail?.pages.some((p) => p.id === imageId) ||
				(!viewport.useBottomSheet && similarLoadedId !== imageId) ||
				typeof window === 'undefined'
			) {
				return;
			}
			const maxScroll = Math.max(
				0,
				document.documentElement.scrollHeight - window.innerHeight,
			);
			if (maxScroll >= saved.scrollY) {
				window.scrollTo({ top: saved.scrollY, behavior: 'instant' });
				pendingScrollRestore = null;
			}
		})();
	});

	$effect(() => {
		return viewport.observe();
	});

	$effect.pre(() => {
		const id = imageId;
		if (!id) return;
		untrack(() => {
			zoomActual = false;
			similarLoadedId = '';
			activePageId = id;
			const keepPrevious = keepPreviousForId === id || navigatingNeighbor;
			if (keepPreviousForId === id) {
				keepPreviousForId = null;
			}
			void loader.load(id, {
				keepPrevious,
				onResetUi: () => {
					lightboxOpen = false;
					viewport.resetImmersive();
				},
			});
		});
	});

	$effect.pre(() => {
		const targetId = neighborStartTopId;
		if (!targetId || targetId !== imageId || !detailMatchesCurrent) return;
		const firstPageId = pages[0]?.id;
		if (!isMultiPage || !firstPageId) return;
		const key = `${targetId}:${firstPageId}`;
		if (key === appliedStartTopKey) return;
		appliedStartTopKey = key;
		untrack(() => {
			activePageId = firstPageId;
		});
	});

	$effect.pre(() => {
		const targetId = resetScrollOnSingleId;
		if (!targetId || targetId !== imageId || !detailMatchesCurrent) return;
		untrack(() => {
			resetScrollOnSingleId = null;
			if (!isMultiPage && typeof window !== 'undefined') {
				window.scrollTo({ top: 0, behavior: 'instant' });
			}
		});
	});

	// Invalidate local neighbor page cache whenever the library revision changes.
	let trackedRevision = untrack(() => libraryEvents.revision);
	$effect(() => {
		const rev = libraryEvents.revision;
		if (rev === trackedRevision) return;
		trackedRevision = rev;
		neighborPagesById = {};
	});

	// Automatically load the next library page as the user approaches the end while swiping.
	$effect(() => {
		if (isSimilarContext) return;
		const ids = activeNavContext.imageIds;
		if (ids.length === 0) return;
		const idx = ids.indexOf(imageId);
		if (idx >= 0 && idx >= ids.length - 6) {
			void libraryEvents.loadMoreForNav();
		}
	});

	// Prefetch prev/next neighbor details so swipe previews match multi-page layout with zero jump.
	$effect(() => {
		const rev = libraryEvents.revision;
		const targets = [targetNavBounds.prevId, targetNavBounds.nextId].filter(
			(id): id is string => Boolean(id),
		);
		if (targets.length === 0) return;

		let cancelled = false;
		for (const targetId of targets) {
			const cachedPages = libraryEvents.getArtworkPages(targetId);
			if (
				cachedPages &&
				untrack(() => neighborPagesById[targetId]) === undefined
			) {
				neighborPagesById = { ...neighborPagesById, [targetId]: cachedPages };
			}
			const cachedDetail = libraryEvents.getDetailCache(targetId);
			if (cachedDetail && cachedDetail.revision === rev) {
				continue;
			}
			void (async () => {
				try {
					const res = await getArtwork(targetId);
					if (cancelled) return;
					libraryEvents.saveDetailCache(targetId, res);
					neighborPagesById = { ...neighborPagesById, [targetId]: res.pages };
				} catch {
					// Ignore transient prefetch errors.
				}
			})();
		}

		return () => {
			cancelled = true;
		};
	});

	$effect(() => {
		const target = pendingScrollRestore;
		if (!target || target.imageId !== imageId || loader.loading) return;
		if (!detail?.pages.some((p) => p.id === target.imageId)) {
			pendingScrollRestore = null;
			return;
		}
		if (!viewport.useBottomSheet && similarLoadedId !== target.imageId) return;

		return scheduleWindowScrollRestore(target.scrollY, () => {
			pendingScrollRestore = null;
		});
	});

	function navigateNeighbor(href: string) {
		saveCurrentArtworkScroll();
		const targetId = extractArtworkIdFromHref(href);
		keepPreviousForId = targetId ?? null;
		appliedStartTopKey = '';
		if (targetId) {
			const saved = libraryEvents.peekArtworkScroll(targetId);
			pendingScrollRestore = saved ? { imageId: targetId, ...saved } : null;
			neighborStartTopId = saved ? null : targetId;
		} else {
			pendingScrollRestore = null;
			neighborStartTopId = null;
		}
		navigatingNeighbor = true;
		void goto(href, {
			replace: true,
			reset: false,
			state: { navContext: cloneNavContext(activeNavContext) },
		}).finally(() => {
			navigatingNeighbor = false;
		});
	}

	function handleBackClick(event: MouseEvent) {
		if (!isPlainLeftClick(event)) return;
		if (!isSimilarContext) {
			libraryEvents.requestLibraryFocusImage(imageId);
			return;
		}
		event.preventDefault();
		window.history.back();
	}

	function handleTagsUpdated(nextTags: ImageTagResponse[]) {
		const target = activePage;
		if (!target) return;
		loader.applyTagsUpdate(target.id, nextTags);
	}

	function syncNeighborPagesFavorite(
		targetId: string,
		isFavorite: boolean,
		favoritedAt?: string,
	) {
		let changed = false;
		const next: Record<string, ArtworkPageSummaryResponse[]> = {};
		for (const [key, list] of Object.entries(neighborPagesById)) {
			if (list.some((p) => p.id === targetId)) {
				changed = true;
				next[key] = list.map((p) =>
					p.id === targetId
						? {
								...p,
								is_favorite: isFavorite,
								favorited_at: isFavorite
									? (favoritedAt ?? p.favorited_at)
									: undefined,
							}
						: p,
				);
			} else {
				next[key] = list;
			}
		}
		if (changed) {
			neighborPagesById = next;
		}
	}

	async function toggleFavorite(explicitPageId?: string) {
		const target = explicitPageId
			? findArtworkPage(detail, explicitPageId)
			: activePage;
		if (!target || favoriteBusyIds.has(target.id)) return;
		const targetId = target.id;
		const nextFavorite = !target.is_favorite;
		favoriteBusyIds.add(targetId);
		loader.applyFavoriteUpdate(targetId, nextFavorite);
		syncNeighborPagesFavorite(targetId, nextFavorite);
		try {
			if (nextFavorite) {
				const res = await favoriteImage(targetId);
				loader.applyFavoriteUpdate(targetId, res.is_favorite, res.favorited_at);
				syncNeighborPagesFavorite(targetId, res.is_favorite, res.favorited_at);
			} else {
				const res = await unfavoriteImage(targetId);
				loader.applyFavoriteUpdate(targetId, res.is_favorite);
				syncNeighborPagesFavorite(targetId, res.is_favorite);
			}
		} catch (err: unknown) {
			loader.applyFavoriteUpdate(targetId, !nextFavorite, target.favorited_at);
			syncNeighborPagesFavorite(targetId, !nextFavorite, target.favorited_at);
			if (err instanceof ApiError && err.status === 401) {
				auth.clearSession();
				await goto('/login', { replaceState: true });
				return;
			}
			toast.show(
				err instanceof ApiError ? err.detail : 'お気に入りの更新に失敗しました',
			);
		} finally {
			favoriteBusyIds.delete(targetId);
		}
	}

	function handleWindowKeydown(event: KeyboardEvent) {
		if (
			event.defaultPrevented ||
			event.metaKey ||
			event.ctrlKey ||
			event.altKey ||
			isTypingTarget(event.target)
		) {
			return;
		}
		if (event.key === 'l' || event.key === 'L') {
			if (detail && activePage && !deleteDialogOpen) {
				event.preventDefault();
				void toggleFavorite();
			}
		}
	}

	async function confirmDelete() {
		const target = activePage;
		if (!target || deleting) return;
		deleting = true;
		try {
			const deletedId = target.id;
			await deleteImage(deletedId);
			deleteDialogOpen = false;
			libraryEvents.removeImageId(deletedId);
			libraryEvents.notifyChanged();
			toast.show('作品をゴミ箱に移動しました');
			await goto(backHref, { replaceState: true });
		} catch (err: unknown) {
			if (err instanceof ApiError && err.status === 401) {
				auth.clearSession();
				await goto('/login', { replaceState: true });
				return;
			}
			toast.show(
				err instanceof ApiError
					? err.detail
					: '作品のゴミ箱への移動に失敗しました',
			);
		} finally {
			deleting = false;
		}
	}
</script>

<svelte:window onkeydown={handleWindowKeydown} />

<svelte:head>
	<title>{pageTitle} - tan</title>
</svelte:head>

<div
	class={[
		'artwork-page',
		viewport.useBottomSheet && 'artwork-page-sheet',
		overlayHeader && 'artwork-page-overlay-header',
		overlayHeader && viewport.immersiveMode && 'artwork-page-immersive',
	]}
>
	<ArtworkHeaderBar
		title={pageTitle}
		subtitle={pageSubtitle}
		{backHref}
		{isSimilarContext}
		hasDetail={Boolean(detail)}
		isFavorite={Boolean(activePage?.is_favorite)}
		favoriteBusy={activeFavoriteBusy}
		downloadImageId={effectiveImageId}
		downloadFilename={activePage?.original_filename ?? 'artwork'}
		{sourceUrl}
		useBottomSheet={viewport.useBottomSheet}
		{overlayHeader}
		immersiveMode={viewport.immersiveMode}
		bind:zoomActual
		bind:showOriginal
		onBackClick={handleBackClick}
		onToggleFavorite={() => void toggleFavorite()}
		onOpenLightbox={() => {
			lightboxOpen = true;
		}}
		onRequestDelete={() => {
			deleteDialogOpen = true;
		}}
	/>

	<div class="artwork-body">
		{#if loader.loading && !detail}
			<div class="artwork-loading">
				<LoadingIndicator contained aria-label="作品を読み込み中" />
			</div>
		{:else if loader.notFound}
			<EmptyState
				icon="hide_image"
				headline="作品が見つかりません"
				description="この作品はゴミ箱に移動されたか削除されたか、URLが正しくありません。"
			>
				{#snippet action()}
					<Button variant="tonal" href={backHref}>ライブラリへ戻る</Button>
				{/snippet}
			</EmptyState>
		{:else if loader.errorMessage && !detail}
			<div class="artwork-error" role="alert">
				<p>{loader.errorMessage}</p>
				<Button
					variant="tonal"
					type="button"
					onclick={() => void loader.load(imageId)}
				>
					再試行
				</Button>
			</div>
		{:else if detail && activePage}
			<div
				class={[
					'artwork-layout',
					viewport.useBottomSheet && 'artwork-layout-sheet',
				]}
			>
				<div class="artwork-stage-area">
					{#if isMultiPage}
						<ArtworkPostStage
							{pages}
							initialPageId={loadedPageId}
							activePageId={effectiveImageId}
							activeTitle={pageTitle}
							prevId={stageNavBounds.prevId}
							nextId={stageNavBounds.nextId}
							prevPages={prevNeighborPages}
							nextPages={nextNeighborPages}
							prevHref={stageNavBounds.prevHref}
							nextHref={stageNavBounds.nextHref}
							sheetMode={viewport.useBottomSheet}
							immersive={viewport.useBottomSheet && viewport.immersiveMode}
							showNavButtons={!viewport.isTouchDevice}
							startAtTop={neighborStartTopId === loadedPageId}
							skipInitialScroll={pendingScrollRestore?.imageId === loadedPageId}
							restoreScrollY={pendingScrollRestore?.imageId === loadedPageId
								? pendingScrollRestore.scrollY
								: undefined}
							{favoriteBusyIds}
							onNavigate={navigateNeighbor}
							onActivePageChange={(id) => {
								activePageId = id;
							}}
							onTogglePageFavorite={(id) => void toggleFavorite(id)}
							bind:showOriginal
							bind:zoomActual
							bind:lightboxOpen
						/>
					{:else}
						<ArtworkStage
							page={activePage}
							prevId={stageNavBounds.prevId}
							nextId={stageNavBounds.nextId}
							prevPages={prevNeighborPages}
							nextPages={nextNeighborPages}
							prevHref={stageNavBounds.prevHref}
							nextHref={stageNavBounds.nextHref}
							sheetMode={viewport.useBottomSheet}
							immersive={viewport.useBottomSheet && viewport.immersiveMode}
							showNavButtons={!viewport.isTouchDevice}
							favoriteBusy={activeFavoriteBusy}
							onNavigate={navigateNeighbor}
							onToggleFavorite={() => void toggleFavorite()}
							bind:showOriginal
							bind:zoomActual
							bind:lightboxOpen
						/>
					{/if}
				</div>

				{#if !viewport.useBottomSheet}
					<aside class="artwork-aside">
						<ArtworkTagPanel
							imageId={activePage.id}
							tags={activePage.tags}
							hasEmbedding={activePage.has_embedding}
							onTagsUpdated={handleTagsUpdated}
						/>
						<Divider />
						<ArtworkMetaPanel page={activePage} posts={detail.posts} />
					</aside>

					<div class="artwork-similar-area">
						<SimilarArtworksSection
							{imageId}
							detailHasEmbedding={findArtworkPage(detail, imageId)
								?.has_embedding ?? activePage.has_embedding}
							eager={pendingScrollRestore?.imageId === imageId}
							onLoaded={(loadedId) => {
								similarLoadedId = loadedId;
							}}
						/>
					</div>
				{/if}
			</div>
		{/if}
	</div>
</div>

<Dialog
	bind:open={deleteDialogOpen}
	headline="作品をゴミ箱に移動しますか？"
	supportingText={activePage
		? `「${activePage.original_filename}」をゴミ箱に移動します。ゴミ箱から復元するか、完全に削除できます。`
		: ''}
	closedby={deleting ? 'none' : 'any'}
>
	{#snippet actions()}
		<Button
			variant="text"
			type="button"
			disabled={deleting}
			onclick={() => {
				deleteDialogOpen = false;
			}}
		>
			キャンセル
		</Button>
		<Button
			variant="filled"
			type="button"
			loading={deleting}
			loadingAriaLabel="移動中"
			disabled={deleting}
			onclick={() => void confirmDelete()}
		>
			ゴミ箱に移動
		</Button>
	{/snippet}
</Dialog>

{#if viewport.useBottomSheet && detail}
	<ArtworkMobileToolbar
		currentId={effectiveImageId}
		{sourceUrl}
		hidden={viewport.immersiveMode}
	/>
{/if}

<style>
	.artwork-page {
		display: flex;
		flex-direction: column;
		min-height: 100dvh;
	}

	.artwork-page-overlay-header :global(.artwork-app-bar) {
		position: fixed;
		inset-block-start: 0;
		inset-inline: 0;
		z-index: 16;
		background-color: transparent;
		--np-app-bar-container-color: transparent;
		--np-app-bar-scrolled-container-color: transparent;
		--np-icon-button-icon-color: var(--np-color-on-surface);
		animation: none;
		text-shadow: 0 1px 3px
			light-dark(rgba(255, 255, 255, 0.85), rgba(0, 0, 0, 0.85));
		transform: translateY(0);
		opacity: 1;
	}

	.artwork-page-overlay-header :global(.artwork-app-bar a),
	.artwork-page-overlay-header :global(.artwork-app-bar button) {
		filter: drop-shadow(
			0 1px 2px light-dark(rgba(255, 255, 255, 0.85), rgba(0, 0, 0, 0.85))
		);
	}

	.artwork-page-immersive :global(.artwork-app-bar) {
		transform: translateY(-100%);
		opacity: 0;
		pointer-events: none;
	}

	@media (prefers-reduced-motion: no-preference) {
		.artwork-page-overlay-header :global(.artwork-app-bar) {
			transition:
				transform var(--np-motion-expressive-default-effects),
				opacity var(--np-motion-expressive-default-effects);
		}
	}

	.artwork-body {
		display: flex;
		flex-direction: column;
		padding: 0;
		flex: 1;
	}

	.artwork-loading {
		display: flex;
		justify-content: center;
		padding: 4.5rem 1rem;
	}

	.artwork-error {
		display: flex;
		flex-direction: column;
		align-items: center;
		gap: 0.75rem;
		padding: 3rem 1rem;
		color: var(--np-color-error);
		text-align: center;
	}

	.artwork-error p {
		margin: 0;
	}

	.artwork-layout {
		display: grid;
		grid-template-columns: minmax(0, 1fr);
		grid-template-areas:
			"stage"
			"aside"
			"similar";
		gap: 0;
		flex: 1;
	}

	.artwork-stage-area {
		grid-area: stage;
		min-width: 0;
		display: flex;
		flex-direction: column;
	}

	.artwork-aside {
		grid-area: aside;
		display: flex;
		flex-direction: column;
		gap: 0.25rem;
		min-width: 0;
		padding: 0.5rem 0.25rem;
	}

	.artwork-similar-area {
		grid-area: similar;
		min-width: 0;
		padding: 1.5rem 1.5rem 2.5rem;
	}

	@media (width < 600px) {
		.artwork-similar-area {
			padding: 1.25rem 0.75rem 2rem;
		}
	}

	@media (width >= 1024px) {
		.artwork-layout:not(.artwork-layout-sheet) {
			grid-template-columns: minmax(0, 1fr) 22.5rem;
			grid-template-rows: auto 1fr;
			grid-template-areas:
				"stage aside"
				"similar aside";
			align-items: start;
		}

		.artwork-layout:not(.artwork-layout-sheet) .artwork-aside {
			position: sticky;
			top: 4rem;
			max-height: calc(100dvh - 4rem);
			overflow-y: auto;
			align-self: start;
			padding: 0.75rem 0.25rem 2rem;
			background-color: var(--np-color-surface-container-low);
		}
	}
</style>
