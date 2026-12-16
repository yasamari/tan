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
	import ArtworkStage from '#lib/components/artwork/ArtworkStage.svelte';
	import ArtworkTagPanel from '#lib/components/artwork/ArtworkTagPanel.svelte';
	import SimilarArtworksSection from '#lib/components/artwork/SimilarArtworksSection.svelte';
	import EmptyState from '#lib/components/EmptyState.svelte';
	import { libraryEvents } from '#lib/library/events.svelte.ts';
	import { toast } from '#lib/ui/toast.svelte.ts';
	import { goto } from '$app/navigation';
	import { page } from '$app/state';

	let imageId = $derived(page.params.id ?? '');
	let backHref = $derived(libraryEvents.navContext.returnUrl || '/');

	let detail = $state<ImageDetailResponse | null>(null);
	let loading = $state(true);
	let notFound = $state(false);
	let errorMessage = $state('');

	let showOriginal = $state(false);
	let zoomActual = $state(false);
	let lightboxOpen = $state(false);

	let deleteDialogOpen = $state(false);
	let deleting = $state(false);
	let loadSeq = 0;

	let navBounds = $derived.by(() => {
		const ids = libraryEvents.navContext.imageIds;
		const idx = ids.indexOf(imageId);
		if (idx < 0) return { prevHref: undefined, nextHref: undefined };
		return {
			prevHref: idx > 0 ? `/images/${ids[idx - 1]}` : undefined,
			nextHref: idx < ids.length - 1 ? `/images/${ids[idx + 1]}` : undefined,
		};
	});

	$effect(() => {
		const id = imageId;
		if (!id) return;
		zoomActual = false;
		const seq = ++loadSeq;
		void loadDetail(id, seq);
	});

	async function loadDetail(id: string, seq: number) {
		loading = true;
		notFound = false;
		errorMessage = '';

		try {
			const res = await getImage(id);
			if (seq !== loadSeq) return;
			detail = res;
		} catch (err: unknown) {
			if (seq !== loadSeq) return;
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
					return;
				}
				errorMessage = err.detail;
				detail = null;
				lightboxOpen = false;
			} else {
				errorMessage = '作品情報の読み込みに失敗しました';
				detail = null;
				lightboxOpen = false;
			}
		} finally {
			if (seq === loadSeq) {
				loading = false;
			}
		}
	}

	function handleTagsUpdated(nextTags: ImageTagResponse[]) {
		if (!detail) return;
		detail = {
			...detail,
			tags: nextTags,
		};
		libraryEvents.notifyChanged();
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
			toast.show('作品を削除しました');
			await goto(backHref, { replaceState: true });
		} catch (err: unknown) {
			if (err instanceof ApiError && err.status === 401) {
				auth.clearSession();
				await goto('/login', { replaceState: true });
				return;
			}
			toast.show(
				err instanceof ApiError ? err.detail : '作品の削除に失敗しました',
			);
		} finally {
			deleting = false;
		}
	}
</script>

<div class="artwork-page">
	<AppBar
		variant="small"
		headline={detail ? detail.original_filename : '作品詳細'}
		subtitle={detail
			? `${formatDimensions(detail.width, detail.height)} ・ ${formatBytes(detail.size_bytes)}`
			: undefined}
		headlineLevel={1}
	>
		{#snippet leading()}
			<IconButton href={backHref} aria-label="ライブラリへ戻る" title="戻る">
				<Icon>arrow_back</Icon>
			</IconButton>
		{/snippet}
		{#snippet trailing()}
			{#if detail}
				<IconButton
					href={imageFileUrl(detail.id, 'original', true)}
					download={detail.original_filename}
					aria-label="オリジナルをダウンロード"
					title="オリジナルをダウンロード"
				>
					<Icon>download</Icon>
				</IconButton>
				{#if detail.can_delete}
					<IconButton
						type="button"
						aria-label="作品を削除"
						title="作品を削除"
						onclick={() => {
							deleteDialogOpen = true;
						}}
					>
						<Icon>delete</Icon>
					</IconButton>
				{/if}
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
				description="この作品は削除されたか、URLが正しくありません。"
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
			<div class="artwork-layout">
				<div class="artwork-stage-area">
					<ArtworkStage
						{detail}
						prevHref={navBounds.prevHref}
						nextHref={navBounds.nextHref}
						bind:showOriginal
						bind:zoomActual
						bind:lightboxOpen
					/>
				</div>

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
					/>
				</div>
			</div>

			<Toolbar
				variant="floating"
				placement="bottom"
				class="artwork-floating-toolbar"
				aria-label="作品操作"
			>
				<IconButton
					href={navBounds.prevHref}
					disabled={!navBounds.prevHref}
					title="前の作品 (←)"
					aria-label="前の作品"
				>
					<Icon>arrow_back</Icon>
				</IconButton>

				<IconButton
					href={navBounds.nextHref}
					disabled={!navBounds.nextHref}
					title="次の作品 (→)"
					aria-label="次の作品"
				>
					<Icon>arrow_forward</Icon>
				</IconButton>

				<IconButton
					type="button"
					toggle
					bind:selected={zoomActual}
					title={zoomActual ? '画面に合わせる' : '原寸表示'}
					aria-label={zoomActual ? '画面に合わせる' : '原寸表示'}
				>
					<Icon>{zoomActual ? 'zoom_out' : 'zoom_in'}</Icon>
				</IconButton>

				<IconButton
					type="button"
					toggle
					bind:selected={showOriginal}
					title={showOriginal ? 'プレビュー表示へ切替' : 'オリジナル画像を表示'}
					aria-label={showOriginal ? 'プレビュー表示' : 'オリジナル画像表示'}
				>
					<Icon>high_quality</Icon>
				</IconButton>

				<IconButton
					type="button"
					title="全画面表示 (F)"
					aria-label="全画面表示"
					onclick={() => {
						lightboxOpen = true;
					}}
				>
					<Icon>fullscreen</Icon>
				</IconButton>

				<IconButton
					href={imageFileUrl(detail.id, 'original', true)}
					download={detail.original_filename}
					title="オリジナルをダウンロード"
					aria-label="オリジナルをダウンロード"
				>
					<Icon>download</Icon>
				</IconButton>

				{#if detail.can_delete}
					<IconButton
						type="button"
						title="作品を削除"
						aria-label="作品を削除"
						onclick={() => {
							deleteDialogOpen = true;
						}}
					>
						<Icon>delete</Icon>
					</IconButton>
				{/if}
			</Toolbar>
		{/if}
	</div>
</div>

<Dialog
	bind:open={deleteDialogOpen}
	headline="作品を削除しますか？"
	supportingText={detail
		? `「${detail.original_filename}」および生成済みバリアント・タグ情報を完全に削除します。この操作は取り消せません。`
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
			loadingAriaLabel="削除中"
			disabled={deleting}
			onclick={() => void confirmDelete()}
		>
			削除する
		</Button>
	{/snippet}
</Dialog>

<style>
	.artwork-page {
		display: flex;
		flex-direction: column;
		min-height: 100dvh;
	}

	.artwork-body {
		display: grid;
		grid-template-columns: minmax(0, 1fr);
		grid-template-rows: 1fr;
		padding: 0;
		flex: 1;
	}

	.artwork-body > * {
		grid-area: 1 / 1;
	}

	.artwork-body > :global(.artwork-floating-toolbar) {
		align-self: end;
		justify-self: center;
		position: sticky;
		z-index: 15;
		--np-toolbar-inset: max(1rem, env(safe-area-inset-bottom));
		margin-block-end: max(1rem, env(safe-area-inset-bottom));
		max-width: calc(100% - 1.5rem);
		overflow-x: auto;
		scrollbar-width: none;
	}

	.artwork-body > :global(.artwork-floating-toolbar::-webkit-scrollbar) {
		display: none;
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
		padding: 1.5rem 1.5rem 6rem;
	}

	@media (width < 600px) {
		.artwork-similar-area {
			padding: 1.25rem 0.75rem 6rem;
		}
	}

	@media (width >= 1024px) {
		.artwork-layout {
			grid-template-columns: minmax(0, 1fr) 22.5rem;
			grid-template-rows: auto 1fr;
			grid-template-areas:
				"stage aside"
				"similar aside";
			align-items: start;
		}

		.artwork-aside {
			align-self: stretch;
			padding: 0.75rem 0.25rem 6rem;
			background-color: var(--np-color-surface-container-low);
		}
	}
</style>
