<script lang="ts">
	import { onMount } from 'svelte';
	import type { CanvasScene } from '#lib/api/canvases.ts';
	import type { CanvasSurfaceController } from '#lib/canvases/canvas-surface.tsx';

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
		scene,
		cardNames,
		replaceVersion,
		readOnly = false,
		hideUi = false,
		minHeight = '32rem',
		onchange,
		onready
	}: Props = $props();
	let surface: HTMLDivElement;
	let controller = $state<CanvasSurfaceController | null>(null);
	let appliedReplaceVersion = -1;
	let mountError = $state('');

	$effect(() => {
		if (controller && replaceVersion !== appliedReplaceVersion) {
			appliedReplaceVersion = replaceVersion;
			controller.replaceScene(scene, cardNames);
		}
	});

	onMount(() => {
		const initialReplaceVersion = replaceVersion;
		let dispose: (() => void) | undefined;
		let active = true;
		void import('#lib/canvases/canvas-surface.tsx')
			.then(({ mountCanvasSurface }) =>
				mountCanvasSurface(surface, {
					worldId,
					scene,
					cardNames,
					readOnly,
					hideUi,
					minHeight,
					onchange: onchange ?? (() => {}),
					onready: (value) => {
						controller = value;
						onready?.(value);
						appliedReplaceVersion = initialReplaceVersion;
					}
				})
			)
			.then((cleanup) => {
				if (active) dispose = cleanup;
				else cleanup();
			})
			.catch(() => {
				mountError =
					'The Canvas editor could not be started. Your saved scene is unchanged; reload to try again.';
			});
		return () => {
			active = false;
			dispose?.();
		};
	});
</script>

{#if mountError}
	<p role="alert" class="p-4 text-sm text-danger">{mountError}</p>
{/if}
<div
	bind:this={surface}
	class="h-full w-full overflow-hidden"
	style:min-height={minHeight}
	aria-label="Infinite Canvas scene editor"
></div>
