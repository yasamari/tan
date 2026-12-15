class ToastStore {
	open = $state(false);
	message = $state('');

	show(message: string): void {
		this.message = message;
		this.open = false;
		queueMicrotask(() => {
			this.open = true;
		});
	}

	close(): void {
		this.open = false;
	}
}

export const toast = new ToastStore();
