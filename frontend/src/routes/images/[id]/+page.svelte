<script lang="ts">
	import {
		AppBar,
		Button,
		Dialog,
		Divider,
		IconButton,
		LoadingIndicator,
		Toolbar,
	} from 'noph-ui';
	import { Icon } from 'noph-ui/icons';
	import { tick, untrack } from 'svelte';
	import { ApiError } from '#lib/api/custom-fetch.ts';
	import { deleteImage, getImage } from '#lib/api/generated/endpoints.ts';
	import type {
		ImageDetailResponse,
		ImageTagResponse,
	} from '#lib/api/generated/model/index.ts';
	import {
		formatBytes,
		formatDimensions,
		imageFileUrl,
	} from '#lib/api/media-url.ts';
	import { auth } from '#lib/auth/auth.svelte.ts';
	import ArtworkMetaPanel from '#lib/components/artwork/ArtworkMetaPanel.svelte';
	import ArtworkPostStage from '#lib/components/artwork/ArtworkPostStage.svelte';
	import ArtworkStage from '#lib/components/artwork/ArtworkStage.svelte';
	import ArtworkTagPanel from '#lib/components/artwork/ArtworkTagPanel.svelte';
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

	let imageId = $derived(page.params.id ?? '');
	let activeNavContext = $derived(
		page.state.navContext ?? libraryEvents.navContext,
	);
	let backHref = $derived(activeNavContext.returnUrl || '/');
	let isSimilarContext = $derived(Boolean(activeNavContext.fromSimilar));

	let detail = $state<ImageDetailResponse | null>(null);
	let activePageId = $state('');
	let activePageDetail = $state<ImageDetailResponse | null>(null);
	let loading = $state(true);
	let notFound = $state(false);
	let errorMessage = $state('');

	let showOriginal = $state(false);
	let zoomActual = $state(false);
	let lightboxOpen = $state(false);

	const SHEET_MEDIA_QUERY = '(max-width: 1023px)';
	const TOUCH_MEDIA_QUERY = '(hover: none) and (pointer: coarse)';

	let useBottomSheet = $state(
		typeof window !== 'undefined'
			? window.matchMedia(SHEET_MEDIA_QUERY).matches
			: false,
	);
	let isTouchDevice = $state(
		typeof window !== 'undefined'
			? window.matchMedia(TOUCH_MEDIA_QUERY).matches
			: false,
	);
	let immersiveMode = $state(false);
	let overlayHeader = $derived(useBottomSheet && Boolean(detail));

	let deleteDialogOpen = $state(false);
	let deleting = $state(false);
	let loadSeq = 0;
	let activePageLoadSeq = 0;

	let postPages = $derived.by(() => {
		const raw =
			detail?.posts?.find((p) => p.pages.length > 1)?.pages ??
			detail?.posts?.[0]?.pages ??
			[];
		return [...raw].sort((a, b) => {
			if (a.page_index !== b.page_index) return a.page_index - b.page_index;
			return a.id.localeCompare(b.id);
		});
	});
	let isMultiPage = $derived(postPages.length > 1);
	let effectiveDetail = $derived(
		isMultiPage && activePageDetail && activePageDetail.id === activePageId
			? activePageDetail
			: detail,
	);
	let effectiveImageId = $derived(
		isMultiPage && activePageId ? activePageId : (detail?.id ?? imageId),
	);
	let activePageLoading = $derived(
		isMultiPage &&
			Boolean(activePageId) &&
			effectiveDetail?.id !== activePageId,
	);
	let activePageIndex = $derived(
		isMultiPage
			? Math.max(
					0,
					postPages.findIndex((p) => p.id === effectiveImageId),
				)
			: 0,
	);
	let pageTitle = $derived(
		activePageLoading
			? `${activePageIndex + 1} / ${postPages.length}`
			: effectiveDetail
				? effectiveDetail.original_filename
				: '作品詳細',
	);
	let pageSubtitle = $derived.by(() => {
		if (activePageLoading) return '読み込み中…';
		if (!effectiveDetail) return undefined;
		const base = `${formatDimensions(effectiveDetail.width, effectiveDetail.height)} ・ ${formatBytes(effectiveDetail.size_bytes)}`;
		if (isMultiPage) {
			return `${activePageIndex + 1} / ${postPages.length} ・ ${base}`;
		}
		return base;
	});

	let similarLoadedId = $state('');
	let navigatingNeighbor = false;
	let pendingScrollRestore = $state<
		({ imageId: string } & ArtworkScrollSnapshot) | null
	>(null);

	beforeNavigate((navigation) => {
		if (navigation.willUnload || navigatingNeighbor || !imageId) return;
		libraryEvents.saveArtworkScroll(imageId, {
			scrollY: typeof window !== 'undefined' ? window.scrollY : 0,
		});
	});

	afterNavigate((navigation) => {
		navigatingNeighbor = false;
		if (navigation.type !== 'popstate') {
			pendingScrollRestore = null;
			return;
		}
		const saved = libraryEvents.consumeArtworkScroll(imageId);
		if (!saved) {
			pendingScrollRestore = null;
			return;
		}
		pendingScrollRestore = { imageId, ...saved };
		void (async () => {
			await tick();
			if (
				!pendingScrollRestore ||
				pendingScrollRestore.imageId !== imageId ||
				useBottomSheet ||
				loading ||
				detail?.id !== imageId ||
				similarLoadedId !== imageId ||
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
		if (typeof window === 'undefined') return;
		const sheetMq = window.matchMedia(SHEET_MEDIA_QUERY);
		const touchMq = window.matchMedia(TOUCH_MEDIA_QUERY);
		useBottomSheet = sheetMq.matches;
		isTouchDevice = touchMq.matches;

		const handleSheetChange = (event: MediaQueryListEvent) => {
			useBottomSheet = event.matches;
			if (event.matches) {
				lightboxOpen = false;
			} else {
				immersiveMode = false;
			}
		};
		const handleTouchChange = (event: MediaQueryListEvent) => {
			isTouchDevice = event.matches;
		};

		sheetMq.addEventListener('change', handleSheetChange);
		touchMq.addEventListener('change', handleTouchChange);
		return () => {
			sheetMq.removeEventListener('change', handleSheetChange);
			touchMq.removeEventListener('change', handleTouchChange);
		};
	});

	let navBounds = $derived.by(() => {
		const ids = activeNavContext.imageIds;
		const idx = ids.indexOf(imageId);
		if (idx < 0) {
			return {
				prevId: undefined,
				nextId: undefined,
				prevHref: undefined,
				nextHref: undefined,
			};
		}
		const prevId = idx > 0 ? ids[idx - 1] : undefined;
		const nextId = idx < ids.length - 1 ? ids[idx + 1] : undefined;
		return {
			prevId,
			nextId,
			prevHref: prevId ? `/images/${prevId}` : undefined,
			nextHref: nextId ? `/images/${nextId}` : undefined,
		};
	});

	$effect(() => {
		const id = imageId;
		if (!id) return;
		untrack(() => {
			zoomActual = false;
			similarLoadedId = '';
			activePageId = id;
			activePageDetail = null;
			const seq = ++loadSeq;
			void loadDetail(id, seq);
		});
	});

	// Debounced fetch of the active page's detail (tags/meta) when scrolling through a multi-page post.
	$effect(() => {
		const targetId = activePageId;
		if (!isMultiPage || !targetId) return;
		if (detail?.id === targetId) {
			activePageDetail = detail;
			return;
		}

		const cached = libraryEvents.getDetailCache(targetId);
		if (cached && cached.revision === libraryEvents.revision) {
			activePageDetail = cached.detail;
			return;
		}

		const seq = ++activePageLoadSeq;
		const timer = window.setTimeout(() => {
			void (async () => {
				try {
					const res = await getImage(targetId);
					if (seq !== activePageLoadSeq) return;
					libraryEvents.saveDetailCache(targetId, res);
					activePageDetail = res;
				} catch {
					// Keep previous detail visible on transient fetch failures.
				}
			})();
		}, 160);

		return () => {
			window.clearTimeout(timer);
		};
	});

	$effect(() => {
		const target = pendingScrollRestore;
		if (!target || target.imageId !== imageId || loading) return;
		if (!detail || detail.id !== target.imageId) {
			pendingScrollRestore = null;
			return;
		}
		if (!useBottomSheet && similarLoadedId !== target.imageId) return;

		return scheduleWindowScrollRestore(target.scrollY, () => {
			pendingScrollRestore = null;
		});
	});

	async function loadDetail(id: string, seq: number) {
		const cached = libraryEvents.getDetailCache(id);
		if (cached) {
			detail = cached.detail;
			loading = false;
			notFound = false;
			errorMessage = '';
			if (cached.revision === libraryEvents.revision) {
				return;
			}
		} else {
			if (!navigatingNeighbor && detail?.id !== id) {
				detail = null;
			}
			loading = true;
			notFound = false;
			errorMessage = '';
		}

		try {
			const res = await getImage(id);
			if (seq !== loadSeq) return;
			detail = res;
			libraryEvents.saveDetailCache(id, res);
		} catch (err: unknown) {
			if (seq !== loadSeq) return;
			if (cached) return;
			if (err instanceof ApiError) {
				if (err.status === 401) {
					auth.clearSession();
					await goto('/login', { replaceState: true });
					return;
				}
				if (err.status === 404 || err.status === 422) {
					notFound = true;
					detail = null;
					lightboxOpen = false;
					immersiveMode = false;
					return;
				}
				errorMessage = err.detail;
				detail = null;
				lightboxOpen = false;
				immersiveMode = false;
			} else {
				errorMessage = '作品情報の読み込みに失敗しました';
				detail = null;
				lightboxOpen = false;
				immersiveMode = false;
			}
		} finally {
			if (seq === loadSeq) {
				loading = false;
			}
		}
	}

	let sourceUrl = $derived(
		detail?.posts?.find((p) => p.source_url?.trim())?.source_url?.trim() ||
			undefined,
	);

	function navigateNeighbor(href: string) {
		navigatingNeighbor = true;
		void goto(href, {
			replace: true,
			state: { navContext: cloneNavContext(activeNavContext) },
		}).finally(() => {
			navigatingNeighbor = false;
		});
	}

	function handleBackClick(event: MouseEvent) {
		if (!isPlainLeftClick(event)) return;
		if (!isSimilarContext) {
			libraryEvents.requestLibraryScrollRestore();
			return;
		}
		event.preventDefault();
		window.history.back();
	}

	function toggleImmersiveMode() {
		if (!useBottomSheet) return;
		immersiveMode = !immersiveMode;
	}

	function handleSubPageClick(event: MouseEvent, href: string) {
		if (!isPlainLeftClick(event)) return;
		event.preventDefault();
		void goto(href, {
			state: { fromArtwork: true },
		});
	}

	function handleTagsUpdated(nextTags: ImageTagResponse[]) {
		const target = effectiveDetail;
		if (!target) return;
		const updatedDetail = {
			...target,
			tags: nextTags,
		};
		if (detail?.id === updatedDetail.id) {
			detail = updatedDetail;
		}
		if (activePageId === updatedDetail.id) {
			activePageDetail = updatedDetail;
		}
		libraryEvents.notifyChanged();
		libraryEvents.saveDetailCache(updatedDetail.id, updatedDetail);
	}

	async function confirmDelete() {
		const target = effectiveDetail;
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

<svelte:head>
	<title>{pageTitle} - tan</title>
</svelte:head>

<div
	class={[
		'artwork-page',
		useBottomSheet && 'artwork-page-sheet',
		overlayHeader && 'artwork-page-overlay-header',
		overlayHeader && immersiveMode && 'artwork-page-immersive',
	]}
>
	<AppBar
		class="artwork-app-bar"
		variant="small"
		headline={pageTitle}
		subtitle={pageSubtitle}
		headlineLevel={1}
		inert={overlayHeader && immersiveMode}
		aria-hidden={overlayHeader && immersiveMode ? 'true' : undefined}
	>
		{#snippet leading()}
			<IconButton
				href={backHref}
				aria-label={isSimilarContext ? '元の作品へ戻る' : 'ライブラリへ戻る'}
				title="戻る"
				onclick={handleBackClick}
			>
				<Icon>arrow_back</Icon>
			</IconButton>
		{/snippet}
		{#snippet trailing()}
			{#if detail}
				<span class="app-bar-wide-actions">
					<IconButton
						type="button"
						toggle
						bind:selected={zoomActual}
						title={zoomActual ? '画面に合わせる' : '原寸表示'}
						aria-label={zoomActual ? '画面に合わせる' : '原寸表示'}
					>
						<Icon>{zoomActual ? 'zoom_out' : 'zoom_in'}</Icon>
					</IconButton>
				</span>
				<IconButton
					type="button"
					toggle
					bind:selected={showOriginal}
					title={showOriginal ? 'プレビュー表示へ切替' : 'オリジナル画像を表示'}
					aria-label={showOriginal ? 'プレビュー表示' : 'オリジナル画像表示'}
				>
					<Icon>high_quality</Icon>
				</IconButton>
				{#if !useBottomSheet}
					<IconButton
						href={sourceUrl}
						target={sourceUrl ? '_blank' : undefined}
						rel={sourceUrl ? 'noopener noreferrer' : undefined}
						disabled={!sourceUrl}
						aria-label={sourceUrl ? 'ソースを開く' : 'ソースなし'}
						title={sourceUrl ? 'ソースを開く' : 'ソースなし'}
					>
						<Icon>open_in_new</Icon>
					</IconButton>
					<IconButton
						type="button"
						aria-label="全画面表示"
						title="全画面表示 (F)"
						onclick={() => {
							lightboxOpen = true;
						}}
					>
						<Icon>fullscreen</Icon>
					</IconButton>
				{/if}
				<IconButton
					href={imageFileUrl(effectiveImageId, 'original', true)}
					download={effectiveDetail?.original_filename ??
						detail.original_filename}
					aria-label="オリジナルをダウンロード"
					title="オリジナルをダウンロード"
				>
					<Icon>download</Icon>
				</IconButton>
				<IconButton
					type="button"
					aria-label="ゴミ箱に移動"
					title="ゴミ箱に移動"
					onclick={() => {
						deleteDialogOpen = true;
					}}
				>
					<Icon>delete</Icon>
				</IconButton>
			{/if}
		{/snippet}
	</AppBar>

	<div class="artwork-body">
		{#if loading && !detail}
			<div class="artwork-loading">
				<LoadingIndicator contained aria-label="作品を読み込み中" />
			</div>
		{:else if notFound}
			<EmptyState
				icon="hide_image"
				headline="作品が見つかりません"
				description="この作品はゴミ箱に移動されたか削除されたか、URLが正しくありません。"
			>
				{#snippet action()}
					<Button variant="tonal" href={backHref}>ライブラリへ戻る</Button>
				{/snippet}
			</EmptyState>
		{:else if errorMessage && !detail}
			<div class="artwork-error" role="alert">
				<p>{errorMessage}</p>
				<Button
					variant="tonal"
					type="button"
					onclick={() => void loadDetail(imageId, ++loadSeq)}
				>
					再試行
				</Button>
			</div>
		{:else if detail}
			<div class={['artwork-layout', useBottomSheet && 'artwork-layout-sheet']}>
				<div class="artwork-stage-area">
					{#if isMultiPage}
						<ArtworkPostStage
							pages={postPages}
							initialPageId={detail.id}
							activePageId={effectiveImageId}
							activeTitle={pageTitle}
							prevHref={navBounds.prevHref}
							nextHref={navBounds.nextHref}
							sheetMode={useBottomSheet}
							immersive={useBottomSheet && immersiveMode}
							showNavButtons={!isTouchDevice}
							skipInitialScroll={pendingScrollRestore?.imageId === detail.id}
							onTapStage={useBottomSheet ? toggleImmersiveMode : undefined}
							onNavigate={navigateNeighbor}
							onActivePageChange={(id) => {
								activePageId = id;
							}}
							bind:showOriginal
							bind:zoomActual
							bind:lightboxOpen
						/>
					{:else}
						<ArtworkStage
							{detail}
							prevId={navBounds.prevId}
							nextId={navBounds.nextId}
							prevHref={navBounds.prevHref}
							nextHref={navBounds.nextHref}
							sheetMode={useBottomSheet}
							immersive={useBottomSheet && immersiveMode}
							showNavButtons={!isTouchDevice}
							onTapStage={useBottomSheet ? toggleImmersiveMode : undefined}
							onNavigate={navigateNeighbor}
							bind:showOriginal
							bind:zoomActual
							bind:lightboxOpen
						/>
					{/if}
				</div>

				{#if !useBottomSheet && effectiveDetail}
					<aside class="artwork-aside" aria-busy={activePageLoading}>
						{#if activePageLoading}
							<div
								class="aside-skeleton"
								role="status"
								aria-label="ページ情報を読み込み中"
							>
								<div class="aside-skeleton-heading"></div>
								<div class="aside-skeleton-chips">
									<span
										class="aside-skeleton-chip"
										style="width: 4.5rem;"
									></span>
									<span class="aside-skeleton-chip" style="width: 6rem;"></span>
									<span class="aside-skeleton-chip" style="width: 5rem;"></span>
									<span class="aside-skeleton-chip" style="width: 7rem;"></span>
									<span class="aside-skeleton-chip" style="width: 4rem;"></span>
									<span
										class="aside-skeleton-chip"
										style="width: 5.5rem;"
									></span>
								</div>
								<Divider />
								<div class="aside-skeleton-heading" style="width: 5rem;"></div>
								<div class="aside-skeleton-rows">
									<div class="aside-skeleton-row"></div>
									<div class="aside-skeleton-row" style="width: 78%;"></div>
									<div class="aside-skeleton-row" style="width: 64%;"></div>
									<div class="aside-skeleton-row" style="width: 85%;"></div>
								</div>
							</div>
						{:else}
							<ArtworkTagPanel
								imageId={effectiveDetail.id}
								tags={effectiveDetail.tags}
								hasEmbedding={effectiveDetail.has_embedding}
								onTagsUpdated={handleTagsUpdated}
							/>
							<Divider />
							<ArtworkMetaPanel detail={effectiveDetail} />
						{/if}
					</aside>

					<div class="artwork-similar-area">
						<SimilarArtworksSection
							imageId={detail.id}
							detailHasEmbedding={detail.has_embedding}
							eager={pendingScrollRestore?.imageId === detail.id}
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
	supportingText={effectiveDetail
		? `「${effectiveDetail.original_filename}」をゴミ箱に移動します。ゴミ箱から復元するか、完全に削除できます。`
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

{#if useBottomSheet && detail}
	{@const currentId = effectiveImageId}
	<div
		class={[
			'artwork-mobile-toolbar-wrap',
			immersiveMode && 'artwork-mobile-toolbar-hidden',
		]}
		inert={immersiveMode}
		aria-hidden={immersiveMode ? 'true' : undefined}
	>
		<Toolbar
			variant="floating"
			placement="bottom"
			class="artwork-mobile-toolbar"
			aria-label="作品メニュー"
		>
			<IconButton
				href={`/images/${currentId}/details`}
				aria-label="詳細"
				title="詳細"
				onclick={(event) =>
					handleSubPageClick(event, `/images/${currentId}/details`)}
			>
				<Icon>info</Icon>
			</IconButton>
			<IconButton
				href={sourceUrl}
				target={sourceUrl ? '_blank' : undefined}
				rel={sourceUrl ? 'noopener noreferrer' : undefined}
				disabled={!sourceUrl}
				aria-label={sourceUrl ? 'ソースを開く' : 'ソースなし'}
				title={sourceUrl ? 'ソースを開く' : 'ソースなし'}
			>
				<Icon>open_in_new</Icon>
			</IconButton>
			<IconButton
				href={`/images/${currentId}/tags`}
				aria-label="タグ"
				title="タグ"
				onclick={(event) =>
					handleSubPageClick(event, `/images/${currentId}/tags`)}
			>
				<Icon>sell</Icon>
			</IconButton>
			<IconButton
				href={`/images/${currentId}/similar`}
				aria-label="関連画像"
				title="関連画像"
				onclick={(event) =>
					handleSubPageClick(event, `/images/${currentId}/similar`)}
			>
				<Icon>auto_awesome</Icon>
			</IconButton>
		</Toolbar>
	</div>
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

	.app-bar-wide-actions {
		display: none;
	}

	@media (width >= 600px) {
		.app-bar-wide-actions {
			display: inline-flex;
			align-items: center;
			gap: 0.25rem;
		}
	}

	.artwork-mobile-toolbar-wrap {
		position: fixed;
		inset-block-end: calc(1rem + env(safe-area-inset-bottom));
		inset-inline: 0;
		z-index: 16;
		display: flex;
		justify-content: center;
		pointer-events: none;
		transform: translateY(0);
		opacity: 1;
	}

	.artwork-mobile-toolbar-wrap :global(.artwork-mobile-toolbar) {
		position: static;
		pointer-events: auto;
	}

	.artwork-mobile-toolbar-hidden {
		transform: translateY(calc(100% + 2rem));
		opacity: 0;
	}

	@media (prefers-reduced-motion: no-preference) {
		.artwork-mobile-toolbar-wrap {
			transition:
				transform var(--np-motion-expressive-default-effects),
				opacity var(--np-motion-expressive-default-effects);
		}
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

	.aside-skeleton {
		display: flex;
		flex-direction: column;
		gap: 0.875rem;
		padding: 0.75rem 1rem;
	}

	.aside-skeleton-heading,
	.aside-skeleton-chip,
	.aside-skeleton-row {
		border-radius: var(--np-shape-corner-small);
		background: linear-gradient(
			110deg,
			var(--np-color-surface-container) 25%,
			var(--np-color-surface-container-highest) 45%,
			var(--np-color-surface-container) 65%
		);
		background-size: 220% 100%;
	}

	.aside-skeleton-heading {
		width: 6.5rem;
		height: 1.125rem;
	}

	.aside-skeleton-chips {
		display: flex;
		flex-wrap: wrap;
		gap: 0.5rem;
	}

	.aside-skeleton-chip {
		height: 1.875rem;
		border-radius: var(--np-shape-corner-full);
	}

	.aside-skeleton-rows {
		display: flex;
		flex-direction: column;
		gap: 0.625rem;
	}

	.aside-skeleton-row {
		width: 92%;
		height: 1rem;
	}

	@media (prefers-reduced-motion: no-preference) {
		.aside-skeleton-heading,
		.aside-skeleton-chip,
		.aside-skeleton-row {
			animation: aside-skeleton-shimmer 1.4s ease-in-out infinite;
		}
	}

	@keyframes aside-skeleton-shimmer {
		0% {
			background-position: 100% 0;
		}
		100% {
			background-position: -100% 0;
		}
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
