import type { LibraryNavContext } from '#lib/library/events.svelte.ts';

declare global {
	namespace App {
		interface PageState {
			navContext?: LibraryNavContext;
			fromArtwork?: boolean;
		}
	}
}
