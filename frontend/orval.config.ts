import { defineConfig } from 'orval';

export default defineConfig({
	tanApi: {
		input: {
			target: '../openapi/openapi.yaml',
		},
		output: {
			mode: 'split',
			target: './src/lib/api/generated/endpoints.ts',
			schemas: './src/lib/api/generated/model',
			client: 'fetch',
			httpClient: 'fetch',
			clean: true,
			override: {
				mutator: {
					path: './src/lib/api/custom-fetch.ts',
					name: 'customFetch',
				},
				fetch: {
					includeHttpResponseReturnType: false,
				},
			},
		},
	},
});
