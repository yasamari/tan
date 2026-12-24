<script lang="ts">
	import { AppBar, Button, IconButton, LoadingIndicator } from 'noph-ui';
	import { Icon } from 'noph-ui/icons';
	import { type Snippet, untrack } from 'svelte';
	import { ApiError } from '#lib/api/custom-fetch.ts';
	import { getImage } from '#lib/api/generated/endpoints.ts';
	import type {
		ImageDetailResponse,
		ImageTagResponse,
	} from '#lib/api/generated/model/index.ts';
	import { auth } from '#lib/auth/auth.svelte.ts';
	import EmptyState from '#lib/components/EmptyState.svelte';
	import {
		isPlainLeftClick,
		libraryEvents,
	} from '#lib/library/events.svelte.ts';
	import { goto } from '$app/navigation';
	import { page } from '$app/state';

	let {
		imageId,
		title,
		children,
	}: {
		imageId: string;
		title: string;
		children: Snippet<
			[ImageDetailResponse, (tags: ImageTagResponse[]) => void]
		>;
	} = $props();

	let detail = $state<ImageDetailResponse | null>(null);
	let loading = $state(true);
	let notFound = $state(false);
	let errorMessage = $state('');
	let loadSeq = 0;

	let backHref = $derived(`/images/${imageId}`);
	let pageTitle = $derived(
		detail ? `${title} - ${detail.original_filename}` : title,
	);

	$effect(() => {
		const id = imageId;
		if (!id) return;
		untrack(() => {
			const seq = ++loadSeq;
			void loadDetail(id, seq);
		});
	});

	async function loadDetail(id: string, seq: number) {
		notFound = false;
		errorMessage = '';

		const cached = libraryEvents.getDetailCache(id);
		if (cached) {
			detail = cached.detail;
			loading = false;
			if (cached.revision === libraryEvents.revision) {
				return;
			}
		} else {
			detail = null;
			loading = true;
		}

		try {
			const res = await getImage(id);
			if (seq !== loadSeq) return;
			detail = res;
			libraryEvents.saveDetailCache(id, res);
		} catch (err: unknown) {
			if (seq !== loadSeq) return;
			if (err instanceof ApiError && err.status === 401) {
				auth.clearSession();
				await goto('/login', { replaceState: true });
				return;
			}
			if (err instanceof ApiError && err.status === 404) {
				detail = null;
				notFound = true;
				return;
			}
			if (!detail) {
				errorMessage =
					err instanceof ApiError
						? err.detail
						: '作品情報の読み込みに失敗しました';
			}
		} finally {
			if (seq === loadSeq) {
				loading = false;
			}
		}
	}

	function handleTagsUpdated(nextTags: ImageTagResponse[]) {
		if (!detail) return;
		const updatedDetail: ImageDetailResponse = {
			...detail,
			tags: nextTags,
		};
		detail = updatedDetail;
		libraryEvents.notifyChanged();
		libraryEvents.saveDetailCache(updatedDetail.id, updatedDetail);
	}

	function handleBackClick(event: MouseEvent) {
		if (!isPlainLeftClick(event)) return;
		if (!page.state.fromArtwork) return;
		event.preventDefault();
		window.history.back();
	}
</script>

<svelte:head>
	<title>{pageTitle} - tan</title>
</svelte:head>

<div class="subpage-shell">
	<AppBar
		variant="small"
		headline={title}
		subtitle={detail?.original_filename}
		headlineLevel={1}
	>
		{#snippet leading()}
			<IconButton
				href={backHref}
				aria-label="作品に戻る"
				title="作品に戻る"
				onclick={handleBackClick}
			>
				<Icon>arrow_back</Icon>
			</IconButton>
		{/snippet}
	</AppBar>

	<div class="subpage-body">
		{#if loading && !detail}
			<div class="subpage-loading">
				<LoadingIndicator contained aria-label="読み込み中" />
			</div>
		{:else if notFound}
			<EmptyState
				icon="hide_image"
				headline="作品が見つかりません"
				description="この作品はゴミ箱に移動されたか削除されたか、URLが正しくありません。"
			>
				{#snippet action()}
					<Button variant="tonal" href="/">ライブラリへ戻る</Button>
				{/snippet}
			</EmptyState>
		{:else if errorMessage && !detail}
			<div class="subpage-error" role="alert">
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
			{@render children(detail, handleTagsUpdated)}
		{/if}
	</div>
</div>

<style>
	.subpage-shell {
		display: flex;
		flex-direction: column;
		min-height: 100dvh;
	}

	.subpage-body {
		flex: 1;
		width: 100%;
		max-width: 60rem;
		margin-inline: auto;
		padding: 0.75rem 1rem max(2rem, env(safe-area-inset-bottom));
		box-sizing: border-box;
	}

	.subpage-loading {
		display: flex;
		justify-content: center;
		padding: 4rem 1rem;
	}

	.subpage-error {
		display: flex;
		flex-direction: column;
		align-items: center;
		gap: 0.75rem;
		padding: 3rem 1rem;
		color: var(--np-color-error);
		text-align: center;
	}

	.subpage-error p {
		margin: 0;
	}
</style>
