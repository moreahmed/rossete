/* eslint @typescript-eslint/require-await: "off" -- Fetch doubles return immediate asynchronous results. */
import assert from 'node:assert/strict';
import { test } from 'node:test';
import {
	CardApiError,
	type Card,
	type CardResult,
	type ContentBlock
} from '../src/lib/api/cards.ts';
import { saveCardChanges } from '../src/lib/cards/save.ts';
import {
	cardToForm,
	cleanAliases,
	emptyCardForm,
	normalizeCardForm,
	mapCardFieldErrors,
	validateCardForm
} from '../src/lib/cards/form.ts';
import { canEditBlock } from '../src/lib/cards/blocks.ts';

const id = (n: number) => `${String(n).padStart(8, '0')}-1111-4111-8111-111111111111`;
const block = (n: number, text = 'Text'): ContentBlock => ({
	id: id(n),
	type: 'text',
	schemaVersion: 1,
	data: { text }
});
const card = (blocks: ContentBlock[] = []): Card => ({
	id: id(1),
	worldId: id(2),
	name: 'Card',
	aliases: [],
	typeId: null,
	subtypeId: null,
	parentDocumentId: null,
	coverImage: null,
	properties: {},
	contentBlocks: blocks,
	status: 'active',
	createdAt: '',
	updatedAt: '',
	version: 1
});

void test('aliases normalize NFC, reject Unicode duplicates and own name, count code points', () => {
	const form = emptyCardForm();
	form.name = 'Card';
	form.aliases = ['  Cafe\u0301  ', 'CAF\u00c9'];
	assert.deepEqual(cleanAliases(form), ['Caf\u00e9', 'CAF\u00c9']);
	assert.match(validateCardForm(form, null, 'create').aliases, /duplicates/);
	form.aliases = ['cArD'];
	assert.match(validateCardForm(form, null, 'create').aliases, /differ/);
	form.aliases = ['i', '\u0131'];
	assert.equal(validateCardForm(form, null, 'create').aliases, undefined);
	form.aliases = ['Stra\u00dfe', 'STRASSE'];
	assert.match(validateCardForm(form, null, 'create').aliases, /duplicates/);
	form.aliases = ['\u{1f600}'.repeat(100)];
	assert.equal(validateCardForm(form, null, 'create').aliases, undefined);
	form.aliases = ['\u{1f600}'.repeat(101)];
	assert.match(validateCardForm(form, null, 'create').aliases, /100/);
});

void test('future block schemas survive form and draft roundtrips and unrelated saves', () => {
	const future = { ...block(3), schemaVersion: 42, data: { future: ['opaque'] } };
	const original = card([future]);
	const form = normalizeCardForm(cardToForm(original));
	assert.deepEqual(form.contentBlocks, [future]);
	assert.equal(canEditBlock(future), false);
	form.name = 'New name';
	assert.deepEqual(validateCardForm(form, null, 'edit', original), {});
});

void test('block saves chain ETags and retain confirmed IDs and remaining draft across failure/retry', async () => {
	const originalFetch = globalThis.fetch;
	let server = card([block(3), block(4)]);
	let etag = '"1"';
	const calls: {
		method: string;
		path: string;
		body: unknown;
		etag: string | null;
	}[] = [];
	let fail = true;
	globalThis.fetch = async (url, init) => {
		assert.equal(typeof url, 'string');
		const path = url as string;
		const method = init?.method ?? 'GET';
		const body = init?.body
			? (JSON.parse(init.body as string) as Partial<Card> & ContentBlock & { blockIds: string[] })
			: ({} as Partial<Card> & ContentBlock & { blockIds: string[] });
		const headers = new Headers(init?.headers);
		calls.push({ method, path, body, etag: headers.get('if-match') });
		assert.equal(headers.get('if-match'), etag);
		if (fail && path.endsWith('/content-block-order')) {
			fail = false;
			return Response.json({ code: 'invalid_block_order', message: 'Try again' }, { status: 422 });
		}
		if (method === 'DELETE')
			server.contentBlocks = server.contentBlocks.filter((b) => !path.endsWith(b.id));
		else if (method === 'POST') {
			assert.equal(body.id, undefined);
			assert.equal(body.schemaVersion, 1);
			server.contentBlocks.push({ ...body, id: id(9) });
		} else if (method === 'PUT')
			server.contentBlocks = body.blockIds.map((key: string) =>
				server.contentBlocks.find((b) => b.id === key)!
			);
		else if (path.includes('/content-blocks/'))
			server.contentBlocks = server.contentBlocks.map((b) =>
				path.endsWith(b.id) ? { ...body, id: b.id } : b
			);
		else server = { ...server, ...body };
		server.version++;
		etag = `"${server.version}"`;
		return method === 'DELETE'
			? new Response(null, { status: 204, headers: { etag } })
			: Response.json(server, { status: method === 'POST' ? 201 : 200, headers: { etag } });
	};
	let confirmed = card([block(3), block(4)]);
	let version = '"1"';
	let desired = [block(5, 'New'), block(3, 'Edited')];
	const onConfirmed = async (result: CardResult, blocks: ContentBlock[]) => {
		confirmed = result.card;
		version = result.etag!;
		desired = blocks;
	};
	try {
		await assert.rejects(
			saveCardChanges({
				worldId: id(2),
				card: confirmed,
				etag: version,
				patch: { aliases: ['Alias'] },
				blocks: desired,
				onConfirmed
			}),
			CardApiError
		);
		assert.equal(version, '"5"');
		assert.equal(desired[0].id, id(9));
		assert.equal(desired[1].data.text, 'Edited');
		await saveCardChanges({
			worldId: id(2),
			card: confirmed,
			etag: version,
			patch: {},
			blocks: desired,
			onConfirmed
		});
		assert.equal(calls.filter((c) => c.method === 'POST').length, 1);
		assert.deepEqual(
			server.contentBlocks.map((b) => b.id),
			[id(9), id(3)]
		);
	} finally {
		globalThis.fetch = originalFetch;
	}
});

void test('stale block save keeps local draft and never advances its baseline', async () => {
	const originalFetch = globalThis.fetch;
	const desired = [block(3, 'Local')];
	let confirmed = false;
	globalThis.fetch = async () =>
		Response.json({ code: 'card_version_conflict', message: 'Changed' }, { status: 412 });
	try {
		await assert.rejects(
			saveCardChanges({
				worldId: id(2),
				card: card([block(3)]),
				etag: '"1"',
				patch: {},
				blocks: desired,
				onConfirmed: async () => {
					confirmed = true;
				}
			}),
			(e: unknown) => e instanceof CardApiError && e.status === 412
		);
		assert.equal(confirmed, false);
		assert.equal(desired[0].data.text, 'Local');
	} finally {
		globalThis.fetch = originalFetch;
	}
});

void test('block validation fields point to the affected block while unknown fields remain general', async () => {
	const originalFetch = globalThis.fetch;
	const original = card([block(3)]);
	const form = cardToForm(original);
	form.contentBlocks[0].data.text = 'Edited';
	globalThis.fetch = async () =>
		Response.json(
			{
				code: 'invalid_block_data',
				message: 'Invalid',
				fieldErrors: [
					{ field: 'data.text', message: 'Text is invalid' },
					{ field: 'hidden', message: 'Unknown field' }
				]
			},
			{ status: 422 }
		);
	try {
		await assert.rejects(
			saveCardChanges({
				worldId: id(2),
				card: original,
				etag: '"1"',
				patch: {},
				blocks: form.contentBlocks,
				onConfirmed: async () => {}
			}),
			(error: unknown) => {
				assert.ok(error instanceof CardApiError);
				const result = mapCardFieldErrors(error.fieldErrors, [], form);
				assert.equal(result.mapped['block.0'], 'Text is invalid');
				assert.deepEqual(result.unmapped, ['hidden: Unknown field']);
				return true;
			}
		);
	} finally {
		globalThis.fetch = originalFetch;
	}
});
