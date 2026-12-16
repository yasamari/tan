<script lang="ts">
	import { Button, Card, Divider, LinearProgress } from 'noph-ui';
	import { Icon } from 'noph-ui/icons';
	import type {
		AdminJobTaskResponse,
		AdminVectorIndexStatusResponse,
	} from '#lib/api/generated/model/index.ts';
	import {
		formatOptionalJobDate,
		getTaskMeta,
		getTaskStatusBadge,
	} from './task-meta.ts';

	interface Props {
		task: AdminJobTaskResponse;
		vectorIndex?: AdminVectorIndexStatusResponse;
		busyTaskAction: string | null;
		onRunMissing: (task: AdminJobTaskResponse) => void;
		onRequestRegenerate: (task: AdminJobTaskResponse) => void;
		onTogglePause: (task: AdminJobTaskResponse) => void;
		onRequestCancelWaiting: (task: AdminJobTaskResponse) => void;
	}

	let {
		task,
		vectorIndex,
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
		<div class="task-header-top">
			<span class="task-icon">
				<Icon>{meta.icon}</Icon>
			</span>

			<h3 class="task-title">{meta.title}</h3>

			<span class={['status-pill', `status-pill-${badge.tone}`]}>
				<span
					class={badge.tone === 'active' ? 'status-icon-spin' : 'status-icon'}
				>
					<Icon>{badge.icon}</Icon>
				</span>
				<span>{badge.label}</span>
			</span>
		</div>

		{#if meta.description}
			<p class="task-description">{meta.description}</p>
		{/if}
	</div>

	{#if task.active_count > 0}
		<div class="task-progress">
			<LinearProgress indeterminate wavy aria-label="{meta.title} 処理中" />
		</div>
	{/if}

	<div class="task-metrics-grid">
		<div class={['metric-tile', task.active_count > 0 && 'metric-tile-active']}>
			<div class="metric-label-row">
				<Icon>sync</Icon>
				<span>処理中</span>
			</div>
			<span class="metric-value">{task.active_count}</span>
		</div>

		<div
			class={['metric-tile', task.waiting_count > 0 && 'metric-tile-waiting']}
		>
			<div class="metric-label-row">
				<Icon>schedule</Icon>
				<span>待機中</span>
			</div>
			<span class="metric-value">{task.waiting_count}</span>
		</div>

		<div class={['metric-tile', task.failed_count > 0 && 'metric-tile-error']}>
			<div class="metric-label-row">
				<Icon>error_outline</Icon>
				<span>失敗</span>
			</div>
			<span class="metric-value">{task.failed_count}</span>
		</div>
	</div>

	{#if task.id === 'vector_index_maintenance' && vectorIndex}
		<div class="vector-index-summary">
			<div class="vector-index-summary-header">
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

			<div class="vector-index-meta-grid">
				<div class="vector-meta-item">
					<span class="vector-meta-label">解析済み画像数</span>
					<span class="vector-meta-value">
						{vectorIndex.current_row_count.toLocaleString('ja-JP')} 件
					</span>
				</div>
				<div class="vector-meta-item">
					<span class="vector-meta-label">前回最適化時の画像数</span>
					<span class="vector-meta-value">
						{vectorIndex.indexed_row_count.toLocaleString('ja-JP')} 件
					</span>
				</div>
				<div class="vector-meta-item">
					<span class="vector-meta-label">最終最適化</span>
					<span class="vector-meta-value">
						{formatOptionalJobDate(vectorIndex.last_rebuilt_at)}
					</span>
				</div>
			</div>
		</div>
	{/if}

	<Divider />

	<div class="task-actions">
		<div class="task-actions-primary">
			<Button
				variant="tonal"
				size="s"
				type="button"
				loading={busyTaskAction === `${task.id}:missing`}
				disabled={busyTaskAction !== null}
				onclick={() => onRunMissing(task)}
			>
				{#snippet start()}
					<Icon>play_arrow</Icon>
				{/snippet}
				{meta.runMissingLabel}
			</Button>

			<Button
				variant="outlined"
				size="s"
				type="button"
				disabled={busyTaskAction !== null}
				onclick={() => onRequestRegenerate(task)}
			>
				{#snippet start()}
					<Icon>restart_alt</Icon>
				{/snippet}
				{meta.runAllLabel}
			</Button>
		</div>

		<div class="task-actions-secondary">
			<Button
				variant="text"
				size="s"
				type="button"
				loading={busyTaskAction === `${task.id}:pause`}
				disabled={busyTaskAction !== null}
				onclick={() => onTogglePause(task)}
			>
				{#snippet start()}
					<Icon>{task.paused ? 'play_arrow' : 'pause'}</Icon>
				{/snippet}
				{task.paused ? '再開' : '一時停止'}
			</Button>

			{#if task.waiting_count > 0}
				<Button
					variant="text"
					size="s"
					type="button"
					disabled={busyTaskAction !== null}
					onclick={() => onRequestCancelWaiting(task)}
				>
					{#snippet start()}
						<Icon>cancel</Icon>
					{/snippet}
					待機中をキャンセル
				</Button>
			{/if}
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

	.task-header {
		display: flex;
		flex-direction: column;
		gap: 0.375rem;
	}

	.task-header-top {
		display: flex;
		align-items: flex-start;
		gap: 0.625rem;
	}

	.task-icon {
		flex: none;
		display: inline-flex;
		padding-top: 0.125rem;
		color: var(--np-color-on-surface-variant);
	}

	.task-title {
		flex: 1;
		min-width: 0;
		margin: 0;
		font-size: 1rem;
		line-height: 1.5rem;
		font-weight: 500;
		color: var(--np-color-on-surface);
	}

	.task-description {
		margin: 0;
		font-size: 0.8125rem;
		line-height: 1.38;
		color: var(--np-color-on-surface-variant);
	}

	.status-pill {
		flex: none;
		display: inline-flex;
		align-items: center;
		gap: 0.375rem;
		padding: 0.25rem 0.625rem;
		border-radius: var(--np-shape-corner-full);
		font-size: 0.75rem;
		line-height: 1rem;
		font-weight: 500;
		--np-icon-size: 1rem;
	}

	.status-icon,
	.status-icon-spin {
		display: inline-flex;
	}

	@media (prefers-reduced-motion: no-preference) {
		.status-icon-spin {
			animation: status-spin 2.4s linear infinite;
		}
	}

	@keyframes status-spin {
		from {
			transform: rotate(360deg);
		}
		to {
			transform: rotate(0deg);
		}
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

	.task-progress {
		margin-top: 0.25rem;
	}

	.task-metrics-grid {
		display: grid;
		grid-template-columns: repeat(3, minmax(0, 1fr));
		gap: 0.5rem;
		margin-top: 0.25rem;
		margin-bottom: 0.25rem;
	}

	.metric-tile {
		display: flex;
		flex-direction: column;
		gap: 0.25rem;
		padding: 0.625rem 0.75rem;
		border-radius: var(--np-shape-corner-medium);
		background-color: var(--np-color-surface-container);
		color: var(--np-color-on-surface-variant);
	}

	.metric-tile-active {
		background-color: var(--np-color-primary-container);
		color: var(--np-color-on-primary-container);
	}

	.metric-tile-waiting {
		background-color: var(--np-color-secondary-container);
		color: var(--np-color-on-secondary-container);
	}

	.metric-tile-error {
		background-color: var(--np-color-error-container);
		color: var(--np-color-on-error-container);
	}

	.metric-label-row {
		display: inline-flex;
		align-items: center;
		gap: 0.375rem;
		font-size: 0.75rem;
		line-height: 1rem;
		font-weight: 500;
		--np-icon-size: 1rem;
	}

	.metric-value {
		font-size: 1.375rem;
		line-height: 1.75rem;
		font-weight: 600;
		font-variant-numeric: tabular-nums;
		color: inherit;
	}

	.task-actions {
		margin-top: 0.25rem;
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		justify-content: space-between;
		gap: 0.5rem;
	}

	.task-actions-primary,
	.task-actions-secondary {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 0.5rem;
	}

	.vector-index-summary {
		display: flex;
		flex-direction: column;
		gap: 0.5rem;
		margin-bottom: 0.25rem;
		padding: 0.75rem;
		border-radius: var(--np-shape-corner-medium);
		background-color: var(--np-color-surface-container);
	}

	.vector-index-summary-header {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		justify-content: space-between;
		gap: 0.5rem;
	}

	.vector-index-label {
		font-size: 0.75rem;
		font-weight: 500;
		color: var(--np-color-on-surface-variant);
	}

	.vector-health-badge {
		display: inline-flex;
		align-items: center;
		padding: 0.125rem 0.5rem;
		border-radius: var(--np-shape-corner-full);
		font-size: 0.75rem;
		font-weight: 500;
		background-color: var(--np-color-surface-container-highest);
		color: var(--np-color-on-surface-variant);
	}

	.vector-health-warn {
		background-color: var(--np-color-tertiary-container);
		color: var(--np-color-on-tertiary-container);
	}

	.vector-health-error {
		background-color: var(--np-color-error-container);
		color: var(--np-color-on-error-container);
	}

	.vector-index-meta-grid {
		display: grid;
		grid-template-columns: repeat(auto-fit, minmax(150px, 1fr));
		gap: 0.5rem 0.75rem;
	}

	.vector-meta-item {
		display: flex;
		flex-direction: column;
		gap: 0.125rem;
	}

	.vector-meta-label {
		font-size: 0.75rem;
		color: var(--np-color-on-surface-variant);
	}

	.vector-meta-value {
		font-size: 0.8125rem;
		font-weight: 500;
		font-variant-numeric: tabular-nums;
		color: var(--np-color-on-surface);
	}

	@media (max-width: 520px) {
		.task-header-top {
			flex-wrap: wrap;
		}
	}
</style>
