export type ImageEventType =
	| 'image.uploaded'
	| 'image.variants.started'
	| 'image.variants.ready'
	| 'image.variants.failed'
	| 'image.tagging.started'
	| 'image.tagging.ready'
	| 'image.tagging.failed';

export interface ImageEventPayload {
	type: ImageEventType;
	image_id: string;
	filename?: string;
	ts: string;
	attempt?: number;
	has_thumbhash?: boolean;
	tag_count?: number;
	error?: string;
}

export type ProcessingStage =
	| 'queued'
	| 'variants_running'
	| 'variants_ready'
	| 'tagging_running'
	| 'completed'
	| 'failed';

export interface ProcessingTaskItem {
	imageId: string;
	filename: string;
	stage: ProcessingStage;
	tagCount?: number;
	error?: string;
	hasVariants: boolean;
	hasTags: boolean;
	updatedAt: number;
}

const COMPLETED_RETENTION_MS = 10_000;
const MAX_ITEMS = 50;

class UploadProgressStore {
	items = $state<ProcessingTaskItem[]>([]);
	expanded = $state(false);
	dismissed = $state(false);

	private dismissTimers = new Map<string, ReturnType<typeof setTimeout>>();

	activeCount = $derived(
		this.items.filter(
			(item) => item.stage !== 'completed' && item.stage !== 'failed',
		).length,
	);
	completedCount = $derived(
		this.items.filter((item) => item.stage === 'completed').length,
	);
	failedCount = $derived(
		this.items.filter((item) => item.stage === 'failed').length,
	);
	visible = $derived(this.items.length > 0 && !this.dismissed);

	overallProgress = $derived.by(() => {
		if (this.items.length === 0) return 0;
		let score = 0;
		for (const item of this.items) {
			switch (item.stage) {
				case 'queued':
					score += 0.1;
					break;
				case 'variants_running':
					score += 0.3;
					break;
				case 'variants_ready':
					score += 0.55;
					break;
				case 'tagging_running':
					score += 0.75;
					break;
				case 'completed':
				case 'failed':
					score += 1;
					break;
			}
		}
		return score / this.items.length;
	});

	/** Registers a freshly uploaded image immediately so progress appears before SSE arrives. */
	trackUpload(imageId: string, filename: string) {
		this.cancelDismissTimer(imageId);
		this.dismissed = false;
		const existing = this.items.find((item) => item.imageId === imageId);
		if (existing) {
			if (!existing.filename && filename) {
				existing.filename = filename;
			}
			return;
		}
		this.items = [
			{
				imageId,
				filename,
				stage: 'queued' as const,
				hasVariants: false,
				hasTags: false,
				updatedAt: Date.now(),
			},
			...this.items,
		].slice(0, MAX_ITEMS);
	}

	/** Applies an incoming SSE image lifecycle event to the tracked task list. */
	applyEvent(ev: ImageEventPayload) {
		if (!ev.image_id) return;
		this.cancelDismissTimer(ev.image_id);
		this.dismissed = false;

		let item = this.items.find((entry) => entry.imageId === ev.image_id);
		if (!item) {
			item = {
				imageId: ev.image_id,
				filename: ev.filename || ev.image_id.slice(0, 8),
				stage: 'queued',
				hasVariants: false,
				hasTags: false,
				updatedAt: Date.now(),
			};
			this.items = [item, ...this.items].slice(0, MAX_ITEMS);
		} else if (ev.filename) {
			item.filename = ev.filename;
		}

		item.updatedAt = Date.now();
		item.error = undefined;

		switch (ev.type) {
			case 'image.uploaded':
				if (item.stage === 'queued') {
					item.stage = 'queued';
				}
				break;
			case 'image.variants.started':
				if (!item.hasVariants) {
					item.stage = 'variants_running';
				}
				break;
			case 'image.variants.ready':
				item.hasVariants = true;
				if (!item.hasTags) {
					item.stage = 'variants_ready';
				}
				break;
			case 'image.variants.failed':
				item.stage = 'failed';
				item.error = ev.error || 'サムネイルの生成に失敗しました';
				break;
			case 'image.tagging.started':
				item.hasVariants = true;
				item.stage = 'tagging_running';
				break;
			case 'image.tagging.ready':
				item.hasVariants = true;
				item.hasTags = true;
				item.tagCount = ev.tag_count;
				item.stage = 'completed';
				this.scheduleAutoDismiss(ev.image_id);
				break;
			case 'image.tagging.failed':
				item.stage = 'failed';
				item.error = ev.error || 'タグの生成に失敗しました';
				break;
		}
	}

	toggleExpanded() {
		this.expanded = !this.expanded;
		if (this.expanded) {
			for (const timer of this.dismissTimers.values()) {
				clearTimeout(timer);
			}
			this.dismissTimers.clear();
		} else {
			for (const item of this.items) {
				if (item.stage === 'completed') {
					this.scheduleAutoDismiss(item.imageId);
				}
			}
		}
	}

	removeItem(imageId: string) {
		this.cancelDismissTimer(imageId);
		this.items = this.items.filter((item) => item.imageId !== imageId);
		if (this.items.length === 0) {
			this.expanded = false;
			this.dismissed = false;
		}
	}

	clearFinished() {
		for (const item of this.items) {
			if (item.stage === 'completed' || item.stage === 'failed') {
				this.cancelDismissTimer(item.imageId);
			}
		}
		this.items = this.items.filter(
			(item) => item.stage !== 'completed' && item.stage !== 'failed',
		);
		if (this.items.length === 0) {
			this.expanded = false;
			this.dismissed = false;
		}
	}

	dismissPanel() {
		if (this.activeCount === 0) {
			for (const timer of this.dismissTimers.values()) {
				clearTimeout(timer);
			}
			this.dismissTimers.clear();
			this.items = [];
			this.expanded = false;
			this.dismissed = false;
		} else {
			this.expanded = false;
			this.dismissed = true;
		}
	}

	reset() {
		for (const timer of this.dismissTimers.values()) {
			clearTimeout(timer);
		}
		this.dismissTimers.clear();
		this.items = [];
		this.expanded = false;
		this.dismissed = false;
	}

	private scheduleAutoDismiss(imageId: string) {
		if (this.expanded) return;
		this.cancelDismissTimer(imageId);
		const timer = setTimeout(() => {
			this.dismissTimers.delete(imageId);
			if (this.expanded) return;
			const target = this.items.find((entry) => entry.imageId === imageId);
			if (target && target.stage === 'completed') {
				this.removeItem(imageId);
			}
		}, COMPLETED_RETENTION_MS);
		this.dismissTimers.set(imageId, timer);
	}

	private cancelDismissTimer(imageId: string) {
		const timer = this.dismissTimers.get(imageId);
		if (timer) {
			clearTimeout(timer);
			this.dismissTimers.delete(imageId);
		}
	}
}

export const uploadProgress = new UploadProgressStore();
