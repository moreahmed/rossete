import { getSchema, type JSONContent } from '@tiptap/core';
import Link from '@tiptap/extension-link';
import TextAlign from '@tiptap/extension-text-align';
import StarterKit from '@tiptap/starter-kit';
import { CardMention, validMention } from './card-mentions.ts';

export function safeLink(href: string) {
	const url = href.trim();
	if (!url || /\s/.test(url)) return false;
	return !/^[^/?#]*:/.test(url) || /^(https?:|mailto:)/i.test(url);
}

export const textExtensions = [
	CardMention,
	StarterKit.configure({ link: false, trailingNode: false }),
	TextAlign.configure({ types: ['paragraph', 'heading'] }),
	Link.extend({
		renderHTML({ HTMLAttributes }) {
			return [
				'a',
				{
					href:
						typeof HTMLAttributes.href === 'string' && safeLink(HTMLAttributes.href)
							? HTMLAttributes.href.trim()
							: '',
					target: '_blank',
					rel: 'noopener noreferrer'
				},
				0
			];
		}
	}).configure({ openOnClick: 'whenNotEditable', isAllowedUri: safeLink })
];

const schema = getSchema(textExtensions);
export const emptyText: JSONContent = { type: 'doc', content: [{ type: 'paragraph' }] };

function hasKnownAttributes(node: JSONContent): boolean {
	if (node.type === 'cardMention') return validMention(node);
	if (Object.keys(node).some((key) => !['type', 'attrs', 'content', 'marks', 'text'].includes(key)))
		return false;
	const attributes = node.type && schema.nodes[node.type]?.spec.attrs;
	if (!node.type || !Object.hasOwn(schema.nodes, node.type)) return false;
	return (
		Object.keys(node.attrs ?? {}).every((name) => attributes && Object.hasOwn(attributes, name)) &&
		(node.marks ?? []).every(
			(mark) =>
				Object.keys(mark).every((key) => ['type', 'attrs'].includes(key)) &&
				Object.hasOwn(schema.marks, mark.type) &&
				Object.keys(mark.attrs ?? {}).every((name) => {
					const attributes = schema.marks[mark.type].spec.attrs;
					return attributes && Object.hasOwn(attributes, name);
				})
		) &&
		(node.content ?? []).every(hasKnownAttributes)
	);
}

export function supportsText(content: unknown): content is JSONContent {
	if (!content || typeof content !== 'object') return false;
	const doc = content as JSONContent;
	if (doc.type !== 'doc') return false;
	try {
		if (!hasKnownAttributes(doc)) return false;
		// The API permits an empty document. ProseMirror needs an initial paragraph.
		schema.nodeFromJSON(doc.content?.length === 0 || !doc.content ? emptyText : doc).check();
		return true;
	} catch {
		return false;
	}
}

export function serializeText(node: JSONContent): JSONContent {
	if (node.type === 'cardMention') return { type: node.type, attrs: node.attrs };
	const result = { ...node };
	if (node.attrs) {
		const attrs = Object.fromEntries(
			Object.entries(node.attrs).filter(([, value]) => value != null)
		);
		if (Object.keys(attrs).length) result.attrs = attrs;
		else delete result.attrs;
	}
	if (node.content) result.content = node.content.map(serializeText);
	if (node.marks) result.marks = node.marks.map(serializeText) as JSONContent['marks'];
	return result;
}
