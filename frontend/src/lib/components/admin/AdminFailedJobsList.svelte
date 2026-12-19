<script lang="ts">
	import { Button, Divider, IconButton, List, ListItem } from 'noph-ui';
	import { Icon } from 'noph-ui/icons';
	import type { AdminFailedJobResponse } from '#lib/api/generated/model/index.ts';
	import { formatJobDate, getFailedJobLabel } from './task-meta.ts';

	interface Props {
		failedJobs: AdminFailedJobResponse[];
		busyFailedAction: boolean;
		actingJobId: number | null;
		onRetryAll: () => void;
		onRequestClearAll: () => void;
		onSelectErrorDetail: (job: AdminFailedJobResponse) => void;
		onRetrySingle: (job: AdminFailedJobResponse) => void;
		onDeleteSingle: (job: AdminFailedJobResponse) => void;
	}

	let {
		failedJobs,
		busyFailedAction,
		actingJobId,
		onRetryAll,
		onRequestClearAll,
		onSelectErrorDetail,
		onRetrySingle,
		onDeleteSingle,
	}: Props = $props();
</script>

<section aria-labelledby="failed-jobs-heading" class="jobs-section">
	<div class="failed-header">
		<h2 id="failed-jobs-heading" class="section-subheader">
			失敗したジョブ
			{#if failedJobs.length > 0}
				({failedJobs.length})
			{/if}
		</h2>

		{#if failedJobs.length > 0}
			<div class="failed-bulk-actions">
				<Button
					variant="tonal"
					size="xs"
					type="button"
					loading={busyFailedAction}
					disabled={actingJobId !== null}
					onclick={onRetryAll}
				>
					すべて再試行
				</Button>
				<Button
					variant="text"
					size="xs"
					type="button"
					disabled={busyFailedAction || actingJobId !== null}
					onclick={onRequestClearAll}
				>
					すべて削除
				</Button>
			</div>
		{/if}
	</div>

	{#if failedJobs.length === 0}
		<div class="failed-empty-bar">
			<span class="empty-icon">
				<Icon>check</Icon>
			</span>
			<span>失敗したジョブはありません</span>
		</div>
	{:else}
		<div class="failed-list-surface">
			<List>
				{#each failedJobs as job, idx (job.id)}
					{@const label = getFailedJobLabel(job)}
					{#if idx > 0}
						<Divider />
					{/if}
					<ListItem type="text">
						{#snippet start()}
							<span class="tone-error">
								<Icon>error</Icon>
							</span>
						{/snippet}

						<div class="failed-title-row">
							<span class="failed-target">{label.primary}</span>
							{#if label.secondary}
								<span class="failed-task-name">{label.secondary}</span>
							{/if}
						</div>

						{#snippet supportingText()}
							<p class="failed-error-msg">{job.error || '不明なエラー'}</p>
							<span class="failed-meta">
								{formatJobDate(job.failed_at)}（試行 {job.attempts} /
								{job.max_attempts}）
							</span>
						{/snippet}

						{#snippet end()}
							<div class="failed-row-actions">
								<IconButton
									type="button"
									size="s"
									aria-label="エラー詳細を表示"
									onclick={() => onSelectErrorDetail(job)}
								>
									<Icon>info</Icon>
								</IconButton>

								<IconButton
									type="button"
									size="s"
									aria-label="再試行"
									disabled={actingJobId === job.id || busyFailedAction}
									onclick={() => onRetrySingle(job)}
								>
									<Icon>replay</Icon>
								</IconButton>

								<IconButton
									type="button"
									size="s"
									aria-label="削除"
									disabled={actingJobId === job.id || busyFailedAction}
									onclick={() => onDeleteSingle(job)}
								>
									<Icon>delete</Icon>
								</IconButton>
							</div>
						{/snippet}
					</ListItem>
				{/each}
			</List>
		</div>
	{/if}
</section>

<style>
	.jobs-section {
		display: flex;
		flex-direction: column;
		gap: 0.5rem;
	}

	.section-subheader {
		margin: 0;
		padding: 0.25rem 0.25rem 0;
		font-size: 0.875rem;
		line-height: 1.25rem;
		font-weight: 500;
		letter-spacing: 0.006rem;
		color: var(--np-color-primary);
	}

	.failed-header {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		justify-content: space-between;
		gap: 0.5rem;
	}

	.failed-bulk-actions {
		display: flex;
		align-items: center;
		gap: 0.25rem;
	}

	.failed-empty-bar {
		display: flex;
		align-items: center;
		gap: 0.625rem;
		padding: 0.875rem 1rem;
		border-radius: var(--np-shape-corner-large);
		background-color: var(--np-color-surface-container-low);
		color: var(--np-color-on-surface-variant);
		font-size: 0.875rem;
	}

	.empty-icon {
		display: inline-flex;
		color: var(--np-color-primary);
		--np-icon-size: 1.25rem;
		--np-icon-weight: 500;
	}

	.failed-list-surface {
		border-radius: var(--np-shape-corner-large);
		background-color: var(--np-color-surface-container-low);
		overflow: hidden;
	}

	.tone-error {
		display: inline-flex;
		color: var(--np-color-error);
	}

	.failed-title-row {
		display: flex;
		align-items: baseline;
		flex-wrap: wrap;
		gap: 0.5rem;
	}

	.failed-target {
		font-weight: 500;
		word-break: break-word;
	}

	.failed-task-name {
		font-size: 0.75rem;
		color: var(--np-color-on-surface-variant);
	}

	.failed-error-msg {
		margin: 0;
		font-size: 0.8125rem;
		color: var(--np-color-error);
		word-break: break-word;
	}

	.failed-meta {
		font-size: 0.75rem;
		color: var(--np-color-on-surface-variant);
	}

	.failed-row-actions {
		display: flex;
		align-items: center;
		gap: 0.125rem;
	}
</style>
