import type { CanvasScene } from '#lib/api/canvases.ts';

export const CANVAS_SCHEMA_VERSION = 1;
export const MAX_CANVAS_ELEMENTS = 2000;
export const MAX_CANVAS_GROUPS = 500;
export const MAX_CANVAS_SCENE_BYTES = 10 * 1024 * 1024;

export function emptyCanvasScene(canvasId: string, sceneVersion = 1): CanvasScene {
	return {
		canvasId,
		schemaVersion: CANVAS_SCHEMA_VERSION,
		sceneVersion,
		elements: [],
		groups: [],
		viewport: { x: 0, y: 0, zoom: 1 }
	};
}

export function validateCanvasScene(scene: CanvasScene): string | null {
	if (scene.elements.length > MAX_CANVAS_ELEMENTS) {
		return `This Canvas has more than ${MAX_CANVAS_ELEMENTS.toLocaleString()} elements. Remove elements before saving.`;
	}
	if (scene.groups.length > MAX_CANVAS_GROUPS) {
		return `This Canvas has more than ${MAX_CANVAS_GROUPS.toLocaleString()} groups. Remove groups before saving.`;
	}
	const elementIds = new Set(scene.elements.map((element) => element.id));
	const groupIds = new Set(scene.groups.map((group) => group.id));
	const parentByChild = new Map<string, string>();
	for (const group of scene.groups) {
		if (group.childIds.length === 0 || group.childIds.length > MAX_CANVAS_ELEMENTS) {
			return `Group ${group.id} must contain between 1 and ${MAX_CANVAS_ELEMENTS.toLocaleString()} items.`;
		}
		if (new Set(group.childIds).size !== group.childIds.length) {
			return `Group ${group.id} contains duplicate items.`;
		}
		for (const childId of group.childIds) {
			if (!elementIds.has(childId) && !groupIds.has(childId)) {
				return `Group ${group.id} refers to a missing item.`;
			}
			const existingParent = parentByChild.get(childId);
			if (existingParent) return `Canvas item ${childId} belongs to more than one group.`;
			parentByChild.set(childId, group.id);
		}
		if (
			(group.x !== undefined && (!Number.isFinite(group.x) || Math.abs(group.x) > 1_000_000)) ||
			(group.y !== undefined && (!Number.isFinite(group.y) || Math.abs(group.y) > 1_000_000)) ||
			(group.width !== undefined &&
				(!Number.isFinite(group.width) || group.width <= 0 || group.width > 20_000)) ||
			(group.height !== undefined &&
				(!Number.isFinite(group.height) || group.height <= 0 || group.height > 20_000))
		) {
			return `Group ${group.id} has invalid bounds.`;
		}
	}
	for (const group of scene.groups) {
		const nestingDepth = groupDepth(group.id, scene.groups, groupIds, new Set());
		if (nestingDepth === null) return `Group ${group.id} contains a cycle.`;
		if (nestingDepth > 8) return `Group ${group.id} exceeds the 8-level nesting limit.`;
	}
	if (new TextEncoder().encode(JSON.stringify(scene)).byteLength > MAX_CANVAS_SCENE_BYTES) {
		return 'This Canvas exceeds the 10 MiB scene limit. Remove content before saving; nothing was truncated.';
	}
	for (const element of scene.elements) {
		if (!Number.isFinite(element.x) || !Number.isFinite(element.y)) {
			return `Element ${element.id} has an invalid position.`;
		}
		if (Math.abs(element.x) > 1_000_000 || Math.abs(element.y) > 1_000_000) {
			return `Element ${element.id} is outside the supported Canvas bounds.`;
		}
		if (
			(element.width !== undefined &&
				(!Number.isFinite(element.width) || element.width <= 0 || element.width > 20_000)) ||
			(element.height !== undefined &&
				(!Number.isFinite(element.height) || element.height <= 0 || element.height > 20_000))
		) {
			return `Element ${element.id} has an invalid size.`;
		}
		if (element.type === 'text') {
			const text = element.text as { text?: unknown } | undefined;
			if (typeof text?.text !== 'string' || text.text.length < 1 || text.text.length > 20_000) {
				return `Text element ${element.id} must contain between 1 and 20,000 characters.`;
			}
		}
		if (element.type === 'draw') {
			const draw = element.draw as
				{ points?: unknown; color?: unknown; width?: unknown; opacity?: unknown } | undefined;
			if (
				!Array.isArray(draw?.points) ||
				draw.points.length < 2 ||
				draw.points.length > 20_000 ||
				typeof draw.color !== 'string' ||
				!/^#[0-9A-Fa-f]{6}$/.test(draw.color) ||
				typeof draw.width !== 'number' ||
				draw.width < 0.5 ||
				draw.width > 64 ||
				typeof draw.opacity !== 'number' ||
				draw.opacity < 0 ||
				draw.opacity > 1
			) {
				return `Freehand element ${element.id} has invalid points or style.`;
			}
			if (
				draw.points.some(
					(point) =>
						!point ||
						typeof point !== 'object' ||
						!Number.isFinite((point as { x?: number }).x) ||
						!Number.isFinite((point as { y?: number }).y)
				)
			) {
				return `Freehand element ${element.id} contains an invalid point.`;
			}
		}
	}
	if (
		!Number.isFinite(scene.viewport.x) ||
		!Number.isFinite(scene.viewport.y) ||
		!Number.isFinite(scene.viewport.zoom) ||
		Math.abs(scene.viewport.x) > 1_000_000 ||
		Math.abs(scene.viewport.y) > 1_000_000 ||
		scene.viewport.zoom < 0.05 ||
		scene.viewport.zoom > 8
	) {
		return 'The Canvas viewport is outside the supported bounds.';
	}
	return null;
}

function groupDepth(
	groupId: string,
	groups: CanvasScene['groups'],
	groupIds: Set<string>,
	visited: Set<string>
): number | null {
	if (visited.has(groupId)) return null;
	const nextVisited = new Set(visited).add(groupId);
	const group = groups.find((item) => item.id === groupId);
	if (!group) return 0;
	let depth = 1;
	for (const childId of group.childIds) {
		if (!groupIds.has(childId)) continue;
		const childDepth = groupDepth(childId, groups, groupIds, nextVisited);
		if (childDepth === null) return null;
		depth = Math.max(depth, childDepth + 1);
	}
	return depth;
}
