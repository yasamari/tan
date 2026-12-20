<script lang="ts">
	import {
		Card,
		CircularProgress,
		MenuItem,
		SplitButton,
		Switch,
	} from 'noph-ui';
	import { Icon } from 'noph-ui/icons';
	import type {
		AdminJobTaskResponse,
		AdminTagIndexStatusResponse,
		AdminVectorIndexStatusResponse,
	} from '#lib/api/generated/model/index.ts';
	import {
		formatBundleBuiltDate,
		formatOptionalJobDate,
		getTaskMeta,
		getTaskStatusBadge,
	} from './task-meta.ts';

	interface Props {
		task: AdminJobTaskResponse;
		vectorIndex?: AdminVectorIndexStatusResponse;
		tagIndex?: AdminTagIndexStatusResponse;
		busyTaskAction: string | null;
		onRunMissing: (task: AdminJobTaskResponse) => void;
		onRequestRegenerate: (task: AdminJobTaskResponse) => void;
		onTogglePause: (task: AdminJobTaskResponse) => void;
		onRequestCancelWaiting: (task: AdminJobTaskResponse) => void;
	}

	let {
		task,
		vectorIndex,
		tagIndex,
		busyTaskAction,
		onRunMissing,
		onRequestRegenerate,
		onTogglePause,
		onRequestCancelWaiting,
	}: Props = $props();

	let meta = $derived(getTaskMeta(task.id));
	let badge = $derived(getTaskStatusBadge(task));
</script>

<Card variant="filled" type="text" class="task-card">
	<div class="task-header">
		<div class="task-title-row">
			<h3 class="task-title">{meta.title}</h3>

			<Switch
				selected={!task.paused}
				disabled={busyTaskAction !== null}
				aria-label={task.paused
					? `${meta.title}を再開`
					: `${meta.title}を一時停止`}
				onchange={() => onTogglePause(task)}
			/>
		</div>
	</div>

	<div class="task-details">
		<p class="task-meta-row">
			<span class="status-slot">
				{#if badge.tone === 'active'}
					<CircularProgress
						indeterminate
						track={false}
						class="status-spinner"
						aria-label="{meta.title}は処理中"
					/>
				{:else}
					<span class={['status-pill', `status-pill-${badge.tone}`]}>
						{badge.label}
					</span>
				{/if}
			</span>
			<span class={task.active_count > 0 ? 'metric-active' : undefined}>
				処理中 {task.active_count}
			</span>
			<span class="meta-separator" aria-hidden="true">·</span>
			<span class={task.waiting_count > 0 ? 'metric-waiting' : undefined}>
				待機中 {task.waiting_count}
			</span>
			<span class="meta-separator" aria-hidden="true">·</span>
			<span class={task.failed_count > 0 ? 'metric-error' : undefined}>
				失敗 {task.failed_count}
			</span>
		</p>

		{#if task.id === 'vector_index_maintenance' && vectorIndex}
			<div class="vector-index-summary">
				<div class="vector-index-status">
					<span class="vector-index-label">インデックス状態</span>
					<span
						class={[
							'vector-health-badge',
							!vectorIndex.ready && 'vector-health-error',
							vectorIndex.ready &&
								vectorIndex.needs_rebuild &&
								'vector-health-warn',
						]}
					>
						{#if !vectorIndex.ready}
							再構築が必要
						{:else if vectorIndex.needs_rebuild}
							最適化を推奨
						{:else}
							良好
						{/if}
					</span>
				</div>

				<div class="vector-index-meta">
					<span class="vector-meta-item">
						<span class="vector-meta-label">解析済み</span>
						<span class="vector-meta-value">
							{vectorIndex.current_row_count.toLocaleString('ja-JP')}件
						</span>
					</span>
					<span class="vector-meta-item">
						<span class="vector-meta-label">前回最適化</span>
						<span class="vector-meta-value">
							{vectorIndex.indexed_row_count.toLocaleString('ja-JP')}件
						</span>
					</span>
					<span class="vector-meta-item">
						<span class="vector-meta-label">最終</span>
						<span class="vector-meta-value">
							{formatOptionalJobDate(vectorIndex.last_rebuilt_at)}
						</span>
					</span>
				</div>
			</div>
		{/if}

		{#if task.id === 'tag_index_sync'}
			<div class="vector-index-summary">
				<div class="vector-index-status">
					<span class="vector-index-label">同期状態</span>
					<span
						class={[
							'vector-health-badge',
							!tagIndex && 'vector-health-warn',
						]}
					>
						{#if tagIndex}
							同期済み
						{:else}
							未同期
						{/if}
					</span>
				</div>

				{#if tagIndex}
					<div class="vector-index-meta">
						<span class="vector-meta-item">
							<span class="vector-meta-label">収録タグ</span>
							<span class="vector-meta-value">
								{tagIndex.tag_count.toLocaleString('ja-JP')}件
							</span>
						</span>
						<span class="vector-meta-item">
							<span class="vector-meta-label">データ日付</span>
							<span class="vector-meta-value">
								{formatBundleBuiltDate(tagIndex.built_date)}
							</span>
						</span>
						<span class="vector-meta-item">
							<span class="vector-meta-label">最終同期</span>
							<span class="vector-meta-value">
								{formatOptionalJobDate(tagIndex.synced_at)}
							</span>
						</span>
					</div>
				{/if}
			</div>
		{/if}

		<div class="task-actions">
			<SplitButton
				variant="tonal"
				size="s"
				label={meta.runMissingLabel}
				menuLabel={`${meta.title}のその他の操作`}
				disabled={busyTaskAction !== null}
				onclick={() => onRunMissing(task)}
			>
				{#snippet icon()}
					<Icon>play_arrow</Icon>
				{/snippet}
				{#snippet menu()}
					<MenuItem
						disabled={busyTaskAction !== null}
						onclick={() => onRequestRegenerate(task)}
					>
						{#snippet start()}
							<Icon>restart_alt</Icon>
						{/snippet}
						{meta.runAllLabel}
					</MenuItem>
					{#if task.waiting_count > 0}
						<MenuItem
							disabled={busyTaskAction !== null}
							onclick={() => onRequestCancelWaiting(task)}
						>
							{#snippet start()}
								<Icon>cancel</Icon>
							{/snippet}
							待機中をキャンセル
						</MenuItem>
					{/if}
				{/snippet}
			</SplitButton>
		</div>
	</div>
</Card>

<style>
	:global(.task-card) {
		display: flex;
		width: 100%;
		min-width: 0;
		--np-filled-card-container-color: var(--np-color-surface-container-low);
		--np-filled-card-container-shape: var(--np-shape-corner-large);
	}

	:global(.task-card .np-card-content) {
		gap: 0.375rem;
	}

	.task-header {
		display: flex;
		flex-direction: column;
	}

	.task-details {
		display: flex;
		flex-direction: column;
		gap: 0.75rem;
	}

	.task-title-row {
		display: flex;
		align-items: center;
		justify-content: space-between;
		flex-wrap: nowrap;
		gap: 0.75rem;
	}

	.task-title {
		flex: 1 1 auto;
		min-width: 0;
		margin: 0;
		font-size: 1rem;
		line-height: 1.5rem;
		font-weight: 600;
		color: var(--np-color-on-surface);
	}

	.task-title-row :global(.np-switch) {
		flex: none;
	}

	.task-meta-row {
		margin: 0;
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		justify-content: flex-start;
		gap: 0.25rem 0.375rem;
		font-size: 0.8125rem;
		line-height: 1.25rem;
		color: var(--np-color-on-surface-variant);
		font-variant-numeric: tabular-nums;
	}

	.status-slot {
		display: inline-flex;
		align-items: center;
		margin-inline-end: 0.25rem;
	}

	.status-pill {
		display: inline-flex;
		align-items: center;
		padding: 0.125rem 0.5rem;
		border-radius: var(--np-shape-corner-full);
		font-size: 0.75rem;
		line-height: 1rem;
		font-weight: 500;
		white-space: nowrap;
	}

	.status-pill-idle {
		background-color: var(--np-color-surface-container-high);
		color: var(--np-color-on-surface-variant);
	}

	.status-pill-active {
		background-color: var(--np-color-primary-container);
		color: var(--np-color-on-primary-container);
	}

	.status-pill-waiting {
		background-color: var(--np-color-secondary-container);
		color: var(--np-color-on-secondary-container);
	}

	.status-pill-paused {
		background-color: var(--np-color-surface-container-highest);
		color: var(--np-color-on-surface-variant);
	}

	.status-pill-error {
		background-color: var(--np-color-error-container);
		color: var(--np-color-on-error-container);
	}

	.task-meta-row :global(.status-spinner) {
		flex: none;
		--np-circular-progress-size: 1.25rem;
		--np-circular-progress-color: var(--np-color-primary);
	}

	.meta-separator {
		opacity: 0.6;
	}

	.metric-active {
		color: var(--np-color-primary);
		font-weight: 600;
	}

	.metric-waiting {
		color: var(--np-color-secondary);
		font-weight: 600;
	}

	.metric-error {
		color: var(--np-color-error);
		font-weight: 600;
	}

	.vector-index-summary {
		display: flex;
		flex-direction: column;
		gap: 0.375rem;
	}

	.vector-index-status {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 0.5rem;
	}

	.vector-index-label {
		font-size: 0.8125rem;
		line-height: 1.25rem;
		color: var(--np-color-on-surface-variant);
	}

	.vector-health-badge {
		display: inline-flex;
		align-items: center;
		padding: 0.125rem 0.5rem;
		border-radius: var(--np-shape-corner-full);
		font-size: 0.75rem;
		line-height: 1rem;
		font-weight: 500;
		background-color: var(--np-color-primary-container);
		color: var(--np-color-on-primary-container);
	}

	.vector-health-warn {
		background-color: var(--np-color-tertiary-container);
		color: var(--np-color-on-tertiary-container);
	}

	.vector-health-error {
		background-color: var(--np-color-error-container);
		color: var(--np-color-on-error-container);
	}

	.vector-index-meta {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 0.25rem 1.25rem;
		font-size: 0.8125rem;
		line-height: 1.25rem;
		font-variant-numeric: tabular-nums;
	}

	.vector-meta-item {
		display: inline-flex;
		align-items: baseline;
		gap: 0.375rem;
		white-space: nowrap;
	}

	.vector-meta-label {
		color: var(--np-color-on-surface-variant);
	}

	.vector-meta-value {
		font-weight: 600;
		color: var(--np-color-on-surface);
	}

	.task-actions {
		display: flex;
		align-items: center;
	}

	.task-actions :global(.np-split-button) {
		flex: none;
		width: 100%;
	}

	@media (width >= 600px) {
		.task-details {
			display: grid;
			grid-template-columns: minmax(0, 1fr) auto;
			align-items: center;
			column-gap: 0.75rem;
			row-gap: 0.75rem;
		}

		.task-meta-row {
			grid-column: 1;
			grid-row: 1;
		}

		.task-actions {
			grid-column: 2;
			grid-row: 1;
			justify-content: flex-end;
		}

		.task-actions :global(.np-split-button) {
			width: fit-content;
		}

		.vector-index-summary {
			grid-column: 1 / -1;
			grid-row: 2;
		}
	}

	@media (width < 600px) {
		.task-actions :global(.np-split-button) {
			display: flex;
		}

		.task-actions
			:global(.np-split-button > .np-button:not(.np-split-button-trigger)) {
			flex: 1 1 auto;
		}

		.task-actions :global(.np-split-button > .np-split-button-trigger) {
			flex: 0 0 2.5rem;
			width: 2.5rem;
		}
	}
</style>
