export type Precision = 'year' | 'month' | 'day' | 'hour';
export interface TimelineDate {
	eraId?: string | null;
	year: number;
	month?: number | null;
	day?: number | null;
	hour?: number | null;
	precision: Precision;
}
export interface Calendar {
	kind: 'earth' | 'generic' | 'custom';
	presetId?: string | null;
	name: string;
	months: { name: string; days: number }[];
	hoursPerDay: number;
	leapYearRule?: 'gregorian' | null;
}
export interface EraInput {
	id?: string;
	name: string;
	startYear: number;
	endYear: number;
	suffix?: string | null;
	position: number;
}
export interface Era extends EraInput {
	id: string;
	timelineId: string;
}
export interface TimelineInput {
	name: string;
	description?: string | null;
	timeMode: 'linear' | 'cyclical';
	calendar: Calendar;
	eras?: EraInput[];
}
export interface Timeline extends TimelineInput {
	id: string;
	worldId: string;
	eras: Era[];
	createdAt: string;
	updatedAt: string;
	version: number;
}
export interface EntryFields {
	name: string;
	description: string | null;
	imageMediaId: string | null;
	color: string | null;
	icon: string | null;
	cardIds: string[];
	displayOrder: number;
}
export type EntryInput = EntryFields &
	(
		| { kind: 'event'; date: TimelineDate }
		| { kind: 'age'; startDate: TimelineDate; endDate: TimelineDate }
	);
export type TimelineEntry = EntryInput & {
	id: string;
	timelineId: string;
	createdAt: string;
	updatedAt: string;
	version: number;
};
export interface CalendarPreset {
	id: string;
	worldId: string | null;
	name: string;
	calendar: Calendar;
	builtIn: boolean;
	version: number;
}
export interface TimelinePage<T> {
	items: T[];
	nextCursor: string | null;
}
export interface TimelineScope {
	worldId: string;
	documentId?: string;
}
export class TimelineApiError extends Error {
	status: number;
	code: string;
	fieldErrors: { field: string; message: string }[];
	retryAfterSeconds: number | null;
	constructor(
		status: number,
		code: string,
		message: string,
		fieldErrors: { field: string; message: string }[] = [],
		retryAfterSeconds: number | null = null
	) {
		super(message);
		this.status = status;
		this.code = code;
		this.fieldErrors = fieldErrors;
		this.retryAfterSeconds = retryAfterSeconds;
		this.name = 'TimelineApiError';
	}
}

function path(
	scope: TimelineScope,
	resource: string,
	query: Record<string, string | number | undefined> = {}
) {
	const params = new URLSearchParams();
	if (scope.documentId) params.set('documentId', scope.documentId);
	for (const [key, value] of Object.entries(query))
		if (value !== undefined) params.set(key, String(value));
	return `/api/v1/worlds/${encodeURIComponent(scope.worldId)}/${resource}${params.size ? `?${params}` : ''}`;
}
export async function timelineRequest<T>(
	url: string,
	init: RequestInit = {}
): Promise<{ data: T; etag: string | null; canWrite?: boolean }> {
	const headers = new Headers(init.headers);
	headers.set('accept', 'application/json');
	if (init.body && !headers.has('content-type')) headers.set('content-type', 'application/json');
	let response: Response;
	try {
		response = await fetch(url, { credentials: 'same-origin', ...init, headers });
	} catch (error) {
		if (error instanceof Error && error.name === 'AbortError') throw error;
		throw new TimelineApiError(
			0,
			'offline',
			'Unable to reach Timelines. Your draft is kept; reconnect and retry.'
		);
	}
	if (response.status === 204) return { data: undefined as T, etag: response.headers.get('etag') };
	let payload: unknown;
	try {
		payload = await response.json();
	} catch {
		payload = null;
	}
	if (!response.ok) {
		const value =
			payload && typeof payload === 'object' ? (payload as Record<string, unknown>) : {};
		const fieldErrors = Array.isArray(value.fieldErrors)
			? value.fieldErrors.map((entry: unknown) => {
					const item = entry && typeof entry === 'object' ? (entry as Record<string, unknown>) : {};
					return {
						field: typeof item.field === 'string' ? item.field : 'request',
						message:
							typeof item.message === 'string'
								? item.message
								: 'The service returned an incomplete validation error.'
					};
				})
			: [];
		const retry = response.headers.get('retry-after');
		const seconds =
			typeof value.retryAfterSeconds === 'number'
				? value.retryAfterSeconds
				: retry
					? Number.isFinite(Number(retry))
						? Number(retry)
						: Math.max(0, Math.ceil((Date.parse(retry) - Date.now()) / 1000))
					: null;
		throw new TimelineApiError(
			response.status,
			typeof value.code === 'string' ? value.code : 'request_failed',
			typeof value.message === 'string'
				? value.message
				: `Timelines could not complete this request (${response.status}).`,
			fieldErrors,
			seconds !== null && Number.isFinite(seconds) ? seconds : null
		);
	}
	if (!payload || typeof payload !== 'object')
		throw new TimelineApiError(
			502,
			'invalid_response',
			'Timelines returned an unexpected response. Retry without discarding your draft.'
		);
	return {
		data: payload as T,
		etag: response.headers.get('etag'),
		canWrite: response.headers.get('x-rossete-can-write-timelines') === 'true'
	};
}
export const listTimelines = (
	scope: TimelineScope,
	cursor?: string,
	q?: string,
	signal?: AbortSignal
) =>
	timelineRequest<TimelinePage<Timeline>>(path(scope, 'timelines', { cursor, q, limit: 100 }), {
		signal
	});
export const getTimeline = (scope: TimelineScope, id: string, signal?: AbortSignal) =>
	timelineRequest<Timeline>(path(scope, `timelines/${encodeURIComponent(id)}`), { signal });
export const createTimeline = (scope: TimelineScope, input: TimelineInput, key: string) =>
	timelineRequest<Timeline>(path(scope, 'timelines'), {
		method: 'POST',
		headers: { 'idempotency-key': key },
		body: JSON.stringify(input)
	});
export const updateTimeline = (
	scope: TimelineScope,
	id: string,
	input: TimelineInput,
	etag: string
) =>
	timelineRequest<Timeline>(path(scope, `timelines/${encodeURIComponent(id)}`), {
		method: 'PATCH',
		headers: { 'if-match': etag, 'content-type': 'application/merge-patch+json' },
		body: JSON.stringify(input)
	});
export const deleteTimeline = (scope: TimelineScope, id: string, etag: string) =>
	timelineRequest<void>(path(scope, `timelines/${encodeURIComponent(id)}`), {
		method: 'DELETE',
		headers: { 'if-match': etag }
	});
export const listTimelineEntries = (
	scope: TimelineScope,
	id: string,
	cursor?: string,
	signal?: AbortSignal
) =>
	timelineRequest<TimelinePage<TimelineEntry>>(
		path(scope, `timelines/${encodeURIComponent(id)}/entries`, { cursor, limit: 100 }),
		{ signal }
	);
export const saveTimelineEntry = (
	scope: TimelineScope,
	id: string,
	entryId: string | null,
	input: EntryInput,
	etag: string,
	key: string
) => {
	const { kind, ...patch } = input;
	return timelineRequest<TimelineEntry>(
		path(
			scope,
			`timelines/${encodeURIComponent(id)}/entries${entryId ? `/${encodeURIComponent(entryId)}` : ''}`
		),
		{
			method: entryId ? 'PATCH' : 'POST',
			headers: {
				'if-match': etag,
				'idempotency-key': key,
				'content-type': entryId ? 'application/merge-patch+json' : 'application/json'
			},
			body: JSON.stringify(entryId ? patch : { ...patch, kind })
		}
	);
};
export const deleteTimelineEntry = (
	scope: TimelineScope,
	id: string,
	entryId: string,
	etag: string
) =>
	timelineRequest<void>(
		path(scope, `timelines/${encodeURIComponent(id)}/entries/${encodeURIComponent(entryId)}`),
		{ method: 'DELETE', headers: { 'if-match': etag } }
	);
export const listCalendarPresets = (scope: TimelineScope) =>
	timelineRequest<{ items: CalendarPreset[] }>(
		path({ worldId: scope.worldId }, 'calendar-presets')
	);
export const saveCalendarPreset = (
	scope: TimelineScope,
	preset: CalendarPreset | null,
	name: string,
	calendar: Calendar
) =>
	timelineRequest<CalendarPreset>(
		path(
			{ worldId: scope.worldId },
			`calendar-presets${preset ? `/${encodeURIComponent(preset.id)}` : ''}`
		),
		{
			method: preset ? 'PATCH' : 'POST',
			headers: preset
				? { 'if-match': `"${preset.version}"`, 'content-type': 'application/merge-patch+json' }
				: {},
			body: JSON.stringify({ name, calendar })
		}
	);
export const deleteCalendarPreset = (scope: TimelineScope, id: string) =>
	timelineRequest<void>(
		path({ worldId: scope.worldId }, `calendar-presets/${encodeURIComponent(id)}`),
		{ method: 'DELETE' }
	);
