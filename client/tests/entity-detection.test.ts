import assert from 'node:assert/strict';
import { test } from 'node:test';
import { getSchema, type Editor, type JSONContent } from '@tiptap/core';
import { EditorState, type Transaction } from '@tiptap/pm/state';
import { textExtensions } from '../src/lib/documents/block-text.ts';

import {
	EntityDetectionCoordinator,
	entityErrorText,
	validEntityDetection,
	type EntityDetection,
	type EntityDetectionState,
	type EntitySuggestion
} from '../src/lib/documents/entity-detection.ts';

const schema = getSchema(textExtensions);
const blockId = '00000000-0000-4000-8000-000000000010';
const card = { cardId: '00000000-0000-4000-8000-000000000020', name: 'Queen Alys' };

void test('entity errors deduplicate repeated operation and field messages while preserving distinct validation details', () => {
	const text = entityErrorText(
		Object.assign(new Error('Paragraph alignment is invalid.'), {
			fieldErrors: {
				'content.attrs.textAlign': ['Paragraph alignment is invalid.'],
				unmapped: ['Reload the content collection.', 'Reload the content collection.'],
				other: ['Use a valid alignment.']
			}
		})
	);
	assert.equal(
		text,
		'Paragraph alignment is invalid. Reload the content collection. Use a valid alignment.'
	);
});

function suggestion(overrides: Partial<EntitySuggestion> = {}): EntitySuggestion {
	return {
		id: 'entity-1',
		label: 'Alys',
		kind: 'person',
		confidence: 'medium',
		resolution: 'existing_match',
		occurrences: [
			{ start: 2, end: 6, unit: 'unicodeCodePoint' },
			{ start: 11, end: 15, unit: 'unicodeCodePoint' }
		],
		existingCards: [card],
		...overrides
	};
}
function detection(suggestions = [suggestion()]): EntityDetection {
	return { blockId, snapshotHash: 'opaque-snapshot', entityDetectionEnabled: true, suggestions };
}
function deferred<T>() {
	let resolve!: (value: T) => void;
	const promise = new Promise<T>((done) => {
		resolve = done;
	});
	return { promise, resolve };
}
function setup(text = '🌹 Alys and Alys') {
	let state = EditorState.create({
		schema,
		doc: schema.nodeFromJSON({
			type: 'doc',
			content: [{ type: 'paragraph', content: [{ type: 'text', text }] }]
		})
	});
	let response = detection();
	let currentScope = 'account:world:doc:block';
	let identity = 'version-1';
	let enabled = true;
	let editable = true;
	let calls = 0;
	let reads = 0;
	let transactions = 0;
	let readAllowed = true;
	let pending: Promise<EntityDetection> | undefined;
	let lastSignal: AbortSignal | undefined;
	let last: EntityDetectionState = { busy: false, error: '', notice: '', suggestions: [] };
	let coordinator: EntityDetectionCoordinator;
	const editor = {
		get state() {
			return state;
		},
		schema,
		getJSON: (): JSONContent => state.doc.toJSON() as JSONContent,
		view: {
			composing: false,
			dispatch: (transaction: Transaction) => {
				transactions++;
				state = state.apply(transaction);
				coordinator.transaction(transaction);
			}
		}
	} as unknown as Editor;
	coordinator = new EntityDetectionCoordinator({
		editor,
		scope: () => currentScope,
		identity: () => `${currentScope}:${identity}`,
		blockId: () => blockId,
		canScan: () => editable,
		preference: () => Promise.resolve(enabled),
		detect: (_content, signal) => {
			calls++;
			lastSignal = signal;
			return pending ?? Promise.resolve(response);
		},
		readCard: () => {
			reads++;
			return readAllowed
				? Promise.resolve({ id: card.cardId, name: card.name, active: true })
				: Promise.reject(Object.assign(new Error('The Card is unavailable.'), { status: 404 }));
		},
		changed: (value) => {
			last = value;
		}
	});
	return {
		editor,
		coordinator,
		last: () => last,
		calls: () => calls,
		reads: () => reads,
		transactions: () => transactions,
		setResponse: (value: EntityDetection) => {
			response = value;
		},
		setPending: (value: Promise<EntityDetection> | undefined) => {
			pending = value;
		},
		setEnabled: (value: boolean) => {
			enabled = value;
		},
		setEditable: (value: boolean) => {
			editable = value;
		},
		setReadAllowed: (value: boolean) => {
			readAllowed = value;
		},
		setScope: (value: string) => {
			currentScope = value;
		},
		setIdentity: (value: string) => {
			identity = value;
		},
		signal: () => lastSignal,
		replace: (value: string) =>
			editor.view.dispatch(state.tr.insertText(value, 1, state.doc.content.size - 1))
	};
}

void test('response validation rejects malformed fields, duplicate IDs, invalid resolutions and oversized ranges', () => {
	assert.equal(validEntityDetection(detection(), blockId), true);
	for (const value of [
		null,
		{},
		{ ...detection(), blockId: 'other' },
		{ ...detection(), suggestions: [suggestion(), suggestion()] },
		detection([suggestion({ resolution: 'new' })]),
		detection([suggestion({ confidence: 'certain' as 'high' })]),
		detection([suggestion({ occurrences: [{ start: 0, end: 201, unit: 'unicodeCodePoint' }] })]),
		detection([suggestion({ existingCards: [{ ...card, cardId: 'invalid' }] })])
	])
		assert.equal(validEntityDetection(value, blockId), false);
});

void test('detection is read-only, groups occurrences, and explicit acceptance preserves Unicode and source label in one transaction', async () => {
	const s = setup();
	try {
		await s.coordinator.scan(true);
		assert.equal(s.transactions(), 0);
		assert.equal(s.last().suggestions[0].occurrences.length, 2);
		assert.equal(await s.coordinator.accept(s.last().suggestions[0], 1, card), true);
		assert.equal(s.transactions(), 1);
		assert.equal(s.editor.state.doc.firstChild?.lastChild?.attrs.cardId, card.cardId);
		assert.equal(s.editor.state.doc.firstChild?.lastChild?.attrs.label, 'Alys');
		assert.equal(s.editor.state.doc.firstChild?.firstChild?.text, '🌹 Alys and ');
		assert.equal(s.last().busy, false);
	} finally {
		s.coordinator.destroy();
	}
});

void test('unchanged successful snapshots and dismissals are not automatically scanned again, even after ETag acknowledgements', async () => {
	const s = setup();
	try {
		await s.coordinator.scan();
		s.coordinator.dismiss(s.last().suggestions[0]);
		s.setIdentity('version-2');
		await s.coordinator.scan();
		assert.equal(s.calls(), 1);
		await s.coordinator.scan(true);
		assert.equal(s.calls(), 2);
		assert.equal(s.last().suggestions.length, 0);
		assert.equal(s.transactions(), 0);
	} finally {
		s.coordinator.destroy();
	}
});

void test('superseded, stale-text, block-switch, and identity-switch responses cannot expose or apply suggestions', async () => {
	for (const change of ['text', 'scope', 'identity', 'cancel'] as const) {
		const s = setup();
		const waiting = deferred<EntityDetection>();
		s.setPending(waiting.promise);
		try {
			const scanning = s.coordinator.scan(true);
			await Promise.resolve();
			assert.equal(s.calls(), 1);
			if (change === 'text') s.replace('Fresh draft');
			if (change === 'scope') s.setScope('account:world:doc:other-block');
			if (change === 'identity') s.setIdentity('version-2');
			if (change === 'cancel') s.coordinator.cancel();
			waiting.resolve(detection());
			await scanning;
			assert.equal(s.last().suggestions.length, 0, change);
			assert.equal(s.last().busy, false);
			if (change === 'text' || change === 'cancel') assert.equal(s.signal()?.aborted, true);
		} finally {
			s.coordinator.destroy();
		}
	}
});

void test('IME, disabled preferences, and read-only blocks skip extraction without mutating text', async () => {
	const s = setup();
	try {
		s.editor.view.composing = true;
		await s.coordinator.scan(true);
		assert.equal(s.calls(), 0);
		s.editor.view.composing = false;
		s.setEnabled(false);
		await s.coordinator.scan(true);
		assert.match(s.last().notice, /disabled/);
		assert.equal(s.calls(), 0);
		s.setEnabled(true);
		s.setEditable(false);
		await s.coordinator.scan(true);
		assert.equal(s.calls(), 0);
		assert.equal(s.transactions(), 0);
	} finally {
		s.coordinator.destroy();
	}
});

void test('offline skips detection and preserves the draft', async () => {
	const original = Object.getOwnPropertyDescriptor(globalThis, 'navigator');
	Object.defineProperty(globalThis, 'navigator', { configurable: true, value: { onLine: false } });
	const s = setup();
	try {
		await s.coordinator.scan(true);
		assert.equal(s.calls(), 0);
		assert.match(s.last().notice, /offline/);
		assert.equal(s.transactions(), 0);
	} finally {
		s.coordinator.destroy();
		if (original) Object.defineProperty(globalThis, 'navigator', original);
		else Reflect.deleteProperty(globalThis, 'navigator');
	}
});

void test('excluded code, URLs, out-of-bounds and existing mention ranges fail safely', async () => {
	for (const [text, range] of [
		['https://alys.test', [0, 4]],
		['Alys', [0, 20]]
	] as const) {
		const s = setup(text);
		try {
			s.setResponse(
				detection([
					suggestion({
						occurrences: [{ start: range[0], end: range[1], unit: 'unicodeCodePoint' }]
					})
				])
			);
			await s.coordinator.scan(true);
			assert.match(s.last().error, /invalid entity suggestions/);
			assert.equal(s.last().suggestions.length, 0);
			assert.equal(s.transactions(), 0);
		} finally {
			s.coordinator.destroy();
		}
	}
});

void test('read errors retain suggestions and newly created Cards can be retried without creating another Card', async () => {
	const s = setup();
	try {
		s.setResponse(detection([suggestion({ resolution: 'new', existingCards: [] })]));
		await s.coordinator.scan(true);
		const entity = s.last().suggestions[0];
		s.coordinator.registerCreated(entity, card);
		s.setReadAllowed(false);
		assert.equal(await s.coordinator.accept(entity, 0, card), false);
		assert.match(s.last().error, /Card is unavailable/);
		assert.equal(s.last().suggestions.length, 1);
		assert.equal(s.transactions(), 0);
		s.setReadAllowed(true);
		assert.equal(await s.coordinator.accept(entity, 0, card), true);
		assert.equal(s.reads(), 2);
		assert.equal(s.transactions(), 1);
	} finally {
		s.coordinator.destroy();
	}
});

void test('stale suggestions and unoffered Cards cannot silently insert a mention', async () => {
	const s = setup();
	try {
		await s.coordinator.scan(true);
		const entity = s.last().suggestions[0];
		assert.equal(
			await s.coordinator.accept(entity, 0, {
				...card,
				cardId: '00000000-0000-4000-8000-000000000099'
			}),
			false
		);
		s.replace('Changed source');
		assert.equal(await s.coordinator.accept(entity, 0, card), false);
		assert.equal(s.reads(), 0);
		assert.equal(s.transactions(), 1);
	} finally {
		s.coordinator.destroy();
	}
});

void test('empty successes are cached and provider failures retain safe retry and validation guidance', async () => {
	const s = setup();
	try {
		s.setResponse(detection([]));
		await s.coordinator.scan();
		await s.coordinator.scan();
		assert.equal(s.calls(), 1);
		assert.match(s.last().notice, /No entity suggestions/);
		const error = Object.assign(new Error('Provider unavailable.'), {
			status: 503,
			fieldErrors: { unexpected: ['Try a smaller block.'], malformed: true },
			retryAfterSeconds: 30
		});
		s.setPending(Promise.reject(error));
		await s.coordinator.scan(true);
		assert.match(s.last().error, /keep writing and saving/);
		assert.match(s.last().error, /Try a smaller block/);
		assert.match(s.last().error, /incomplete validation details/);
		assert.match(s.last().error, /30 seconds/);
		assert.equal(s.transactions(), 0);
		assert.match(entityErrorText(null), /Try again/);
	} finally {
		s.coordinator.destroy();
	}
});
