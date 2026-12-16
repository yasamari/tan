import type { AdminJobTaskResponse } from '#lib/api/generated/model/index.ts';

export interface TaskMeta {
	title: string;
	description: string;
	icon: string;
}

const taskMetadata: Record<string, TaskMeta> = {
	image_variants: {
		title: 'サムネイル・プレビュー生成',
		description:
			'アップロード済み画像から一覧用サムネイルと詳細プレビュー画像を生成します。',
		icon: 'auto_fix_high',
	},
};

export function getTaskMeta(taskId: string): TaskMeta {
	return (
		taskMetadata[taskId] ?? {
			title: taskId,
			description: '',
			icon: 'work_history',
		}
	);
}

export interface TaskStatusBadge {
	label: string;
	icon: string;
	tone: 'paused' | 'active' | 'waiting' | 'error' | 'idle';
}

export function getTaskStatusBadge(
	task: AdminJobTaskResponse,
): TaskStatusBadge {
	if (task.paused) {
		return { label: '一時停止中', icon: 'pause_circle', tone: 'paused' };
	}
	if (task.active_count > 0) {
		return { label: '処理中', icon: 'sync', tone: 'active' };
	}
	if (task.waiting_count > 0) {
		return { label: '待機中', icon: 'schedule', tone: 'waiting' };
	}
	if (task.failed_count > 0) {
		return { label: 'エラーあり', icon: 'error', tone: 'error' };
	}
	return { label: 'アイドル', icon: 'check_circle', tone: 'idle' };
}

export function formatJobDate(iso: string): string {
	try {
		return new Intl.DateTimeFormat('ja-JP', {
			dateStyle: 'short',
			timeStyle: 'short',
		}).format(new Date(iso));
	} catch {
		return iso;
	}
}
