export interface ContentBlock {
	id: string;
	documentId: string;
	type: string;
	schemaVersion: number;
	position: number;
	data: Record<string, unknown>;
	createdBy: string;
	updatedBy: string;
	createdAt: string;
	updatedAt: string;
}

export interface ContentBlockCollection {
	documentId: string;
	version: number;
	items: ContentBlock[];
}

export interface TextBlockData extends Record<string, unknown> {
	content: import('@tiptap/core').JSONContent;
}

export interface MediaBlockData extends Record<string, unknown> {
	mediaId: string;
	caption?: string;
	altText?: string;
}

export type BlockInput =
	| {
			type: 'timeline';
			schemaVersion: 1;
			data: {
				config: { timelineId: string; viewMode?: 'timeline' | 'list'; visibleKinds?: string[] };
			};
	  }
	| {
			type: 'tool.canvas';
			schemaVersion: 1;
			data: {
				canvasId: string;
				viewMode?: 'interactive' | 'preview';
				showTitle?: boolean;
			};
	  }
	| { type: 'text'; schemaVersion: 1; data: TextBlockData }
	| { type: 'media'; schemaVersion: 1; data: MediaBlockData };
