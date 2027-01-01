import assert from 'node:assert/strict';
import { test } from '@playwright/test';
import { getSchema, type JSONContent } from '@tiptap/core';
import { serializeText, textExtensions } from './block-text.ts';
import { documentBlocksApi } from '../api/content-blocks.ts';

test('ROS-014 both advisory APIs match saved canonical snapshots after schema hydration adds null defaults', async () => {
	const schema = getSchema(textExtensions);
	const blockId = '00000000-0000-4000-8000-000000000010';
	const raw = schema
		.nodeFromJSON({
			type: 'doc',
			content: [
				{ type: 'paragraph', content: [{ type: 'text', text: '🌹 Alys' }] },
				{ type: 'heading', attrs: { level: 2 }, content: [{ type: 'text', text: 'Moonhaven' }] },
				{
					type: 'heading',
					attrs: { level: 3, textAlign: 'center' },
					content: [{ type: 'text', text: 'Aligned heading' }]
				},
				{ type: 'codeBlock', content: [{ type: 'text', text: 'Alys is code here' }] }
			]
		})
		.toJSON() as JSONContent;
	assert.equal(raw.content?.[0].attrs?.textAlign, null);
	assert.equal(raw.content?.[1].attrs?.textAlign, null);
	assert.equal(raw.content?.[3].attrs?.language, null);
	const before = JSON.stringify(raw);
	const canonical = serializeText(raw);
	assert.equal(canonical.content?.[0].attrs, undefined);
	assert.deepEqual(canonical.content?.[1].attrs, { level: 2 });
	assert.deepEqual(canonical.content?.[2].attrs, { level: 3, textAlign: 'center' });
	assert.equal(canonical.content?.[3].attrs, undefined);
	const submitted: {
		body: { content?: JSONContent; data?: { content: JSONContent }; mode?: string };
		headers: Headers;
		signal?: AbortSignal | null;
	}[] = [];
	const originalFetch = globalThis.fetch;
	globalThis.fetch = (input, init) => {
		const url = typeof input === 'string' ? input : input instanceof URL ? input.href : input.url;
		assert.ok(typeof init?.body === 'string');
		const body = JSON.parse(init.body) as (typeof submitted)[number]['body'];
		submitted.push({ body, headers: new Headers(init?.headers), signal: init?.signal });
		return Promise.resolve(
			Response.json(
				url.endsWith('/entity-detections')
					? { blockId, snapshotHash: 'opaque', entityDetectionEnabled: true, suggestions: [] }
					: url.endsWith('/card-mention-detections')
						? { blockId, snapshotHash: 'opaque', autoLinkingEnabled: false, matches: [] }
						: { id: blockId },
				{ headers: { etag: '"blocks-2"' } }
			)
		);
	};
	try {
		const api = documentBlocksApi('world', 'document');
		const signal = new AbortController().signal;
		await api.update(blockId, { content: canonical }, '"blocks-1"');
		await api.detectEntities(blockId, raw, '"blocks-1"', signal);
		await api.detectMentions(blockId, raw, 'review', '"blocks-1"', signal);
		assert.deepEqual(submitted[1].body.content, submitted[0].body.data?.content);
		assert.deepEqual(submitted[2].body.content, submitted[0].body.data?.content);
		assert.equal(submitted[2].body.mode, 'review');
		for (const request of submitted) assert.equal(request.headers.get('If-Match'), '"blocks-1"');
		assert.equal(submitted[1].signal, signal);
		assert.equal(submitted[2].signal, signal);
		assert.equal(
			JSON.stringify(raw),
			before,
			'Advisory serialization must preserve raw coordinator snapshots and editor state.'
		);
	} finally {
		globalThis.fetch = originalFetch;
	}
});
