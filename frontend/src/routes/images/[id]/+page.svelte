<script lang="ts">
	import {
		AppBar,
		Button,
		Dialog,
		Divider,
		IconButton,
		LoadingIndicator,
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
	import ArtworkBottomSheet, {
		type BottomSheetSnap,
	} from '#lib/components/artwork/ArtworkBottomSheet.svelte';
	import ArtworkMetaPanel from '#lib/components/artwork/ArtworkMetaPanel.svelte';
	import ArtworkStage from '#lib/components/artwork/ArtworkStage.svelte';
	import ArtworkTagPanel from '#lib/components/artwork/ArtworkTagPanel.svelte';
	import PostPagesStream from '#lib/components/artwork/PostPagesStream.svelte';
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
	let detailsSheetSnap = $state<BottomSheetSnap>('peek');
	let detailsSheetRaised = $derived(
		useBottomSheet && detailsSheetSnap !== 'peek',
	);
	let immersiveMode = $state(false);
	let overlayHeader = $derived(useBottomSheet && Boolean(detail));

	let deleteDialogOpen = $state(false);
	let deleting = $state(false);
	let loadSeq = 0;

	let pageTitle = $derived(detail ? detail.original_filename : '作品詳細');

	let sheetBodyElement = $state<HTMLDivElement | undefined>(undefined);
	let similarLoadedId = $state('');
	let navigatingNeighbor = false;
	let pendingScrollRestore = $state<
		({ imageId: string } & ArtworkScrollSnapshot) | null
	>(null);

	beforeNavigate((navigation) => {
		if (navigation.willUnload || navigatingNeighbor || !imageId) return;
		libraryEvents.saveArtworkScroll(imageId, {
			scrollY: typeof window !== 'undefined' ? window.scrollY : 0,
			sheetSnap: detailsSheetSnap,
			sheetScrollTop: sheetBodyElement?.scrollTop ?? 0,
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
				detailsSheetSnap = 'peek';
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
			if (pendingScrollRestore?.imageId !== id) {
				detailsSheetSnap = 'peek';
			}
			const seq = ++loadSeq;
			void loadDetail(id, seq);
		});
	});

	$effect(() => {
		const target = pendingScrollRestore;
		if (!target || target.imageId !== imageId || loading) return;
		if (!detail || detail.id !== target.imageId) {
			pendingScrollRestore = null;
			return;
		}
		if (similarLoadedId !== target.imageId) return;

		if (useBottomSheet) {
			detailsSheetSnap = target.sheetSnap;
			if (
				typeof window === 'undefined' ||
				target.sheetSnap === 'peek' ||
				target.sheetScrollTop <= 0
			) {
				pendingScrollRestore = null;
				return;
			}
			let cancelled = false;
			let attempts = 0;

			const tryRestoreSheet = () => {
				if (cancelled) return;
				const body = sheetBodyElement;
				if (body && !body.classList.contains('sheet-body-peek')) {
					const maxScroll = Math.max(0, body.scrollHeight - body.clientHeight);
					if (maxScroll >= target.sheetScrollTop || attempts >= 24) {
						body.scrollTop = Math.min(target.sheetScrollTop, maxScroll);
						pendingScrollRestore = null;
						return;
					}
				}
				attempts += 1;
				requestAnimationFrame(tryRestoreSheet);
			};

			requestAnimationFrame(tryRestoreSheet);
			return () => {
				cancelled = true;
			};
		}

		return scheduleWindowScrollRestore(target.scrollY, () => {
			pendingScrollRestore = null;
		});
	});

	$effect(() => {
		if (lightboxOpen) {
			detailsSheetSnap = 'peek';
		}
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
					detailsSheetSnap = 'peek';
					immersiveMode = false;
					return;
				}
				errorMessage = err.detail;
				detail = null;
				lightboxOpen = false;
				detailsSheetSnap = 'peek';
				immersiveMode = false;
			} else {
				errorMessage = '作品情報の読み込みに失敗しました';
				detail = null;
				lightboxOpen = false;
				detailsSheetSnap = 'peek';
				immersiveMode = false;
			}
		} finally {
			if (seq === loadSeq) {
				loading = false;
			}
		}
	}

	let postPages = $derived(
		detail?.posts?.find((p) => p.pages.length > 1)?.pages ??
			detail?.posts?.[0]?.pages ??
			[],
	);
	let currentPostPageIdx = $derived(
		postPages.findIndex((p) => p.id === detail?.id),
	);
	let prevPostPage = $derived(
		currentPostPageIdx > 0 ? postPages[currentPostPageIdx - 1] : undefined,
	);
	let nextPostPage = $derived(
		currentPostPageIdx >= 0 && currentPostPageIdx < postPages.length - 1
			? postPages[currentPostPageIdx + 1]
			: undefined,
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

	function scrollToPostPage(pageId: string) {
		if (typeof document === 'undefined') return;
		if (pageId === detail?.id) {
			window.scrollTo({ top: 0, behavior: 'smooth' });
			return;
		}
		const target = document.getElementById(`post-page-${pageId}`);
		if (target) {
			target.scrollIntoView({ behavior: 'smooth', block: 'start' });
			return;
		}
		navigateNeighbor(`/images/${pageId}`);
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
		if (detailsSheetSnap !== 'peek') {
			detailsSheetSnap = 'peek';
			return;
		}
		immersiveMode = !immersiveMode;
	}

	function handleTagsUpdated(nextTags: ImageTagResponse[]) {
		if (!detail) return;
		const updatedDetail = {
			...detail,
			tags: nextTags,
		};
		detail = updatedDetail;
		libraryEvents.notifyChanged();
		libraryEvents.saveDetailCache(updatedDetail.id, updatedDetail);
	}

	async function confirmDelete() {
		if (!detail || deleting) return;
		deleting = true;
		try {
			const deletedId = detail.id;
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
		subtitle={detail
			? `${formatDimensions(detail.width, detail.height)} ・ ${formatBytes(detail.size_bytes)}`
			: undefined}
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
					href={imageFileUrl(detail.id, 'original', true)}
					download={detail.original_filename}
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
					<ArtworkStage
						{detail}
						prevId={navBounds.prevId}
						nextId={navBounds.nextId}
						prevHref={navBounds.prevHref}
						nextHref={navBounds.nextHref}
						sheetMode={useBottomSheet}
						immersive={useBottomSheet && immersiveMode}
						showNavButtons={!isTouchDevice}
						disableShortcuts={detailsSheetRaised}
						onSwipeUp={useBottomSheet && postPages.length <= 1
							? () => {
									immersiveMode = false;
									detailsSheetSnap = 'half';
								}
							: undefined}
						onTapStage={useBottomSheet ? toggleImmersiveMode : undefined}
						onNavigate={navigateNeighbor}
						bind:showOriginal
						bind:zoomActual
						bind:lightboxOpen
					/>

					{#if postPages.length > 1 && !(useBottomSheet && immersiveMode)}
						<nav class="post-pager" aria-label="投稿内ページ切り替え">
							<IconButton
								type="button"
								size="xs"
								variant="tonal"
								disabled={!prevPostPage}
								aria-label="前のページ"
								onclick={() =>
									prevPostPage &&
									navigateNeighbor(`/images/${prevPostPage.id}`)}
							>
								<Icon>chevron_left</Icon>
							</IconButton>

							<div class="post-pager-pills">
								{#each postPages as p, idx (p.id)}
									<button
										type="button"
										class={[
											'post-page-pill',
											p.id === detail.id && 'is-current',
										]}
										aria-current={p.id === detail.id ? 'page' : undefined}
										onclick={() => scrollToPostPage(p.id)}
									>
										{idx + 1}
									</button>
								{/each}
							</div>

							<span class="post-pager-count">
								{currentPostPageIdx + 1} / {postPages.length}
							</span>

							<IconButton
								type="button"
								size="xs"
								variant="tonal"
								disabled={!nextPostPage}
								aria-label="次のページ"
								onclick={() =>
									nextPostPage &&
									navigateNeighbor(`/images/${nextPostPage.id}`)}
							>
								<Icon>chevron_right</Icon>
							</IconButton>
						</nav>
					{/if}

					{#if postPages.length > 1}
						<PostPagesStream
							pages={postPages}
							currentImageId={detail.id}
							{showOriginal}
							sheetMode={useBottomSheet}
							onOpenPage={(id) => navigateNeighbor(`/images/${id}`)}
						/>
					{/if}
				</div>

				{#if !useBottomSheet}
					<aside class="artwork-aside">
						<ArtworkTagPanel
							imageId={detail.id}
							tags={detail.tags}
							hasEmbedding={detail.has_embedding}
							onTagsUpdated={handleTagsUpdated}
						/>
						<Divider />
						<ArtworkMetaPanel {detail} />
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
	supportingText={detail
		? `「${detail.original_filename}」をゴミ箱に移動します。ゴミ箱から復元するか、完全に削除できます。`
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
	<ArtworkBottomSheet
		bind:snap={detailsSheetSnap}
		bind:bodyElement={sheetBodyElement}
		hidden={immersiveMode}
	>
		<div class="artwork-sheet-content">
			<ArtworkTagPanel
				imageId={detail.id}
				tags={detail.tags}
				hasEmbedding={detail.has_embedding}
				onTagsUpdated={handleTagsUpdated}
			/>
			<Divider />
			<ArtworkMetaPanel {detail} />
			<Divider />
			<div class="sheet-similar-section">
				<SimilarArtworksSection
					imageId={detail.id}
					detailHasEmbedding={detail.has_embedding}
					eager={pendingScrollRestore?.imageId === detail.id}
					compact
					onLoaded={(loadedId) => {
						similarLoadedId = loadedId;
					}}
				/>
			</div>
		</div>
	</ArtworkBottomSheet>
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

	.artwork-sheet-content :global(.tag-panel-inner) {
		padding: 0.25rem 1rem 0.75rem;
		gap: 0.75rem;
	}

	.artwork-sheet-content :global(.meta-panel-inner) {
		padding: 0.75rem 1rem;
		gap: 0.625rem;
	}

	.sheet-similar-section {
		padding: 0.75rem 1rem 0.5rem;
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

	.post-pager {
		display: flex;
		align-items: center;
		justify-content: center;
		gap: 0.5rem;
		padding: 0.5rem 1rem;
		background-color: var(--np-color-surface-container-low);
		border-bottom: 1px solid var(--np-color-outline-variant);
	}

	.post-pager-pills {
		display: flex;
		align-items: center;
		gap: 0.25rem;
		overflow-x: auto;
		max-width: 100%;
		padding-block: 0.125rem;
	}

	.post-page-pill {
		appearance: none;
		border: 0;
		background: var(--np-color-surface-container-highest);
		color: var(--np-color-on-surface-variant);
		min-width: 1.75rem;
		height: 1.75rem;
		padding-inline: 0.45rem;
		border-radius: var(--np-shape-corner-full);
		font-size: 0.75rem;
		font-weight: 500;
		cursor: pointer;
	}

	.post-page-pill.is-current {
		background: var(--np-color-primary);
		color: var(--np-color-on-primary);
	}

	.post-pager-count {
		font-size: 0.75rem;
		color: var(--np-color-on-surface-variant);
		font-variant-numeric: tabular-nums;
		white-space: nowrap;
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
			align-self: stretch;
			padding: 0.75rem 0.25rem 2rem;
			background-color: var(--np-color-surface-container-low);
		}
	}
</style>
