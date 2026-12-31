export interface ApiFieldError {
	message?: string;
	location?: string;
	value?: unknown;
}

interface ProblemDetails {
	title?: string;
	status?: number;
	detail?: string;
	errors?: ApiFieldError[];
}

export interface TextFieldIssue {
	message: string;
}

export class ApiError extends Error {
	readonly status: number;
	readonly title: string;
	readonly detail: string;
	readonly errors: ApiFieldError[];

	constructor(status: number, problem: ProblemDetails) {
		const title = problem.title ?? `HTTP ${status}`;
		const detail = problem.detail ?? title;
		super(detail);
		this.name = 'ApiError';
		this.status = status;
		this.title = title;
		this.detail = detail;
		this.errors = Array.isArray(problem.errors) ? problem.errors : [];
	}

	issuesFor(field: string): TextFieldIssue[] | undefined {
		const targetSuffix = `.${field}`;
		const matched = this.errors
			.filter(
				(e): e is ApiFieldError & { message: string } =>
					typeof e.message === 'string' &&
					(e.location === field ||
						(typeof e.location === 'string' &&
							e.location.endsWith(targetSuffix))),
			)
			.map((e) => ({ message: e.message }));

		return matched.length > 0 ? matched : undefined;
	}
}

export const customFetch = async <T>(
	url: string,
	options: RequestInit = {},
): Promise<T> => {
	const response = await fetch(url, {
		...options,
		credentials: 'include',
	});

	if (!response.ok) {
		const raw = await response.text().catch(() => '');
		let parsed: ProblemDetails = {};
		if (raw) {
			try {
				parsed = JSON.parse(raw) as ProblemDetails;
			} catch {
				parsed = { detail: raw };
			}
		}
		throw new ApiError(response.status, parsed);
	}

	if (response.status === 204 || response.status === 205) {
		return undefined as T;
	}

	const contentType = response.headers.get('content-type') ?? '';
	if (
		contentType.includes('application/zip') ||
		contentType.includes('application/octet-stream')
	) {
		return (await response.blob()) as unknown as T;
	}

	const text = await response.text();
	if (!text) {
		return undefined as T;
	}

	return JSON.parse(text) as T;
};
