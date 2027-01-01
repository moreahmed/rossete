<script lang="ts">
	import { onMount } from 'svelte';
	import { goto } from '$app/navigation';
	import { resolve } from '$app/paths';
	import {
		SvelteFlow,
		Background,
		Controls,
		type Node,
		type Edge,
		type Connection
	} from '@xyflow/svelte';
	import '@xyflow/svelte/dist/style.css';
	import { generateUuid, getCard, listCards, type Card } from '#lib/api/cards.ts';
	import { listRelationships, type CardRelationship } from '#lib/api/relationships.ts';
	import MediaPicker from '#lib/components/media/MediaPicker.svelte';
	import MediaImage from '#lib/components/media/MediaImage.svelte';
	import RelationEdge from './RelationEdge.svelte';
	import { iconLabel } from '#lib/relation-trees/icons.ts';
	import type { MediaAsset } from '#lib/api/media.ts';
	import * as api from '#lib/api/relation-trees.ts';
	import { draftKey, readDraft, writeDraft, removeDraft } from '#lib/relation-trees/drafts.ts';
	const edgeTypes = { authored: RelationEdge };
	let {
		accountId,
		worldId,
		treeId = ''
	}: { accountId: string; worldId: string; treeId?: string } = $props();
	let trees = $state<api.Tree[]>([]);
	let tree = $state<api.Tree | null>(null);
	let variants = $state<api.Variant[]>([]);
	let variantId = $state('');
	let graph = $state<api.Graph | null>(null);
	let remoteGraph = $state<api.Graph | null>(null);
	let compareOpen = $state(false);
	let treeEtag = $state('');
	let graphEtag = $state('');
	let name = $state('');
	let description = $state('');
	let newVariantName = $state('');
	let newNodeLabel = $state('');
	let newNodeKind = $state<api.RelationNode['kind']>('character');
	let placement = $state<'free' | 'left' | 'right' | 'above' | 'below' | 'child'>('free');
	let cardId = $state('');
	let cardQuery = $state('');
	let cards = $state<Card[]>([]);
	let relationships = $state<CardRelationship[]>([]);
	let relationshipLoading = $state(false);
	let mediaPickerOpen = $state(false);
	let cardNames = $state<Record<string, string>>({});
	let selectedNodeId = $state('');
	let selectedEdgeId = $state('');
	let selectedAnnotationId = $state('');
	let drawing = $state(false);
	let drawPoints = $state<api.Point[]>([]);
	let viewport = $state({ x: 0, y: 0, zoom: 1 });
	let canvasElement = $state<HTMLDivElement>();
	let history = $state<api.Graph[]>([]);
	let future = $state<api.Graph[]>([]);
	let error = $state('');
	let fieldErrors = $state<Record<string, string>>({});
	let loading = $state(true);
	let busy = $state(false);
	let saveState = $state<'saved' | 'pending' | 'saving' | 'offline' | 'conflict'>('saved');
	let offline = $state(false);
	let draftError = $state('');
	let revision = 0;
	let draftWrite: Promise<unknown> = Promise.resolve();
	let saveTimer: ReturnType<typeof setTimeout> | undefined;
	let alive = true;
	let selectedNode = $derived(graph?.nodes.find((node) => node.id === selectedNodeId) ?? null);
	let selectedEdge = $derived(graph?.edges.find((edge) => edge.id === selectedEdgeId) ?? null);
	let selectedAnnotation = $derived(
		graph?.annotations.find((item) => item.id === selectedAnnotationId) ?? null
	);
	let flowNodes = $derived<Node[]>([
		...(graph?.nodes.map((node) => ({
			id: node.id,
			position: node.position,
			data: {
				label:
					`${iconLabel(node.style.icon)} ${(node.cardId && cardNames[node.cardId]) || node.label || 'Unavailable Card'}${node.lifeStatus ? ` · ${node.lifeStatus}` : ''}`.trim(),
				kind: node.kind,
				status: node.lifeStatus
			},
			style: `background: var(--rs-surface-2); color: var(--rs-foreground); border: 1px solid ${node.style.color ?? 'var(--rs-border-strong)'}; border-radius: 8px; width: ${node.size?.width ?? 160}px; height: ${node.size?.height ?? 72}px;`
		})) ?? []),
		...(graph?.annotations
			.filter((item) => item.kind === 'text')
			.map((item) => ({
				id: item.id,
				position: item.position,
				data: { label: item.text },
				style: `background: var(--rs-surface-3); color: var(--rs-foreground); border: 1px dashed var(--rs-border-strong); border-radius: 8px; width: ${item.size.width}px; min-height: ${item.size.height}px;`
			})) ?? [])
	]);
	let flowEdges = $derived.by((): Edge[] => {
		if (!graph) return [];
		const snapshot = graph;
		return snapshot.edges.flatMap((edge) => {
			const sourceNode = snapshot.nodes.find((node) => node.id === edge.sourceNodeId);
			const targetNode = snapshot.nodes.find((node) => node.id === edge.targetNodeId);
			if (!sourceNode || !targetNode) return [];
			return [
				{
					id: edge.id,
					type: 'authored',
					source: edge.sourceNodeId,
					target: edge.targetNodeId,
					data: { edge, sourceNode, targetNode },
					markerEnd: edge.direction === 'directed' ? { type: 'arrowclosed' } : undefined,
					ariaLabel: `${edge.label}, ${edge.direction} connection`
				}
			];
		});
	});
	function showError(value: unknown) {
		error = value instanceof Error ? value.message : 'The action failed. Try again.';
		fieldErrors = {};
		if (value instanceof api.RelationTreeError) {
			for (const item of value.fieldErrors) fieldErrors[item.field] = item.message;
			if (value.status === 412) saveState = 'conflict';
			if (value.status === 0) saveState = 'offline';
		}
	}
	function key() {
		return draftKey(accountId, worldId, treeId, variantId);
	}
	async function persistDraft() {
		if (!graph || !treeId || !variantId) return;
		try {
			const record = {
				key: key(),
				accountId,
				worldId,
				treeId,
				variantId,
				graph: $state.snapshot(graph),
				etag: graphEtag,
				updatedAt: Date.now()
			};
			draftWrite = draftWrite.catch(() => undefined).then(() => writeDraft(record));
			await draftWrite;
			draftError = '';
		} catch {
			draftError = 'Local draft storage is unavailable. Keep this page open until saving succeeds.';
		}
	}
	function changed() {
		const conflicted = saveState === 'conflict';
		revision += 1;
		const current = revision;
		saveState = conflicted ? 'conflict' : offline ? 'offline' : 'pending';
		if (saveTimer) clearTimeout(saveTimer);
		void persistDraft().then(() => {
			if (current === revision && !offline && !conflicted)
				saveTimer = setTimeout(() => void save(), 900);
		});
	}
	async function save() {
		if (!graph || !variantId || !graphEtag || busy || offline || saveState === 'conflict') return;
		const current = revision;
		const snapshot = $state.snapshot(graph);
		busy = true;
		saveState = 'saving';
		error = '';
		try {
			await draftWrite;
			const result = await api.saveGraph(worldId, treeId, variantId, snapshot, graphEtag);
			if (!alive) return;
			graphEtag = result.etag;
			if (current === revision) {
				graph = result.data;
				saveState = 'saved';
				await removeDraft(key());
			} else {
				saveState = 'pending';
				void persistDraft();
			}
		} catch (value) {
			if (alive) {
				showError(value);
				if (!(value instanceof api.RelationTreeError && value.status === 412))
					saveState = offline ? 'offline' : 'pending';
			}
		} finally {
			busy = false;
			if (alive && saveState === 'pending' && !error)
				saveTimer = setTimeout(() => void save(), 500);
		}
	}
	async function loadTrees() {
		loading = true;
		error = '';
		try {
			const all: api.Tree[] = [];
			let cursor: string | null | undefined;
			do {
				const result = await api.listTrees(worldId, cursor ?? undefined);
				all.push(...result.data.items);
				cursor = result.data.nextCursor;
			} while (cursor);
			if (alive) trees = all;
		} catch (value) {
			if (alive) showError(value);
		} finally {
			if (alive) loading = false;
		}
	}
	async function loadTree() {
		loading = true;
		error = '';
		try {
			const [detail, list] = await Promise.all([
				api.getTree(worldId, treeId),
				api.listVariants(worldId, treeId)
			]);
			if (!alive) return;
			tree = detail.data;
			treeEtag = detail.etag || `"${detail.data.version}"`;
			variants = list.data.items.sort((a, b) => a.position - b.position);
			name = tree.name;
			description = tree.description ?? '';
			await selectVariant(variantId || variants[0]?.id || '');
		} catch (value) {
			if (alive) showError(value);
		} finally {
			if (alive) loading = false;
		}
	}
	async function selectVariant(id: string) {
		if (!id) {
			variantId = '';
			graph = null;
			return;
		}
		if (variantId && saveState !== 'saved') await persistDraft();
		variantId = id;
		selectedNodeId = '';
		selectedEdgeId = '';
		error = '';
		try {
			const [version, result] = await Promise.all([
				api.getVariant(worldId, treeId, id),
				api.getGraph(worldId, treeId, id)
			]);
			if (!alive || id !== variantId) return;
			graphEtag = result.etag || `"${version.data.graphVersion}"`;
			const local = await readDraft(key());
			if (!alive || id !== variantId) return;
			graph = local?.graph ?? result.data;
			remoteGraph = local?.etag && local.etag !== result.etag ? result.data : null;
			viewport = graph.viewport ?? { x: 0, y: 0, zoom: 1 };
			saveState = local ? (local.etag === graphEtag ? 'pending' : 'conflict') : 'saved';
			if (local) {
				graphEtag = local.etag;
				error =
					local.etag !== result.etag
						? 'This local draft conflicts with a newer server graph. Review it before recovery.'
						: '';
			}
			void resolveCards();
			if (local && local.etag === result.etag && !offline)
				saveTimer = setTimeout(() => void save(), 900);
		} catch (value) {
			if (alive) showError(value);
		}
	}
	async function resolveCards() {
		if (!graph) return;
		for (const id of [
			...new Set(graph.nodes.map((node) => node.cardId).filter((id): id is string => !!id))
		]) {
			try {
				const result = await getCard(worldId, id);
				if (alive && result.card.status === 'active') cardNames[id] = result.card.name;
			} catch {
				if (alive) cardNames[id] = '';
			}
		}
	}
	async function loadCards() {
		try {
			const result = await listCards(worldId, { limit: 100, query: cardQuery.trim() || undefined });
			if (alive) cards = result.page.items.filter((card) => card.status === 'active');
		} catch (value) {
			if (alive) showError(value);
		}
	}
	async function createTree() {
		if (!name.trim()) {
			fieldErrors.name = 'Enter a tree name.';
			return;
		}
		busy = true;
		error = '';
		fieldErrors = {};
		try {
			const result = await api.createTree(
				worldId,
				name.trim(),
				description.trim() || null,
				generateUuid()
			);
			await goto(
				resolve('/worlds/[worldId]/relation-trees/[[treeId]]', { worldId, treeId: result.data.id })
			);
		} catch (value) {
			showError(value);
		} finally {
			busy = false;
		}
	}
	async function renameTree() {
		if (!tree) return;
		if (!name.trim()) {
			fieldErrors.name = 'Enter a tree name.';
			return;
		}
		busy = true;
		error = '';
		fieldErrors = {};
		try {
			const result = await api.updateTree(
				worldId,
				treeId,
				{ name: name.trim(), description: description.trim() || null },
				treeEtag
			);
			tree = result.data;
			treeEtag = result.etag || `"${result.data.version}"`;
		} catch (value) {
			showError(value);
		} finally {
			busy = false;
		}
	}
	async function removeTree() {
		if (!tree || !confirm(`Remove “${tree.name}”?`)) return;
		busy = true;
		error = '';
		try {
			await api.deleteTree(worldId, treeId, treeEtag);
			await goto(resolve('/worlds/[worldId]/relation-trees/[[treeId]]', { worldId }));
		} catch (value) {
			showError(value);
		} finally {
			busy = false;
		}
	}
	async function addVariant(duplicate = false) {
		if (!newVariantName.trim()) {
			fieldErrors.variantName = 'Enter a variant name.';
			return;
		}
		busy = true;
		error = '';
		fieldErrors = {};
		try {
			const result = await api.createVariant(
				worldId,
				treeId,
				{ name: newVariantName.trim(), duplicateVariantId: duplicate ? variantId : null },
				generateUuid()
			);
			variants = [...variants, result.data];
			newVariantName = '';
			await selectVariant(result.data.id);
		} catch (value) {
			showError(value);
		} finally {
			busy = false;
		}
	}
	async function duplicateLocalDraft() {
		if (!graph) return;
		const local = $state.snapshot(graph);
		const oldVariantId = variantId;
		const label = `${variants.find((item) => item.id === oldVariantId)?.name ?? 'Variant'} recovery`;
		busy = true;
		error = '';
		try {
			const created = await api.createVariant(worldId, treeId, { name: label }, generateUuid());
			variants = [...variants, created.data];
			const empty = await api.getGraph(worldId, treeId, created.data.id);
			await api.saveGraph(worldId, treeId, created.data.id, local, empty.etag);
			await selectVariant(created.data.id);
		} catch (value) {
			showError(value);
		} finally {
			busy = false;
		}
	}
	async function renameVariant(variant: api.Variant) {
		const value = prompt('Variant name', variant.name)?.trim();
		if (!value || value === variant.name) return;
		busy = true;
		error = '';
		try {
			const version = await api.getVariant(worldId, treeId, variant.id);
			const result = await api.updateVariant(
				worldId,
				treeId,
				variant.id,
				{ name: value },
				version.etag || `"${variant.graphVersion}"`
			);
			variants = variants.map((item) => (item.id === variant.id ? result.data : item));
		} catch (value) {
			showError(value);
		} finally {
			busy = false;
		}
	}
	async function moveVariant(variant: api.Variant, step: -1 | 1) {
		const ordered = [...variants].sort((a, b) => a.position - b.position);
		const index = ordered.findIndex((item) => item.id === variant.id);
		const adjacent = ordered[index + step];
		if (!adjacent) return;
		busy = true;
		error = '';
		try {
			const current = await api.getVariant(worldId, treeId, variant.id);
			await api.updateVariant(
				worldId,
				treeId,
				variant.id,
				{ position: adjacent.position },
				current.etag
			);
			const neighbor = await api.getVariant(worldId, treeId, adjacent.id);
			await api.updateVariant(
				worldId,
				treeId,
				adjacent.id,
				{ position: variant.position },
				neighbor.etag
			);
			variants = (await api.listVariants(worldId, treeId)).data.items.sort(
				(a, b) => a.position - b.position
			);
		} catch (value) {
			showError(value);
			try {
				variants = (await api.listVariants(worldId, treeId)).data.items.sort(
					(a, b) => a.position - b.position
				);
			} catch {
				/* original error shown */
			}
		} finally {
			busy = false;
		}
	}
	async function removeVariant(variant: api.Variant) {
		if (variants.length <= 1) {
			error = 'Every tree needs at least one variant.';
			return;
		}
		if (!confirm(`Remove variant “${variant.name}”?`)) return;
		busy = true;
		error = '';
		try {
			const version = await api.getVariant(worldId, treeId, variant.id);
			await api.deleteVariant(
				worldId,
				treeId,
				variant.id,
				version.etag || `"${variant.graphVersion}"`
			);
			variants = variants.filter((item) => item.id !== variant.id);
			if (variantId === variant.id) await selectVariant(variants[0].id);
		} catch (value) {
			showError(value);
		} finally {
			busy = false;
		}
	}
	function mutate(edit: (snapshot: api.Graph) => void) {
		if (!graph) return;
		history = [...history.slice(-29), $state.snapshot(graph)];
		future = [];
		const snapshot = structuredClone($state.snapshot(graph));
		edit(snapshot);
		graph = snapshot;
		changed();
	}
	function undo() {
		if (!graph || history.length === 0) return;
		future = [...future, $state.snapshot(graph)];
		graph = history.pop()!;
		changed();
	}
	function redo() {
		if (!graph || future.length === 0) return;
		history = [...history, $state.snapshot(graph)];
		graph = future.pop()!;
		changed();
	}
	function addNode() {
		if (!graph) return;
		if (!cardId && !newNodeLabel.trim()) {
			fieldErrors.nodeLabel = 'Enter a label or choose a Card.';
			return;
		}
		fieldErrors = {};
		const chosen = cards.find((card) => card.id === cardId);
		const reference = graph.nodes.find((item) => item.id === selectedNodeId);
		const offset =
			placement === 'left'
				? { x: -220, y: 0 }
				: placement === 'right'
					? { x: 220, y: 0 }
					: placement === 'above'
						? { x: 0, y: -160 }
						: placement === 'below' || placement === 'child'
							? { x: 0, y: 160 }
							: { x: 0, y: 0 };
		const node: api.RelationNode = {
			id: generateUuid(),
			cardId: cardId || null,
			label: cardId ? null : newNodeLabel.trim(),
			kind: newNodeKind,
			description: null,
			imageMediaId: null,
			lifeStatus: null,
			position:
				reference && placement !== 'free'
					? { x: reference.position.x + offset.x, y: reference.position.y + offset.y }
					: { x: graph.nodes.length * 55, y: graph.nodes.length * 35 },
			size: null,
			style: {}
		};
		mutate((snapshot) => snapshot.nodes.push(node));
		if (chosen) cardNames[chosen.id] = chosen.name;
		selectedNodeId = node.id;
		selectedEdgeId = '';
		selectedAnnotationId = '';
		newNodeLabel = '';
		cardId = '';
	}
	function connect(connection: Connection) {
		if (
			!connection.source ||
			!connection.target ||
			connection.source === connection.target ||
			!graph
		)
			return;
		if (
			!graph.nodes.some((node) => node.id === connection.source) ||
			!graph.nodes.some((node) => node.id === connection.target)
		)
			return;
		const edge: api.RelationEdge = {
			id: generateUuid(),
			sourceNodeId: connection.source,
			targetNodeId: connection.target,
			label: 'Relationship',
			icon: null,
			relationshipId: null,
			direction: 'undirected',
			lineStyle: 'solid',
			sourceAnchor: { x: 0.5, y: 0.5 },
			targetAnchor: { x: 0.5, y: 0.5 },
			bendPoints: [],
			color: null
		};
		mutate((snapshot) => snapshot.edges.push(edge));
		void selectEdge(edge.id);
	}
	async function selectEdge(id: string) {
		selectedEdgeId = id;
		selectedNodeId = '';
		selectedAnnotationId = '';
		relationships = [];
		const edge = graph?.edges.find((item) => item.id === id);
		const source = graph?.nodes.find((node) => node.id === edge?.sourceNodeId)?.cardId;
		const target = graph?.nodes.find((node) => node.id === edge?.targetNodeId)?.cardId;
		if (!source || !target) return;
		relationshipLoading = true;
		try {
			const found: CardRelationship[] = [];
			let cursor: string | null = null;
			do {
				const page = await listRelationships(worldId, source, {
					cursor: cursor ?? undefined,
					limit: 100
				});
				found.push(...page.items);
				cursor = page.nextCursor;
			} while (cursor);
			if (selectedEdgeId === id)
				relationships = found.filter(
					(item) =>
						(item.sourceCardId === source && item.targetCardId === target) ||
						(item.sourceCardId === target && item.targetCardId === source)
				);
		} catch (value) {
			if (selectedEdgeId === id) showError(value);
		} finally {
			relationshipLoading = false;
		}
	}
	function moveNode(id: string, position: api.Point) {
		mutate((snapshot) => {
			const node = snapshot.nodes.find((item) => item.id === id);
			if (node) node.position = position;
			const annotation = snapshot.annotations.find((item) => item.id === id);
			if (annotation?.kind === 'text') annotation.position = position;
		});
	}
	function removeNode() {
		if (
			!selectedNode ||
			!confirm(
				`Remove this node and its ${graph?.edges.filter((edge) => edge.sourceNodeId === selectedNodeId || edge.targetNodeId === selectedNodeId).length ?? 0} connected edges?`
			)
		)
			return;
		mutate((snapshot) => {
			snapshot.nodes = snapshot.nodes.filter((node) => node.id !== selectedNodeId);
			snapshot.edges = snapshot.edges.filter(
				(edge) => edge.sourceNodeId !== selectedNodeId && edge.targetNodeId !== selectedNodeId
			);
		});
		selectedNodeId = '';
	}
	function addText() {
		const annotation: api.Annotation = {
			id: generateUuid(),
			kind: 'text',
			text: 'Note',
			position: { x: 40, y: 40 },
			size: { width: 200, height: 100 }
		};
		mutate((snapshot) => snapshot.annotations.push(annotation));
		selectedAnnotationId = annotation.id;
		selectedNodeId = '';
		selectedEdgeId = '';
	}
	function addStroke() {
		drawing = !drawing;
		drawPoints = [];
	}
	function canvasPoint(event: PointerEvent): api.Point {
		const bounds = canvasElement!.getBoundingClientRect();
		return {
			x: (event.clientX - bounds.left - viewport.x) / viewport.zoom,
			y: (event.clientY - bounds.top - viewport.y) / viewport.zoom
		};
	}
	function startStroke(event: PointerEvent) {
		if (!drawing) return;
		if (event.currentTarget instanceof Element)
			event.currentTarget.setPointerCapture(event.pointerId);
		drawPoints = [canvasPoint(event)];
	}
	function continueStroke(event: PointerEvent) {
		if (drawing && drawPoints.length > 0) drawPoints = [...drawPoints, canvasPoint(event)];
	}
	function finishStroke() {
		if (drawPoints.length < 2) {
			drawPoints = [];
			return;
		}
		const annotation: api.Annotation = {
			id: generateUuid(),
			kind: 'stroke',
			points: drawPoints,
			color: '#8DBBD7',
			width: 3,
			opacity: 1
		};
		mutate((snapshot) => snapshot.annotations.push(annotation));
		selectedAnnotationId = annotation.id;
		selectedNodeId = '';
		selectedEdgeId = '';
		drawPoints = [];
		drawing = false;
	}
	function movedViewport(value: { x: number; y: number; zoom: number }) {
		if (viewport.x === value.x && viewport.y === value.y && viewport.zoom === value.zoom) return;
		viewport = value;
		mutate((snapshot) => (snapshot.viewport = value));
	}
	function fitViewport() {
		if (!graph || !canvasElement || graph.nodes.length === 0) {
			movedViewport({ x: 0, y: 0, zoom: 1 });
			return;
		}
		const xs = graph.nodes.map((node) => node.position.x);
		const ys = graph.nodes.map((node) => node.position.y);
		const left = Math.min(...xs);
		const top = Math.min(...ys);
		const width = Math.max(...xs) - left + 180;
		const height = Math.max(...ys) - top + 100;
		const zoom = Math.max(
			0.1,
			Math.min(
				2,
				(canvasElement.clientWidth - 80) / width,
				(canvasElement.clientHeight - 80) / height
			)
		);
		movedViewport({
			x: (canvasElement.clientWidth - width * zoom) / 2 - left * zoom,
			y: (canvasElement.clientHeight - height * zoom) / 2 - top * zoom,
			zoom
		});
	}
	function editNode(patch: Partial<api.RelationNode>) {
		mutate((snapshot) => {
			const node = snapshot.nodes.find((item) => item.id === selectedNodeId);
			if (node) Object.assign(node, patch);
		});
	}
	function editEdge(patch: Partial<api.RelationEdge>) {
		mutate((snapshot) => {
			const edge = snapshot.edges.find((item) => item.id === selectedEdgeId);
			if (edge) Object.assign(edge, patch);
		});
	}
	function editAnnotation(text: string) {
		mutate((snapshot) => {
			const item = snapshot.annotations.find((entry) => entry.id === selectedAnnotationId);
			if (item?.kind === 'text') item.text = text;
		});
	}
	function editStroke(patch: Partial<Extract<api.Annotation, { kind: 'stroke' }>>) {
		mutate((snapshot) => {
			const item = snapshot.annotations.find((entry) => entry.id === selectedAnnotationId);
			if (item?.kind === 'stroke') Object.assign(item, patch);
		});
	}
	function removeEdge() {
		mutate(
			(snapshot) => (snapshot.edges = snapshot.edges.filter((edge) => edge.id !== selectedEdgeId))
		);
		selectedEdgeId = '';
	}
	function removeAnnotation() {
		mutate(
			(snapshot) =>
				(snapshot.annotations = snapshot.annotations.filter(
					(item) => item.id !== selectedAnnotationId
				))
		);
		selectedAnnotationId = '';
	}
	function connectionChanged() {
		offline = !navigator.onLine;
		if (!offline && saveState === 'offline') void save();
	}
	async function reloadGraph() {
		if (!variantId || !confirm('Discard the local draft and reload the server graph?')) return;
		if (saveTimer) clearTimeout(saveTimer);
		await removeDraft(key());
		graph = null;
		saveState = 'saved';
		await selectVariant(variantId);
	}
	async function compareGraph() {
		try {
			remoteGraph = (await api.getGraph(worldId, treeId, variantId)).data;
			compareOpen = true;
		} catch (value) {
			showError(value);
		}
	}
	onMount(() => {
		alive = true;
		offline = !navigator.onLine;
		if (treeId) {
			void loadTree();
			void loadCards();
		} else void loadTrees();
		window.addEventListener('online', connectionChanged);
		window.addEventListener('offline', connectionChanged);
		return () => {
			alive = false;
			if (saveTimer) clearTimeout(saveTimer);
			window.removeEventListener('online', connectionChanged);
			window.removeEventListener('offline', connectionChanged);
		};
	});
</script>

<div class="space-y-4">
	<nav aria-label="Breadcrumb" class="text-xs text-muted-foreground">
		<a href={resolve('/worlds/[worldId]', { worldId })} class="hover:text-foreground">World</a>
		<span aria-hidden="true"> / </span>
		{#if treeId}<a
				href={resolve('/worlds/[worldId]/relation-trees/[[treeId]]', { worldId })}
				class="hover:text-foreground"
			>
				Relation Trees
			</a><span aria-hidden="true"> / </span>{tree?.name ?? 'Tree'}{:else}<span aria-current="page">
				Relation Trees
			</span>{/if}
	</nav>
	{#if error}<div
			role="alert"
			class="rounded-md border border-danger/40 bg-danger/10 p-3 text-sm text-danger"
		>
			{error}{#each Object.entries(fieldErrors).filter(([field]) => !['name', 'variantName', 'nodeLabel'].includes(field)) as [field, message] (field)}<p>
					{field}: {message}
				</p>{/each}
		</div>{/if}
	{#if draftError}<div
			role="alert"
			class="rounded-md border border-warning/40 bg-warning/10 p-3 text-sm text-warning"
		>
			{draftError}
		</div>{/if}
	{#if loading}<p role="status" class="text-sm text-muted-foreground">
			Loading Relation Trees…
		</p>{/if}
	{#if !treeId}
		<header>
			<h1 class="text-2xl font-semibold">Relation Trees</h1>
			<p class="text-sm text-muted-foreground">Compose World relationships as authored diagrams.</p>
		</header>
		<form
			onsubmit={(event) => {
				event.preventDefault();
				void createTree();
			}}
			class="rs-panel flex flex-wrap items-end gap-3 p-4"
		>
			<label class="min-w-48 flex-1 text-sm">
				Tree name<input
					class="rs-control mt-1 w-full px-3 py-2"
					bind:value={name}
					aria-invalid={!!fieldErrors.name}
				/>
			</label>
			<label class="min-w-48 flex-1 text-sm">
				Description<input class="rs-control mt-1 w-full px-3 py-2" bind:value={description} />
			</label>
			<button class="rs-control px-3 py-2 text-sm" disabled={busy}>Create tree</button>
			{#if fieldErrors.name}<p class="w-full text-xs text-danger">{fieldErrors.name}</p>{/if}
		</form>
		{#if !loading && trees.length === 0}<div class="rs-panel p-6 text-sm text-muted-foreground">
				No Relation Trees yet. Create the first tree above.
			</div>{/if}
		<ul class="space-y-2">
			{#each trees as item (item.id)}<li>
					<a
						class="rs-panel block p-4 hover:bg-surface-hover"
						href={resolve('/worlds/[worldId]/relation-trees/[[treeId]]', {
							worldId,
							treeId: item.id
						})}
					>
						<span class="font-medium">{item.name}</span>{#if item.description}<p
								class="mt-1 text-sm text-muted-foreground"
							>
								{item.description}
							</p>{/if}
					</a>
				</li>{/each}
		</ul>
		{#if error}<button
				type="button"
				class="rs-control px-3 py-2 text-sm"
				onclick={() => void loadTrees()}
			>
				Retry
			</button>{/if}
	{:else if tree}
		<header class="flex flex-wrap items-start justify-between gap-3">
			<div>
				<h1 class="text-2xl font-semibold">{tree.name}</h1>
				<p class="text-sm text-muted-foreground">{tree.description || 'Relation Tree'}</p>
			</div>
			<div class="flex gap-2">
				<button
					type="button"
					class="rs-control px-3 py-2 text-sm"
					onclick={() => void renameTree()}
					disabled={busy}
				>
					Save details
				</button><button
					type="button"
					class="rs-control px-3 py-2 text-sm text-danger"
					onclick={() => void removeTree()}
					disabled={busy}
				>
					Remove tree
				</button>
			</div>
		</header>
		<details class="rs-panel p-3">
			<summary class="cursor-pointer text-sm">Tree details</summary>
			<div class="mt-3 grid gap-3 md:grid-cols-2">
				<label class="text-sm">
					Name<input
						class="rs-control mt-1 w-full px-3 py-2"
						bind:value={name}
						aria-invalid={!!fieldErrors.name}
					/>{#if fieldErrors.name}<span class="text-xs text-danger">{fieldErrors.name}</span>{/if}
				</label><label class="text-sm">
					Description<textarea class="rs-control mt-1 w-full px-3 py-2" bind:value={description}
					></textarea>
				</label>
			</div>
		</details>
		<div
			class="flex flex-wrap items-center gap-2 border-b border-border pb-2"
			aria-label="Variants"
		>
			{#each variants as item (item.id)}<div
					class="flex items-center rounded-md border border-border bg-surface-2"
				>
					<button
						type="button"
						class={`px-3 py-2 text-sm ${variantId === item.id ? 'text-foreground' : 'text-muted-foreground'}`}
						aria-current={variantId === item.id ? 'true' : undefined}
						onclick={() => void selectVariant(item.id)}
					>
						{item.name}
					</button><button
						type="button"
						class="px-2 text-xs"
						aria-label={`Move ${item.name} left`}
						title="Move left"
						disabled={busy || variants[0]?.id === item.id}
						onclick={() => void moveVariant(item, -1)}
					>
						←
					</button><button
						type="button"
						class="px-2 text-xs"
						aria-label={`Move ${item.name} right`}
						title="Move right"
						disabled={busy || variants[variants.length - 1]?.id === item.id}
						onclick={() => void moveVariant(item, 1)}
					>
						→
					</button><button
						type="button"
						class="px-2 text-xs"
						aria-label={`Rename ${item.name}`}
						title="Rename"
						onclick={() => void renameVariant(item)}
					>
						✎
					</button><button
						type="button"
						class="px-2 text-xs text-danger"
						aria-label={`Remove ${item.name}`}
						title="Remove"
						onclick={() => void removeVariant(item)}
					>
						×
					</button>
				</div>{/each}
			<label class="sr-only" for="new-variant-name">New variant name</label><input
				id="new-variant-name"
				class="rs-control w-36 px-2 py-1.5 text-sm"
				placeholder="Variant name"
				bind:value={newVariantName}
				aria-invalid={!!fieldErrors.variantName}
			/><button
				type="button"
				class="rs-control px-2 py-1.5 text-sm"
				onclick={() => void addVariant(false)}
				disabled={busy}
			>
				Add variant
			</button><button
				type="button"
				class="rs-control px-2 py-1.5 text-sm"
				onclick={() => void addVariant(true)}
				disabled={busy || !variantId}
			>
				Duplicate
			</button>
			{#if fieldErrors.variantName}<span class="text-xs text-danger">
					{fieldErrors.variantName}
				</span>{/if}
		</div>
		{#if graph}
			<div class="flex flex-wrap items-center gap-2 text-xs">
				<span role="status">
					{saveState === 'saved'
						? 'Saved'
						: saveState === 'saving'
							? 'Saving…'
							: saveState === 'offline'
								? 'Offline draft'
								: saveState === 'conflict'
									? 'Conflict: local draft retained'
									: 'Local changes pending'}
				</span><button
					type="button"
					class="rs-control px-2 py-1"
					onclick={() => void save()}
					disabled={busy || saveState === 'conflict'}
				>
					Save now
				</button><button
					type="button"
					class="rs-control px-2 py-1"
					onclick={undo}
					disabled={history.length === 0}
				>
					Undo
				</button><button
					type="button"
					class="rs-control px-2 py-1"
					onclick={redo}
					disabled={future.length === 0}
				>
					Redo
				</button><button type="button" class="rs-control px-2 py-1" onclick={fitViewport}>
					Fit content
				</button><button
					type="button"
					class="rs-control px-2 py-1"
					onclick={() => movedViewport({ x: 0, y: 0, zoom: 1 })}
				>
					Reset view
				</button>{#if saveState === 'conflict'}<button
						type="button"
						class="rs-control px-2 py-1"
						onclick={() => void reloadGraph()}
					>
						Reload server graph
					</button><button
						type="button"
						class="rs-control px-2 py-1"
						onclick={() => void duplicateLocalDraft()}
					>
						Duplicate local draft
					</button><button
						type="button"
						class="rs-control px-2 py-1"
						onclick={() => void compareGraph()}
					>
						Compare
					</button>{/if}
			</div>
			{#if compareOpen && remoteGraph}<div class="rs-panel p-3 text-xs">
					<div class="flex justify-between">
						<h2 class="font-semibold">Local and server graph</h2>
						<button
							type="button"
							class="rs-control px-2 py-1"
							onclick={() => (compareOpen = false)}
						>
							Close
						</button>
					</div>
					<div class="mt-2 grid gap-3 sm:grid-cols-2">
						<div>
							<h3>Local draft</h3>
							<p>
								{graph.nodes.length} nodes · {graph.edges.length} edges · {graph.annotations.length} annotations
							</p>
							<ul>
								{#each graph.nodes as node (node.id)}<li>
										{node.label || cardNames[node.cardId ?? ''] || 'Unavailable Card'}
									</li>{/each}
							</ul>
						</div>
						<div>
							<h3>Server graph</h3>
							<p>
								{remoteGraph.nodes.length} nodes · {remoteGraph.edges.length} edges · {remoteGraph
									.annotations.length} annotations
							</p>
							<ul>
								{#each remoteGraph.nodes as node (node.id)}<li>
										{node.label || cardNames[node.cardId ?? ''] || 'Unavailable Card'}
									</li>{/each}
							</ul>
						</div>
					</div>
				</div>{/if}
			<div class="grid min-h-[620px] gap-3 lg:grid-cols-[220px_minmax(0,1fr)_260px]">
				<aside class="rs-panel space-y-3 p-3" aria-label="Tree tools">
					<h2 class="text-sm font-semibold">Add node</h2>
					<form
						class="flex gap-1"
						onsubmit={(event) => {
							event.preventDefault();
							void loadCards();
						}}
					>
						<label class="sr-only" for="tree-card-search">Search Cards</label><input
							id="tree-card-search"
							class="rs-control min-w-0 flex-1 px-2 py-1 text-xs"
							placeholder="Search Cards"
							bind:value={cardQuery}
						/><button class="rs-control px-2 py-1 text-xs">Search</button>
					</form>
					<label class="block text-xs">
						Card<select class="rs-control mt-1 w-full px-2 py-2" bind:value={cardId}>
							<option value="">Independent node</option>{#each cards as card (card.id)}<option
									value={card.id}
								>
									{card.name}
								</option>{/each}
						</select>
					</label>
					<label class="block text-xs">
						Label<input
							class="rs-control mt-1 w-full px-2 py-2"
							bind:value={newNodeLabel}
							disabled={!!cardId}
							aria-invalid={!!fieldErrors.nodeLabel}
						/>{#if fieldErrors.nodeLabel}<span class="text-danger">
								{fieldErrors.nodeLabel}
							</span>{/if}
					</label>
					<label class="block text-xs">
						Kind<select class="rs-control mt-1 w-full px-2 py-2" bind:value={newNodeKind}>
							<option value="character">Character</option><option value="entity">
								Entity
							</option><option value="group">Group</option><option value="place">
								Place
							</option><option value="other">Other</option>
						</select>
					</label>
					<label class="block text-xs">
						Placement<select class="rs-control mt-1 w-full px-2 py-2" bind:value={placement}>
							<option value="free">Free</option><option value="left">
								Left of selected
							</option><option value="right">Right of selected</option><option value="above">
								Above selected
							</option><option value="below">Below selected</option><option value="child">
								Child of selected
							</option>
						</select>
					</label>
					<button type="button" class="rs-control w-full px-3 py-2 text-sm" onclick={addNode}>
						Add node
					</button>
					<div class="border-t border-border pt-3">
						<h2 class="mb-2 text-sm font-semibold">Annotations</h2>
						<div class="flex flex-wrap gap-2">
							<button type="button" class="rs-control px-2 py-1 text-xs" onclick={addText}>
								Add text
							</button><button
								type="button"
								class="rs-control px-2 py-1 text-xs"
								onclick={addStroke}
							>
								{drawing ? 'Cancel drawing' : 'Draw stroke'}
							</button>
						</div>
						{#if drawing}<p role="status" class="mt-2 text-xs text-muted-foreground">
								Drag on the canvas to draw a stroke.
							</p>{/if}
					</div>
					<div class="border-t border-border pt-3">
						<h2 class="text-sm font-semibold">Outline</h2>
						<ul class="mt-2 space-y-1 text-xs">
							{#each graph.nodes as node (node.id)}<li>
									<button
										type="button"
										class="w-full rounded px-2 py-1 text-left hover:bg-surface-hover"
										onclick={() => {
											selectedNodeId = node.id;
											selectedEdgeId = '';
											selectedAnnotationId = '';
										}}
									>
										{node.cardId ? cardNames[node.cardId] || 'Unavailable Card' : node.label} · {node.kind}{node.lifeStatus
											? ` · ${node.lifeStatus}`
											: ''}
									</button>
								</li>{/each}{#each graph.edges as edge (edge.id)}<li>
									<button
										type="button"
										class="w-full rounded px-2 py-1 text-left hover:bg-surface-hover"
										onclick={() => void selectEdge(edge.id)}
									>
										{edge.label} · {edge.direction}
									</button>
								</li>{/each}{#each graph.annotations as item (item.id)}<li>
									<button
										type="button"
										class="w-full rounded px-2 py-1 text-left hover:bg-surface-hover"
										onclick={() => {
											selectedAnnotationId = item.id;
											selectedNodeId = '';
											selectedEdgeId = '';
										}}
									>
										{item.kind === 'text' ? item.text : 'Freehand stroke'}
									</button>
								</li>{/each}
						</ul>
					</div>
				</aside>
				<div
					bind:this={canvasElement}
					class="relative min-h-[620px] overflow-hidden rounded-lg border border-border bg-surface"
					aria-label="Relation Tree canvas"
				>
					{#if graph.nodes.length === 0 && graph.annotations.length === 0}<div
							class="pointer-events-none absolute inset-x-0 top-16 z-10 text-center text-sm text-muted-foreground"
						>
							Add your first node using the tools on the left.
						</div>{/if}
					<SvelteFlow
						nodes={flowNodes}
						edges={flowEdges}
						{edgeTypes}
						{viewport}
						onmoveend={(_, value) => movedViewport(value)}
						fitView
						onconnect={connect}
						onnodeclick={({ node }) => {
							if (graph?.nodes.some((item) => item.id === node.id)) {
								selectedNodeId = node.id;
								selectedEdgeId = '';
								selectedAnnotationId = '';
							} else {
								selectedAnnotationId = node.id;
								selectedNodeId = '';
								selectedEdgeId = '';
							}
						}}
						onedgeclick={({ edge }) => void selectEdge(edge.id)}
						onnodedragstop={({ targetNode }) => {
							if (targetNode) moveNode(targetNode.id, targetNode.position);
						}}
						deleteKey={null}
					>
						<Background /><Controls />
					</SvelteFlow>
					<svg
						class="absolute inset-0 z-10 h-full w-full"
						style:pointer-events={drawing ? 'auto' : 'none'}
						role="img"
						aria-label={drawing
							? 'Draw a freehand stroke with the pointer'
							: 'Freehand annotations'}
						onpointerdown={startStroke}
						onpointermove={continueStroke}
						onpointerup={finishStroke}
						onpointercancel={() => (drawPoints = [])}
					>
						<g transform={`translate(${viewport.x} ${viewport.y}) scale(${viewport.zoom})`}>
							{#each graph.annotations as item (item.id)}{#if item.kind === 'stroke'}<polyline
										points={item.points.map((point) => `${point.x},${point.y}`).join(' ')}
										fill="none"
										stroke={item.color}
										stroke-width={item.width}
										stroke-opacity={item.opacity}
										stroke-linecap="round"
										stroke-linejoin="round"
									/>{/if}{/each}
							{#if drawPoints.length > 1}<polyline
									points={drawPoints.map((point) => `${point.x},${point.y}`).join(' ')}
									fill="none"
									stroke="var(--rs-info)"
									stroke-width="3"
									stroke-linecap="round"
									stroke-linejoin="round"
								/>{/if}
						</g>
					</svg>
				</div>
				<aside class="rs-panel space-y-3 p-3" aria-label="Inspector">
					<h2 class="text-sm font-semibold">Inspector</h2>
					{#if selectedNode}
						<p class="text-xs text-muted-foreground">Node · {selectedNode.kind}</p>
						{#if selectedNode.cardId}<p class="text-xs">
								Card: {cardNames[selectedNode.cardId] || 'Unavailable Card'}
							</p>
							<button
								type="button"
								class="rs-control px-2 py-1 text-xs"
								onclick={() => {
									const label = prompt(
										'Independent node label',
										cardNames[selectedNode.cardId!] || selectedNode.label || ''
									);
									if (label?.trim()) editNode({ cardId: null, label: label.trim() });
								}}
							>
								Detach from Card
							</button>{/if}
						<label class="block text-xs">
							{selectedNode.cardId ? 'Display label override' : 'Label'}<input
								class="rs-control mt-1 w-full px-2 py-2"
								value={selectedNode.label ?? ''}
								oninput={(event) => editNode({ label: event.currentTarget.value })}
							/>
						</label>
						<label class="block text-xs">
							Description<textarea
								class="rs-control mt-1 w-full px-2 py-2"
								value={selectedNode.description ?? ''}
								oninput={(event) => editNode({ description: event.currentTarget.value || null })}
							></textarea>
						</label>
						<div class="space-y-2 text-xs">
							<span>Image</span>{#if selectedNode.imageMediaId}<div
									class="h-24 w-24 overflow-hidden rounded border border-border"
								>
									<MediaImage
										{worldId}
										mediaId={selectedNode.imageMediaId}
										alt="Node image"
										imgClass="h-full w-full object-cover"
									/>
								</div>{/if}
							<div class="flex gap-2">
								<button
									type="button"
									class="rs-control px-2 py-1"
									onclick={() => (mediaPickerOpen = true)}
								>
									Choose image
								</button>{#if selectedNode.imageMediaId}<button
										type="button"
										class="rs-control px-2 py-1"
										onclick={() => editNode({ imageMediaId: null })}
									>
										Remove image
									</button>{/if}
							</div>
						</div>
						<label class="block text-xs">
							Node color<input
								type="color"
								class="rs-control mt-1 w-full"
								value={selectedNode.style.color ?? '#8dbbd7'}
								onchange={(event) =>
									editNode({ style: { ...selectedNode.style, color: event.currentTarget.value } })}
							/>
						</label>
						<label class="block text-xs">
							Icon key<input
								class="rs-control mt-1 w-full px-2 py-2"
								value={selectedNode.style.icon ?? ''}
								oninput={(event) =>
									editNode({
										style: { ...selectedNode.style, icon: event.currentTarget.value || null }
									})}
							/>
						</label>
						<label class="block text-xs">
							Kind<select
								class="rs-control mt-1 w-full px-2 py-2"
								value={selectedNode.kind}
								onchange={(event) =>
									editNode({
										kind: event.currentTarget.value as api.RelationNode['kind'],
										lifeStatus:
											event.currentTarget.value === 'character' ? selectedNode?.lifeStatus : null
									})}
							>
								<option value="character">Character</option><option value="entity">
									Entity
								</option><option value="group">Group</option><option value="place">
									Place
								</option><option value="other">Other</option>
							</select>
						</label>
						{#if selectedNode.kind === 'character'}<label class="block text-xs">
								Life status<select
									class="rs-control mt-1 w-full px-2 py-2"
									value={selectedNode.lifeStatus ?? ''}
									onchange={(event) =>
										editNode({
											lifeStatus: (event.currentTarget.value ||
												null) as api.RelationNode['lifeStatus']
										})}
								>
									<option value="">Unspecified</option><option value="alive">Alive</option><option
										value="deceased"
									>
										Deceased
									</option>
								</select>
							</label>{/if}
						<div class="grid grid-cols-2 gap-2">
							<label class="text-xs">
								X<input
									type="number"
									class="rs-control mt-1 w-full px-2 py-2"
									value={selectedNode.position.x}
									onchange={(event) =>
										editNode({
											position: { ...selectedNode.position, x: Number(event.currentTarget.value) }
										})}
								/>
							</label><label class="text-xs">
								Y<input
									type="number"
									class="rs-control mt-1 w-full px-2 py-2"
									value={selectedNode.position.y}
									onchange={(event) =>
										editNode({
											position: { ...selectedNode.position, y: Number(event.currentTarget.value) }
										})}
								/>
							</label>
						</div>
						<div class="grid grid-cols-2 gap-2 text-xs">
							<label>
								Width<input
									type="number"
									min="1"
									max="2000"
									class="rs-control mt-1 w-full px-2 py-2"
									value={selectedNode.size?.width ?? 160}
									onchange={(event) =>
										editNode({
											size: {
												width: Number(event.currentTarget.value),
												height: selectedNode.size?.height ?? 72
											}
										})}
								/>
							</label><label>
								Height<input
									type="number"
									min="1"
									max="2000"
									class="rs-control mt-1 w-full px-2 py-2"
									value={selectedNode.size?.height ?? 72}
									onchange={(event) =>
										editNode({
											size: {
												width: selectedNode.size?.width ?? 160,
												height: Number(event.currentTarget.value)
											}
										})}
								/>
							</label>
						</div>
						<button
							type="button"
							class="rs-control px-2 py-1 text-xs text-danger"
							onclick={removeNode}
						>
							Remove node
						</button>
					{:else if selectedEdge}
						<p class="text-xs text-muted-foreground">Connection</p>
						<label class="block text-xs">
							Label<input
								class="rs-control mt-1 w-full px-2 py-2"
								value={selectedEdge.label}
								oninput={(event) => editEdge({ label: event.currentTarget.value })}
							/>
						</label>
						<label class="block text-xs">
							Direction<select
								class="rs-control mt-1 w-full px-2 py-2"
								value={selectedEdge.direction}
								onchange={(event) =>
									editEdge({
										direction: event.currentTarget.value as api.RelationEdge['direction']
									})}
							>
								<option value="undirected">Undirected</option><option value="directed">
									Directed
								</option>
							</select>
						</label>
						<label class="block text-xs">
							Line style<select
								class="rs-control mt-1 w-full px-2 py-2"
								value={selectedEdge.lineStyle}
								onchange={(event) =>
									editEdge({
										lineStyle: event.currentTarget.value as api.RelationEdge['lineStyle']
									})}
							>
								<option value="solid">Solid</option><option value="dashed">Dashed</option><option
									value="dotted"
								>
									Dotted
								</option>
							</select>
						</label>
						<label class="block text-xs">
							Icon key<input
								class="rs-control mt-1 w-full px-2 py-2"
								value={selectedEdge.icon ?? ''}
								oninput={(event) => editEdge({ icon: event.currentTarget.value || null })}
							/>
						</label>
						<label class="block text-xs">
							Existing relationship<select
								class="rs-control mt-1 w-full px-2 py-2"
								value={selectedEdge.relationshipId ?? ''}
								disabled={relationshipLoading}
								onchange={(event) =>
									editEdge({ relationshipId: event.currentTarget.value || null })}
							>
								<option value="">None</option>
								{#if selectedEdge.relationshipId && !relationships.some((item) => item.id === selectedEdge.relationshipId)}<option
										value={selectedEdge.relationshipId}
									>
										Unavailable relationship
									</option>{/if}
								{#each relationships as item (item.id)}<option value={item.id}>
										{item.type} · {item.sourceCard.name} / {item.targetCard.name}
									</option>{/each}
							</select>
						</label>
						{#if relationshipLoading}<p role="status" class="text-xs text-muted-foreground">
								Loading relationships…
							</p>{/if}
						<label class="block text-xs">
							Line color<input
								type="color"
								class="rs-control mt-1 w-full"
								value={selectedEdge.color ?? '#8dbbd7'}
								onchange={(event) => editEdge({ color: event.currentTarget.value })}
							/>
						</label>
						<fieldset class="grid grid-cols-2 gap-2 text-xs">
							<legend>Source anchor (0–1)</legend><label>
								X<input
									type="number"
									min="0"
									max="1"
									step="0.05"
									class="rs-control mt-1 w-full px-2 py-1"
									value={selectedEdge.sourceAnchor.x}
									onchange={(event) =>
										editEdge({
											sourceAnchor: {
												...selectedEdge.sourceAnchor,
												x: Number(event.currentTarget.value)
											}
										})}
								/>
							</label><label>
								Y<input
									type="number"
									min="0"
									max="1"
									step="0.05"
									class="rs-control mt-1 w-full px-2 py-1"
									value={selectedEdge.sourceAnchor.y}
									onchange={(event) =>
										editEdge({
											sourceAnchor: {
												...selectedEdge.sourceAnchor,
												y: Number(event.currentTarget.value)
											}
										})}
								/>
							</label>
						</fieldset>
						<fieldset class="grid grid-cols-2 gap-2 text-xs">
							<legend>Target anchor (0–1)</legend><label>
								X<input
									type="number"
									min="0"
									max="1"
									step="0.05"
									class="rs-control mt-1 w-full px-2 py-1"
									value={selectedEdge.targetAnchor.x}
									onchange={(event) =>
										editEdge({
											targetAnchor: {
												...selectedEdge.targetAnchor,
												x: Number(event.currentTarget.value)
											}
										})}
								/>
							</label><label>
								Y<input
									type="number"
									min="0"
									max="1"
									step="0.05"
									class="rs-control mt-1 w-full px-2 py-1"
									value={selectedEdge.targetAnchor.y}
									onchange={(event) =>
										editEdge({
											targetAnchor: {
												...selectedEdge.targetAnchor,
												y: Number(event.currentTarget.value)
											}
										})}
								/>
							</label>
						</fieldset>
						<div class="text-xs">
							<div class="flex items-center justify-between">
								<span>Bend points</span><button
									type="button"
									class="rs-control px-2 py-1"
									disabled={selectedEdge.bendPoints.length >= 20}
									onclick={() =>
										editEdge({ bendPoints: [...selectedEdge.bendPoints, { x: 0, y: 0 }] })}
								>
									Add point
								</button>
							</div>
							{#each selectedEdge.bendPoints as point, index (index)}<div
									class="mt-1 flex items-center gap-1"
								>
									<label class="sr-only" for={`bend-x-${index}`}>Bend {index + 1} X</label><input
										id={`bend-x-${index}`}
										type="number"
										class="rs-control w-20 px-1 py-1"
										value={point.x}
										onchange={(event) =>
											editEdge({
												bendPoints: selectedEdge.bendPoints.map((item, at) =>
													at === index ? { ...item, x: Number(event.currentTarget.value) } : item
												)
											})}
									/><label class="sr-only" for={`bend-y-${index}`}>Bend {index + 1} Y</label><input
										id={`bend-y-${index}`}
										type="number"
										class="rs-control w-20 px-1 py-1"
										value={point.y}
										onchange={(event) =>
											editEdge({
												bendPoints: selectedEdge.bendPoints.map((item, at) =>
													at === index ? { ...item, y: Number(event.currentTarget.value) } : item
												)
											})}
									/><button
										type="button"
										class="rs-control px-1 py-1"
										aria-label={`Remove bend ${index + 1}`}
										onclick={() =>
											editEdge({
												bendPoints: selectedEdge.bendPoints.filter((_, at) => at !== index)
											})}
									>
										×
									</button>
								</div>{/each}
						</div>
						<button
							type="button"
							class="rs-control px-2 py-1 text-xs text-danger"
							onclick={removeEdge}
						>
							Remove connection
						</button>
					{:else if selectedAnnotation}
						<p class="text-xs text-muted-foreground">
							{selectedAnnotation.kind === 'text' ? 'Text annotation' : 'Freehand stroke'}
						</p>
						{#if selectedAnnotation.kind === 'text'}<label class="block text-xs">
								Text<textarea
									class="rs-control mt-1 w-full px-2 py-2"
									value={selectedAnnotation.text}
									oninput={(event) => editAnnotation(event.currentTarget.value)}></textarea>
							</label>{:else}<label class="block text-xs">
								Stroke color<input
									type="color"
									class="rs-control mt-1 w-full"
									value={selectedAnnotation.color}
									onchange={(event) => editStroke({ color: event.currentTarget.value })}
								/>
							</label><label class="block text-xs">
								Width<input
									type="number"
									min="0.5"
									max="64"
									step="0.5"
									class="rs-control mt-1 w-full px-2 py-2"
									value={selectedAnnotation.width}
									onchange={(event) => editStroke({ width: Number(event.currentTarget.value) })}
								/>
							</label><label class="block text-xs">
								Opacity<input
									type="number"
									min="0"
									max="1"
									step="0.1"
									class="rs-control mt-1 w-full px-2 py-2"
									value={selectedAnnotation.opacity}
									onchange={(event) => editStroke({ opacity: Number(event.currentTarget.value) })}
								/>
							</label>{/if}
						<button
							type="button"
							class="rs-control px-2 py-1 text-xs text-danger"
							onclick={removeAnnotation}
						>
							Remove annotation
						</button>
					{:else}<p class="text-xs text-muted-foreground">
							Select a node, connection, or annotation to edit it. Drag from a node handle to
							connect nodes.
						</p>{/if}
				</aside>
			</div>
		{:else if !loading}<div role="alert" class="rs-panel p-4 text-sm">
				Unable to load a variant graph. <button
					type="button"
					class="rs-control px-2 py-1"
					onclick={() => void loadTree()}
				>
					Retry
				</button>
			</div>{/if}
	{/if}
</div>
<MediaPicker
	{worldId}
	open={mediaPickerOpen}
	selectedId={selectedNode?.imageMediaId ?? null}
	title="Choose node image"
	onclose={() => (mediaPickerOpen = false)}
	onselect={(asset: MediaAsset) => {
		editNode({ imageMediaId: asset.id });
		mediaPickerOpen = false;
	}}
/>
