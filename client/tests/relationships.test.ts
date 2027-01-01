import assert from 'node:assert/strict';
import { test } from 'node:test';
import { CardApiError } from '../src/lib/api/cards.ts';
import {
	createRelationship,
	deleteRelationship,
	listRelationships,
	updateRelationship
} from '../src/lib/api/relationships.ts';
import { relationshipError, validateRelationship } from '../src/lib/cards/relationships.ts';

void test('relationship validation handles self-links, blank labels and Unicode length', () => {
	assert.deepEqual(
		validateRelationship(
			{
				targetCardId: 'target',
				type: ' x ',
				direction: 'directed',
				description: '🌹'.repeat(2000)
			},
			'source'
		),
		{}
	);
	const errors = validateRelationship(
		{ targetCardId: 'source', type: ' ', direction: 'directed', description: 'x'.repeat(2001) },
		'source'
	);
	assert.deepEqual(Object.keys(errors).sort(), ['description', 'targetCardId', 'type']);
});

void test('relationship errors retain mapped fields and expose every unmapped detail', () => {
	const result = relationshipError(
		new CardApiError(422, 'invalid', 'Check values.', [
			{ field: 'targetCardId', message: 'Select a Card.' },
			{ field: 'hidden', message: 'Permission context changed.' },
			{ field: 'request', message: 'Incomplete validation detail.' }
		])
	);
	assert.equal(result.fields.targetCardId, 'Select a Card.');
	assert.match(result.message, /Permission context changed/);
	assert.match(result.message, /Incomplete validation detail/);
	assert.equal(
		relationshipError(new Error('secret')).message,
		'An unexpected error occurred. Try again.'
	);
});

void test('API preserves direction, target, pagination, idempotency and If-Match preconditions', async () => {
	const previousFetch = globalThis.fetch;
	const requests: { url: string; method: string; headers: Headers; body: unknown }[] = [];
	globalThis.fetch = (url, init) => {
		requests.push({
			url: typeof url === 'string' ? url : url instanceof URL ? url.href : url.url,
			method: init?.method ?? 'GET',
			headers: new Headers(init?.headers),
			body: typeof init?.body === 'string' ? JSON.parse(init.body) : null
		});
		return Promise.resolve(
			new Response(
				init?.method === 'DELETE'
					? null
					: JSON.stringify({ items: [], nextCursor: null, version: 1 }),
				{ status: init?.method === 'DELETE' ? 204 : 200 }
			)
		);
	};
	try {
		const input = {
			targetCardId: 'target',
			type: 'member of',
			direction: 'undirected' as const,
			description: null
		};
		await listRelationships('world', 'card', {
			cursor: 'opaque+cursor',
			type: 'member of',
			direction: 'undirected',
			limit: 25
		});
		assert.equal(
			new URL(requests[0].url, 'https://example.test').searchParams.get('cursor'),
			'opaque+cursor'
		);
		await createRelationship('world', 'card', input, 'stable-retry-key');
		assert.equal(requests[1].headers.get('idempotency-key'), 'stable-retry-key');
		await updateRelationship('world', 'relationship', input, '"7"');
		assert.equal(requests[2].headers.get('if-match'), '"7"');
		assert.equal(requests[2].headers.get('content-type'), 'application/merge-patch+json');
		assert.deepEqual(requests[2].body, input);
		await deleteRelationship('world', 'relationship', '"8"');
		assert.equal(requests[3].headers.get('if-match'), '"8"');
	} finally {
		globalThis.fetch = previousFetch;
	}
});
