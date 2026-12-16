import type {
	AdminFailedJobResponse,
	AdminJobTaskResponse,
} from '#lib/api/generated/model/index.ts';

export interface TaskMeta {
	title: string;
	description: string;
	icon: string;
	runMissingLabel: string;
	runAllLabel: string;
	confirmAllHeadline: string;
	confirmAllDescription: string;
	confirmAllButtonLabel: string;
	queuedMissingToast: string;
	alreadyQueuedMissingToast: string;
	queuedAllToast: string;
	alreadyQueuedAllToast: string;
}

const taskMetadata: Record<string, TaskMeta> = {
	image_variants: {
		title: 'サムネイル・プレビュー生成',
		description:
			'アップロードされた画像から一覧用のサムネイルと表示用画像を生成します。',
		icon: 'auto_fix_high',
		runMissingLabel: '未生成を実行',
		runAllLabel: 'すべて再生成',
		confirmAllHeadline: 'すべての画像を再生成しますか？',
		confirmAllDescription:
			'ライブラリ内のすべての画像に対して、サムネイルと表示用画像の再生成をバックグラウンドで開始します。',
		confirmAllButtonLabel: 'すべて再生成',
		queuedMissingToast: '未生成の登録処理を開始しました',
		alreadyQueuedMissingToast: '未生成の登録処理はすでに実行中または待機中です',
		queuedAllToast: 'すべて再生成の登録処理を開始しました',
		alreadyQueuedAllToast:
			'すべて再生成の登録処理はすでに実行中または待機中です',
	},
	image_tagging: {
		title: '自動タグ付け・類似画像解析',
		description:
			'画像からタグを自動で付与し、類似検索用の解析データを生成します。',
		icon: 'sell',
		runMissingLabel: '未解析を実行',
		runAllLabel: 'すべて再解析',
		confirmAllHeadline: 'すべての画像を再解析しますか？',
		confirmAllDescription:
			'すべての画像に対してタグと類似検索用の解析データを再生成します。手動で追加・削除したタグは上書きされません。',
		confirmAllButtonLabel: 'すべて再解析',
		queuedMissingToast: '未解析の登録処理を開始しました',
		alreadyQueuedMissingToast: '未解析の登録処理はすでに実行中または待機中です',
		queuedAllToast: 'すべて再解析の登録処理を開始しました',
		alreadyQueuedAllToast:
			'すべて再解析の登録処理はすでに実行中または待機中です',
	},
	vector_index_maintenance: {
		title: '類似検索インデックス最適化',
		description:
			'登録されている画像数の変化に合わせて、類似検索用インデックスを自動で最適化します。',
		icon: 'hub',
		runMissingLabel: '必要時のみ最適化',
		runAllLabel: '強制再構築',
		confirmAllHeadline: '類似検索インデックスを再構築しますか？',
		confirmAllDescription:
			'現在の画像数に合わせて類似検索用インデックスをバックグラウンドで再構築します。検索機能はそのまま利用できます。',
		confirmAllButtonLabel: '再構築する',
		queuedMissingToast: '最適化チェックを登録しました',
		alreadyQueuedMissingToast: '最適化チェックはすでに登録済みです',
		queuedAllToast: 'インデックス再構築を登録しました',
		alreadyQueuedAllToast: 'インデックス再構築はすでに登録済みです',
	},
};

export function getTaskMeta(taskId: string): TaskMeta {
	return (
		taskMetadata[taskId] ?? {
			title: taskId,
			description: '',
			icon: 'work_history',
			runMissingLabel: '未処理を実行',
			runAllLabel: 'すべて再実行',
			confirmAllHeadline: 'すべて再実行しますか？',
			confirmAllDescription:
				'対象データの再処理をバックグラウンドで開始します。',
			confirmAllButtonLabel: 'すべて再実行',
			queuedMissingToast: '登録処理を開始しました',
			alreadyQueuedMissingToast: '登録処理はすでに実行中または待機中です',
			queuedAllToast: '再実行の登録処理を開始しました',
			alreadyQueuedAllToast: '再実行の登録処理はすでに実行中または待機中です',
		}
	);
}

export interface FailedJobLabel {
	primary: string;
	secondary: string | null;
}

export function getFailedJobLabel(job: AdminFailedJobResponse): FailedJobLabel {
	const meta = getTaskMeta(job.task_id);
	if (job.target) {
		return { primary: job.target, secondary: meta.title };
	}

	switch (job.target_kind) {
		case 'bulk_missing':
			return { primary: '一括登録（未処理分）', secondary: meta.title };
		case 'bulk_all':
			return { primary: '一括登録（すべて）', secondary: meta.title };
		case 'index_check':
			return { primary: '定期最適化チェック', secondary: meta.title };
		case 'index_force':
			return { primary: '強制再構築', secondary: meta.title };
		default:
			return { primary: meta.title, secondary: null };
	}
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

export function formatOptionalJobDate(iso: string): string {
	if (!iso) {
		return '未実施';
	}
	const date = new Date(iso);
	if (Number.isNaN(date.getTime()) || date.getUTCFullYear() <= 1) {
		return '未実施';
	}
	return formatJobDate(iso);
}
