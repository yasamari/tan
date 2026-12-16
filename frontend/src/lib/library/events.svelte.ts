export interface LibraryNavContext {
	imageIds: string[];
	returnUrl: string;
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
