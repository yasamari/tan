import {
	type ImageEventPayload,
	type ImageEventType,
	type ImportEventPayload,
	type ImportEventType,
	uploadProgress,
} from '#lib/events/upload-progress.svelte.ts';
import { libraryEvents } from '#lib/library/events.svelte.ts';

const IMAGE_EVENT_TYPES: ImageEventType[] = [
	'image.uploaded',
	'image.variants.started',
	'image.variants.ready',
	'image.variants.failed',
	'image.validation.started',
	'image.validation.passed',
	'image.validation.rejected',
	'image.validation.failed',
	'image.tagging.started',
	'image.tagging.ready',
	'image.tagging.failed',
];

const IMPORT_EVENT_TYPES: ImportEventType[] = [
	'import.started',
	'import.progress',
	'import.completed',
	'import.failed',
];

const REFRESH_DEBOUNCE_MS = 600;
const IMPORT_BURST_REFRESH_MS = 2_500;

class EventStreamClient {
	connected = $state(false);

	private source: EventSource | null = null;
	private refreshTimer: ReturnType<typeof setTimeout> | null = null;
	private refreshBurstMode = false;
	private hasConnectedOnce = false;

	/** Opens the shared SSE connection for the current browser tab if not already active. */
	connect() {
		if (typeof window === 'undefined' || this.source) return;

		const es = new EventSource('/api/v1/events', { withCredentials: true });
		this.source = es;

		es.addEventListener('ready', () => {
			this.connected = true;
			// On reconnect, refresh active views so events missed while offline are caught up.
			if (this.hasConnectedOnce) {
				this.scheduleLibraryRefresh();
			}
			this.hasConnectedOnce = true;
		});

		es.onerror = () => {
			this.connected = false;
		};

		for (const eventType of IMAGE_EVENT_TYPES) {
			es.addEventListener(eventType, (rawEvent) => {
				const message = rawEvent as MessageEvent<string>;
				this.handleImageEvent(message.data);
			});
		}

		for (const eventType of IMPORT_EVENT_TYPES) {
			es.addEventListener(eventType, (rawEvent) => {
				const message = rawEvent as MessageEvent<string>;
				this.handleImportEvent(message.data);
			});
		}
	}

	/** Closes the active SSE connection and clears pending refresh timers. */
	disconnect() {
		if (this.refreshTimer) {
			clearTimeout(this.refreshTimer);
			this.refreshTimer = null;
		}
		if (this.source) {
			this.source.close();
			this.source = null;
		}
		this.connected = false;
		this.hasConnectedOnce = false;
	}

	private handleImageEvent(rawData: string) {
		let parsed: ImageEventPayload;
		try {
			parsed = JSON.parse(rawData) as ImageEventPayload;
		} catch {
			return;
		}

		uploadProgress.applyEvent(parsed);

		if (parsed.type === 'image.validation.rejected' && parsed.image_id) {
			libraryEvents.removeImageId(parsed.image_id);
		}

		if (
			parsed.type === 'image.variants.ready' ||
			parsed.type === 'image.validation.rejected' ||
			parsed.type === 'image.tagging.ready'
		) {
			const isImportBurst = Boolean(
				parsed.import_run_id || uploadProgress.hasActiveImport,
			);
			this.scheduleLibraryRefresh(isImportBurst);
		}
	}

	private handleImportEvent(rawData: string) {
		let parsed: ImportEventPayload;
		try {
			parsed = JSON.parse(rawData) as ImportEventPayload;
		} catch {
			return;
		}
		uploadProgress.applyImportEvent(parsed);
		if (
			parsed.type === 'import.completed' &&
			(parsed.imported_count ?? 0) > 0
		) {
			this.scheduleLibraryRefresh(false);
		}
	}

	private scheduleLibraryRefresh(burst = false) {
		if (burst) {
			// During bulk import bursts, throttle refreshes to at most once every 2.5s
			// without resetting the timer so the library updates steadily while importing.
			if (this.refreshTimer && this.refreshBurstMode) {
				return;
			}
			if (this.refreshTimer) {
				clearTimeout(this.refreshTimer);
			}
			this.refreshBurstMode = true;
			this.refreshTimer = setTimeout(() => {
				this.refreshTimer = null;
				this.refreshBurstMode = false;
				libraryEvents.notifyBackgroundChanged();
			}, IMPORT_BURST_REFRESH_MS);
			return;
		}

		if (this.refreshTimer) {
			clearTimeout(this.refreshTimer);
		}
		this.refreshBurstMode = false;
		this.refreshTimer = setTimeout(() => {
			this.refreshTimer = null;
			libraryEvents.notifyBackgroundChanged();
		}, REFRESH_DEBOUNCE_MS);
	}
}

export const eventStream = new EventStreamClient();
