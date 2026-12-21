import {
	type ImageEventPayload,
	type ImageEventType,
	uploadProgress,
} from '#lib/events/upload-progress.svelte.ts';
import { libraryEvents } from '#lib/library/events.svelte.ts';

const IMAGE_EVENT_TYPES: ImageEventType[] = [
	'image.uploaded',
	'image.variants.started',
	'image.variants.ready',
	'image.variants.failed',
	'image.tagging.started',
	'image.tagging.ready',
	'image.tagging.failed',
];

const REFRESH_DEBOUNCE_MS = 600;

class EventStreamClient {
	connected = $state(false);

	private source: EventSource | null = null;
	private refreshTimer: ReturnType<typeof setTimeout> | null = null;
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

		if (
			parsed.type === 'image.variants.ready' ||
			parsed.type === 'image.tagging.ready'
		) {
			this.scheduleLibraryRefresh();
		}
	}

	private scheduleLibraryRefresh() {
		if (this.refreshTimer) {
			clearTimeout(this.refreshTimer);
		}
		this.refreshTimer = setTimeout(() => {
			this.refreshTimer = null;
			libraryEvents.notifyChanged();
		}, REFRESH_DEBOUNCE_MS);
	}
}

export const eventStream = new EventStreamClient();
