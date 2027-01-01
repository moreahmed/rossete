<script lang="ts">
	import { BaseEdge, type EdgeProps } from '@xyflow/svelte';
	import type { RelationEdge as AuthoredEdge, RelationNode } from '#lib/api/relation-trees.ts';
	import { iconLabel } from '#lib/relation-trees/icons.ts';
	import { edgePoints, edgePath, edgeLabelCenter } from '#lib/relation-trees/geometry.ts';

	type EdgeData = { edge: AuthoredEdge; sourceNode: RelationNode; targetNode: RelationNode };
	let { id, data, markerEnd }: EdgeProps = $props();
	let authored = $derived(data as EdgeData | undefined);
	let points = $derived(
		authored ? edgePoints(authored.edge, authored.sourceNode, authored.targetNode) : []
	);
	let path = $derived(edgePath(points));
	let center = $derived(edgeLabelCenter(points));
	let stroke = $derived(authored?.edge.color ?? 'var(--rs-muted)');
	let dash = $derived(
		authored?.edge.lineStyle === 'dashed'
			? '7 5'
			: authored?.edge.lineStyle === 'dotted'
				? '2 5'
				: 'none'
	);
	let label = $derived(
		authored ? `${iconLabel(authored.edge.icon)} ${authored.edge.label}`.trim() : ''
	);
</script>

{#if authored}
	<BaseEdge
		{id}
		{path}
		{label}
		labelX={center.x}
		labelY={center.y}
		{markerEnd}
		style={`stroke: ${stroke}; stroke-width: 2; stroke-dasharray: ${dash};`}
		labelStyle="fill: var(--rs-foreground); font-size: 12px;"
	/>
{/if}
