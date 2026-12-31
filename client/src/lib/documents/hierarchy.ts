import type { DocumentKind, DocumentTreeNode } from '#lib/api/documents.ts';

export type DocumentAction = 'create' | 'rename' | 'move' | 'archive' | 'restore' | 'reorder';

export interface DocumentDraft {
	action: DocumentAction;
	kind: DocumentKind;
	name: string;
	parentId: string;
	position: string;
	restoreAsRoot: boolean;
}

export interface DocumentRow {
	node: DocumentTreeNode;
	depth: number;
}

export function documentRows(
	nodes: DocumentTreeNode[],
	options: { expanded?: ReadonlySet<string>; query?: string } = {}
): DocumentRow[] {
	const query = options.query?.trim().toLowerCase();
	const visit = (entries: DocumentTreeNode[], depth: number): DocumentRow[] =>
		entries.flatMap((node) => {
			const children =
				query || !options.expanded || options.expanded.has(node.id)
					? visit(node.children, depth + 1)
					: [];
			return !query || node.name.toLowerCase().includes(query) || children.length
				? [{ node, depth }, ...children]
				: [];
		});
	return visit(nodes, 0);
}

export function invalidMoveParents(nodes: DocumentTreeNode[], id: string): Set<string> {
	const subtree = documentRows(nodes).find(({ node }) => node.id === id)?.node;
	return new Set(
		subtree ? [id, ...documentRows(subtree.children).map(({ node }) => node.id)] : [id]
	);
}
