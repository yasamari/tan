<script lang="ts">
	import {
		Button,
		CircularProgress,
		Dialog,
		Divider,
		IconButton,
		LinearProgress,
		List,
		ListItem,
	} from 'noph-ui';
	import { Icon } from 'noph-ui/icons';
	import { ApiError } from '#lib/api/custom-fetch.ts';
	import { uploadImage } from '#lib/api/generated/endpoints.ts';
	import type { ImageResponse } from '#lib/api/generated/model/index.ts';
	import { auth } from '#lib/auth/auth.svelte.ts';
	import { uploadProgress } from '#lib/events/upload-progress.svelte.ts';
	import { libraryEvents } from '#lib/library/events.svelte.ts';
	import { toast } from '#lib/ui/toast.svelte.ts';
	import { goto } from '$app/navigation';

	type QueueStatus = 'pending' | 'uploading' | 'done' | 'error';

	interface UploadQueueItem {
		id: string;
		file: File;
		status: QueueStatus;
		errorMessage?: string;
		result?: ImageResponse;
	}

	const ACCEPT_TYPES =
		'image/png,image/jpeg,image/webp,image/gif,image/avif,image/bmp';
	const TOUCH_MEDIA_QUERY = '(hover: none) and (pointer: coarse)';

	let { open = $bindable(false) }: { open?: boolean } = $props();

	let queue = $state<UploadQueueItem[]>([]);
	let uploading = $state(false);
	let dragActive = $state(false);
	let isTouchDevice = $state(
		typeof window !== 'undefined'
			? window.matchMedia(TOUCH_MEDIA_QUERY).matches
			: false,
	);
	let fileInput = $state<HTMLInputElement | undefined>(undefined);
	let nextSeq = 0;

	$effect(() => {
		if (typeof window === 'undefined') return;
		const touchMq = window.matchMedia(TOUCH_MEDIA_QUERY);
		isTouchDevice = touchMq.matches;

		const handleTouchChange = (event: MediaQueryListEvent) => {
			isTouchDevice = event.matches;
			if (event.matches) {
				dragActive = false;
			}
		};

		touchMq.addEventListener('change', handleTouchChange);
		return () => {
			touchMq.removeEventListener('change', handleTouchChange);
		};
	});

	let actionableCount = $derived(
		queue.filter((item) => item.status === 'pending' || item.status === 'error')
			.length,
	);
	let completedCount = $derived(
		queue.filter((item) => item.status === 'done').length,
	);

	function addFiles(files: FileList | File[] | null | undefined) {
		if (!files || uploading) return;
		const incoming = Array.from(files);
		if (incoming.length === 0) return;

		const additions: UploadQueueItem[] = incoming.map((file) => ({
			id: `upload-${++nextSeq}`,
			file,
			status: 'pending',
		}));
		queue = [...queue, ...additions];
	}

	function handleFileChange(event: Event) {
		const target = event.currentTarget as HTMLInputElement;
		addFiles(target.files);
		target.value = '';
	}

	function handleDrop(event: DragEvent) {
		event.preventDefault();
		dragActive = false;
		if (uploading) return;
		addFiles(event.dataTransfer?.files);
	}

	function handleDragOver(event: DragEvent) {
		event.preventDefault();
		if (!uploading) {
			dragActive = true;
		}
	}

	function handleDragLeave(event: DragEvent) {
		const related = event.relatedTarget as Node | null;
		const current = event.currentTarget as HTMLElement;
		if (!related || !current.contains(related)) {
			dragActive = false;
		}
	}

	function removeItem(id: string) {
		if (uploading) return;
		queue = queue.filter((item) => item.id !== id);
	}

	function clearAll() {
		if (uploading) return;
		queue = [];
	}

	function closeDialog() {
		if (uploading) return;
		open = false;
		if (queue.length > 0 && actionableCount === 0) {
			queue = [];
		}
	}

	function formatBytes(bytes: number): string {
		if (bytes < 1024) return `${bytes} B`;
		if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
		return `${(bytes / (1024 * 1024)).toFixed(2)} MB`;
	}

	function itemSupportingText(item: UploadQueueItem): string {
		const sizeText = formatBytes(item.file.size);
		if (item.status === 'error' && item.errorMessage) {
			return `${sizeText} ・ ${item.errorMessage}`;
		}
		if (item.status === 'done' && item.result) {
			const dims =
				item.result.width && item.result.height
					? `${item.result.width}×${item.result.height} ・ `
					: '';
			return `${dims}${sizeText} ・ 保存完了`;
		}
		if (item.status === 'uploading') {
			return `${sizeText} ・ アップロード中...`;
		}
		return sizeText;
	}

	async function startUpload() {
		if (uploading || actionableCount === 0) return;
		uploading = true;

		let uploadedNow = 0;
		let authFailed = false;

		for (const item of queue) {
			if (item.status !== 'pending' && item.status !== 'error') continue;

			item.status = 'uploading';
			item.errorMessage = undefined;

			try {
				const res = await uploadImage({ file: item.file });
				item.status = 'done';
				item.result = res;
				uploadedNow += 1;
				uploadProgress.trackUpload(res.id, item.file.name);
			} catch (err: unknown) {
				if (err instanceof ApiError && err.status === 401) {
					authFailed = true;
					break;
				}
				item.status = 'error';
				if (err instanceof ApiError) {
					if (err.status === 413) {
						item.errorMessage = 'ファイルサイズが上限を超えています';
					} else if (err.status === 415) {
						item.errorMessage = '対応していない画像形式です';
					} else {
						item.errorMessage = err.detail;
					}
				} else {
					item.errorMessage = 'アップロードに失敗しました';
				}
			}
		}

		uploading = false;

		if (authFailed) {
			open = false;
			queue = [];
			auth.clearSession();
			await goto('/login', { replaceState: true });
			return;
		}

		if (actionableCount === 0 && uploadedNow > 0) {
			libraryEvents.notifyChanged();
			toast.show(`${uploadedNow} 件の画像をアップロードしました`);
			queue = [];
			open = false;
		} else if (uploadedNow > 0) {
			libraryEvents.notifyChanged();
			toast.show(
				`${uploadedNow} 件アップロードしました（一部エラーがあります）`,
			);
		}
	}
</script>

<Dialog
	bind:open
	headline="画像をアップロード"
	supportingText="PNG・JPEG・WebP・GIF・AVIF・BMP 形式の画像を保存します。"
	closedby={uploading ? 'none' : 'any'}
	class="upload-dialog"
>
	<div class="upload-body">
		<input
			bind:this={fileInput}
			type="file"
			accept={ACCEPT_TYPES}
			multiple
			hidden
			onchange={handleFileChange}
		>

		{#if isTouchDevice}
			<div class="touch-picker">
				<Button
					variant="tonal"
					size="m"
					type="button"
					class="touch-select-btn"
					disabled={uploading}
					onclick={() => fileInput?.click()}
				>
					{#snippet start()}
						<Icon>add_photo_alternate</Icon>
					{/snippet}
					画像を選択
				</Button>
				<span class="dropzone-hint"
					>複数ファイルの同時選択に対応しています</span
				>
			</div>
		{:else}
			<button
				type="button"
				class={['dropzone', dragActive && 'dropzone-active']}
				disabled={uploading}
				onclick={() => fileInput?.click()}
				ondragover={handleDragOver}
				ondragleave={handleDragLeave}
				ondrop={handleDrop}
			>
				<span class="dropzone-icon" aria-hidden="true">
					<Icon>cloud_upload</Icon>
				</span>
				<span class="dropzone-title">
					クリックして画像を選択、またはここにドロップ
				</span>
				<span class="dropzone-hint"
					>複数ファイルの同時選択に対応しています</span
				>
			</button>
		{/if}

		{#if uploading && queue.length > 0}
			<LinearProgress
				value={completedCount}
				max={queue.length}
				wavy
				aria-label="アップロード進捗"
			/>
		{/if}

		{#if queue.length > 0}
			<div class="queue-header">
				<span class="queue-count">{queue.length} 件選択中</span>
				{#if !uploading}
					<Button variant="text" size="xs" type="button" onclick={clearAll}>
						すべてクリア
					</Button>
				{/if}
			</div>

			<div class="queue-list-scroll">
				<List>
					{#each queue as item, idx (item.id)}
						{#if idx > 0}
							<Divider />
						{/if}
						<ListItem type="text" supportingText={itemSupportingText(item)}>
							{#snippet start()}
								{#if item.status === 'uploading'}
									<CircularProgress indeterminate aria-label="アップロード中" />
								{:else if item.status === 'done'}
									<span class="status-done"><Icon>check_circle</Icon></span>
								{:else if item.status === 'error'}
									<span class="status-error"><Icon>error</Icon></span>
								{:else}
									<Icon>image</Icon>
								{/if}
							{/snippet}

							<span class="file-name">{item.file.name}</span>

							{#snippet end()}
								{#if !uploading && item.status !== 'uploading'}
									<IconButton
										type="button"
										aria-label={`${item.file.name} を削除`}
										onclick={() => removeItem(item.id)}
									>
										<Icon>close</Icon>
									</IconButton>
								{/if}
							{/snippet}
						</ListItem>
					{/each}
				</List>
			</div>
		{/if}
	</div>

	{#snippet actions()}
		<Button
			variant="text"
			type="button"
			disabled={uploading}
			onclick={closeDialog}
		>
			閉じる
		</Button>
		<Button
			variant="filled"
			type="button"
			loading={uploading}
			loadingAriaLabel="アップロード中"
			disabled={uploading || actionableCount === 0}
			onclick={startUpload}
		>
			{#snippet start()}
				<Icon>upload</Icon>
			{/snippet}
			アップロード{actionableCount > 0 ? ` (${actionableCount})` : ''}
		</Button>
	{/snippet}
</Dialog>

<style>
	:global(.upload-dialog .np-dialog) {
		width: min(32rem, calc(100vw - 2rem));
	}

	.upload-body {
		display: flex;
		flex-direction: column;
		gap: 1rem;
		padding-top: 0.25rem;
	}

	.touch-picker {
		display: flex;
		flex-direction: column;
		align-items: center;
		gap: 0.5rem;
	}

	:global(.touch-select-btn) {
		width: 100%;
	}

	.dropzone {
		appearance: none;
		width: 100%;
		padding: 1.75rem 1.25rem;
		border: 1px dashed var(--np-color-outline-variant);
		border-radius: var(--np-shape-corner-large);
		background-color: var(--np-color-surface-container-low);
		color: var(--np-color-on-surface);
		display: flex;
		flex-direction: column;
		align-items: center;
		gap: 0.375rem;
		text-align: center;
		font: inherit;
		cursor: pointer;
		transition:
			background-color var(--np-motion-expressive-fast-effects),
			border-color var(--np-motion-expressive-fast-effects);
	}

	.dropzone:hover:not(:disabled),
	.dropzone:focus-visible {
		background-color: var(--np-color-surface-container);
		border-color: var(--np-color-primary);
		outline: none;
	}

	.dropzone-active {
		background-color: color-mix(
			in srgb,
			var(--np-color-primary-container) 35%,
			var(--np-color-surface)
		);
		border-color: var(--np-color-primary);
		border-style: solid;
	}

	.dropzone:disabled {
		opacity: 0.6;
		cursor: default;
	}

	.dropzone-icon {
		display: inline-flex;
		align-items: center;
		justify-content: center;
		width: 2.75rem;
		height: 2.75rem;
		border-radius: var(--np-shape-corner-full);
		background-color: var(--np-color-secondary-container);
		color: var(--np-color-on-secondary-container);
		margin-bottom: 0.25rem;
	}

	.dropzone-title {
		font-size: 0.9375rem;
		font-weight: 500;
	}

	.dropzone-hint {
		font-size: 0.8125rem;
		color: var(--np-color-on-surface-variant);
	}

	.queue-header {
		display: flex;
		align-items: center;
		justify-content: space-between;
	}

	.queue-count {
		font-size: 0.8125rem;
		font-weight: 500;
		color: var(--np-color-on-surface-variant);
	}

	.queue-list-scroll {
		max-height: 15rem;
		overflow-y: auto;
	}

	.file-name {
		display: block;
		overflow: hidden;
		text-overflow: ellipsis;
		white-space: nowrap;
	}

	.status-done {
		display: inline-flex;
		color: var(--np-color-primary);
	}

	.status-error {
		display: inline-flex;
		color: var(--np-color-error);
	}
</style>
