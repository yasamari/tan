import {
	SHEET_MEDIA_QUERY,
	TOUCH_MEDIA_QUERY,
} from '#lib/components/artwork/artwork-detail.ts';

export class ArtworkViewportState {
	useBottomSheet = $state(
		typeof window !== 'undefined'
			? window.matchMedia(SHEET_MEDIA_QUERY).matches
			: false,
	);
	isTouchDevice = $state(
		typeof window !== 'undefined'
			? window.matchMedia(TOUCH_MEDIA_QUERY).matches
			: false,
	);
	immersiveMode = $state(false);

	observe(onEnterSheetMode?: () => void): () => void {
		if (typeof window === 'undefined') return () => {};

		const sheetMq = window.matchMedia(SHEET_MEDIA_QUERY);
		const touchMq = window.matchMedia(TOUCH_MEDIA_QUERY);
		this.useBottomSheet = sheetMq.matches;
		this.isTouchDevice = touchMq.matches;

		const handleSheetChange = (event: MediaQueryListEvent) => {
			this.useBottomSheet = event.matches;
			if (event.matches) {
				onEnterSheetMode?.();
			} else {
				this.immersiveMode = false;
			}
		};
		const handleTouchChange = (event: MediaQueryListEvent) => {
			this.isTouchDevice = event.matches;
		};

		sheetMq.addEventListener('change', handleSheetChange);
		touchMq.addEventListener('change', handleTouchChange);
		return () => {
			sheetMq.removeEventListener('change', handleSheetChange);
			touchMq.removeEventListener('change', handleTouchChange);
		};
	}

	toggleImmersive() {
		if (!this.useBottomSheet) return;
		this.immersiveMode = !this.immersiveMode;
	}

	resetImmersive() {
		this.immersiveMode = false;
	}
}
