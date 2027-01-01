<script lang="ts">
	import { onMount } from 'svelte';
	import type { CanvasElement, CanvasScene } from '#lib/api/canvases.ts';
	import { generateUuid } from '#lib/api/cards.ts';
	import { mediaContentPath } from '#lib/api/media.ts';
	import type { CanvasSurfaceController } from '#lib/canvases/canvas-surface.ts';

	interface Props {
		worldId: string;
		scene: CanvasScene;
		cardNames: Record<string, string>;
		replaceVersion: number;
		readOnly?: boolean;
		hideUi?: boolean;
		minHeight?: string;
		onchange?: (scene: CanvasScene) => void;
		onready?: (controller: CanvasSurfaceController) => void;
	}
	let {
		worldId,
		scene: incoming,
		cardNames,
		replaceVersion,
		readOnly = false,
		hideUi = false,
		minHeight = '32rem',
		onchange,
		onready
	}: Props = $props();
	type Point = { x: number; y: number };
	type Drag =
		| { kind: 'pan'; start: Point; x: number; y: number }
		| { kind: 'move'; start: Point; origins: Map<string, Point> }
		| { kind: 'resize'; start: Point; id: string; width: number; height: number; points: Point[] }
		| { kind: 'draw'; points: Point[] };
	let surface: HTMLDivElement;
	// A copy keeps local pointer edits separate from the parent scene until they are queued.
	// svelte-ignore state_referenced_locally
	let scene = $state.raw<CanvasScene>(JSON.parse(JSON.stringify(incoming)) as CanvasScene);
	let forcedReadOnly = $state(false);
	let selected = $state<string[]>([]);
	let drawMode = $state(false);
	let drag = $state<Drag | null>(null);
	let width = $state(800);
	let height = $state(500);
	let editId = $state<string | null>(null);
	let editLabel = $state('');
	// svelte-ignore state_referenced_locally
	let appliedVersion = replaceVersion;
	let timer: ReturnType<typeof setTimeout> | undefined;
	const viewport = $derived(scene.viewport);
	const selectedIds = $derived(new Set(selected));
	const isReadOnly = $derived(readOnly || forcedReadOnly);
	const editableSelection = $derived(
		scene.elements.find(
			(element) =>
				element.id === selected[0] && (element.type === 'text' || element.type === 'frame')
		)
	);

	function data(element: CanvasElement): Record<string, unknown> {
		const value = element[element.type];
		return value && typeof value === 'object' && !Array.isArray(value)
			? (value as Record<string, unknown>)
			: {};
	}
	function text(value: unknown, fallback: string): string {
		return typeof value === 'string' ? value : fallback;
	}
	function label(element: CanvasElement): string {
		const value = data(element);
		if (element.type === 'card') return cardNames[text(value.cardId, '')] ?? 'Unavailable Card';
		if (element.type === 'text') return text(value.text, 'Text');
		if (element.type === 'frame') return text(value.title, 'Section');
		if (element.type === 'image') return text(value.altText, 'Media reference');
		return 'Unsupported element';
	}
	function dimensions(element: CanvasElement): Point {
		return {
			x: Number(element.width ?? (element.type === 'frame' ? 440 : 180)),
			y: Number(element.height ?? (element.type === 'frame' ? 300 : 120))
		};
	}
	function drawPoints(element: CanvasElement): string {
		const points = data(element).points;
		return Array.isArray(points)
			? (points as Point[]).map((p) => `${p.x - element.x},${p.y - element.y}`).join(' ')
			: '';
	}
	function local(event: MouseEvent | PointerEvent | WheelEvent): Point {
		const rect = surface.getBoundingClientRect();
		return { x: event.clientX - rect.left, y: event.clientY - rect.top };
	}
	function world(event: MouseEvent | PointerEvent): Point {
		const p = local(event);
		return { x: p.x / viewport.zoom - viewport.x, y: p.y / viewport.zoom - viewport.y };
	}
	function changed(next: CanvasScene, save = true): void {
		scene = next;
		if (!save || isReadOnly) return;
		if (timer) clearTimeout(timer);
		timer = setTimeout(() => {
			timer = undefined;
			onchange?.(scene);
		}, 650);
	}
	function replace(next: CanvasScene): void {
		if (timer) clearTimeout(timer);
		timer = undefined;
		scene = JSON.parse(JSON.stringify(next)) as CanvasScene;
		selected = [];
		drag = null;
		editId = null;
	}
	function add(
		type: CanvasElement['type'],
		payload: Record<string, unknown>,
		w: number,
		h: number
	): void {
		if (isReadOnly) return;
		const element: CanvasElement = {
			id: generateUuid(),
			type,
			x: width / (2 * viewport.zoom) - viewport.x - w / 2,
			y: height / (2 * viewport.zoom) - viewport.y - h / 2,
			width: w,
			height: h,
			[type]: payload
		};
		changed({ ...scene, elements: [...scene.elements, element] });
		selected = [element.id];
		drawMode = false;
	}
	const controller: CanvasSurfaceController = {
		replaceScene(next) {
			replace(next);
		},
		addText() {
			add('text', { text: 'Text', fontSize: 16, align: 'left', color: '#172A3A' }, 220, 60);
		},
		addShape() {
			add(
				'shape',
				{ shapeKind: 'rectangle', fill: '#172A3A', stroke: '#B7D5EB', strokeWidth: 1 },
				180,
				120
			);
		},
		addEllipse() {
			add(
				'shape',
				{ shapeKind: 'ellipse', fill: '#172A3A', stroke: '#B7D5EB', strokeWidth: 1 },
				180,
				120
			);
		},
		addLine() {
			add(
				'shape',
				{ shapeKind: 'line', fill: '#172A3A', stroke: '#B7D5EB', strokeWidth: 2 },
				180,
				100
			);
		},
		addFrame() {
			add('frame', { title: 'Section' }, 440, 300);
		},
		addCard(cardId) {
			add('card', { cardId, displayMode: 'card', labelOverride: null }, 260, 130);
		},
		addImage(mediaId, altText) {
			add('image', { mediaId, altText: altText.slice(0, 1000) }, 260, 170);
		},
		groupSelected() {
			if (isReadOnly || selected.length < 2) return;
			const assigned = new Set(scene.groups.flatMap((group) => group.childIds));
			const ids = selected.filter((id) => !assigned.has(id));
			if (ids.length > 1)
				changed({
					...scene,
					groups: [...scene.groups, { id: generateUuid(), name: 'Group', childIds: ids }]
				});
		},
		ungroupSelected() {
			if (isReadOnly) return;
			const ids = new Set(selected);
			changed({
				...scene,
				groups: scene.groups.filter((group) => !group.childIds.some((id) => ids.has(id)))
			});
		},
		setReadOnly(value) {
			forcedReadOnly = value;
		},
		activateDraw() {
			if (!isReadOnly) drawMode = true;
		},
		selectElement(id) {
			selected = [id];
			surface?.focus();
		}
	};
	$effect(() => {
		if (replaceVersion !== appliedVersion) {
			appliedVersion = replaceVersion;
			replace(incoming);
		}
	});
	onMount(() => {
		const observer = new ResizeObserver(([entry]) => {
			width = Math.max(1, entry.contentRect.width);
			height = Math.max(1, entry.contentRect.height);
		});
		observer.observe(surface);
		onready?.(controller);
		return () => {
			observer.disconnect();
			if (timer) clearTimeout(timer);
		};
	});
	function pointerDown(event: PointerEvent): void {
		if (event.button !== 0) return;
		if (event.target instanceof Element && event.target.closest('button, input, form')) return;
		surface.focus();
		if (drawMode && !isReadOnly) drag = { kind: 'draw', points: [world(event)] };
		else {
			selected = [];
			const p = local(event);
			drag = { kind: 'pan', start: p, x: viewport.x, y: viewport.y };
		}
		surface.setPointerCapture(event.pointerId);
	}
	function elementDown(event: PointerEvent, element: CanvasElement): void {
		if (event.button !== 0) return;
		event.stopPropagation();
		if (event.detail === 2) {
			beginEdit(element);
			return;
		}
		surface.focus();
		selected = event.shiftKey
			? selected.includes(element.id)
				? selected.filter((id) => id !== element.id)
				: [...selected, element.id]
			: selected.includes(element.id)
				? selected
				: [element.id];
		if (isReadOnly || drawMode || element.locked) return;
		const ids = [...selected];
		for (const group of scene.groups) {
			if (group.childIds.some((id) => ids.includes(id))) {
				for (const id of group.childIds) if (!ids.includes(id)) ids.push(id);
			}
		}
		const origins = new Map(
			scene.elements
				.filter((e) => ids.includes(e.id) && !e.locked)
				.map((e) => [e.id, { x: e.x, y: e.y }])
		);
		drag = { kind: 'move', start: world(event), origins };
		surface.setPointerCapture(event.pointerId);
	}
	function resizeDown(event: PointerEvent, element: CanvasElement): void {
		if (event.button !== 0 || isReadOnly || element.locked) return;
		event.stopPropagation();
		const d = dimensions(element);
		const points = element.type === 'draw' ? (data(element).points as Point[]) : [];
		drag = { kind: 'resize', start: world(event), id: element.id, width: d.x, height: d.y, points };
		surface.setPointerCapture(event.pointerId);
	}
	function pointerMove(event: PointerEvent): void {
		if (!drag) return;
		if (drag.kind === 'pan') {
			const p = local(event);
			changed(
				{
					...scene,
					viewport: {
						...viewport,
						x: drag.x + (p.x - drag.start.x) / viewport.zoom,
						y: drag.y + (p.y - drag.start.y) / viewport.zoom
					}
				},
				false
			);
		} else if (drag.kind === 'draw') drag = { ...drag, points: [...drag.points, world(event)] };
		else if (drag.kind === 'resize') {
			const p = world(event),
				w = Math.max(1, Math.min(20000, drag.width + p.x - drag.start.x));
			const h = Math.max(1, Math.min(20000, drag.height + p.y - drag.start.y));
			const resizing = drag;
			changed(
				{
					...scene,
					elements: scene.elements.map((e) => {
						if (e.id !== resizing.id) return e;
						if (e.type !== 'draw') return { ...e, width: w, height: h };
						return {
							...e,
							width: w,
							height: h,
							draw: {
								...data(e),
								points: resizing.points.map((point) => ({
									x: e.x + ((point.x - e.x) * w) / resizing.width,
									y: e.y + ((point.y - e.y) * h) / resizing.height
								}))
							}
						};
					})
				},
				false
			);
		} else {
			const p = world(event),
				dx = p.x - drag.start.x,
				dy = p.y - drag.start.y;
			const origins = drag.origins;
			changed(
				{
					...scene,
					elements: scene.elements.map((e) => {
						const origin = origins.get(e.id);
						if (!origin) return e;
						const moved: CanvasElement = { ...e, x: origin.x + dx, y: origin.y + dy };
						if (e.type === 'draw') {
							const points = data(e).points as Point[];
							moved.draw = {
								...data(e),
								points: points.map((point) => ({
									x: point.x + moved.x - e.x,
									y: point.y + moved.y - e.y
								}))
							};
						}
						return moved;
					})
				},
				false
			);
		}
	}
	function pointerUp(event: PointerEvent): void {
		if (!drag) return;
		if (surface.hasPointerCapture(event.pointerId)) surface.releasePointerCapture(event.pointerId);
		if (drag.kind === 'draw' && drag.points.length > 1) {
			const points = drag.points,
				xs = points.map((p) => p.x),
				ys = points.map((p) => p.y);
			const element: CanvasElement = {
				id: generateUuid(),
				type: 'draw',
				x: Math.min(...xs),
				y: Math.min(...ys),
				width: Math.max(1, Math.max(...xs) - Math.min(...xs)),
				height: Math.max(1, Math.max(...ys) - Math.min(...ys)),
				draw: { points, color: '#B7D5EB', width: 3, opacity: 1 }
			};
			changed({ ...scene, elements: [...scene.elements, element] });
			selected = [element.id];
			drawMode = false;
		} else if (drag.kind !== 'draw') changed({ ...scene }, !isReadOnly);
		drag = null;
	}
	function zoom(factor: number, p: Point = { x: width / 2, y: height / 2 }): void {
		const z = Math.min(8, Math.max(0.05, viewport.zoom * factor));
		changed(
			{
				...scene,
				viewport: {
					x: p.x / z - (p.x / viewport.zoom - viewport.x),
					y: p.y / z - (p.y / viewport.zoom - viewport.y),
					zoom: z
				}
			},
			!isReadOnly
		);
	}
	function wheel(event: WheelEvent): void {
		event.preventDefault();
		if (event.ctrlKey || event.metaKey) zoom(event.deltaY < 0 ? 1.1 : 1 / 1.1, local(event));
		else
			changed(
				{
					...scene,
					viewport: {
						...viewport,
						x: viewport.x - event.deltaX / viewport.zoom,
						y: viewport.y - event.deltaY / viewport.zoom
					}
				},
				!isReadOnly
			);
	}
	function keydown(event: KeyboardEvent): void {
		if (event.key === 'Escape') {
			selected = [];
			drawMode = false;
			return;
		}
		if (
			isReadOnly ||
			event.target instanceof HTMLInputElement ||
			(event.key !== 'Delete' && event.key !== 'Backspace')
		)
			return;
		if (!selected.length) return;
		event.preventDefault();
		const ids = new Set(selected);
		changed({
			...scene,
			elements: scene.elements.filter((e) => !ids.has(e.id)),
			groups: scene.groups
				.map((g) => ({ ...g, childIds: g.childIds.filter((id) => !ids.has(id)) }))
				.filter((g) => g.childIds.length)
		});
		selected = [];
	}
	function beginEdit(element: CanvasElement): void {
		if (isReadOnly || element.locked || (element.type !== 'text' && element.type !== 'frame'))
			return;
		editId = element.id;
		editLabel = label(element);
	}
	function saveEdit(): void {
		const value = editLabel.trim();
		if (!editId || !value) return;
		changed({
			...scene,
			elements: scene.elements.map((e) =>
				e.id === editId
					? { ...e, [e.type]: { ...data(e), [e.type === 'text' ? 'text' : 'title']: value } }
					: e
			)
		});
		editId = null;
	}
</script>

<!-- The Canvas is an application region with pointer and keyboard editing. -->
<!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
<div
	bind:this={surface}
	class="relative h-full w-full overflow-hidden bg-surface focus-visible:outline-2 focus-visible:outline-focus"
	style:min-height={minHeight}
	role="application"
	tabindex="-1"
	aria-label="Infinite Canvas scene editor"
	onpointerdown={pointerDown}
	onpointermove={pointerMove}
	onpointerup={pointerUp}
	onpointercancel={pointerUp}
	onwheel={wheel}
	onkeydown={keydown}
>
	<svg
		class="h-full w-full touch-none"
		viewBox={`0 0 ${width} ${height}`}
		aria-label="Canvas elements"
	>
		<g
			transform={`translate(${viewport.x * viewport.zoom} ${viewport.y * viewport.zoom}) scale(${viewport.zoom})`}
		>
			{#each scene.elements as element (element.id)}
				{@const d = dimensions(element)}
				{@const value = data(element)}
				<g
					transform={`translate(${element.x} ${element.y}) rotate(${Number(element.rotation ?? 0)})`}
					role="button"
					tabindex="0"
					onpointerdown={(event) => elementDown(event, element)}
					ondblclick={() => beginEdit(element)}
					onkeydown={(event) => {
						if (event.key === 'Enter' || event.key === ' ') {
							event.preventDefault();
							selected = [element.id];
						}
					}}
					aria-label={label(element)}
				>
					{#if element.type === 'draw'}
						<polyline
							points={drawPoints(element)}
							fill="none"
							stroke={text(value.color, '#B7D5EB')}
							stroke-width={Number(value.width ?? 3)}
							opacity={Number(value.opacity ?? 1)}
							stroke-linecap="round"
						/>
					{:else if element.type === 'shape' && value.shapeKind === 'line'}
						<polyline
							points={`0,0 ${d.x},${d.y}`}
							fill="none"
							stroke={text(value.stroke, '#B7D5EB')}
							stroke-width={Number(value.strokeWidth ?? 2)}
						/>
					{:else if element.type === 'shape' && value.shapeKind === 'ellipse'}
						<ellipse
							cx={d.x / 2}
							cy={d.y / 2}
							rx={d.x / 2}
							ry={d.y / 2}
							fill="none"
							stroke={text(value.stroke, '#B7D5EB')}
							stroke-width={Number(value.strokeWidth ?? 1)}
						/>
					{:else}
						<rect
							width={d.x}
							height={d.y}
							rx="5"
							fill={element.type === 'frame' ? 'transparent' : '#172A3A'}
							stroke={selectedIds.has(element.id) ? '#5ca5ff' : '#B7D5EB'}
							stroke-width={selectedIds.has(element.id) ? 2 : 1}
						/>
						{#if element.type === 'image' && typeof value.mediaId === 'string'}
							<image
								href={mediaContentPath(worldId, value.mediaId)}
								width={d.x}
								height={d.y}
								preserveAspectRatio="xMidYMid meet"
							/>
						{:else}<text x="12" y="25" fill="#e9f3fb" font-size="16">
								{label(element).slice(0, 80)}
							</text>{/if}
					{/if}
					{#if selectedIds.has(element.id) && !isReadOnly && !element.locked}
						<circle
							cx={d.x}
							cy={d.y}
							r="7"
							fill="#5ca5ff"
							stroke="#172A3A"
							stroke-width="2"
							role="button"
							tabindex="0"
							aria-label={`Resize ${label(element)}`}
							onpointerdown={(event) => resizeDown(event, element)}
							onkeydown={(event) => {
								if (event.key === 'Enter') event.preventDefault();
							}}
						/>
					{/if}
				</g>
			{/each}
			{#if drag?.kind === 'draw'}
				<polyline
					points={drag.points.map((p) => `${p.x},${p.y}`).join(' ')}
					fill="none"
					stroke="#B7D5EB"
					stroke-width="3"
				/>
			{/if}
		</g>
	</svg>
	{#if !hideUi}
		<div
			class="absolute bottom-3 left-3 flex gap-1 rounded-lg border border-border bg-surface p-1 text-xs"
		>
			<button
				type="button"
				class="rs-control px-2 py-1"
				aria-label="Zoom out"
				onclick={() => zoom(1 / 1.2)}
			>
				−
			</button>
			<span class="px-2 py-1" aria-label="Zoom level">{Math.round(viewport.zoom * 100)}%</span>
			<button
				type="button"
				class="rs-control px-2 py-1"
				aria-label="Zoom in"
				onclick={() => zoom(1.2)}
			>
				+
			</button>
			{#if editableSelection && !isReadOnly}
				<button
					type="button"
					class="rs-control px-2 py-1"
					onclick={() => beginEdit(editableSelection)}
				>
					Edit selected
				</button>
			{/if}
			{#if drawMode}<span class="px-2 py-1">Draw on the Canvas</span>{/if}
		</div>
	{/if}
	{#if editId}
		<form
			class="absolute top-3 right-3 flex gap-2 rounded-lg border border-border bg-surface p-2 shadow-lg"
			onsubmit={(event) => {
				event.preventDefault();
				saveEdit();
			}}
		>
			<label class="text-xs">
				Edit label <input
					class="rs-control mt-1 w-full px-2 py-1"
					bind:value={editLabel}
					maxlength={20000}
					required
				/>
			</label>
			<button type="submit" class="rs-control self-end px-2 py-1">Save</button>
			<button type="button" class="rs-control self-end px-2 py-1" onclick={() => (editId = null)}>
				Cancel
			</button>
		</form>
	{/if}
</div>
