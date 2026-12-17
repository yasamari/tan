export interface LibraryNavContext {
	imageIds: string[];
	returnUrl: string;
	fromSimilar?: boolean;
}

/** Returns a serializable copy of a detail navigation context for history state. */
export function cloneNavContext(context: LibraryNavContext): LibraryNavContext {
	return {
		imageIds: [...context.imageIds],
		returnUrl: context.returnUrl || '/',
		...(context.fromSimilar ? { fromSimilar: true } : {}),
	};
}

/** Returns true for unmodified primary-button mouse clicks on links. */
export function isPlainLeftClick(event: MouseEvent): boolean {
	return (
		event.button === 0 &&
		!event.metaKey &&
		!event.ctrlKey &&
		!event.shiftKey &&
		!event.altKey
	);
}

class LibraryEventsStore {
	revision = $state(0);
	navContext = $state<LibraryNavContext>({
		imageIds: [],
		returnUrl: '/',
	});

	/** Increments the library revision so active views refresh after uploads or deletions. */
	notifyChanged() {
		this.revision += 1;
	}

	/** Saves the currently visible artwork sequence and return URL for detail navigation. */
	setNavContext(imageIds: string[], returnUrl: string) {
		this.navContext = {
			imageIds: [...imageIds],
			returnUrl: returnUrl || '/',
		};
	}

	/** Removes a deleted image ID from the active detail navigation context. */
	removeImageId(id: string) {
		if (!this.navContext.imageIds.includes(id)) return;
		this.navContext = {
			...this.navContext,
			imageIds: this.navContext.imageIds.filter((item) => item !== id),
		};
	}
}

export const libraryEvents = new LibraryEventsStore();
