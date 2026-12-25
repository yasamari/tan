import { prefersReducedMotion } from '#lib/components/artwork/artwork-detail.ts';

export const SWIPE_GAP = 16;
export const SWIPE_LOCK_PX = 6;
export const SWIPE_VELOCITY_THRESHOLD = 0.3;
export const SWIPE_TRANSITION_MS = 200;

export interface SwipeSnapshotBase {
	currentId: string;
}

export interface HorizontalSwipeCallbacks<TSnapshot extends SwipeSnapshotBase> {
	canSwipe: () => boolean;
	getPrev: () => { id?: string; href?: string };
	getNext: () => { id?: string; href?: string };
	getViewportWidth: () => number;
	createSnapshot: () => TSnapshot;
	onNavigate: (href: string) => void;
	onTap?: () => void;
	onCommittedFinished?: () => void;
	ignoreSelector?: string;
	edgeResistance?: number;
}

export class HorizontalSwipeController<TSnapshot extends SwipeSnapshotBase> {
	offset = $state(0);
	dragging = $state(false);
	transitioning = $state(false);
	frozen = $state.raw<TSnapshot | null>(null);

	private activePointerId: number | null = null;
	private activeTouchPointers = new Set<number>();
	private axis: 'pending' | 'horizontal' | 'vertical' = 'pending';
	private startX = 0;
	private startY = 0;
	private lastX = 0;
	private lastTime = 0;
	private velocityX = 0;
	private stride = 0;
	private slideDone = false;
	private targetId: string | undefined;
	private pendingHref: string | undefined;
	private fallbackTimer: number | undefined;
	private stallTimer: number | undefined;
	private tapCandidate = false;
	private tapPointerId: number | null = null;
	private tapStartX = 0;
	private tapStartY = 0;
	private suppressClickUntil = 0;
	private dragPrev: { id?: string; href?: string } = {};
	private dragNext: { id?: string; href?: string } = {};

	constructor(private readonly cb: HorizontalSwipeCallbacks<TSnapshot>) {}

	get isClickSuppressed(): boolean {
		return performance.now() < this.suppressClickUntil;
	}

	clearTimers() {
		if (this.fallbackTimer !== undefined) {
			window.clearTimeout(this.fallbackTimer);
			this.fallbackTimer = undefined;
		}
		if (this.stallTimer !== undefined) {
			window.clearTimeout(this.stallTimer);
			this.stallTimer = undefined;
		}
	}

	reset() {
		this.clearTimers();
		this.frozen = null;
		this.targetId = undefined;
		this.pendingHref = undefined;
		this.slideDone = false;
		this.transitioning = false;
		this.dragging = false;
		this.offset = 0;
		this.velocityX = 0;
		this.activePointerId = null;
		this.axis = 'pending';
		this.tapCandidate = false;
		this.tapPointerId = null;
		this.dragPrev = {};
		this.dragNext = {};
	}

	notifyCurrentIdChanged(currentId: string) {
		if (!this.frozen) return;
		if (currentId !== this.frozen.currentId) {
			if (this.targetId && currentId !== this.targetId) {
				this.reset();
			} else if (this.slideDone) {
				this.finishCommittedSwipe();
			}
		}
	}

	private finishCommittedSwipe() {
		if (!this.frozen || !this.slideDone) return;
		const onDone = this.cb.onCommittedFinished;
		this.reset();
		onDone?.();
	}

	private snapBack() {
		if (this.fallbackTimer !== undefined) {
			window.clearTimeout(this.fallbackTimer);
			this.fallbackTimer = undefined;
		}
		if (Math.abs(this.offset) < 1 || prefersReducedMotion()) {
			this.offset = 0;
			this.transitioning = false;
			return;
		}
		this.transitioning = true;
		this.offset = 0;
		this.fallbackTimer = window.setTimeout(
			() => this.onTransitionEnd(),
			SWIPE_TRANSITION_MS + 60,
		);
	}

	private commit(dir: 'prev' | 'next', targetId: string, targetHref: string) {
		this.clearTimers();
		const width = this.cb.getViewportWidth() || window.innerWidth || 360;
		const stride = this.stride > 0 ? this.stride : width + SWIPE_GAP;

		this.frozen = this.cb.createSnapshot();
		this.targetId = targetId;
		this.pendingHref = targetHref;
		this.slideDone = false;

		if (prefersReducedMotion()) {
			this.transitioning = false;
			this.offset = dir === 'prev' ? stride : -stride;
			this.onTransitionEnd();
			return;
		}

		this.transitioning = true;
		this.offset = dir === 'prev' ? stride : -stride;
		this.fallbackTimer = window.setTimeout(
			() => this.onTransitionEnd(),
			SWIPE_TRANSITION_MS + 60,
		);
	}

	onTransitionEnd(event?: TransitionEvent) {
		if (
			event &&
			(event.target !== event.currentTarget ||
				event.propertyName !== 'transform')
		) {
			return;
		}
		if (this.fallbackTimer !== undefined) {
			window.clearTimeout(this.fallbackTimer);
			this.fallbackTimer = undefined;
		}
		if (this.frozen) {
			this.slideDone = true;
			this.transitioning = false;
			if (this.pendingHref) {
				const href = this.pendingHref;
				this.pendingHref = undefined;
				this.cb.onNavigate(href);
			}
			const currentSnapshot = this.frozen;
			if (
				currentSnapshot &&
				this.cb.createSnapshot().currentId !== currentSnapshot.currentId
			) {
				this.finishCommittedSwipe();
			}
			if (this.frozen !== null && this.stallTimer === undefined) {
				this.stallTimer = window.setTimeout(() => this.reset(), 2000);
			}
		} else {
			this.transitioning = false;
		}
	}

	onPointerDown(event: PointerEvent) {
		if (event.pointerType === 'mouse' && event.button !== 0) return;

		if (event.pointerType === 'touch') {
			if (event.isPrimary) {
				this.activeTouchPointers.clear();
			}
			this.activeTouchPointers.add(event.pointerId);
			if (this.activeTouchPointers.size > 1) {
				this.tapCandidate = false;
				this.tapPointerId = null;
				this.dragging = false;
				if (this.axis === 'horizontal') {
					this.snapBack();
				}
				this.activePointerId = null;
				this.axis = 'pending';
				return;
			}
		}

		const target = event.target as Element | null;
		const ignore = this.cb.ignoreSelector ?? 'button, a';
		if (target?.closest(ignore)) return;

		if (this.frozen !== null) {
			if (this.pendingHref) {
				const href = this.pendingHref;
				this.pendingHref = undefined;
				this.clearTimers();
				this.slideDone = true;
				this.transitioning = false;
				this.cb.onNavigate(href);
				if (
					this.frozen &&
					this.cb.createSnapshot().currentId !== this.frozen.currentId
				) {
					this.finishCommittedSwipe();
				} else if (this.frozen !== null) {
					this.stallTimer = window.setTimeout(() => this.reset(), 2000);
					return;
				}
			} else if (
				this.slideDone &&
				this.cb.createSnapshot().currentId !== this.frozen.currentId
			) {
				this.finishCommittedSwipe();
			} else {
				return;
			}
		} else if (this.transitioning) {
			this.clearTimers();
			this.transitioning = false;
			this.offset = 0;
		}

		if (this.cb.onTap && this.activeTouchPointers.size <= 1) {
			this.tapCandidate = true;
			this.tapPointerId = event.pointerId;
			this.tapStartX = event.clientX;
			this.tapStartY = event.clientY;
		}

		if (!this.cb.canSwipe()) return;
		const prev = this.cb.getPrev();
		const next = this.cb.getNext();
		if (!prev.href && !next.href) return;

		if (event.pointerType === 'mouse') {
			event.preventDefault();
		}

		this.dragPrev = prev;
		this.dragNext = next;
		this.startX = event.clientX;
		this.startY = event.clientY;
		this.lastX = event.clientX;
		this.lastTime = event.timeStamp;
		this.velocityX = 0;
		this.stride =
			(this.cb.getViewportWidth() || window.innerWidth || 360) + SWIPE_GAP;
		this.activePointerId = event.pointerId;
		this.axis = 'pending';
	}

	onPointerMove(event: PointerEvent) {
		if (
			this.tapCandidate &&
			event.pointerId === this.tapPointerId &&
			Math.hypot(
				event.clientX - this.tapStartX,
				event.clientY - this.tapStartY,
			) >= SWIPE_LOCK_PX
		) {
			this.tapCandidate = false;
			this.tapPointerId = null;
		}

		if (event.pointerId !== this.activePointerId) return;

		if (event.pointerType === 'touch' && this.activeTouchPointers.size > 1) {
			this.tapCandidate = false;
			this.tapPointerId = null;
			this.dragging = false;
			if (this.axis === 'horizontal') {
				this.snapBack();
			}
			this.activePointerId = null;
			this.axis = 'pending';
			return;
		}

		const dx = event.clientX - this.startX;
		const dy = event.clientY - this.startY;

		if (this.axis === 'pending') {
			if (Math.hypot(dx, dy) < SWIPE_LOCK_PX) return;
			if (Math.abs(dx) > Math.abs(dy)) {
				this.axis = 'horizontal';
				this.dragging = true;
				try {
					(event.currentTarget as HTMLElement).setPointerCapture(
						event.pointerId,
					);
				} catch {
					// Ignore capture failures on detached or cancelled pointers.
				}
			} else {
				this.axis = 'vertical';
				this.activePointerId = null;
				return;
			}
		}

		if (this.axis === 'horizontal') {
			const dt = event.timeStamp - this.lastTime;
			if (dt > 0) {
				const instVelocity = (event.clientX - this.lastX) / dt;
				this.velocityX = this.velocityX * 0.4 + instVelocity * 0.6;
			}
			this.lastX = event.clientX;
			this.lastTime = event.timeStamp;

			const atStartEdge = dx > 0 && !this.dragPrev.href;
			const atEndEdge = dx < 0 && !this.dragNext.href;
			const damping = this.cb.edgeResistance ?? 0.28;
			this.offset = atStartEdge || atEndEdge ? dx * damping : dx;
		}
	}

	onPointerEnd(event: PointerEvent) {
		if (event.pointerType === 'touch') {
			this.activeTouchPointers.delete(event.pointerId);
		}

		const wasTapCandidate =
			this.tapCandidate && event.pointerId === this.tapPointerId;
		if (wasTapCandidate) {
			this.tapCandidate = false;
			this.tapPointerId = null;
		}

		if (event.pointerId !== this.activePointerId) {
			if (
				wasTapCandidate &&
				event.type === 'pointerup' &&
				this.axis === 'pending' &&
				!this.dragging
			) {
				this.cb.onTap?.();
			}
			return;
		}

		this.dragging = false;
		try {
			(event.currentTarget as HTMLElement).releasePointerCapture(
				event.pointerId,
			);
		} catch {
			// Ignore when pointer capture was never acquired.
		}
		this.activePointerId = null;

		if (this.axis !== 'horizontal') {
			this.axis = 'pending';
			if (wasTapCandidate && event.type === 'pointerup') {
				this.cb.onTap?.();
			}
			return;
		}

		this.axis = 'pending';
		this.suppressClickUntil = performance.now() + 350;

		if (event.type === 'pointercancel') {
			this.snapBack();
			return;
		}

		const viewportWidth = Math.max(1, this.stride - SWIPE_GAP);
		const distanceThreshold = Math.min(96, viewportWidth * 0.18);
		const prev = this.dragPrev;
		const next = this.dragNext;

		const goPrev =
			Boolean(prev.href && prev.id) &&
			(this.offset > distanceThreshold ||
				(this.velocityX > SWIPE_VELOCITY_THRESHOLD && this.offset > 16));
		const goNext =
			Boolean(next.href && next.id) &&
			(this.offset < -distanceThreshold ||
				(this.velocityX < -SWIPE_VELOCITY_THRESHOLD && this.offset < -16));

		if (goPrev && prev.id && prev.href) {
			this.commit('prev', prev.id, prev.href);
		} else if (goNext && next.id && next.href) {
			this.commit('next', next.id, next.href);
		} else {
			this.snapBack();
		}
	}
}
