import type { Point, RelationEdge, RelationNode } from '#lib/api/relation-trees.ts';

export function edgePoints(
	edge: RelationEdge,
	source: RelationNode,
	target: RelationNode
): Point[] {
	return [
		{
			x: source.position.x + (source.size?.width ?? 160) * edge.sourceAnchor.x,
			y: source.position.y + (source.size?.height ?? 72) * edge.sourceAnchor.y
		},
		...edge.bendPoints,
		{
			x: target.position.x + (target.size?.width ?? 160) * edge.targetAnchor.x,
			y: target.position.y + (target.size?.height ?? 72) * edge.targetAnchor.y
		}
	];
}

export function edgePath(points: Point[]): string {
	return points.map((point, index) => `${index === 0 ? 'M' : 'L'} ${point.x} ${point.y}`).join(' ');
}

export function edgeLabelCenter(points: Point[]): Point {
	if (points.length < 2) return { x: 0, y: 0 };
	const middle = Math.floor((points.length - 1) / 2);
	return {
		x: (points[middle].x + points[middle + 1].x) / 2,
		y: (points[middle].y + points[middle + 1].y) / 2
	};
}
