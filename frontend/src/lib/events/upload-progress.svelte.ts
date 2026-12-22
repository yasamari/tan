export type ImageEventType =
	| 'image.uploaded'
	| 'image.variants.started'
	| 'image.variants.ready'
	| 'image.variants.failed'
	| 'image.validation.started'
	| 'image.validation.passed'
	| 'image.validation.rejected'
	| 'image.validation.failed'
	| 'image.tagging.started'
	| 'image.tagging.ready'
	| 'image.tagging.failed';

export type ImportEventType =
	| 'import.started'
	| 'import.progress'
	| 'import.completed'
	| 'import.failed';

export interface ImageEventPayload {
	type: ImageEventType;
	image_id: string;
	import_run_id?: string;
	filename?: string;
	ts: string;
	attempt?: number;
	has_thumbhash?: boolean;
	tag_count?: number;
	classification?: string;
	reason?: string;
	score?: number;
	trashed?: boolean;
	error?: string;
}

export interface ImportEventPayload {
	type: ImportEventType;
	run_id: string;
	source_id?: string;
	target_url?: string;
	ts: string;
	discovered_count?: number;
	imported_count?: number;
	skipped_count?: number;
	failed_count?: number;
	aborted_early?: boolean;
	error?: string;
}

export type ProcessingStage =
	| 'queued'
	| 'variants_running'
	| 'variants_ready'
	| 'validation_running'
	| 'validation_passed'
	| 'tagging_running'
	| 'completed'
	| 'rejected'
	| 'failed';

export interface ProcessingTaskItem {
	imageId: string;
	filename: string;
	stage: ProcessingStage;
	tagCount?: number;
	classification?: string;
	reason?: string;
	error?: string;
	hasVariants: boolean;
	hasTags: boolean;
	updatedAt: number;
}

export interface ImportProgressItem {
	runId: string;
	targetUrl: string;
	status: 'running' | 'completed' | 'failed';
	discoveredCount: number;
	importedCount: number;
	skippedCount: number;
	failedCount: number;
	taggedCount: number;
	rejectedCount: number;
	abortedEarly: boolean;
	error?: string;
	updatedAt: number;
}

const COMPLETED_RETENTION_MS = 10_000;
const MAX_ITEMS = 50;

class UploadProgressStore {
	items = $state<ProcessingTaskItem[]>([]);
	imports = $state<ImportProgressItem[]>([]);
	expanded = $state(false);
	dismissed = $state(false);

	private dismissTimers = new Map<string, ReturnType<typeof setTimeout>>();
	private importImageOutcomes = new Map<string, 'completed' | 'rejected'>();

	hasActiveImport = $derived(
		this.imports.some((imp) => imp.status === 'running'),
	);

	activeCount = $derived(
		this.items.filter(
			(item) =>
				item.stage !== 'completed' &&
				item.stage !== 'rejected' &&
				item.stage !== 'failed',
		).length + this.imports.filter((imp) => imp.status === 'running').length,
	);
	completedCount = $derived(
		this.items.filter(
			(item) => item.stage === 'completed' || item.stage === 'rejected',
		).length + this.imports.filter((imp) => imp.status === 'completed').length,
	);
	rejectedCount = $derived(
		this.items.filter((item) => item.stage === 'rejected').length,
	);
	failedCount = $derived(
		this.items.filter((item) => item.stage === 'failed').length +
			this.imports.filter((imp) => imp.status === 'failed').length,
	);
	visible = $derived(
		(this.items.length > 0 || this.imports.length > 0) && !this.dismissed,
	);

	overallProgress = $derived.by(() => {
		const total = this.items.length + this.imports.length;
		if (total === 0) return 0;
		let score = 0;
		for (const item of this.items) {
			switch (item.stage) {
				case 'queued':
					score += 0.1;
					break;
				case 'variants_running':
					score += 0.25;
					break;
				case 'variants_ready':
					score += 0.4;
					break;
				case 'validation_running':
					score += 0.55;
					break;
				case 'validation_passed':
					score += 0.7;
					break;
				case 'tagging_running':
					score += 0.85;
					break;
				case 'completed':
				case 'rejected':
				case 'failed':
					score += 1;
					break;
			}
		}
		for (const imp of this.imports) {
			score += imp.status === 'running' ? 0.4 : 1;
		}
		return score / total;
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

		// Aggregate bulk-imported image events onto their parent import run entry so large
		// imports do not flood or evict the per-file progress panel. Terminal failures still
		// fall through so errors remain individually actionable.
		if (ev.import_run_id) {
			const isTerminalFailure =
				ev.type === 'image.variants.failed' ||
				ev.type === 'image.validation.failed' ||
				ev.type === 'image.tagging.failed';
			this.aggregateImportImageEvent(ev);
			if (!isTerminalFailure) {
				return;
			}
		}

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
			case 'image.validation.started':
				item.hasVariants = true;
				item.stage = 'validation_running';
				break;
			case 'image.validation.passed':
				item.hasVariants = true;
				item.classification = ev.classification;
				if (!item.hasTags) {
					item.stage = 'validation_passed';
				}
				break;
			case 'image.validation.rejected':
				item.hasVariants = true;
				item.classification = ev.classification;
				item.reason = ev.reason;
				item.stage = 'rejected';
				this.scheduleAutoDismiss(ev.image_id);
				break;
			case 'image.validation.failed':
				item.stage = 'failed';
				item.error = ev.error || '前段分類に失敗しました';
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

	/** Applies an incoming SSE gallery-dl import lifecycle event. */
	applyImportEvent(ev: ImportEventPayload) {
		if (!ev.run_id) return;
		this.dismissed = false;
		const key = `import:${ev.run_id}`;
		this.cancelDismissTimer(key);

		let entry = this.imports.find((item) => item.runId === ev.run_id);
		if (!entry) {
			entry = {
				runId: ev.run_id,
				targetUrl: ev.target_url || ev.run_id.slice(0, 8),
				status: 'running',
				discoveredCount: 0,
				importedCount: 0,
				skippedCount: 0,
				failedCount: 0,
				taggedCount: 0,
				rejectedCount: 0,
				abortedEarly: false,
				updatedAt: Date.now(),
			};
			this.imports = [entry, ...this.imports].slice(0, 20);
		} else if (ev.target_url) {
			entry.targetUrl = ev.target_url;
		}

		entry.updatedAt = Date.now();
		if (ev.discovered_count !== undefined)
			entry.discoveredCount = ev.discovered_count;
		if (ev.imported_count !== undefined)
			entry.importedCount = ev.imported_count;
		if (ev.skipped_count !== undefined) entry.skippedCount = ev.skipped_count;
		if (ev.failed_count !== undefined) entry.failedCount = ev.failed_count;
		if (ev.aborted_early !== undefined) entry.abortedEarly = ev.aborted_early;

		switch (ev.type) {
			case 'import.started':
			case 'import.progress':
				entry.status = 'running';
				entry.error = undefined;
				break;
			case 'import.completed':
				entry.status = 'completed';
				entry.error = undefined;
				this.scheduleImportDismiss(ev.run_id);
				break;
			case 'import.failed':
				entry.status = 'failed';
				entry.error = ev.error || 'URL インポートに失敗しました';
				break;
		}
	}

	removeImport(runId: string) {
		this.cancelDismissTimer(`import:${runId}`);
		this.imports = this.imports.filter((item) => item.runId !== runId);
		const prefix = `${runId}:`;
		for (const k of this.importImageOutcomes.keys()) {
			if (k.startsWith(prefix)) {
				this.importImageOutcomes.delete(k);
			}
		}
		if (this.items.length === 0 && this.imports.length === 0) {
			this.expanded = false;
			this.dismissed = false;
		}
	}

	private aggregateImportImageEvent(ev: ImageEventPayload) {
		const runId = ev.import_run_id;
		if (!runId) return;
		const entry = this.imports.find((item) => item.runId === runId);
		if (!entry) return;

		entry.updatedAt = Date.now();
		const outcomeKey = `${runId}:${ev.image_id}`;
		if (ev.type === 'image.tagging.ready') {
			if (this.importImageOutcomes.get(outcomeKey) !== 'completed') {
				this.importImageOutcomes.set(outcomeKey, 'completed');
				entry.taggedCount += 1;
			}
			if (entry.status === 'completed') {
				this.scheduleImportDismiss(runId);
			}
		} else if (ev.type === 'image.validation.rejected') {
			if (this.importImageOutcomes.get(outcomeKey) !== 'rejected') {
				this.importImageOutcomes.set(outcomeKey, 'rejected');
				entry.rejectedCount += 1;
			}
			if (entry.status === 'completed') {
				this.scheduleImportDismiss(runId);
			}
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
				if (item.stage === 'completed' || item.stage === 'rejected') {
					this.scheduleAutoDismiss(item.imageId);
				}
			}
			for (const imp of this.imports) {
				if (imp.status === 'completed') {
					this.scheduleImportDismiss(imp.runId);
				}
			}
		}
	}

	removeItem(imageId: string) {
		this.cancelDismissTimer(imageId);
		this.items = this.items.filter((item) => item.imageId !== imageId);
		if (this.items.length === 0 && this.imports.length === 0) {
			this.expanded = false;
			this.dismissed = false;
		}
	}

	clearFinished() {
		for (const item of this.items) {
			if (
				item.stage === 'completed' ||
				item.stage === 'rejected' ||
				item.stage === 'failed'
			) {
				this.cancelDismissTimer(item.imageId);
			}
		}
		this.items = this.items.filter(
			(item) =>
				item.stage !== 'completed' &&
				item.stage !== 'rejected' &&
				item.stage !== 'failed',
		);
		for (const imp of this.imports) {
			if (imp.status !== 'running') {
				this.cancelDismissTimer(`import:${imp.runId}`);
			}
		}
		this.imports = this.imports.filter((imp) => imp.status === 'running');
		if (this.items.length === 0 && this.imports.length === 0) {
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
			this.imports = [];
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
		this.importImageOutcomes.clear();
		this.items = [];
		this.imports = [];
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
			if (
				target &&
				(target.stage === 'completed' || target.stage === 'rejected')
			) {
				this.removeItem(imageId);
			}
		}, COMPLETED_RETENTION_MS);
		this.dismissTimers.set(imageId, timer);
	}

	private scheduleImportDismiss(runId: string) {
		if (this.expanded) return;
		const key = `import:${runId}`;
		this.cancelDismissTimer(key);
		const timer = setTimeout(() => {
			this.dismissTimers.delete(key);
			if (this.expanded) return;
			const target = this.imports.find((entry) => entry.runId === runId);
			if (target && target.status === 'completed') {
				this.removeImport(runId);
			}
		}, COMPLETED_RETENTION_MS);
		this.dismissTimers.set(key, timer);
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
