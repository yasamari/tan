<script lang="ts">
	import {
		Button,
		Card,
		CircularProgress,
		Divider,
		IconButton,
		LinearProgress,
		List,
		ListItem,
	} from 'noph-ui';
	import { Icon } from 'noph-ui/icons';
	import { cancelImportRun } from '#lib/api/generated/endpoints.ts';
	import {
		type ImportProgressItem,
		type ProcessingTaskItem,
		uploadProgress,
	} from '#lib/events/upload-progress.svelte.ts';
	import { selectionMode } from '#lib/ui/selection-mode.svelte.ts';
	import { toast } from '#lib/ui/toast.svelte.ts';

	let cancellingRunIds = $state<Record<string, boolean>>({});

	async function handleCancelImport(runId: string) {
		if (cancellingRunIds[runId]) return;
		cancellingRunIds = { ...cancellingRunIds, [runId]: true };
		try {
			await cancelImportRun(runId);
			toast.show('取り込みを中断しました');
		} catch {
			toast.show('取り込みの中断に失敗しました');
		} finally {
			const next = { ...cancellingRunIds };
			delete next[runId];
			cancellingRunIds = next;
		}
	}

	let {
		withBottomBar = false,
		placement = 'bottom',
	}: {
		withBottomBar?: boolean;
		placement?: 'top' | 'bottom';
	} = $props();

	let headerTitle = $derived.by(() => {
		if (uploadProgress.activeCount > 0) {
			return `${uploadProgress.activeCount} 件を処理中`;
		}
		if (uploadProgress.failedCount > 0) {
			return `${uploadProgress.failedCount} 件でエラー`;
		}
		return `${uploadProgress.completedCount} 件の処理が完了`;
	});

	let headerSubtitle = $derived.by(() => {
		const active = uploadProgress.items.filter(
			(item) =>
				item.stage !== 'completed' &&
				item.stage !== 'rejected' &&
				item.stage !== 'failed',
		);
		const activeImports = uploadProgress.imports.filter(
			(imp) => imp.status === 'running',
		).length;
		if (active.length > 0 || activeImports > 0) {
			const tagging = active.filter(
				(item) =>
					item.stage === 'tagging_running' ||
					item.stage === 'validation_passed',
			).length;
			const validating = active.filter(
				(item) =>
					item.stage === 'validation_running' ||
					item.stage === 'variants_ready',
			).length;
			const variants = active.filter(
				(item) => item.stage === 'variants_running' || item.stage === 'queued',
			).length;
			const parts: string[] = [];
			if (activeImports > 0) parts.push(`URL 取り込み ${activeImports}`);
			if (variants > 0) parts.push(`サムネイル ${variants}`);
			if (validating > 0) parts.push(`自動仕分け ${validating}`);
			if (tagging > 0) parts.push(`タグ生成 ${tagging}`);
			return parts.join(' ・ ');
		}
		if (uploadProgress.rejectedCount > 0 && uploadProgress.failedCount === 0) {
			return `${uploadProgress.rejectedCount} 件を自動でゴミ箱へ移動`;
		}
		if (uploadProgress.failedCount > 0 && uploadProgress.completedCount > 0) {
			return `完了 ${uploadProgress.completedCount} ・ 失敗 ${uploadProgress.failedCount}`;
		}
		if (uploadProgress.failedCount > 0) {
			return '詳細を確認してください';
		}
		return 'すべての処理が完了しました';
	});

	function stageLabel(item: ProcessingTaskItem): string {
		switch (item.stage) {
			case 'queued':
				return '処理待ち...';
			case 'variants_running':
				return 'サムネイル生成中...';
			case 'variants_ready':
				return 'サムネイル完了 ・ 判定待ち';
			case 'validation_running':
				return '画像を判定中...';
			case 'validation_passed':
				return '判定完了 ・ タグ待ち';
			case 'tagging_running':
				return 'タグ・埋め込み生成中...';
			case 'completed':
				return item.tagCount !== undefined
					? `完了 ・ ${item.tagCount} タグ`
					: '完了';
			case 'rejected':
				return item.reason === 'validation_real'
					? '実写のためゴミ箱へ移動'
					: '対象外の画像のためゴミ箱へ移動';
			case 'failed':
				return item.error || '処理に失敗しました';
		}
	}

	function importLabel(imp: ImportProgressItem): string {
		if (imp.status === 'failed') {
			return imp.error || '取り込みに失敗しました';
		}
		const parts: string[] = [];
		if (imp.importedCount > 0) parts.push(`取得 ${imp.importedCount}`);
		if (imp.taggedCount > 0) parts.push(`解析完了 ${imp.taggedCount}`);
		if (imp.rejectedCount > 0) parts.push(`ゴミ箱 ${imp.rejectedCount}`);
		if (imp.skippedCount > 0) parts.push(`重複 ${imp.skippedCount}`);
		if (imp.abortedEarly) parts.push('重複で終了');
		if (imp.status === 'running') {
			return parts.length > 0
				? `取得中 ・ ${parts.join(' / ')}`
				: 'URL から取得中...';
		}
		return parts.length > 0
			? `完了 ・ ${parts.join(' / ')}`
			: '完了（新着なし）';
	}

	function hasFinishedItems(): boolean {
		return uploadProgress.completedCount > 0 || uploadProgress.failedCount > 0;
	}
</script>

{#if uploadProgress.visible}
	<aside
		class={[
			'progress-float',
			withBottomBar && 'with-bottom-bar',
			selectionMode.active && 'with-selection-bar',
			placement === 'top' && 'is-top',
			uploadProgress.expanded && 'is-expanded',
		]}
		aria-label="アップロード処理の進捗"
		aria-live="polite"
	>
		<Card variant="elevated" class="progress-card">
			<div class="progress-header">
				<button
					type="button"
					class="header-toggle"
					aria-expanded={uploadProgress.expanded}
					onclick={() => uploadProgress.toggleExpanded()}
				>
					{#if uploadProgress.activeCount === 0}
						<span class="header-leading" aria-hidden="true">
							{#if uploadProgress.failedCount > 0}
								<span class="icon-error"><Icon>error</Icon></span>
							{:else}
								<span class="icon-done"><Icon>check_circle</Icon></span>
							{/if}
						</span>
					{/if}

					<span class="header-text">
						<span class="header-title">{headerTitle}</span>
						<span class="header-subtitle">{headerSubtitle}</span>
					</span>
				</button>

				<div class="header-actions">
					<IconButton
						type="button"
						aria-label={uploadProgress.expanded
							? '進捗パネルを折りたたむ'
							: '進捗パネルを展開'}
						onclick={() => uploadProgress.toggleExpanded()}
					>
						<span class={['expand-icon', uploadProgress.expanded && 'rotated']}>
							<Icon>expand_less</Icon>
						</span>
					</IconButton>
					<IconButton
						type="button"
						aria-label="進捗パネルを閉じる"
						onclick={() => uploadProgress.dismissPanel()}
					>
						<Icon>close</Icon>
					</IconButton>
				</div>
			</div>

			{#if uploadProgress.activeCount > 0}
				<div class="overall-progress">
					<LinearProgress
						value={uploadProgress.overallProgress}
						max={1}
						wavy
						aria-label="全体の生成進捗"
					/>
				</div>
			{/if}

			<div
				class={['panel-expand', uploadProgress.expanded && 'is-open']}
				aria-hidden={!uploadProgress.expanded}
				inert={!uploadProgress.expanded}
			>
				<div class="panel-expand-inner">
					<Divider />
					<div class="task-list-scroll">
						<List>
							{#each uploadProgress.imports as imp, idx (imp.runId)}
								{#if idx > 0}
									<Divider />
								{/if}
								<ListItem type="text" supportingText={importLabel(imp)}>
									{#snippet start()}
										{#if imp.status === 'completed'}
											<span class="icon-done"><Icon>cloud_done</Icon></span>
										{:else if imp.status === 'failed'}
											<span class="icon-error"><Icon>error</Icon></span>
										{:else}
											<CircularProgress
												indeterminate
												aria-label={importLabel(imp)}
												class="item-spinner"
											/>
										{/if}
									{/snippet}

									<a
										href="/admin/imports"
										class="item-link"
										title={imp.targetUrl}
									>
										{imp.targetUrl}
									</a>

									{#snippet end()}
										{#if imp.status === 'running'}
											<IconButton
												type="button"
												title="取り込みを中断"
												aria-label="取り込みを中断"
												disabled={Boolean(cancellingRunIds[imp.runId])}
												onclick={() => void handleCancelImport(imp.runId)}
											>
												<Icon>stop_circle</Icon>
											</IconButton>
										{:else}
											<IconButton
												type="button"
												aria-label="閉じる"
												onclick={() => uploadProgress.removeImport(imp.runId)}
											>
												<Icon>close</Icon>
											</IconButton>
										{/if}
									{/snippet}
								</ListItem>
							{/each}

							{#each uploadProgress.items as item, idx (item.imageId)}
								{#if idx > 0 || uploadProgress.imports.length > 0}
									<Divider />
								{/if}
								<ListItem type="text" supportingText={stageLabel(item)}>
									{#snippet start()}
										{#if item.stage === 'completed'}
											<span class="icon-done"><Icon>check_circle</Icon></span>
										{:else if item.stage === 'rejected'}
											<span class="icon-warn"><Icon>delete_outline</Icon></span>
										{:else if item.stage === 'failed'}
											<span class="icon-error"><Icon>error</Icon></span>
										{:else}
											<CircularProgress
												indeterminate
												aria-label={stageLabel(item)}
												class="item-spinner"
											/>
										{/if}
									{/snippet}

									<a
										href={item.stage === 'rejected'
											? '/trash'
											: `/artworks/${item.imageId}`}
										class="item-link"
									>
										{item.filename}
									</a>

									{#snippet end()}
										{#if item.stage === 'completed' ||
											item.stage === 'rejected' ||
											item.stage === 'failed'}
											<IconButton
												type="button"
												aria-label={`${item.filename} を閉じる`}
												onclick={() => uploadProgress.removeItem(item.imageId)}
											>
												<Icon>close</Icon>
											</IconButton>
										{/if}
									{/snippet}
								</ListItem>
							{/each}
						</List>
					</div>

					{#if hasFinishedItems()}
						<Divider />
						<div class="panel-footer">
							<Button
								variant="text"
								size="xs"
								type="button"
								onclick={() => uploadProgress.clearFinished()}
							>
								クリア
							</Button>
						</div>
					{/if}
				</div>
			</div>
		</Card>
	</aside>
{/if}

<style>
	.progress-float {
		position: fixed;
		inset-inline-end: 1.25rem;
		inset-block-end: calc(1.25rem + env(safe-area-inset-bottom));
		width: min(23.5rem, calc(100vw - 2rem));
		z-index: 20;
		pointer-events: auto;
	}

	.progress-float.with-bottom-bar {
		inset-inline-end: 1rem;
		inset-block-end: calc(9.5rem + env(safe-area-inset-bottom));
	}

	:global(.progress-float .np-card-container.progress-card) {
		display: flex;
		width: 100%;
		--np-elevated-card-container-shape: var(--np-shape-corner-extra-large);
		border-radius: var(--np-shape-corner-extra-large);
		background-color: var(--np-color-surface-container-high);
		overflow: hidden;
		box-shadow: var(--np-elevation-level-3);
	}

	:global(.progress-float .np-card-container.progress-card > .np-card-content) {
		display: flex;
		flex-direction: column;
		margin: 0;
		gap: 0;
		width: 100%;
		min-width: 0;
		box-sizing: border-box;
	}

	.progress-header {
		display: flex;
		align-items: center;
		gap: 0.25rem;
		padding: 0.625rem 0.5rem 0.625rem 0.875rem;
	}

	.header-toggle {
		appearance: none;
		border: 0;
		background: transparent;
		color: inherit;
		font: inherit;
		text-align: left;
		flex: 1;
		min-width: 0;
		display: flex;
		align-items: center;
		gap: 0.75rem;
		padding: 0.25rem 0;
		cursor: pointer;
	}

	.header-toggle:focus-visible {
		outline: 2px solid var(--np-color-primary);
		outline-offset: 2px;
		border-radius: var(--np-shape-corner-small);
	}

	.header-leading {
		flex: none;
		display: inline-flex;
		align-items: center;
		justify-content: center;
		width: 2rem;
		height: 2rem;
		border-radius: var(--np-shape-corner-full);
		background-color: var(--np-color-surface-container-highest);
	}

	:global(.item-spinner) {
		--np-circular-progress-size: 1.5rem;
	}

	.header-text {
		min-width: 0;
		display: flex;
		flex-direction: column;
		gap: 0.125rem;
	}

	.header-title {
		font-size: 0.9375rem;
		font-weight: 600;
		color: var(--np-color-on-surface);
		white-space: nowrap;
		overflow: hidden;
		text-overflow: ellipsis;
	}

	.header-subtitle {
		font-size: 0.75rem;
		color: var(--np-color-on-surface-variant);
		white-space: nowrap;
		overflow: hidden;
		text-overflow: ellipsis;
	}

	.header-actions {
		flex: none;
		display: flex;
		align-items: center;
	}

	.overall-progress {
		padding: 0 1rem 0.75rem;
	}

	.task-list-scroll {
		max-height: 17rem;
		overflow-y: auto;
	}

	.item-link {
		display: block;
		overflow: hidden;
		text-overflow: ellipsis;
		white-space: nowrap;
		color: var(--np-color-on-surface);
		text-decoration: none;
		font-weight: 500;
	}

	.item-link:hover {
		color: var(--np-color-primary);
		text-decoration: underline;
	}

	.panel-footer {
		display: flex;
		justify-content: flex-end;
		padding: 0.375rem 0.75rem;
	}

	.icon-done {
		display: inline-flex;
		color: var(--np-color-primary);
	}

	.icon-warn {
		display: inline-flex;
		color: var(--np-color-tertiary, var(--np-color-on-surface-variant));
	}

	.icon-error {
		display: inline-flex;
		color: var(--np-color-error);
	}

	.expand-icon {
		display: inline-flex;
		transform: rotate(0deg);
	}

	.expand-icon.rotated {
		transform: rotate(180deg);
	}

	.panel-expand {
		display: grid;
		grid-template-rows: 0fr;
		opacity: 0;
	}

	.panel-expand.is-open {
		grid-template-rows: 1fr;
		opacity: 1;
	}

	.panel-expand-inner {
		overflow: hidden;
		min-height: 0;
		transform: translateY(-0.375rem) scale(0.985);
		transform-origin: top center;
	}

	.panel-expand.is-open .panel-expand-inner {
		transform: translateY(0) scale(1);
	}

	@media (prefers-reduced-motion: no-preference) {
		.progress-float {
			animation: progress-panel-enter var(--np-motion-expressive-fast-spatial)
				both;
			transition:
				inset-inline-end var(--np-motion-expressive-default-spatial),
				max-width var(--np-motion-expressive-default-spatial),
				width var(--np-motion-expressive-default-spatial);
		}

		:global(.progress-float .np-card-container.progress-card) {
			transition:
				border-radius var(--np-motion-expressive-fast-spatial),
				box-shadow var(--np-motion-expressive-default-effects);
		}

		.expand-icon {
			transition: transform var(--np-motion-expressive-fast-spatial);
		}

		.panel-expand {
			transition:
				grid-template-rows var(--np-motion-expressive-default-spatial),
				opacity var(--np-motion-expressive-default-effects);
		}

		.panel-expand-inner {
			transition: transform var(--np-motion-expressive-default-spatial);
		}
	}

	@keyframes progress-panel-enter {
		from {
			opacity: 0;
			transform: translateY(0.75rem) scale(0.94);
		}
		to {
			opacity: 1;
			transform: translateY(0) scale(1);
		}
	}

	@keyframes progress-panel-enter-top {
		from {
			opacity: 0;
			transform: translateY(-0.5rem) scale(0.95);
		}
		to {
			opacity: 1;
			transform: translateY(0) scale(1);
		}
	}

	.progress-float.is-top {
		inset-inline-start: 1rem;
		inset-inline-end: 1rem;
		inset-block-start: calc(4.5rem + env(safe-area-inset-top));
		inset-block-end: auto;
		width: auto;
		max-width: calc(100vw - 2rem);
		transform-origin: top center;
	}

	.progress-float.is-top:not(.is-expanded) {
		width: fit-content;
		min-width: min(14rem, calc(100vw - 2rem));
		inset-inline-end: auto;
	}

	@media (prefers-reduced-motion: no-preference) {
		.progress-float.is-top {
			animation: progress-panel-enter-top
				var(--np-motion-expressive-fast-spatial) both;
		}
	}

	.progress-float.is-top :global(.np-card-container.progress-card) {
		--np-elevated-card-container-shape: var(--np-shape-corner-large);
		border-radius: var(--np-shape-corner-large);
	}

	.progress-float.is-top:not(.is-expanded)
		:global(.np-card-container.progress-card) {
		min-height: 3rem;
	}

	.progress-float.is-top:not(.is-expanded)
		:global(.np-card-container.progress-card > .np-card-content) {
		min-height: 3rem;
		display: flex;
		flex-direction: column;
		justify-content: center;
		position: relative;
	}

	.progress-float.is-top:not(.is-expanded) .progress-header {
		gap: 0;
		padding: 0 0.25rem 0 0.875rem;
	}

	.progress-float.is-top:not(.is-expanded) .header-toggle {
		gap: 0.5rem;
		padding: 0.25rem 0;
	}

	.progress-float.is-top:not(.is-expanded) .header-leading {
		width: 1.25rem;
		height: 1.25rem;
		background-color: transparent;
	}

	.progress-float.is-top:not(.is-expanded) .header-title {
		font-size: 0.875rem;
	}

	.progress-float.is-top:not(.is-expanded) .header-subtitle {
		display: none;
	}

	.progress-float.is-top:not(.is-expanded) .overall-progress {
		position: absolute;
		inset-inline: 0.75rem;
		inset-block-end: 0.25rem;
		padding: 0;
	}

	@media (max-width: 599px) {
		.progress-float:not(.is-top) {
			inset-inline-start: 1rem;
			inset-inline-end: 1rem;
			inset-block-end: calc(1rem + env(safe-area-inset-bottom));
			width: auto;
			max-width: calc(100vw - 6rem);
		}

		.progress-float:not(.is-top).with-bottom-bar {
			inset-inline-start: 1rem;
			inset-inline-end: 1rem;
			inset-block-end: calc(5rem + env(safe-area-inset-bottom));
		}

		.progress-float:not(.is-top).with-selection-bar {
			inset-block-end: calc(5.25rem + env(safe-area-inset-bottom));
		}

		.progress-float:not(.is-top).with-bottom-bar.with-selection-bar {
			inset-block-end: calc(9.25rem + env(safe-area-inset-bottom));
		}

		.progress-float:not(.is-top).is-expanded {
			max-width: calc(100vw - 2rem);
		}

		.progress-float:not(.is-top) :global(.np-card-container.progress-card) {
			--np-elevated-card-container-shape: var(--np-shape-corner-large);
			border-radius: var(--np-shape-corner-large);
		}

		.progress-float:not(.is-top):not(.is-expanded)
			:global(.np-card-container.progress-card) {
			min-height: 3.5rem;
		}

		.progress-float:not(.is-top):not(.is-expanded)
			:global(.np-card-container.progress-card > .np-card-content) {
			min-height: 3.5rem;
			display: flex;
			flex-direction: column;
			justify-content: center;
			position: relative;
		}

		.progress-float:not(.is-top):not(.is-expanded) .progress-header {
			gap: 0;
			padding: 0 0.25rem 0 0.875rem;
		}

		.progress-float:not(.is-top):not(.is-expanded) .header-toggle {
			gap: 0.5rem;
			padding: 0.25rem 0;
		}

		.progress-float:not(.is-top):not(.is-expanded) .header-leading {
			width: 1.25rem;
			height: 1.25rem;
			background-color: transparent;
		}

		.progress-float:not(.is-top):not(.is-expanded) .header-title {
			font-size: 0.875rem;
		}

		.progress-float:not(.is-top):not(.is-expanded) .header-subtitle {
			display: none;
		}

		.progress-float:not(.is-top):not(.is-expanded) .overall-progress {
			position: absolute;
			inset-inline: 0.75rem;
			inset-block-end: 0.25rem;
			padding: 0;
		}
	}
</style>
