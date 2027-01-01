import assert from 'node:assert/strict';
import { test } from 'node:test';
import { RelationTreeError, saveGraph, type Graph } from '../src/lib/api/relation-trees.ts';
import { edgePoints, edgePath } from '../src/lib/relation-trees/geometry.ts';

const graph: Graph = {
	variantId: 'variant',
	nodes: [],
	edges: [],
	annotations: [],
	viewport: null
};

void test('edge geometry follows normalized anchors and authored bends', () => {
	const source = {
		id: 'one',
		cardId: null,
		label: 'One',
		kind: 'character' as const,
		description: null,
		imageMediaId: null,
		lifeStatus: null,
		position: { x: 10, y: 20 },
		size: { width: 100, height: 80 },
		style: {}
	};
	const target = { ...source, id: 'two', position: { x: 200, y: 100 } };
	const edge = {
		id: 'edge',
		sourceNodeId: 'one',
		targetNodeId: 'two',
		label: 'Sibling',
		icon: null,
		relationshipId: null,
		direction: 'undirected' as const,
		lineStyle: 'solid' as const,
		sourceAnchor: { x: 1, y: 0.5 },
		targetAnchor: { x: 0, y: 0.5 },
		bendPoints: [{ x: 160, y: 40 }],
		color: null
	};
	const points = edgePoints(edge, source, target);
	assert.deepEqual(points, [
		{ x: 110, y: 60 },
		{ x: 160, y: 40 },
		{ x: 200, y: 140 }
	]);
	assert.equal(edgePath(points), 'M 110 60 L 160 40 L 200 140');
});

void test('graph save sends captured ETag and full snapshot, and reads the new ETag', async () => {
	const original = globalThis.fetch;
	let request: Request | undefined;
	globalThis.fetch = (input, init) => {
		request = new Request(
			new URL(input instanceof Request ? input.url : input, 'http://localhost'),
			init
		);
		return Promise.resolve(
			new Response(JSON.stringify(graph), { status: 200, headers: { etag: '"graph-2"' } })
		);
	};
	try {
		const result = await saveGraph('world', 'tree', 'variant', graph, '"graph-1"');
		assert.equal(request?.method, 'PUT');
		assert.equal(request?.headers.get('if-match'), '"graph-1"');
		assert.equal(
			request?.url.endsWith('/worlds/world/relation-trees/tree/variants/variant/graph'),
			true
		);
		assert.deepEqual(await request?.json(), {
			nodes: [],
			edges: [],
			annotations: [],
			viewport: null
		});
		assert.equal(result.etag, '"graph-2"');
	} finally {
		globalThis.fetch = original;
	}
});

void test('stale graph writes expose 412 and field errors for draft recovery', async () => {
	const original = globalThis.fetch;
	globalThis.fetch = () =>
		Promise.resolve(
			new Response(
				JSON.stringify({
					code: 'stale_etag',
					message: 'Graph changed elsewhere.',
					fieldErrors: [{ field: 'nodes[0].label', message: 'Invalid label' }]
				}),
				{ status: 412 }
			)
		);
	try {
		await assert.rejects(
			saveGraph('world', 'tree', 'variant', graph, '"old"'),
			(error: unknown) => {
				assert.ok(error instanceof RelationTreeError);
				assert.equal(error.status, 412);
				assert.deepEqual(error.fieldErrors, [
					{ field: 'nodes[0].label', message: 'Invalid label' }
				]);
				return true;
			}
		);
	} finally {
		globalThis.fetch = original;
	}
});
