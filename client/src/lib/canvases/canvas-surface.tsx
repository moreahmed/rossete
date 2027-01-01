import { useCallback, useEffect, useRef } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { Editor, Tldraw, createShapeId, toRichText, type TLShape, type TLShapeId } from 'tldraw';
import type { CanvasElement, CanvasScene } from '#lib/api/canvases.ts';
import { generateUuid } from '#lib/api/cards.ts';
import { mediaContentPath } from '#lib/api/media.ts';
import 'tldraw/tldraw.css';

export interface CanvasSurfaceController {
	replaceScene(scene: CanvasScene, cardNames?: Record<string, string>): void;
	addText(): void;
	addShape(): void;
	addEllipse(): void;
	addLine(): void;
	addFrame(): void;
	addCard(cardId: string, label: string): void;
	addImage(mediaId: string, altText: string): void;
	groupSelected(): void;
	ungroupSelected(): void;
	setReadOnly(value: boolean): void;
	activateDraw(): void;
	selectElement(elementId: string): void;
}

function drawSizePixels(value: string): number {
	return value === 's' ? 1.5 : value === 'l' ? 5 : value === 'xl' ? 8 : 3;
}

interface MountOptions {
	worldId: string;
	scene: CanvasScene;
	cardNames: Record<string, string>;
	readOnly?: boolean;
	hideUi?: boolean;
	minHeight?: string;
	onchange: (scene: CanvasScene) => void;
	onready: (controller: CanvasSurfaceController) => void;
}

interface RosseteMeta {
	elementId: string;
	elementType: CanvasElement['type'] | 'unavailable';
	data?: Record<string, unknown>;
	baseX?: number;
	baseY?: number;
	label?: string;
	originalElement?: unknown;
}

interface RosseteGroupMeta {
	groupId: string;
	name?: string;
}

function readMeta(shape: TLShape): RosseteMeta | null {
	const rossete = (shape.meta as { rossete?: RosseteMeta } | undefined)?.rossete;
	return rossete?.elementId && rossete.elementType ? rossete : null;
}

function readGroupMeta(shape: TLShape): RosseteGroupMeta | null {
	const rossete = (shape.meta as { rosseteGroup?: RosseteGroupMeta } | undefined)?.rosseteGroup;
	return rossete?.groupId ? rossete : null;
}

function apiElementShape(
	element: CanvasElement,
	worldId: string,
	cardNames: Record<string, string>
) {
	const meta: RosseteMeta = {
		elementId: element.id,
		elementType: element.type,
		data: payloadOf(element),
		baseX: element.x,
		baseY: element.y,
		label: labelFor(element, cardNames),
		originalElement: element
	};
	const base = {
		id: createShapeId(element.id),
		x: element.x,
		y: element.y,
		rotation: Number(element.rotation ?? 0) * (Math.PI / 180),
		isLocked: element.locked ?? false,
		meta: { rossete: meta }
	};
	if (!['card', 'image', 'text', 'shape', 'frame', 'draw'].includes(element.type)) {
		return {
			...base,
			isLocked: true,
			type: 'geo',
			props: {
				geo: 'rectangle',
				w: Number(element.width ?? 220),
				h: Number(element.height ?? 100),
				richText: toRichText('Unsupported element · read-only'),
				fill: 'semi',
				color: 'black'
			},
			meta: {
				rossete: {
					...meta,
					elementType: 'unavailable'
				}
			}
		};
	}
	if (element.type === 'text') {
		const text = element.text as {
			text?: string;
			fontSize?: number;
			color?: string;
			align?: string;
		};
		return {
			...base,
			type: 'text',
			props: {
				richText: toRichText(text.text ?? 'Text'),
				w: Number(element.width ?? 220),
				size: textSize(text.fontSize),
				textAlign: text.align === 'center' ? 'middle' : text.align === 'right' ? 'end' : 'start',
				color: 'black'
			}
		};
	}
	if (element.type === 'frame') {
		const frame = element.frame as { title?: string };
		return {
			...base,
			type: 'frame',
			props: {
				w: Number(element.width ?? 440),
				h: Number(element.height ?? 300),
				name: frame.title ?? 'Section',
				color: 'blue'
			}
		};
	}
	if (element.type === 'image') {
		const image = element.image as {
			mediaId?: string;
			altText?: string;
			crop?: { x: number; y: number; width: number; height: number };
		};
		const crop = image.crop
			? {
					topLeft: { x: image.crop.x, y: image.crop.y },
					bottomRight: {
						x: image.crop.x + image.crop.width,
						y: image.crop.y + image.crop.height
					}
				}
			: null;
		return {
			...base,
			type: 'image',
			props: {
				w: Number(element.width ?? 260),
				h: Number(element.height ?? 170),
				playing: false,
				url: image.mediaId ? mediaContentPath(worldId, image.mediaId) : '',
				assetId: null,
				crop,
				flipX: false,
				flipY: false,
				altText: image.altText ?? 'Media reference'
			}
		};
	}
	if (element.type === 'draw') {
		const draw = element.draw as {
			points?: { x: number; y: number }[];
			color?: string;
			width?: number;
			opacity?: number;
		};
		const points = draw.points ?? [];
		return {
			...base,
			type: 'draw',
			props: {
				color: 'blue',
				fill: 'none',
				dash: 'draw',
				size: drawSize(draw.width),
				segments:
					points.length > 1
						? [{ type: 'free', path: encodePath(points, element.x, element.y), dim: 2 }]
						: [],
				isComplete: true,
				isClosed: false,
				isPen: false,
				scale: 1,
				scaleX: 1,
				scaleY: 1
			}
		};
	}

	const payload = (element[element.type] ?? {}) as Record<string, unknown>;
	if (element.type === 'shape' && payload.shapeKind === 'line') {
		return {
			...base,
			type: 'arrow',
			props: {
				kind: 'elbow',
				start: { x: 0, y: 0 },
				end: { x: Number(element.width ?? 180), y: Number(element.height ?? 120) },
				arrowheadStart: 'none',
				arrowheadEnd: 'none'
			}
		};
	}
	const kind =
		element.type === 'card'
			? 'rectangle'
			: payload.shapeKind === 'ellipse'
				? 'ellipse'
				: 'rectangle';
	const label =
		element.type === 'card'
			? typeof payload.cardId === 'string'
				? (cardNames[payload.cardId] ?? 'Unavailable Card')
				: 'Unavailable Card'
			: '';
	return {
		...base,
		type: 'geo',
		props: {
			geo: kind,
			w: Number(element.width ?? (element.type === 'card' ? 260 : 180)),
			h: Number(element.height ?? (element.type === 'card' ? 130 : 120)),
			richText: toRichText(label),
			fill: element.type === 'card' ? 'semi' : 'none',
			color: 'blue',
			dash: 'draw',
			size: 'm',
			labelColor: 'black',
			url: '',
			growY: 0,
			scale: 1,
			flipX: false,
			flipY: false,
			font: 'draw',
			align: 'middle',
			verticalAlign: 'middle'
		}
	};
}

function payloadOf(element: CanvasElement): Record<string, unknown> | undefined {
	const key = element.type;
	const value = element[key];
	return value && typeof value === 'object' && !Array.isArray(value)
		? (value as Record<string, unknown>)
		: undefined;
}

function labelFor(element: CanvasElement, cardNames: Record<string, string>): string | undefined {
	const payload = payloadOf(element);
	if (element.type === 'card') {
		const cardId = typeof payload?.cardId === 'string' ? payload.cardId : '';
		return cardNames[cardId] ?? 'Unavailable Card';
	}
	if (element.type === 'image')
		return typeof payload?.altText === 'string' ? payload.altText : 'Image reference';
	if (element.type === 'frame')
		return typeof payload?.title === 'string' ? payload.title : 'Section';
	if (element.type === 'text') return typeof payload?.text === 'string' ? payload.text : 'Text';
	return undefined;
}

function textSize(value: unknown): 's' | 'm' | 'l' | 'xl' {
	const size = Number(value ?? 16);
	return size < 14 ? 's' : size < 22 ? 'm' : size < 36 ? 'l' : 'xl';
}

function drawSize(value: unknown): 's' | 'm' | 'l' | 'xl' {
	const size = Number(value ?? 2);
	return size < 2 ? 's' : size < 4 ? 'm' : size < 8 ? 'l' : 'xl';
}

function toPlainText(value: unknown): string {
	if (!value || typeof value !== 'object') return '';
	const doc = value as { content?: unknown[] };
	return (doc.content ?? [])
		.map((block) => {
			if (!block || typeof block !== 'object') return '';
			const content = (block as { content?: unknown[] }).content ?? [];
			return content
				.map((node) =>
					node && typeof node === 'object' && typeof (node as { text?: unknown }).text === 'string'
						? (node as { text: string }).text
						: ''
				)
				.join('');
		})
		.join('\n');
}

function encodePath(points: { x: number; y: number }[], originX: number, originY: number): string {
	const bytes = new Uint8Array(12 + Math.max(0, points.length - 1) * 4);
	const view = new DataView(bytes.buffer);
	let previousX = points[0].x - originX;
	let previousY = points[0].y - originY;
	view.setFloat32(0, previousX, true);
	view.setFloat32(4, previousY, true);
	view.setFloat32(8, 0.5, true);
	for (let index = 1; index < points.length; index += 1) {
		const offset = 12 + (index - 1) * 4;
		const x = points[index].x - originX;
		const y = points[index].y - originY;
		view.setInt16(offset, floatToHalf(x - previousX), true);
		view.setInt16(offset + 2, floatToHalf(y - previousY), true);
		previousX = x;
		previousY = y;
	}
	let binary = '';
	for (const byte of bytes) binary += String.fromCharCode(byte);
	return btoa(binary);
}

function floatToHalf(value: number): number {
	const float = new Float32Array([value]);
	const bits = new Uint32Array(float.buffer)[0];
	const sign = (bits >>> 16) & 0x8000;
	const exponent = ((bits >>> 23) & 0xff) - 127 + 15;
	let mantissa = bits & 0x7fffff;
	if (exponent <= 0) {
		if (exponent < -10) return sign;
		mantissa = (mantissa | 0x800000) >> (1 - exponent);
		return sign | ((mantissa + 0x1000) >> 13);
	}
	if (exponent >= 31) return sign | 0x7c00;
	return sign | (exponent << 10) | ((mantissa + 0x1000) >> 13);
}

function halfToFloat(value: number): number {
	const sign = (value & 0x8000) === 0 ? 1 : -1;
	const exponent = (value >> 10) & 0x1f;
	const fraction = value & 0x3ff;
	if (exponent === 0) return sign * Math.pow(2, -14) * (fraction / 1024);
	if (exponent === 31) return sign * (fraction ? Number.NaN : Number.POSITIVE_INFINITY);
	return sign * Math.pow(2, exponent - 15) * (1 + fraction / 1024);
}

function decodePath(
	path: string,
	x: number,
	y: number,
	dimension: number
): { x: number; y: number }[] {
	const binary = atob(path);
	const bytes = Uint8Array.from(binary, (character) => character.charCodeAt(0));
	if (bytes.byteLength < 12) return [];
	const view = new DataView(bytes.buffer, bytes.byteOffset, bytes.byteLength);
	const result = [{ x: x + view.getFloat32(0, true), y: y + view.getFloat32(4, true) }];
	let currentX = view.getFloat32(0, true);
	let currentY = view.getFloat32(4, true);
	const step = dimension === 2 ? 4 : 6;
	for (let offset = 12; offset + step <= bytes.byteLength; offset += step) {
		currentX += halfToFloat(view.getInt16(offset, true));
		currentY += halfToFloat(view.getInt16(offset + 2, true));
		result.push({ x: x + currentX, y: y + currentY });
	}
	return result;
}

function fromShape(editor: Editor, shape: TLShape): CanvasElement | null {
	if (shape.type === 'group') return null;
	let meta = readMeta(shape);
	if (!meta) {
		meta = {
			elementId: generateUuid(),
			elementType:
				shape.type === 'text'
					? 'text'
					: shape.type === 'draw'
						? 'draw'
						: shape.type === 'frame'
							? 'frame'
							: 'shape',
			baseX: shape.x,
			baseY: shape.y
		};
		editor.updateShape({
			id: shape.id,
			type: shape.type,
			meta: { ...shape.meta, rossete: meta }
		} as never);
	}
	if (meta.elementType === 'unavailable') {
		return meta.originalElement && typeof meta.originalElement === 'object'
			? (meta.originalElement as CanvasElement)
			: null;
	}
	const bounds = editor.getShapePageBounds(shape.id);
	const width = bounds?.w ?? 160;
	const height = bounds?.h ?? 100;
	const element: CanvasElement = {
		id: meta.elementId,
		type: meta.elementType,
		x: shape.x,
		y: shape.y,
		width,
		height,
		rotation: (shape.rotation * 180) / Math.PI,
		locked: shape.isLocked
	};
	const saved = meta.data ?? {};
	if (meta.elementType === 'text' && shape.type === 'text') {
		element.text = {
			...saved,
			text: toPlainText(shape.props.richText),
			fontSize: Number(saved.fontSize ?? 16),
			align:
				shape.props.textAlign === 'middle'
					? 'center'
					: shape.props.textAlign === 'end'
						? 'right'
						: 'left',
			color: typeof saved.color === 'string' ? saved.color : '#172A3A'
		};
	} else if (meta.elementType === 'frame' && shape.type === 'frame') {
		element.frame = { ...saved, title: shape.props.name };
	} else if (meta.elementType === 'draw' && shape.type === 'draw') {
		const points = shape.props.segments.flatMap((segment) =>
			decodePath(segment.path, shape.x, shape.y, segment.dim ?? 3)
		);
		element.draw = {
			...saved,
			points,
			color: typeof saved.color === 'string' ? saved.color : '#B7D5EB',
			width: Number(saved.width ?? drawSizePixels(shape.props.size)),
			opacity: Number(saved.opacity ?? 1)
		};
	} else if (meta.elementType === 'card') {
		element.card = saved;
	} else if (meta.elementType === 'image') {
		const crop =
			shape.type === 'image' && shape.props.crop
				? {
						x: shape.props.crop.topLeft.x,
						y: shape.props.crop.topLeft.y,
						width: shape.props.crop.bottomRight.x - shape.props.crop.topLeft.x,
						height: shape.props.crop.bottomRight.y - shape.props.crop.topLeft.y
					}
				: (saved.crop as Record<string, unknown> | undefined);
		element.image = {
			...saved,
			...(crop ? { crop } : {}),
			...(shape.type === 'image' ? { altText: shape.props.altText } : {})
		};
	} else {
		const shapeKind =
			shape.type === 'arrow'
				? 'line'
				: shape.type === 'geo' && shape.props.geo === 'ellipse'
					? 'ellipse'
					: ((saved.shapeKind as string) ?? 'rectangle');
		element.shape = {
			...saved,
			shapeKind: shapeKind === 'ellipse' || shapeKind === 'line' ? shapeKind : 'rectangle',
			strokeWidth: Number(saved.strokeWidth ?? 1)
		};
	}
	if (meta.originalElement && typeof meta.originalElement === 'object') {
		const original = meta.originalElement as CanvasElement;
		const originalPayload = original[meta.elementType];
		const updatedPayload = element[meta.elementType];
		return {
			...original,
			...element,
			[meta.elementType]: {
				...(originalPayload && typeof originalPayload === 'object' ? originalPayload : {}),
				...(updatedPayload && typeof updatedPayload === 'object' ? updatedPayload : {})
			}
		};
	}
	return element;
}

function shapesFromScene(
	editor: Editor,
	scene: CanvasScene,
	worldId: string,
	cardNames: Record<string, string>
): void {
	const oldIds = editor.getCurrentPageShapes().map((shape) => shape.id);
	if (oldIds.length) editor.deleteShapes(oldIds);
	const elements = JSON.parse(JSON.stringify(scene.elements)) as CanvasElement[];
	const shapes = elements.map(
		(element) => apiElementShape(element, worldId, cardNames) as unknown as TLShape
	);
	if (shapes.length) editor.createShapes(shapes);
	const ids = new Map<string, TLShapeId>(
		scene.elements.map((element) => [element.id, createShapeId(element.id)])
	);
	let pending = [...scene.groups];
	while (pending.length) {
		const next = pending.filter((group) => group.childIds.every((childId) => ids.has(childId)));
		if (!next.length) break;
		for (const group of next) {
			const groupId = createShapeId(group.id);
			editor.groupShapes(
				group.childIds.map((childId) => ids.get(childId)!),
				{ groupId, select: false }
			);
			const created = editor.getShape(groupId);
			if (created) {
				editor.updateShape({
					id: groupId,
					type: 'group',
					meta: { ...created.meta, rosseteGroup: { groupId: group.id, name: group.name } }
				});
				ids.set(group.id, groupId);
			}
			pending = pending.filter((candidate) => candidate.id !== group.id);
		}
	}
	editor.setCamera({ x: scene.viewport.x, y: scene.viewport.y, z: scene.viewport.zoom });
}

function serializeScene(editor: Editor, scene: CanvasScene): CanvasScene {
	const shapes = editor.getCurrentPageShapes();
	const elements = shapes
		.map((shape) => fromShape(editor, shape))
		.filter((element): element is CanvasElement => element !== null);
	const groupShapes = editor.getCurrentPageShapes().filter((shape) => shape.type === 'group');
	for (const shape of groupShapes) {
		if (!readGroupMeta(shape)) {
			const meta = { groupId: generateUuid(), name: 'Group' };
			editor.updateShape({
				id: shape.id,
				type: 'group',
				meta: { ...shape.meta, rosseteGroup: meta }
			});
		}
	}
	const groups = groupShapes
		.map((shape) => {
			const meta = readGroupMeta(shape)!;
			const bounds = editor.getShapePageBounds(shape.id);
			const childIds = editor
				.getCurrentPageShapes()
				.filter((child) => child.parentId === shape.id)
				.map((child) =>
					child.type === 'group' ? readGroupMeta(child)?.groupId : readMeta(child)?.elementId
				)
				.filter((id): id is string => Boolean(id));
			return {
				id: meta.groupId,
				name: meta.name ?? 'Group',
				childIds,
				...(bounds ? { x: bounds.x, y: bounds.y, width: bounds.w, height: bounds.h } : {})
			};
		})
		.filter((group) => group.childIds.length > 0);
	const camera = editor.getCamera();
	return {
		...scene,
		elements,
		groups,
		viewport: { x: camera.x, y: camera.y, zoom: camera.z }
	};
}

function CanvasApp({
	worldId,
	initialScene,
	cardNames: initialCardNames,
	readOnly,
	hideUi,
	minHeight,
	onchange,
	onready
}: Omit<MountOptions, 'scene'> & { initialScene: CanvasScene; readOnly: boolean }) {
	const editorRef = useRef<Editor | null>(null);
	const sceneRef = useRef(initialScene);
	const cardNamesRef = useRef(initialCardNames);
	const onchangeRef = useRef(onchange);
	const onreadyRef = useRef(onready);
	const timerRef = useRef<ReturnType<typeof setTimeout> | null>(null);
	const replacingSceneRef = useRef(false);
	sceneRef.current = initialScene;
	onchangeRef.current = onchange;
	onreadyRef.current = onready;
	useEffect(() => {
		editorRef.current?.updateInstanceState({ isReadonly: readOnly });
	}, [readOnly]);

	const scheduleSave = useCallback(() => {
		if (replacingSceneRef.current) return;
		if (timerRef.current) clearTimeout(timerRef.current);
		timerRef.current = setTimeout(() => {
			const editor = editorRef.current;
			if (editor) onchangeRef.current(serializeScene(editor, sceneRef.current));
		}, 650);
	}, []);

	const handleMount = useCallback(
		(editor: Editor) => {
			editorRef.current = editor;
			shapesFromScene(editor, sceneRef.current, worldId, cardNamesRef.current);
			editor.updateInstanceState({ isReadonly: readOnly });
			editor.store.listen(scheduleSave, { scope: 'all' });
			onreadyRef.current({
				replaceScene(nextScene, nextCardNames = cardNamesRef.current) {
					sceneRef.current = nextScene;
					cardNamesRef.current = nextCardNames;
					if (timerRef.current) clearTimeout(timerRef.current);
					timerRef.current = null;
					replacingSceneRef.current = true;
					try {
						shapesFromScene(editor, nextScene, worldId, nextCardNames);
					} finally {
						replacingSceneRef.current = false;
					}
				},
				addText() {
					const elementId = generateUuid();
					const point = editor.getViewportPageBounds().center;
					editor.createShape({
						id: createShapeId(elementId),
						type: 'text',
						x: point.x,
						y: point.y,
						props: { richText: toRichText('Text'), w: 220 },
						meta: {
							rossete: {
								elementId,
								elementType: 'text',
								baseX: point.x,
								baseY: point.y,
								data: { text: 'Text', fontSize: 16, align: 'left', color: '#172A3A' }
							}
						}
					});
					editor.setCurrentTool('select');
				},
				addShape() {
					const elementId = generateUuid();
					const point = editor.getViewportPageBounds().center;
					editor.createShape({
						id: createShapeId(elementId),
						type: 'geo',
						x: point.x,
						y: point.y,
						props: { geo: 'rectangle', w: 180, h: 120 },
						meta: {
							rossete: {
								elementId,
								elementType: 'shape',
								baseX: point.x,
								baseY: point.y,
								data: {
									shapeKind: 'rectangle',
									fill: '#172A3A',
									stroke: '#B7D5EB',
									strokeWidth: 1
								}
							}
						}
					});
					editor.setCurrentTool('select');
				},
				addEllipse() {
					const elementId = generateUuid();
					const point = editor.getViewportPageBounds().center;
					editor.createShape({
						id: createShapeId(elementId),
						type: 'geo',
						x: point.x,
						y: point.y,
						props: { geo: 'ellipse', w: 180, h: 120 },
						meta: {
							rossete: {
								elementId,
								elementType: 'shape',
								baseX: point.x,
								baseY: point.y,
								data: {
									shapeKind: 'ellipse',
									fill: '#172A3A',
									stroke: '#B7D5EB',
									strokeWidth: 1
								}
							}
						}
					});
					editor.setCurrentTool('select');
				},
				addLine() {
					const elementId = generateUuid();
					const point = editor.getViewportPageBounds().center;
					editor.createShape({
						id: createShapeId(elementId),
						type: 'arrow',
						x: point.x,
						y: point.y,
						props: {
							kind: 'elbow',
							start: { x: 0, y: 0 },
							end: { x: 180, y: 100 },
							arrowheadStart: 'none',
							arrowheadEnd: 'none'
						},
						meta: {
							rossete: {
								elementId,
								elementType: 'shape',
								baseX: point.x,
								baseY: point.y,
								data: {
									shapeKind: 'line',
									fill: '#172A3A',
									stroke: '#B7D5EB',
									strokeWidth: 2
								}
							}
						}
					});
					editor.setCurrentTool('select');
				},
				addFrame() {
					const elementId = generateUuid();
					const point = editor.getViewportPageBounds().center;
					editor.createShape({
						id: createShapeId(elementId),
						type: 'frame',
						x: point.x,
						y: point.y,
						props: { w: 440, h: 300, name: 'Section' },
						meta: {
							rossete: {
								elementId,
								elementType: 'frame',
								baseX: point.x,
								baseY: point.y,
								data: { title: 'Section' }
							}
						}
					});
					editor.setCurrentTool('select');
				},
				addCard(cardId, label) {
					createReference(editor, 'card', cardId, label, worldId);
				},
				addImage(mediaId, altText) {
					createReference(editor, 'image', mediaId, altText.slice(0, 1000), worldId);
				},
				groupSelected() {
					const selected = editor.getSelectedShapeIds();
					if (selected.length > 1) editor.groupShapes(selected);
				},
				ungroupSelected() {
					const groups = editor
						.getSelectedShapeIds()
						.map((id) => editor.getShape(id))
						.filter((shape) => shape?.type === 'group')
						.map((shape) => shape.id);
					if (groups.length) editor.ungroupShapes(groups);
				},
				setReadOnly(value) {
					editor.updateInstanceState({ isReadonly: value });
				},
				activateDraw() {
					editor.setCurrentTool('draw');
				},
				selectElement(elementId) {
					const shape = editor
						.getCurrentPageShapes()
						.find((candidate) => readMeta(candidate)?.elementId === elementId);
					if (shape) editor.select(shape.id);
				}
			});
			return () => {
				if (timerRef.current) clearTimeout(timerRef.current);
				editorRef.current = null;
			};
		},
		[scheduleSave, worldId, readOnly]
	);

	return (
		<div
			className="canvas-tldraw-surface"
			style={{
				height: '100%',
				minHeight: minHeight ?? '32rem',
				position: 'relative',
				width: '100%'
			}}
		>
			<Tldraw hideUi={hideUi} onMount={handleMount} />
		</div>
	);
}

function createReference(
	editor: Editor,
	type: 'card' | 'image',
	resourceId: string,
	label: string,
	worldId: string
): void {
	const elementId = generateUuid();
	const point = editor.getViewportPageBounds().center;
	if (type === 'image') {
		editor.createShape({
			id: createShapeId(elementId),
			type: 'image',
			x: point.x,
			y: point.y,
			props: {
				w: 260,
				h: 170,
				playing: false,
				url: mediaContentPath(worldId, resourceId),
				assetId: null,
				crop: null,
				flipX: false,
				flipY: false,
				altText: label
			},
			meta: {
				rossete: {
					elementId,
					elementType: 'image',
					baseX: point.x,
					baseY: point.y,
					label,
					data: { mediaId: resourceId, altText: label }
				}
			}
		});
		editor.setCurrentTool('select');
		return;
	}
	editor.createShape({
		id: createShapeId(elementId),
		type: 'geo',
		x: point.x,
		y: point.y,
		props: {
			geo: 'rectangle',
			w: 260,
			h: 130,
			richText: toRichText(label || (type === 'card' ? 'Card reference' : 'Image reference')),
			fill: 'semi',
			color: type === 'card' ? 'blue' : 'green',
			dash: 'draw'
		},
		meta: {
			rossete: {
				elementId,
				elementType: type,
				baseX: point.x,
				baseY: point.y,
				label,
				data:
					type === 'card'
						? { cardId: resourceId, displayMode: 'card', labelOverride: null }
						: { mediaId: resourceId, altText: label }
			}
		}
	});
	editor.setCurrentTool('select');
}

export function mountCanvasSurface(element: HTMLElement, options: MountOptions): () => void {
	const root: Root = createRoot(element);
	root.render(
		<CanvasApp
			worldId={options.worldId}
			initialScene={options.scene}
			cardNames={options.cardNames}
			readOnly={options.readOnly ?? false}
			hideUi={options.hideUi}
			minHeight={options.minHeight}
			onchange={options.onchange}
			onready={options.onready}
		/>
	);
	return () => root.unmount();
}
