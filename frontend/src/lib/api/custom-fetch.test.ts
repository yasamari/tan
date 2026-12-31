import { afterEach, describe, expect, it, vi } from 'vitest';
import { ApiError, customFetch } from '#lib/api/custom-fetch.ts';
import {
	formatBytes,
	formatDimensions,
	imageFileUrl,
} from '#lib/api/media-url.ts';

describe('ApiError & customFetch', () => {
	afterEach(() => {
		vi.restoreAllMocks();
	});

	it('extracts field-specific validation issues by exact match or suffix', () => {
		const err = new ApiError(422, {
			title: 'Unprocessable Entity',
			detail: 'validation failed',
			errors: [
				{ location: 'body.name', message: '名前を入力してください' },
				{ location: 'query.limit', message: '上限を超えています' },
			],
		});
		expect(err.issuesFor('name')).toEqual([
			{ message: '名前を入力してください' },
		]);
		expect(err.issuesFor('missing')).toBeUndefined();
	});

	it('handles JSON responses, 204 empty responses, binary ZIP blobs, and error payloads', async () => {
		const fetchSpy = vi.spyOn(globalThis, 'fetch');

		fetchSpy.mockResolvedValueOnce(
			new Response(JSON.stringify({ ok: true }), {
				status: 200,
				headers: { 'content-type': 'application/json' },
			}),
		);
		await expect(
			customFetch<{ ok: boolean }>('/api/v1/health'),
		).resolves.toEqual({
			ok: true,
		});

		fetchSpy.mockResolvedValueOnce(new Response(null, { status: 204 }));
		await expect(
			customFetch<void>('/api/v1/images/1'),
		).resolves.toBeUndefined();

		fetchSpy.mockResolvedValueOnce(
			new Response(new Uint8Array([0x50, 0x4b, 0x03, 0x04]), {
				status: 200,
				headers: { 'content-type': 'application/zip' },
			}),
		);
		const zipBlob = await customFetch<Blob>('/api/v1/images/batch/download');
		expect(zipBlob).toBeInstanceOf(Blob);
		expect(zipBlob.size).toBe(4);

		fetchSpy.mockResolvedValueOnce(
			new Response(
				JSON.stringify({ title: 'Not Found', detail: 'Resource not found' }),
				{
					status: 404,
					headers: { 'content-type': 'application/problem+json' },
				},
			),
		);
		await expect(customFetch('/api/v1/missing')).rejects.toMatchObject({
			name: 'ApiError',
			status: 404,
			detail: 'Resource not found',
		});
	});
});

describe('media-url formatting helpers', () => {
	it('builds image streaming URLs and formats bytes & dimensions', () => {
		expect(imageFileUrl('id-1', 'thumbnail')).toBe(
			'/api/v1/images/id-1/file?variant=thumbnail',
		);
		expect(imageFileUrl('id-1', 'original', true)).toBe(
			'/api/v1/images/id-1/file?variant=original&download=true',
		);
		expect(formatBytes(512)).toBe('512 B');
		expect(formatBytes(2048)).toBe('2.0 KB');
		expect(formatBytes(5 * 1024 * 1024)).toBe('5.00 MB');
		expect(formatDimensions(1920, 1080)).toBe('1920 × 1080');
		expect(formatDimensions(null, 1080)).toBe('不明');
	});
});
