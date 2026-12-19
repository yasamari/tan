import { version } from '$app/env';
import { assets, immutable, prerendered } from '$app/manifest';
import { self } from '$app/service-worker';

const CACHE = `tan-cache-${version}`;
const SCOPE_URL = new URL('./', self.registration.scope);
const APP_SHELL_URL = SCOPE_URL.href;
const SERVICE_WORKER_URL = new URL('service-worker.js', SCOPE_URL).href;
const IMMUTABLE_PREFIX = new URL('_app/immutable/', SCOPE_URL).pathname;
const FONT_EXT_RE = /\.(?:woff2?|ttf|otf)$/i;

const PRECACHE_URLS = Array.from(
	new Set(
		[
			...immutable.filter((entry) => !FONT_EXT_RE.test(entry.path)),
			...assets,
			...prerendered,
		].map((entry) => new URL(entry.path, SCOPE_URL).href),
	),
);
const PRECACHE_SET = new Set(PRECACHE_URLS);

self.addEventListener('install', (event) => {
	event.waitUntil(
		(async () => {
			const cache = await caches.open(CACHE);
			await cache.addAll(PRECACHE_URLS);
			try {
				const shellResponse = await fetch(APP_SHELL_URL, { cache: 'reload' });
				if (shellResponse.ok) {
					await cache.put(APP_SHELL_URL, shellResponse);
				}
			} catch {
				// Best-effort shell cache; navigation handler updates it later.
			}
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
		})(),
	);
});

self.addEventListener('fetch', (event) => {
	const { request } = event;
	if (request.method !== 'GET') return;

	const url = new URL(request.url);
	if (url.origin !== self.location.origin) return;
	if (url.pathname === '/api' || url.pathname.startsWith('/api/')) return;
	if (url.href === SERVICE_WORKER_URL) return;

	if (PRECACHE_SET.has(url.href) || url.pathname.startsWith(IMMUTABLE_PREFIX)) {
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

	if (request.mode === 'navigate') {
		event.respondWith(
			(async () => {
				const cache = await caches.open(CACHE);
				try {
					const response = await fetch(request);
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
	}
});
