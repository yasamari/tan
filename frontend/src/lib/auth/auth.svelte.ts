import { ApiError } from '#lib/api/custom-fetch.ts';
import {
	login as apiLogin,
	logout as apiLogout,
	register as apiRegister,
	getAuthConfig,
	getMe,
} from '#lib/api/generated/endpoints.ts';
import type {
	AuthConfigOutputBody,
	AuthSessionOutputBody,
	SessionResponse,
	UserResponse,
} from '#lib/api/generated/model/index.ts';

class AuthStore {
	user = $state<UserResponse | null>(null);
	session = $state<SessionResponse | null>(null);
	config = $state<AuthConfigOutputBody | null>(null);
	initialized = $state(false);
	loading = $state(false);

	get isAuthenticated(): boolean {
		return this.user !== null;
	}

	get isAdmin(): boolean {
		return this.user?.role === 'admin';
	}

	async init(): Promise<void> {
		if (this.initialized) return;
		this.loading = true;
		try {
			const [cfg, me] = await Promise.all([
				getAuthConfig().catch(() => null),
				getMe().catch((err: unknown) => {
					if (err instanceof ApiError && err.status === 401) {
						return null;
					}
					throw err;
				}),
			]);

			this.config = cfg;
			if (me) {
				this.user = me.user;
				this.session = me.session;
			} else {
				this.user = null;
				this.session = null;
			}
		} catch {
			this.user = null;
			this.session = null;
		} finally {
			this.loading = false;
			this.initialized = true;
		}
	}

	async refreshConfig(): Promise<void> {
		try {
			this.config = await getAuthConfig();
		} catch {
			// Ignore transient config fetch errors
		}
	}

	async refreshMe(): Promise<boolean> {
		try {
			const me = await getMe();
			this.user = me.user;
			this.session = me.session;
			return true;
		} catch (err: unknown) {
			if (err instanceof ApiError && err.status === 401) {
				this.user = null;
				this.session = null;
				return false;
			}
			throw err;
		}
	}

	async login(
		username: string,
		password: string,
	): Promise<AuthSessionOutputBody> {
		const res = await apiLogin({ username, password });
		this.user = res.user;
		this.session = res.session;
		return res;
	}

	async register(
		username: string,
		password: string,
	): Promise<AuthSessionOutputBody> {
		const res = await apiRegister({ username, password });
		this.user = res.user;
		this.session = res.session;
		if (this.config) {
			this.config = { ...this.config, has_users: true };
		} else {
			await this.refreshConfig();
		}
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
			this.user = null;
			this.session = null;
			await this.refreshConfig();
		}
	}

	clearSession(): void {
		this.user = null;
		this.session = null;
	}
}

export const auth = new AuthStore();
