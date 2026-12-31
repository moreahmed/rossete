import { expect, test } from '@playwright/test';
import { CardApiError } from '#lib/api/cards.ts';
import {
	cachedMention,
	invalidateCardReads,
	markCardDeleted,
	readCardResource
} from '#lib/cards/read-cache.ts';
import { serializeText, supportsText } from './block-text.ts';

const cardId = '00000000-0000-4000-8000-000000000001';
const mention = { type: 'cardMention', attrs: { cardId, label: 'Queen Alys' } };
const document = (node: object) => ({
	type: 'doc',
	content: [{ type: 'paragraph', content: [node] }]
});

test('ROS-012 text schema round-trips exact mentions and preserves unsupported content by refusing destructive edits', () => {
	expect(supportsText(document(mention))).toBe(true);
	expect(serializeText(document(mention))).toEqual(document(mention));
	for (const node of [
		{ ...mention, content: [] },
		{ ...mention, marks: [] },
		{ ...mention, attrs: { ...mention.attrs, worldId: cardId } },
		{ ...mention, attrs: { ...mention.attrs, cardId: 'invalid' } },
		{ ...mention, attrs: { ...mention.attrs, label: ' Queen Alys ' } },
		{ ...mention, attrs: { ...mention.attrs, label: '' } },
		{ ...mention, attrs: { ...mention.attrs, label: 'x'.repeat(201) } },
		{ type: 'futureNode', attrs: { raw: true } }
	])
		expect(supportsText(document(node))).toBe(false);
	expect(
		supportsText(document({ ...mention, attrs: { ...mention.attrs, label: '🌹'.repeat(200) } }))
	).toBe(true);
	expect(serializeText({ ...mention, marks: [{ type: 'bold' }] })).toEqual(mention);
});

test('ROS-012 canonical names, deletion fallbacks, account isolation, denied and missing targets use authorized cache only', async () => {
	const world = crypto.randomUUID();
	const read = (name: string, status = 'active') =>
		readCardResource('account-a', world, ['card', cardId], () =>
			Promise.resolve({
				card: { id: cardId, name, status }
			})
		);
	const presentation = (account = 'account-a') =>
		cachedMention(account, world, cardId, 'Queen Alys');
	expect(presentation()).toEqual({ label: 'Queen Alys', state: 'fallback' });
	await read('Queen Alys II');
	expect(presentation()).toEqual({ label: 'Queen Alys II', state: 'available' });
	expect(presentation('account-b').state).toBe('fallback');
	await read('Hidden deleted name', 'deleted');
	expect(presentation()).toEqual({ label: 'Queen Alys', state: 'deleted' });
	invalidateCardReads(world);
	markCardDeleted(world, cardId);
	expect(presentation()).toEqual({ label: 'Queen Alys', state: 'deleted' });
	await read('Queen Alys II');
	await expect(
		readCardResource('account-a', world, ['card', cardId], () =>
			Promise.reject(new CardApiError(404, 'not_found', 'Unavailable'))
		)
	).rejects.toThrow();
	expect(presentation()).toEqual({ label: 'Unavailable Card', state: 'unavailable' });
	await read('Restored Alys');
	expect(presentation().label).toBe('Restored Alys');
	await expect(
		readCardResource('account-a', world, ['cards'], () =>
			Promise.reject(new CardApiError(403, 'forbidden', 'Unavailable'))
		)
	).rejects.toThrow();
	expect(presentation().label).toBe('Unavailable Card');
	expect(presentation('account-b').state).toBe('fallback');
	await readCardResource('account-a', world, ['world'], () => Promise.resolve({ name: 'World' }));
	expect(presentation().label).toBe('Unavailable Card');
	await read('Authorized Alys');
	expect(presentation().label).toBe('Authorized Alys');
	invalidateCardReads(world);
});
