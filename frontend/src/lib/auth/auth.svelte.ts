import { ApiError } from '#lib/api/custom-fetch.ts';
import {
	login as apiLogin,
	logout as apiLogout,
	getMe,
} from '#lib/api/generated/endpoints.ts';
import type {
	LoginOutputBody,
	SessionResponse,
} from '#lib/api/generated/model/index.ts';

class AuthStore {
	session = $state<SessionResponse | null>(null);
	initialized = $state(false);
	loading = $state(false);

	get isAuthenticated(): boolean {
		return this.session !== null;
	}

	async init(): Promise<void> {
		if (this.initialized) return;
		this.loading = true;
		try {
			const me = await getMe();
			this.session = me.session;
		} catch (err: unknown) {
			if (err instanceof ApiError && err.status === 401) {
				this.session = null;
			} else {
				this.session = null;
			}
		} finally {
			this.loading = false;
			this.initialized = true;
		}
	}

	async login(password: string): Promise<LoginOutputBody> {
		const res = await apiLogin({ password });
		this.session = res.session;
		return res;
	}

	async logout(): Promise<void> {
		try {
			await apiLogout();
		} catch (err: unknown) {
			if (!(err instanceof ApiError && err.status === 401)) {
				throw err;
			}
		} finally {
			this.session = null;
		}
	}

	clearSession(): void {
		this.session = null;
	}
}

export const auth = new AuthStore();
