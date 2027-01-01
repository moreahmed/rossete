import assert from 'node:assert/strict';
import { test } from 'node:test';
import {
	CanvasApiError,
	archiveCanvas,
	createCanvas,
	getCanvas,
	getCanvasScene,
	listCanvases,
	replaceCanvasScene,
	restoreCanvas,
	updateCanvas,
	type Canvas,
	type CanvasScene
} from '../src/lib/api/canvases.ts';
import { resolveCanvasCardReferences } from '../src/lib/canvases/card-references.ts';
import { emptyCanvasScene, validateCanvasScene } from '../src/lib/canvases/scene.ts';
import {
	createCanvasSceneSyncAdapter,
	CANVAS_SCENE_RESOURCE_TYPE
} from '../src/lib/sync/adapters/canvas.ts';
import type { PendingOperationRow } from '../src/lib/sync/types.ts';

const canvas: Canvas = {
	id: 'f28f6a24-e291-4e50-a216-dcc691101620',
	worldId: '4ae93d10-76cf-43f3-ae75-3da705511d08',
	name: 'First Canvas',
	description: null,
	createdBy: 'ad4d45a2-9220-4c50-8f08-1e08ef1bc060',
	updatedBy: 'ad4d45a2-9220-4c50-8f08-1e08ef1bc060',
	createdAt: '2026-01-01T00:00:00Z',
	updatedAt: '2026-01-01T00:00:00Z',
	metadataVersion: 1,
	sceneVersion: 1
};

function jsonResponse(value: unknown, etag?: string, status = 200): Response {
	return new Response(JSON.stringify(value), {
		status,
		headers: { 'content-type': 'application/json', ...(etag ? { etag } : {}) }
	});
}

void test('Canvas list uses the contract query names and returns opaque cursors', async () => {
	const previous = globalThis.fetch;
	let requestedUrl = '';
	globalThis.fetch = async (input) => {
		requestedUrl = String(input);
		return jsonResponse({ items: [canvas], nextCursor: 'opaque-cursor' });
	};
	try {
		const result = await listCanvases(canvas.worldId, { q: 'old map', limit: 100 });
		assert.equal(
			new URL(requestedUrl, 'http://localhost').pathname,
			`/api/v1/worlds/${canvas.worldId}/canvases`
		);
		assert.equal(new URL(requestedUrl, 'http://localhost').searchParams.get('q'), 'old map');
		assert.equal(new URL(requestedUrl, 'http://localhost').searchParams.get('limit'), '100');
		assert.equal(new URL(requestedUrl, 'http://localhost').searchParams.get('query'), null);
		assert.equal(new URL(requestedUrl, 'http://localhost').searchParams.get('status'), null);
		assert.equal(result.data.nextCursor, 'opaque-cursor');
	} finally {
		globalThis.fetch = previous;
	}
});

void test('archived Canvas listing sends the contract status filter', async () => {
	const previous = globalThis.fetch;
	let requestedUrl = '';
	globalThis.fetch = async (input) => {
		requestedUrl = String(input);
		return jsonResponse({ items: [canvas], nextCursor: null });
	};
	try {
		await listCanvases(canvas.worldId, { status: 'archived' });
		assert.equal(new URL(requestedUrl, 'http://localhost').searchParams.get('status'), 'archived');
	} finally {
		globalThis.fetch = previous;
	}
});

void test('Canvas creation, metadata updates, and archive send idempotency and If-Match headers', async () => {
	const previous = globalThis.fetch;
	const requests: { url: string; method: string; headers: Headers; body: unknown }[] = [];
	globalThis.fetch = async (input, init) => {
		requests.push({
			url: String(input),
			method: init?.method ?? 'GET',
			headers: new Headers(init?.headers),
			body: init?.body ? JSON.parse(String(init.body)) : null
		});
		if (init?.method === 'DELETE') return new Response(null, { status: 204 });
		return jsonResponse(canvas, '"metadata-v1"');
	};
	try {
		await createCanvas(
			canvas.worldId,
			{ name: canvas.name },
			'e7a52319-5fbb-4fab-91c0-466010f04109'
		);
		await updateCanvas(canvas.worldId, canvas.id, { name: 'Renamed' }, '"metadata-v1"');
		await archiveCanvas(canvas.worldId, canvas.id, '"metadata-v2"');
		assert.equal(requests[0].method, 'POST');
		assert.equal(
			requests[0].headers.get('idempotency-key'),
			'e7a52319-5fbb-4fab-91c0-466010f04109'
		);
		assert.equal(requests[1].headers.get('if-match'), '"metadata-v1"');
		assert.equal(requests[1].headers.get('content-type'), 'application/merge-patch+json');
		assert.deepEqual(requests[1].body, { name: 'Renamed' });
		assert.equal(requests[2].method, 'DELETE');
		assert.equal(requests[2].headers.get('if-match'), '"metadata-v2"');
	} finally {
		globalThis.fetch = previous;
	}
});

void test('restore fetches no metadata itself and sends the supplied metadata ETag', async () => {
	const previous = globalThis.fetch;
	const requests: { method: string; url: string; headers: Headers }[] = [];
	globalThis.fetch = async (input, init) => {
		requests.push({
			method: init?.method ?? 'GET',
			url: String(input),
			headers: new Headers(init?.headers)
		});
		return jsonResponse(canvas, '"metadata-v8"');
	};
	try {
		const metadata = await getCanvas(canvas.worldId, canvas.id);
		assert.equal(metadata.etag, '"metadata-v8"');
		if (!metadata.etag) throw new Error('The test metadata response did not include its ETag.');
		await restoreCanvas(canvas.worldId, canvas.id, metadata.etag);
		assert.equal(requests[0].method, 'GET');
		assert.equal(requests[1].method, 'POST');
		assert.equal(
			new URL(requests[1].url, 'http://localhost').pathname,
			`/api/v1/worlds/${canvas.worldId}/canvases/${canvas.id}/restore`
		);
		assert.equal(requests[1].headers.get('if-match'), '"metadata-v8"');
	} finally {
		globalThis.fetch = previous;
	}
});

void test('Card reference labels only include authorized active same-World Card reads', async () => {
	const previous = globalThis.fetch;
	const accessibleId = '11111111-1111-4111-8111-111111111111';
	const hiddenId = '22222222-2222-4222-8222-222222222222';
	const otherWorldId = '33333333-3333-4333-8333-333333333333';
	const requestedPaths: string[] = [];
	globalThis.fetch = async (input) => {
		const url = new URL(String(input), 'http://localhost');
		requestedPaths.push(url.pathname);
		if (url.pathname.endsWith(`/${hiddenId}`)) {
			return jsonResponse({ code: 'not_found', message: 'Secret card name' }, undefined, 404);
		}
		return jsonResponse({
			id: url.pathname.endsWith(`/${otherWorldId}`) ? otherWorldId : accessibleId,
			worldId: url.pathname.endsWith(`/${otherWorldId}`) ? otherWorldId : canvas.worldId,
			name: url.pathname.endsWith(`/${otherWorldId}`) ? 'Other World secret' : 'Canonical name',
			status: 'active'
		});
	};
	try {
		const scene = emptyCanvasScene(canvas.id);
		scene.elements = [accessibleId, accessibleId, hiddenId, otherWorldId].map((cardId, index) => ({
			id: `element-${index}`,
			type: 'card' as const,
			x: index * 10,
			y: 0,
			card: { cardId, labelOverride: 'Stale untrusted label' }
		}));
		const references = await resolveCanvasCardReferences(canvas.worldId, scene);
		assert.deepEqual(references.names, { [accessibleId]: 'Canonical name' });
		assert.equal(references.unavailableCount, 2);
		assert.equal(requestedPaths.length, 3);
		assert.ok(
			requestedPaths.every((path) => path.startsWith(`/api/v1/worlds/${canvas.worldId}/cards/`))
		);
		assert.equal(JSON.stringify(references).includes('Secret'), false);
	} finally {
		globalThis.fetch = previous;
	}
});

void test('Card lookup failures are surfaced separately from inaccessible references', async () => {
	const previous = globalThis.fetch;
	globalThis.fetch = async () =>
		jsonResponse(
			{ code: 'service_unavailable', message: 'Card service unavailable' },
			undefined,
			503
		);
	try {
		const scene = emptyCanvasScene(canvas.id);
		scene.elements = [
			{
				id: 'element-card',
				type: 'card',
				x: 0,
				y: 0,
				card: { cardId: '11111111-1111-4111-8111-111111111111' }
			}
		];
		const references = await resolveCanvasCardReferences(canvas.worldId, scene);
		assert.deepEqual(references.names, {});
		assert.equal(references.unavailableCount, 0);
		assert.equal(references.lookupErrorCount, 1);
	} finally {
		globalThis.fetch = previous;
	}
});

void test('Canvas scene replacement carries the exact strong scene ETag', async () => {
	const previous = globalThis.fetch;
	let request: { method: string; headers: Headers; body: CanvasScene | null } | null = null;
	globalThis.fetch = async (_input, init) => {
		request = {
			method: init?.method ?? 'GET',
			headers: new Headers(init?.headers),
			body: init?.body ? (JSON.parse(String(init.body)) as CanvasScene) : null
		};
		return jsonResponse(emptyCanvasScene(canvas.id, 2), '"scene-v2"');
	};
	try {
		const scene = emptyCanvasScene(canvas.id);
		const saved = await replaceCanvasScene(canvas.worldId, canvas.id, scene, '"scene-v1"');
		assert.equal(request?.method, 'PUT');
		assert.equal(request?.headers.get('if-match'), '"scene-v1"');
		assert.equal(request?.headers.get('content-type'), 'application/json');
		assert.deepEqual(request?.body, scene);
		assert.equal(saved.etag, '"scene-v2"');
	} finally {
		globalThis.fetch = previous;
	}
});

void test('Canvas scene API errors preserve the contract field error map and stale status', async () => {
	const previous = globalThis.fetch;
	globalThis.fetch = async () =>
		jsonResponse(
			{
				code: 'stale_version',
				message: 'Scene changed',
				fieldErrors: { elements: ['Invalid element'] }
			},
			'"scene-v2"',
			412
		);
	try {
		await assert.rejects(
			replaceCanvasScene(canvas.worldId, canvas.id, emptyCanvasScene(canvas.id), '"scene-v1"'),
			(error: unknown) => {
				assert.ok(error instanceof CanvasApiError);
				assert.equal(error.status, 412);
				assert.deepEqual(error.fieldErrors, { elements: ['Invalid element'] });
				assert.equal(error.etag, '"scene-v2"');
				return true;
			}
		);
	} finally {
		globalThis.fetch = previous;
	}
});

void test('Canvas scene validation blocks excessive and out-of-bounds content without truncation', () => {
	const scene = emptyCanvasScene(canvas.id);
	scene.elements.push({
		id: '3f5c3f9f-446c-4356-b675-9c9644eb4620',
		type: 'text',
		x: 1_000_001,
		y: 0,
		text: { text: 'Draft' }
	});
	assert.match(validateCanvasScene(scene) ?? '', /bounds/);
	scene.elements = Array.from({ length: 2001 }, (_, index) => ({
		id: `element-${index}`,
		type: 'text' as const,
		x: 0,
		y: 0
	}));
	assert.match(validateCanvasScene(scene) ?? '', /2,000 elements/);
});

void test('scene adapter rejects a stale strong ETag before sending a replacement', async () => {
	const previous = globalThis.fetch;
	const methods: string[] = [];
	globalThis.fetch = async (_input, init) => {
		methods.push(init?.method ?? 'GET');
		return jsonResponse(emptyCanvasScene(canvas.id, 4), '"scene-v4"');
	};
	const operation = {
		operationId: 'operation',
		accountId: canvas.createdBy,
		worldId: canvas.worldId,
		resourceKey: 'resource',
		resourceType: CANVAS_SCENE_RESOURCE_TYPE,
		resourceId: canvas.id,
		sequence: 1,
		operationType: 'replace-scene',
		payload: emptyCanvasScene(canvas.id),
		baseVersion: '"scene-v3"',
		idempotencyKey: null,
		createdAt: '',
		attemptCount: 0,
		nextAttemptAt: null,
		status: 'queued',
		lastErrorCode: null,
		lastErrorMessage: null
	} satisfies PendingOperationRow;
	try {
		await assert.rejects(
			createCanvasSceneSyncAdapter().submit(operation, new AbortController().signal),
			{
				status: 412
			}
		);
		assert.deepEqual(methods, ['GET']);
	} finally {
		globalThis.fetch = previous;
	}
});

void test('scene adapter writes the base scene version and exact If-Match ETag', async () => {
	const previous = globalThis.fetch;
	const requests: { method: string; headers: Headers; body: CanvasScene | null }[] = [];
	globalThis.fetch = async (_input, init) => {
		requests.push({
			method: init?.method ?? 'GET',
			headers: new Headers(init?.headers),
			body: init?.body ? (JSON.parse(String(init.body)) as CanvasScene) : null
		});
		if (init?.method === 'PUT') return jsonResponse(emptyCanvasScene(canvas.id, 5), '"scene-v5"');
		return jsonResponse(emptyCanvasScene(canvas.id, 4), '"scene-v4"');
	};
	const operation = {
		operationId: 'operation',
		accountId: canvas.createdBy,
		worldId: canvas.worldId,
		resourceKey: 'resource',
		resourceType: CANVAS_SCENE_RESOURCE_TYPE,
		resourceId: canvas.id,
		sequence: 1,
		operationType: 'replace-scene',
		payload: emptyCanvasScene(canvas.id, 1),
		baseVersion: '"scene-v4"',
		idempotencyKey: null,
		createdAt: '',
		attemptCount: 0,
		nextAttemptAt: null,
		status: 'queued',
		lastErrorCode: null,
		lastErrorMessage: null
	} satisfies PendingOperationRow;
	try {
		const ack = await createCanvasSceneSyncAdapter().submit(
			operation,
			new AbortController().signal
		);
		assert.deepEqual(
			requests.map((request) => request.method),
			['GET', 'PUT']
		);
		assert.equal(requests[1].headers.get('if-match'), '"scene-v4"');
		assert.equal(requests[1].body?.sceneVersion, 4);
		assert.equal(ack.serverVersion, '"scene-v5"');
	} finally {
		globalThis.fetch = previous;
	}
});

void test('Canvas scene validation rejects cyclic and over-nested groups', () => {
	const scene = emptyCanvasScene(canvas.id);
	scene.groups = [
		{ id: 'group-a', name: 'A', childIds: ['group-b'] },
		{ id: 'group-b', name: 'B', childIds: ['group-a'] }
	];
	assert.match(validateCanvasScene(scene) ?? '', /cycle/);
	scene.groups = Array.from({ length: 9 }, (_, index) => ({
		id: `group-${index}`,
		name: `Group ${index}`,
		childIds: index === 8 ? ['leaf'] : [`group-${index + 1}`]
	}));
	scene.elements = [{ id: 'leaf', type: 'text', x: 0, y: 0, text: { text: 'leaf' } }];
	assert.match(validateCanvasScene(scene) ?? '', /8-level nesting limit/);
});
