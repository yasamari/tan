class SelectionModeState {
	/** Whether the current page shows a selection toolbar that owns the bottom edge. */
	active = $state(false);
}

export const selectionMode = new SelectionModeState();
