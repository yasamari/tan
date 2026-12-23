import { version } from '$app/env';
import { assets, immutable, prerendered } from '$app/manifest';
import { self } from '$app/service-worker';

const CACHE = `tan-cache-${version}`;
const SCOPE_URL = new URL('./', self.registration.scope);
const APP_SHELL_URL = SCOPE_URL.href;
const SERVICE_WORKER_URL = new URL('service-worker.js', SCOPE_URL).href;
const VERSION_URL = new URL('_app/version.json', SCOPE_URL).href;
const IMMUTABLE_PREFIX = new URL('_app/immutable/', SCOPE_URL).pathname;
const FONT_EXT_RE = /\.(?:woff2?|ttf|otf)$/i;

const IMMUTABLE_URLS = Array.from(
	new Set(
		immutable
			.filter((entry) => !FONT_EXT_RE.test(entry.path))
			.map((entry) => new URL(entry.path, SCOPE_URL).href),
	),
);
const REVALIDATE_URLS = Array.from(
	new Set(
		[...assets, ...prerendered].map(
			(entry) => new URL(entry.path, SCOPE_URL).href,
		),
	),
);
const REVALIDATE_SET = new Set(REVALIDATE_URLS);

async function cacheWithReload(cache: Cache, url: string): Promise<void> {
	try {
		const response = await fetch(url, { cache: 'reload' });
		if (response.ok) {
			await cache.put(url, response);
		}
	} catch {
		// Best-effort cache; fetch handler updates it when online.
	}
}

self.addEventListener('install', (event) => {
	event.waitUntil(
		(async () => {
			const cache = await caches.open(CACHE);
			await cache.addAll(IMMUTABLE_URLS);
			await Promise.all([
				...REVALIDATE_URLS.map((url) => cacheWithReload(cache, url)),
				cacheWithReload(cache, APP_SHELL_URL),
			]);
			await self.skipWaiting();
		})(),
	);
});

self.addEventListener('activate', (event) => {
	event.waitUntil(
		(async () => {
			for (const key of await caches.keys()) {
				if (key !== CACHE) {
					await caches.delete(key);
				}
			}
			await self.clients.claim();
		})(),
	);
});

self.addEventListener('message', (event) => {
	if (event.data?.type === 'SKIP_WAITING') {
		void self.skipWaiting();
	}
});

self.addEventListener('fetch', (event) => {
	const { request } = event;
	if (request.method !== 'GET') return;

	const url = new URL(request.url);
	if (url.origin !== self.location.origin) return;
	if (url.pathname === '/api' || url.pathname.startsWith('/api/')) return;
	if (url.href === SERVICE_WORKER_URL || url.href === VERSION_URL) return;

	// Always revalidate navigations first so a new deploy's index.html is picked up immediately.
	if (request.mode === 'navigate') {
		event.respondWith(
			(async () => {
				const cache = await caches.open(CACHE);
				try {
					const response = await fetch(request, { cache: 'no-cache' });
					if (
						response.ok &&
						response.headers.get('content-type')?.includes('text/html')
					) {
						await cache.put(APP_SHELL_URL, response.clone());
					}
					return response;
				} catch {
					const cached = await cache.match(APP_SHELL_URL);
					if (cached) return cached;
					return new Response('Offline', {
						status: 503,
						headers: { 'Content-Type': 'text/plain; charset=utf-8' },
					});
				}
			})(),
		);
		return;
	}

	// Content-hashed immutable assets can safely be served cache-first.
	if (url.pathname.startsWith(IMMUTABLE_PREFIX)) {
		event.respondWith(
			(async () => {
				const cache = await caches.open(CACHE);
				const cached = await cache.match(request);
				if (cached) return cached;

				const response = await fetch(request);
				if (response.ok) {
					await cache.put(request, response.clone());
				}
				return response;
			})(),
		);
		return;
	}

	// Unhashed static assets (manifest, icons, favicon) use network-first with cache fallback.
	if (REVALIDATE_SET.has(url.href)) {
		event.respondWith(
			(async () => {
				const cache = await caches.open(CACHE);
				try {
					const response = await fetch(request, { cache: 'no-cache' });
					if (response.ok) {
						await cache.put(request, response.clone());
					}
					return response;
				} catch {
					const cached = await cache.match(request);
					if (cached) return cached;
					throw new Error(`Offline and not cached: ${url.href}`);
				}
			})(),
		);
	}
});
