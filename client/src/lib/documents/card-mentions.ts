import { Node, type Editor, type JSONContent } from '@tiptap/core';

export interface MentionTrigger {
	from: number;
	to: number;
	query: string;
}

export interface MentionPresentation {
	label: string;
	state: 'available' | 'fallback' | 'unavailable' | 'deleted';
}

export function validMention(node: JSONContent): boolean {
	const attrs = node.attrs;
	return (
		Object.keys(node).every((key) => ['type', 'attrs'].includes(key)) &&
		!!attrs &&
		Object.keys(attrs).length === 2 &&
		typeof attrs.cardId === 'string' &&
		/^[\da-f]{8}-[\da-f]{4}-[\da-f]{4}-[\da-f]{4}-[\da-f]{12}$/i.test(attrs.cardId) &&
		typeof attrs.label === 'string' &&
		attrs.label === attrs.label.trim() &&
		Array.from(attrs.label).length >= 1 &&
		Array.from(attrs.label).length <= 200
	);
}

export function mentionTrigger(editor: Editor): MentionTrigger | undefined {
	const { selection } = editor.state;
	if (
		!editor.isEditable ||
		editor.view.composing ||
		!selection.empty ||
		!selection.$from.parent.isTextblock ||
		editor.isActive('codeBlock') ||
		editor.isActive('code') ||
		editor.isActive('link')
	)
		return;
	const before = selection.$from.parent.textBetween(
		0,
		selection.$from.parentOffset,
		'\n',
		'\ufffc'
	);
	// A whitespace boundary excludes email addresses and URLs. Multi-word names are supported.
	const match = /(?:^|\s)@([^@\n\ufffc]{0,200})$/.exec(before);
	if (!match) return;
	return { from: selection.from - match[1].length - 1, to: selection.from, query: match[1] };
}

export const CardMention = Node.create<{
	worldId: string;
	cardHref?: (cardId: string) => string;
	present: (cardId: string, label: string) => MentionPresentation;
	subscribe: (listener: () => void) => () => void;
}>({
	name: 'cardMention',
	group: 'inline',
	inline: true,
	atom: true,
	selectable: true,
	marks: '',
	addOptions() {
		return {
			worldId: '',
			present: (_id, label) => ({ label, state: 'fallback' }),
			subscribe: () => () => {}
		};
	},
	addAttributes() {
		return { cardId: { default: null }, label: { default: null } };
	},
	// HTML paste cannot create trusted Card references. Only explicit picker insertion does.
	parseHTML() {
		return [];
	},
	renderHTML({ node }) {
		return ['span', { 'data-card-mention': String(node.attrs.cardId) }, String(node.attrs.label)];
	},
	renderText({ node }) {
		return String(node.attrs.label);
	},
	addNodeView() {
		return ({ node }) => {
			const dom = document.createElement('a');
			const cardId = String(node.attrs.cardId);
			dom.href =
				this.options.cardHref?.(cardId) ??
				`/worlds/${encodeURIComponent(this.options.worldId)}/cards/${encodeURIComponent(cardId)}`;
			dom.contentEditable = 'false';
			dom.className = 'card-mention';
			dom.dataset.cardMention = cardId;
			const refresh = () => {
				const { label, state } = this.options.present(cardId, String(node.attrs.label));
				dom.dataset.mentionState = state;
				dom.textContent = state === 'deleted' ? `${label} (unavailable)` : label;
				dom.setAttribute('aria-label', `${dom.textContent}, open Card`);
			};
			refresh();
			return { dom, destroy: this.options.subscribe(refresh) };
		};
	}
});
