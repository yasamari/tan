<script lang="ts">
	import { AppBar, Button, IconButton, LoadingIndicator } from 'noph-ui';
	import { Icon } from 'noph-ui/icons';
	import { type Snippet, untrack } from 'svelte';
	import type {
		ArtworkDetailResponse,
		ArtworkPageDetailResponse,
		ImageTagResponse,
	} from '#lib/api/generated/model/index.ts';
	import {
		artworkHref,
		findArtworkPage,
	} from '#lib/components/artwork/artwork-detail.ts';
	import { ArtworkDetailLoader } from '#lib/components/artwork/artwork-detail-loader.svelte.ts';
	import EmptyState from '#lib/components/EmptyState.svelte';
	import { isPlainLeftClick } from '#lib/library/events.svelte.ts';
	import { page } from '$app/state';

	let {
		imageId,
		title,
		children,
	}: {
		imageId: string;
		title: string;
		children: Snippet<
			[
				ArtworkDetailResponse,
				ArtworkPageDetailResponse,
				(tags: ImageTagResponse[]) => void,
			]
		>;
	} = $props();

	const loader = new ArtworkDetailLoader();

	let activePage = $derived(findArtworkPage(loader.detail, imageId));
	let backHref = $derived(artworkHref(imageId));
	let pageTitle = $derived(
		activePage ? `${title} - ${activePage.original_filename}` : title,
	);

	$effect(() => {
		const id = imageId;
		if (!id) return;
		untrack(() => {
			void loader.load(id);
		});
	});

	function handleTagsUpdated(nextTags: ImageTagResponse[]) {
		const targetId = activePage?.id ?? imageId;
		loader.applyTagsUpdate(targetId, nextTags);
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
		subtitle={activePage?.original_filename}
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
		{#if loader.loading && !loader.detail}
			<div class="subpage-loading">
				<LoadingIndicator contained aria-label="読み込み中" />
			</div>
		{:else if loader.notFound}
			<EmptyState
				icon="hide_image"
				headline="作品が見つかりません"
				description="この作品はゴミ箱に移動されたか削除されたか、URLが正しくありません。"
			>
				{#snippet action()}
					<Button variant="tonal" href="/">ライブラリへ戻る</Button>
				{/snippet}
			</EmptyState>
		{:else if loader.errorMessage && !loader.detail}
			<div class="subpage-error" role="alert">
				<p>{loader.errorMessage}</p>
				<Button
					variant="tonal"
					type="button"
					onclick={() => void loader.load(imageId)}
				>
					再試行
				</Button>
			</div>
		{:else if loader.detail && activePage}
			{@render children(loader.detail, activePage, handleTagsUpdated)}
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
