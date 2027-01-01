import assert from 'node:assert/strict';
import { test } from 'node:test';
import {
	earthCalendar,
	genericCalendar,
	validateDate,
	instant,
	timelineError
} from '../src/lib/timelines/domain.ts';
import {
	TimelineApiError,
	getTimeline,
	saveTimelineEntry,
	type Timeline,
	type EntryInput
} from '../src/lib/api/timelines.ts';
const timeline: Timeline = {
	id: 't',
	worldId: 'w',
	name: 'History',
	timeMode: 'linear',
	calendar: earthCalendar(),
	eras: [],
	version: 1,
	createdAt: '',
	updatedAt: ''
};
void test('date precision, Gregorian century leap years, custom month/hour bounds', () => {
	assert.equal(
		validateDate(
			{ year: 2000, month: 2, day: 29, precision: 'day' },
			earthCalendar(),
			[],
			'linear'
		),
		''
	);
	assert.notEqual(
		validateDate(
			{ year: 1900, month: 2, day: 29, precision: 'day' },
			earthCalendar(),
			[],
			'linear'
		),
		''
	);
	assert.notEqual(
		validateDate({ year: 1, month: 1, precision: 'year' }, earthCalendar(), [], 'linear'),
		''
	);
	assert.equal(validateDate({ year: 1, precision: 'year' }, genericCalendar(), [], 'linear'), '');
	const custom = {
		...genericCalendar(),
		kind: 'custom' as const,
		hoursPerDay: 3,
		months: [{ name: 'Moon', days: 5 }]
	};
	assert.notEqual(
		validateDate({ year: 1, month: 1, day: 6, precision: 'day' }, custom, [], 'linear'),
		''
	);
	assert.notEqual(
		validateDate({ year: 1, month: 1, day: 5, hour: 3, precision: 'hour' }, custom, [], 'linear'),
		''
	);
});
void test('cyclical years remain separated and partial intervals include complete years', () => {
	const cyclic = {
		...timeline,
		timeMode: 'cyclical' as const,
		eras: [
			{ id: 'a', timelineId: 't', name: 'First', startYear: 1, endYear: 10, position: 0 },
			{ id: 'b', timelineId: 't', name: 'Second', startYear: 1, endYear: 10, position: 1 }
		]
	};
	assert.ok(
		instant({ year: 1, eraId: 'b', precision: 'year' }, cyclic) >
			instant({ year: 10, eraId: 'a', precision: 'year' }, cyclic, true)
	);
	assert.ok(
		instant({ year: 2000, precision: 'year' }, timeline, true) >
			instant({ year: 2000, month: 12, day: 31, precision: 'day' }, timeline)
	);
});
void test('errors preserve mapped, unmapped, and missing validation details', () => {
	const result = timelineError(
		new TimelineApiError(412, 'stale', 'Changed', [
			{ field: 'date.year', message: 'Invalid year' },
			{ field: 'unknown', message: 'Permission changed' }
		])
	);
	assert.equal(result.stale, true);
	assert.equal(result.fields['date.year'], 'Invalid year');
	assert.equal(result.fields.unknown, 'Permission changed');
	assert.match(timelineError(new Error('private')).message, /unexpected/);
});
void test('embedded API forwards document context, aggregate ETag and capability header', async () => {
	const previous = globalThis.fetch;
	const requests: { url: string; init?: RequestInit }[] = [];
	globalThis.fetch = (url, init) => {
		requests.push({
			url: typeof url === 'string' ? url : url instanceof URL ? url.href : url.url,
			init
		});
		return Promise.resolve(
			new Response(JSON.stringify(timeline), {
				headers: { etag: '"12"', 'x-rossete-can-write-timelines': 'true' }
			})
		);
	};
	try {
		const read = await getTimeline({ worldId: 'w', documentId: 'doc' }, 't');
		assert.equal(read.canWrite, true);
		assert.equal(read.etag, '"12"');
		assert.match(requests[0].url, /documentId=doc/);
		const input: EntryInput = {
			kind: 'event',
			name: 'Founded',
			date: { year: 1, precision: 'year' },
			description: null,
			imageMediaId: null,
			color: null,
			icon: null,
			cardIds: [],
			displayOrder: 0
		};
		await saveTimelineEntry(
			{ worldId: 'w', documentId: 'doc' },
			't',
			'entry',
			input,
			'"12"',
			'key'
		);
		assert.equal(new Headers(requests[1].init?.headers).get('if-match'), '"12"');
		assert.equal(
			(JSON.parse(requests[1].init?.body as string) as Record<string, unknown>).kind,
			undefined
		);
	} finally {
		globalThis.fetch = previous;
	}
});
