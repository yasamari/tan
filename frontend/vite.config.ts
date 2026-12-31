import adapter from '@sveltejs/adapter-static';
import { sveltekit } from '@sveltejs/kit/vite';
import { vitePreprocess } from '@sveltejs/vite-plugin-svelte';
import { loadEnv } from 'vite';
import { defineConfig } from 'vitest/config';

export default defineConfig(({ mode }) => {
	const env = loadEnv(mode, '.', 'VITE_');
	const apiTarget = env.VITE_API_PROXY_TARGET || 'http://127.0.0.1:8080';

	return {
		plugins: [
			sveltekit({
				preprocess: vitePreprocess(),
				adapter: adapter({
					pages: 'build',
					assets: 'build',
					fallback: 'index.html',
					precompress: false,
					strict: true,
				}),
				serviceWorker: {
					register: true,
					options: {
						updateViaCache: 'none',
					},
				},
			}),
		],
		server: {
			proxy: {
				'/api': {
					target: apiTarget,
					changeOrigin: false,
				},
			},
		},
		test: {
			include: ['src/**/*.test.ts'],
		},
	};
});
