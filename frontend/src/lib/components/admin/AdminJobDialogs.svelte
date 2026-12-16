<script lang="ts">
	import { Button, Dialog } from 'noph-ui';
	import type {
		AdminFailedJobResponse,
		AdminJobTaskResponse,
	} from '#lib/api/generated/model/index.ts';
	import {
		formatJobDate,
		getFailedJobLabel,
		getTaskMeta,
	} from './task-meta.ts';

	interface Props {
		regenerateDialogOpen: boolean;
		regenerateTaskTarget: AdminJobTaskResponse | null;
		cancelDialogOpen: boolean;
		cancelTaskTarget: AdminJobTaskResponse | null;
		clearFailedDialogOpen: boolean;
		errorDetailDialogOpen: boolean;
		errorDetailJob: AdminFailedJobResponse | null;
		failedJobsCount: number;
		busyTaskAction: string | null;
		busyFailedAction: boolean;
		actingJobId: number | null;
		onConfirmRegenerateAll: () => void;
		onConfirmCancelWaiting: () => void;
		onConfirmClearAllFailed: () => void;
		onRetrySingle: (job: AdminFailedJobResponse) => void;
		onDeleteSingle: (job: AdminFailedJobResponse) => void;
	}

	let {
		regenerateDialogOpen = $bindable(false),
		regenerateTaskTarget,
		cancelDialogOpen = $bindable(false),
		cancelTaskTarget,
		clearFailedDialogOpen = $bindable(false),
		errorDetailDialogOpen = $bindable(false),
		errorDetailJob,
		failedJobsCount,
		busyTaskAction,
		busyFailedAction,
		actingJobId,
		onConfirmRegenerateAll,
		onConfirmCancelWaiting,
		onConfirmClearAllFailed,
		onRetrySingle,
		onDeleteSingle,
	}: Props = $props();

	let regenerateMeta = $derived(
		regenerateTaskTarget ? getTaskMeta(regenerateTaskTarget.id) : null,
	);
	let errorDetailLabel = $derived(
		errorDetailJob ? getFailedJobLabel(errorDetailJob) : null,
	);
</script>

<Dialog
	bind:open={regenerateDialogOpen}
	headline={regenerateMeta?.confirmAllHeadline ?? 'すべて再生成しますか？'}
	supportingText={regenerateMeta?.confirmAllDescription}
>
	{#snippet actions()}
		<Button
			variant="text"
			type="button"
			disabled={busyTaskAction !== null}
			onclick={() => {
				regenerateDialogOpen = false;
			}}
		>
			キャンセル
		</Button>
		<Button
			variant="filled"
			type="button"
			loading={regenerateTaskTarget !== null &&
				busyTaskAction === `${regenerateTaskTarget.id}:all`}
			onclick={onConfirmRegenerateAll}
		>
			{regenerateMeta?.confirmAllButtonLabel ?? 'すべて再生成'}
		</Button>
	{/snippet}
</Dialog>

<Dialog
	bind:open={cancelDialogOpen}
	headline="待機中のジョブをキャンセルしますか？"
	supportingText={cancelTaskTarget
		? `${getTaskMeta(cancelTaskTarget.id).title}の待機中ジョブ（${cancelTaskTarget.waiting_count} 件）をすべてキャンセルします。`
		: undefined}
>
	{#snippet actions()}
		<Button
			variant="text"
			type="button"
			disabled={busyTaskAction !== null}
			onclick={() => {
				cancelDialogOpen = false;
			}}
		>
			戻る
		</Button>
		<Button
			variant="filled"
			type="button"
			loading={cancelTaskTarget !== null &&
				busyTaskAction === `${cancelTaskTarget.id}:cancel`}
			onclick={onConfirmCancelWaiting}
		>
			キャンセルする
		</Button>
	{/snippet}
</Dialog>

<Dialog
	bind:open={clearFailedDialogOpen}
	headline="失敗したジョブをすべて削除しますか？"
	supportingText={`失敗一覧に表示されている ${failedJobsCount} 件のジョブ記録を削除します。この操作は取り消せません。`}
>
	{#snippet actions()}
		<Button
			variant="text"
			type="button"
			disabled={busyFailedAction}
			onclick={() => {
				clearFailedDialogOpen = false;
			}}
		>
			キャンセル
		</Button>
		<Button
			variant="filled"
			type="button"
			loading={busyFailedAction}
			onclick={onConfirmClearAllFailed}
		>
			削除する
		</Button>
	{/snippet}
</Dialog>

<Dialog
	bind:open={errorDetailDialogOpen}
	headline={errorDetailLabel ? errorDetailLabel.primary : 'エラー詳細'}
	supportingText={errorDetailJob
		? `${getTaskMeta(errorDetailJob.task_id).title}・${formatJobDate(errorDetailJob.failed_at)}`
		: undefined}
>
	{#if errorDetailJob}
		<div class="detail-body">
			<p class="detail-attempts">
				試行回数: {errorDetailJob.attempts} / {errorDetailJob.max_attempts}
			</p>
			<div class="detail-error-box">
				<p class="detail-error-text">
					{errorDetailJob.error || '不明なエラー'}
				</p>
			</div>
			{#if errorDetailJob.trace}
				<pre class="detail-trace">{errorDetailJob.trace}</pre>
			{/if}
		</div>
	{/if}

	{#snippet actions()}
		{#if errorDetailJob}
			<Button
				variant="text"
				type="button"
				disabled={actingJobId === errorDetailJob.id}
				onclick={() => errorDetailJob && onRetrySingle(errorDetailJob)}
			>
				再試行
			</Button>
			<Button
				variant="text"
				type="button"
				disabled={actingJobId === errorDetailJob.id}
				onclick={() => errorDetailJob && onDeleteSingle(errorDetailJob)}
			>
				削除
			</Button>
		{/if}
		<Button
			variant="filled"
			type="button"
			onclick={() => {
				errorDetailDialogOpen = false;
			}}
		>
			閉じる
		</Button>
	{/snippet}
</Dialog>

<style>
	.detail-body {
		display: flex;
		flex-direction: column;
		gap: 0.75rem;
		min-width: min(460px, 78vw);
		max-height: 55dvh;
		overflow-y: auto;
	}

	.detail-attempts {
		margin: 0;
		font-size: 0.8125rem;
		color: var(--np-color-on-surface-variant);
	}

	.detail-error-box {
		padding: 0.75rem 1rem;
		border-radius: var(--np-shape-corner-small);
		background-color: var(--np-color-error-container);
		color: var(--np-color-on-error-container);
	}

	.detail-error-text {
		margin: 0;
		font-size: 0.875rem;
		line-height: 1.43;
		word-break: break-word;
	}

	.detail-trace {
		margin: 0;
		padding: 0.75rem;
		border-radius: var(--np-shape-corner-small);
		background-color: var(--np-color-surface-container-highest);
		color: var(--np-color-on-surface);
		font-size: 0.75rem;
		line-height: 1.45;
		overflow-x: auto;
		white-space: pre-wrap;
		word-break: break-word;
	}
</style>
