<script lang="ts">
	import { AppBar, IconButton } from 'noph-ui';
	import { Icon } from 'noph-ui/icons';
	import { imageFileUrl } from '#lib/api/media-url.ts';

	let {
		title,
		subtitle,
		backHref,
		isSimilarContext,
		hasDetail,
		isFavorite = false,
		favoriteBusy = false,
		downloadImageId,
		downloadFilename,
		sourceUrl,
		useBottomSheet,
		overlayHeader,
		immersiveMode,
		zoomActual = $bindable(false),
		showOriginal = $bindable(false),
		onBackClick,
		onToggleFavorite,
		onOpenLightbox,
		onRequestDelete,
	}: {
		title: string;
		subtitle?: string;
		backHref: string;
		isSimilarContext: boolean;
		hasDetail: boolean;
		isFavorite?: boolean;
		favoriteBusy?: boolean;
		downloadImageId: string;
		downloadFilename: string;
		sourceUrl?: string;
		useBottomSheet: boolean;
		overlayHeader: boolean;
		immersiveMode: boolean;
		zoomActual?: boolean;
		showOriginal?: boolean;
		onBackClick: (event: MouseEvent) => void;
		onToggleFavorite?: () => void;
		onOpenLightbox: () => void;
		onRequestDelete: () => void;
	} = $props();
</script>

<AppBar
	class="artwork-app-bar"
	variant="small"
	headline={title}
	{subtitle}
	headlineLevel={1}
	inert={overlayHeader && immersiveMode}
	aria-hidden={overlayHeader && immersiveMode ? 'true' : undefined}
>
	{#snippet leading()}
		<IconButton
			href={backHref}
			aria-label={isSimilarContext ? '元の作品へ戻る' : 'ライブラリへ戻る'}
			title="戻る"
			onclick={onBackClick}
		>
			<Icon>arrow_back</Icon>
		</IconButton>
	{/snippet}
	{#snippet trailing()}
		{#if hasDetail}
			{#if !useBottomSheet}
				<IconButton
					type="button"
					class={isFavorite ? 'favorite-btn-active' : undefined}
					disabled={favoriteBusy}
					aria-pressed={isFavorite}
					aria-label={isFavorite ? 'お気に入りを解除' : 'お気に入りに追加'}
					title={isFavorite ? 'お気に入りを解除 (L)' : 'お気に入りに追加 (L)'}
					onclick={() => onToggleFavorite?.()}
				>
					<Icon>favorite</Icon>
				</IconButton>
			{/if}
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
					onclick={onOpenLightbox}
				>
					<Icon>fullscreen</Icon>
				</IconButton>
			{/if}
			<IconButton
				href={imageFileUrl(downloadImageId, 'original', true)}
				download={downloadFilename}
				aria-label="オリジナルをダウンロード"
				title="オリジナルをダウンロード"
			>
				<Icon>download</Icon>
			</IconButton>
			<IconButton
				type="button"
				aria-label="ゴミ箱に移動"
				title="ゴミ箱に移動"
				onclick={onRequestDelete}
			>
				<Icon>delete</Icon>
			</IconButton>
		{/if}
	{/snippet}
</AppBar>

<style>
	.app-bar-wide-actions {
		display: none;
	}

	:global(.favorite-btn-active) {
		--np-icon-button-icon-color: light-dark(#d92954, #ff859d);
		color: light-dark(#d92954, #ff859d);
	}

	:global(.favorite-btn-active .np-icon) {
		font-variation-settings: "FILL" 1;
	}

	@media (width >= 600px) {
		.app-bar-wide-actions {
			display: inline-flex;
			align-items: center;
			gap: 0.25rem;
		}
	}
</style>
