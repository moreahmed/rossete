import assert from 'node:assert/strict';
import { test } from 'node:test';
import { getSchema, type Editor, type JSONContent } from '@tiptap/core';
import { EditorState, TextSelection } from '@tiptap/pm/state';
import { textExtensions } from '../src/lib/documents/block-text.ts';
import {
	AutoMentionCoordinator,
	applyMentionMatches,
	mapMentionMatch,
	mentionProjection,
	type AutoMentionState,
	type MentionDetection,
	type MentionMatch
} from '../src/lib/documents/auto-mentions.ts';

const schema = getSchema(textExtensions);
const cardId = '00000000-0000-4000-8000-000000000001';
const candidate = { cardId, label: 'Alys', matchKind: 'name' as const };
const match = (start: number, end: number, matchedText = 'Alys'): MentionMatch => ({
	range: { start, end, unit: 'unicodeCodePoint' },
	matchedText,
	resolution: 'unique',
	candidates: [candidate]
});
function document(content: object[]) {
	return schema.nodeFromJSON({ type: 'doc', content });
}
function fakeEditor(text = 'Alys') {
	let state = EditorState.create({
		schema,
		doc: document([{ type: 'paragraph', content: [{ type: 'text', text }] }])
	});
	let transactions = 0;
	const editor = {
		get state() {
			return state;
		},
		schema,
		getJSON: (): JSONContent => state.doc.toJSON() as JSONContent,
		view: {
			composing: false,
			dispatch: (transaction: Parameters<EditorState['apply']>[0]) => {
				transactions++;
				state = state.apply(transaction);
			}
		}
	} as unknown as Editor;
	return { editor, transactions: () => transactions };
}

void test('projection maps scalar offsets across formatting and all excluded nodes', () => {
	const doc = document([
		{
			type: 'paragraph',
			content: [
				{ type: 'text', text: '🌹 Al' },
				{ type: 'text', text: 'ys', marks: [{ type: 'bold' }] },
				{ type: 'cardMention', attrs: { cardId, label: 'Existing' } },
				{ type: 'hardBreak' },
				{ type: 'text', text: 'Alys', marks: [{ type: 'code' }] },
				{ type: 'text', text: 'Alys', marks: [{ type: 'link', attrs: { href: '/card' } }] }
			]
		},
		{ type: 'horizontalRule' },
		{ type: 'codeBlock', content: [{ type: 'text', text: 'Alys' }] },
		{ type: 'heading', attrs: { level: 2 }, content: [{ type: 'text', text: 'Alys' }] }
	]);
	assert.equal(
		mentionProjection(doc)
			.map((point) => point.text)
			.join(''),
		'🌹 Alys\ufffc\nAlysAlys\n\nAlys\nAlys\n'
	);
	assert.deepEqual(mapMentionMatch(doc, match(2, 6)), { from: 4, to: 8 });
	assert.equal(mapMentionMatch(doc, match(8, 12)), undefined);
	assert.equal(mapMentionMatch(doc, match(12, 16)), undefined);
	assert.equal(mapMentionMatch(doc, match(18, 22)), undefined);
	assert.equal(mapMentionMatch(doc, match(0, 6)), undefined);
});

void test('batch conversion is one transaction, preserves original label, rejects intersecting spans and stale text', () => {
	const { editor, transactions } = fakeEditor('ALYS and Alys');
	assert.equal(
		applyMentionMatches(editor, [
			{ match: match(0, 4, 'ALYS'), candidate },
			{ match: match(9, 13), candidate }
		]),
		true
	);
	assert.equal(transactions(), 1);
	assert.equal(editor.state.doc.firstChild?.child(0).attrs.label, 'ALYS');
	assert.equal(editor.state.doc.firstChild?.child(2).attrs.cardId, cardId);
	assert.equal(applyMentionMatches(editor, [{ match: match(0, 4), candidate }]), false);
	const other = fakeEditor('Alys Alys');
	assert.equal(
		applyMentionMatches(other.editor, [
			{ match: match(0, 4), candidate },
			{ match: match(0, 4), candidate }
		]),
		false
	);
	assert.equal(other.transactions(), 0);
});

function coordinator(
	options: { preference?: boolean; detect?: () => Promise<MentionDetection> } = {}
) {
	const { editor, transactions } = fakeEditor();
	let state: AutoMentionState = { busy: false, error: '', notice: '', matches: [] };
	let calls = 0;
	const result = (matches = [match(0, 4)]): MentionDetection => ({
		blockId: 'block',
		snapshotHash: 'snapshot',
		autoLinkingEnabled: true,
		matches
	});
	const controller = new AutoMentionCoordinator({
		editor,
		canScan: () => true,
		preference: () => Promise.resolve(options.preference ?? true),
		detect: () => {
			calls++;
			return options.detect?.() ?? Promise.resolve(result());
		},
		changed: (next) => {
			state = next;
		}
	});
	return { controller, editor, transactions, state: () => state, calls: () => calls, result };
}

void test('disabled canonical preference prevents automatic detection; explicit review requires acceptance', async () => {
	const fixture = coordinator({ preference: false });
	await fixture.controller.scan('automatic');
	assert.equal(fixture.calls(), 0);
	await fixture.controller.scan('review');
	assert.equal(fixture.transactions(), 0);
	fixture.controller.accept(fixture.state().matches[0], candidate);
	assert.equal(fixture.transactions(), 1);
	fixture.controller.destroy();
});

void test('ambiguity and intersections never apply automatically; dismiss suppresses repeated suggestions', async () => {
	const ambiguous = {
		...match(0, 4),
		resolution: 'ambiguous' as const,
		candidates: [candidate, { ...candidate, cardId: 'other' }]
	};
	const fixture = coordinator({
		detect: () =>
			Promise.resolve({
				blockId: 'block',
				snapshotHash: 'hash',
				autoLinkingEnabled: true,
				matches: [ambiguous]
			})
	});
	await fixture.controller.scan('automatic');
	assert.equal(fixture.transactions(), 0);
	fixture.controller.dismiss(fixture.state().matches[0]);
	await fixture.controller.scan('review');
	assert.equal(fixture.state().matches.length, 0);
	fixture.controller.destroy();
});

void test('new text, selection changes, composition and canceled responses never mutate the editor', async () => {
	for (const change of ['text', 'selection', 'composition', 'cancel']) {
		let resolve!: (result: MentionDetection) => void;
		const pending = new Promise<MentionDetection>((done) => {
			resolve = done;
		});
		const fixture = coordinator({ detect: () => pending });
		const scan = fixture.controller.scan('review');
		if (change === 'text')
			fixture.editor.view.dispatch(fixture.editor.state.tr.insertText('new ', 1));
		if (change === 'selection')
			fixture.editor.view.dispatch(
				fixture.editor.state.tr.setSelection(TextSelection.create(fixture.editor.state.doc, 2))
			);
		if (change === 'composition')
			(fixture.editor.view as unknown as { composing: boolean }).composing = true;
		if (change === 'cancel') fixture.controller.cancel();
		const before = fixture.transactions();
		resolve(fixture.result());
		await scan;
		assert.equal(fixture.transactions(), before);
		assert.equal(fixture.state().matches.length, 0);
		fixture.controller.destroy();
	}
});

void test('detection failures expose all validation details without changing the draft', async () => {
	const fixture = coordinator({
		detect: () =>
			Promise.reject(
				Object.assign(new Error('Invalid snapshot.'), {
					fieldErrors: {
						'content.future': ['Unsupported field.'],
						'content.attrs.textAlign': ['Invalid snapshot.'],
						unmapped: ['Reload the content collection.', 'Reload the content collection.']
					}
				})
			)
	});
	await fixture.controller.scan('review');
	assert.equal(
		fixture.state().error,
		'Invalid snapshot. Unsupported field. Reload the content collection.'
	);
	assert.equal(fixture.editor.state.doc.textContent, 'Alys');
	assert.equal(fixture.transactions(), 0);
	fixture.controller.destroy();
});

void test('automatic unique linking is idempotent and undo keeps restored text unlinked', async () => {
	const fixture = coordinator();
	await fixture.controller.scan('automatic');
	assert.equal(fixture.editor.state.doc.firstChild?.firstChild?.type.name, 'cardMention');
	await fixture.controller.scan('automatic');
	assert.equal(fixture.transactions(), 1);
	const undo = fixture.editor.state.tr.replaceWith(1, 2, schema.text('Alys'));
	fixture.editor.view.dispatch(undo);
	fixture.controller.transaction(undo);
	await fixture.controller.scan('automatic');
	assert.equal(fixture.transactions(), 2);
	assert.equal(fixture.editor.state.doc.textContent, 'Alys');
	// Unrelated text edits preserve the dismissal as positions move.
	const surrounding = fixture.editor.state.tr.insertText('New ', 1);
	fixture.editor.view.dispatch(surrounding);
	fixture.controller.transaction(surrounding);
	fixture.controller.destroy();
});

void test('an intersecting ambiguous range prevents automatic conversion of a unique range', async () => {
	const ambiguous = {
		...match(0, 4),
		resolution: 'ambiguous' as const,
		candidates: [candidate, { ...candidate, cardId: 'other' }]
	};
	const fixture = coordinator({
		detect: () =>
			Promise.resolve({
				blockId: 'block',
				snapshotHash: 'hash',
				autoLinkingEnabled: true,
				matches: [match(0, 4), ambiguous]
			})
	});
	await fixture.controller.scan('automatic');
	assert.equal(fixture.transactions(), 0);
	fixture.controller.destroy();
});

void test('accept and dismiss remain usable while the same draft preview refreshes after autosave', async () => {
	for (const action of ['accept', 'dismiss']) {
		const { editor, transactions } = fakeEditor();
		let state: AutoMentionState = { busy: false, error: '', notice: '', matches: [] };
		let etag = 'version1';
		let calls = 0;
		let finish!: (value: MentionDetection) => void;
		const pending = new Promise<MentionDetection>((resolve) => {
			finish = resolve;
		});
		const response: MentionDetection = {
			blockId: 'block',
			snapshotHash: 'hash',
			autoLinkingEnabled: true,
			matches: [
				{
					...match(0, 4),
					resolution: 'ambiguous',
					candidates: [candidate, { ...candidate, cardId: 'other' }]
				}
			]
		};
		const controller = new AutoMentionCoordinator({
			editor,
			identity: () => etag,
			scope: () => 'same-block',
			canScan: () => true,
			preference: () => Promise.resolve(true),
			detect: () => (++calls === 1 ? Promise.resolve(response) : pending),
			changed: (next) => {
				state = next;
			}
		});
		await controller.scan('review');
		const suggestion = state.matches[0];
		etag = 'version2';
		controller.schedule();
		const refresh = controller.scan('review');
		assert.equal(
			state.matches[0],
			suggestion,
			'the review control remains mounted during a same-draft refresh'
		);
		if (action === 'accept') controller.accept(suggestion, candidate);
		else controller.dismiss(suggestion);
		finish(response);
		await refresh;
		assert.equal(state.error, '');
		assert.equal(transactions(), action === 'accept' ? 1 : 0);
		if (action === 'dismiss')
			assert.equal(state.matches.length, 0, 'the canceled preview must not restore a dismissal');
		controller.destroy();
	}
});
