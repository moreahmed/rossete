import type { Editor, JSONContent } from '@tiptap/core';
import type { Node as ProseMirrorNode } from '@tiptap/pm/model';
import type { Transaction } from '@tiptap/pm/state';

export interface MentionCandidate {
	cardId: string;
	label: string;
	matchKind: 'name' | 'alias';
}
export interface MentionMatch {
	range: { start: number; end: number; unit: 'unicodeCodePoint' };
	matchedText: string;
	resolution: 'unique' | 'ambiguous';
	candidates: MentionCandidate[];
}
export interface MentionDetection {
	blockId: string;
	snapshotHash: string;
	autoLinkingEnabled: boolean;
	matches: MentionMatch[];
}

// Keep every code point in the server's projection, including excluded text.
// Each entry maps one scalar to its exact UTF-16 ProseMirror source range.
export function mentionProjection(doc: ProseMirrorNode) {
	const points: { text: string; from: number; to: number; eligible: boolean }[] = [];
	function visit(node: ProseMirrorNode, position: number, excluded = false) {
		const blocked =
			excluded ||
			node.type.name === 'codeBlock' ||
			node.marks.some((mark) => mark.type.name === 'code' || mark.type.name === 'link');
		if (node.isText) {
			let offset = position;
			for (const text of node.text ?? '') {
				points.push({ text, from: offset, to: offset + text.length, eligible: !blocked });
				offset += text.length;
			}
		} else if (node.isLeaf) {
			points.push({
				text: ['hardBreak', 'horizontalRule'].includes(node.type.name) ? '\n' : '\ufffc',
				from: position,
				to: position + node.nodeSize,
				eligible: false
			});
		} else {
			node.forEach((child, offset) =>
				visit(child, position + (node.type.name === 'doc' ? 0 : 1) + offset, blocked)
			);
		}
		if (['paragraph', 'heading', 'codeBlock'].includes(node.type.name))
			points.push({
				text: '\n',
				from: position + node.nodeSize - 1,
				to: position + node.nodeSize - 1,
				eligible: false
			});
	}
	visit(doc, 0);
	return points;
}

export function mapMentionMatch(doc: ProseMirrorNode, match: MentionMatch) {
	const { start, end, unit } = match.range;
	if (
		unit !== 'unicodeCodePoint' ||
		!Number.isInteger(start) ||
		!Number.isInteger(end) ||
		start < 0 ||
		end <= start
	)
		return;
	const points = mentionProjection(doc);
	const span = points.slice(start, end);
	if (
		end > points.length ||
		span.some((point) => !point.eligible) ||
		span.map((point) => point.text).join('') !== match.matchedText
	)
		return;
	if (match.matchedText.trim() !== match.matchedText || Array.from(match.matchedText).length > 200)
		return;
	return { from: span[0].from, to: span[span.length - 1].to };
}

export function applyMentionMatches(
	editor: Editor,
	choices: { match: MentionMatch; candidate: MentionCandidate }[]
) {
	const spans = choices.map(({ match, candidate }) => ({
		match,
		candidate,
		span: mapMentionMatch(editor.state.doc, match)
	}));
	if (
		spans.some(
			({ span, candidate, match }) =>
				!span || !match.candidates.some((item) => item.cardId === candidate.cardId)
		)
	)
		return false;
	spans.sort((a, b) => b.span!.from - a.span!.from);
	if (spans.some((item, index) => index > 0 && item.span!.to > spans[index - 1].span!.from))
		return false;
	const transaction = editor.state.tr;
	for (const { match, candidate, span } of spans)
		transaction.replaceWith(
			span!.from,
			span!.to,
			editor.schema.nodes.cardMention.create({ cardId: candidate.cardId, label: match.matchedText })
		);
	if (!spans.length) return false;
	editor.view.dispatch(transaction);
	return true;
}

export interface AutoMentionState {
	busy: boolean;
	error: string;
	notice: string;
	matches: MentionMatch[];
}

interface AutoMentionOptions {
	editor: Editor;
	identity?: () => string;
	scope?: () => string;
	canScan: () => boolean;
	preference: (signal: AbortSignal) => Promise<boolean>;
	detect: (
		content: JSONContent,
		mode: 'automatic' | 'review',
		signal: AbortSignal
	) => Promise<MentionDetection>;
	changed: (state: AutoMentionState) => void;
}

export class AutoMentionCoordinator {
	private timer?: ReturnType<typeof setTimeout>;
	private request?: AbortController;
	private generation = 0;
	private destroyed = false;
	private snapshot = '';
	private identity?: string;
	private scope?: string;
	private suppressed: { from: number; to: number; text: string }[] = [];
	private state: AutoMentionState = { busy: false, error: '', notice: '', matches: [] };
	private options: AutoMentionOptions;
	constructor(options: AutoMentionOptions) {
		this.options = options;
	}
	private publish(update: Partial<AutoMentionState>) {
		this.state = { ...this.state, ...update };
		this.options.changed(this.state);
	}
	cancel() {
		clearTimeout(this.timer);
		this.request?.abort();
		this.generation++;
		this.publish({ busy: false });
	}
	schedule() {
		this.cancel();
		if (this.destroyed || !this.options.canScan()) return;
		this.timer = setTimeout(() => void this.scan('automatic'), 650);
	}
	transaction(transaction: Transaction) {
		if (!transaction.docChanged) return;
		this.suppressed = this.suppressed.flatMap((range) => {
			const from = transaction.mapping.map(range.from, 1);
			const to = transaction.mapping.map(range.to, -1);
			return from < to && transaction.doc.textBetween(from, to) === range.text
				? [{ ...range, from, to }]
				: [];
		});
		// Undo or an ordinary editor replacement can also unlink an atom.
		transaction.before.descendants((node, position) => {
			if (node.type.name !== 'cardMention') return;
			const from = transaction.mapping.map(position, -1);
			const label = String(node.attrs.label);
			const to = from + label.length;
			if (to <= transaction.doc.content.size && transaction.doc.textBetween(from, to) === label)
				this.suppressed.push({ from, to, text: label });
		});
		this.publish({ matches: [], notice: '' });
		this.schedule();
	}
	private allowed(match: MentionMatch) {
		const span = mapMentionMatch(this.options.editor.state.doc, match);
		return span && !this.suppressed.some((range) => span.from < range.to && range.from < span.to);
	}
	async scan(mode: 'automatic' | 'review') {
		this.cancel();
		if (this.destroyed || !this.options.canScan() || this.options.editor.view.composing) return;
		if (typeof navigator !== 'undefined' && navigator.onLine === false) {
			this.publish({ notice: 'You are offline. Reconnect to review Card mentions.' });
			return;
		}
		const request = new AbortController();
		this.request = request;
		const generation = this.generation;
		const editor = this.options.editor;
		const content = editor.getJSON();
		const identity = this.options.identity?.();
		const scope = this.options.scope?.();
		const snapshot = JSON.stringify(content);
		const selection = editor.state.selection;
		// A new collection ETag may acknowledge this same local draft. Keep its
		// review controls mounted while refreshing that advisory preview.
		this.publish({
			busy: true,
			error: '',
			notice: '',
			...(snapshot !== this.snapshot || scope !== this.scope ? { matches: [] } : {})
		});
		try {
			if (mode === 'automatic' && !(await this.options.preference(request.signal))) return;
			const result = await this.options.detect(content, mode, request.signal);
			if (
				generation !== this.generation ||
				request.signal.aborted ||
				this.destroyed ||
				!this.options.canScan() ||
				identity !== this.options.identity?.() ||
				editor.view.composing ||
				snapshot !== JSON.stringify(editor.getJSON()) ||
				!selection.eq(editor.state.selection)
			)
				return;
			this.snapshot = snapshot;
			this.identity = identity;
			this.scope = scope;
			const matches = result.matches
				.filter((match) => this.allowed(match))
				.map(
					(match) =>
						this.state.matches.find(
							(previous) => JSON.stringify(previous) === JSON.stringify(match)
						) ?? match
				);
			const automatic =
				mode === 'automatic' && result.autoLinkingEnabled
					? matches.filter(
							(match) =>
								match.resolution === 'unique' &&
								match.candidates.length === 1 &&
								!matches.some(
									(other) =>
										other !== match &&
										other.range.start < match.range.end &&
										match.range.start < other.range.end
								)
						)
					: [];
			if (
				automatic.length &&
				applyMentionMatches(
					editor,
					automatic.map((match) => ({ match, candidate: match.candidates[0] }))
				)
			)
				return;
			this.publish({
				matches,
				notice: !matches.length && mode === 'review' ? 'No Card mentions to review.' : ''
			});
		} catch (error) {
			if (!request.signal.aborted && generation === this.generation) {
				const details = error as {
					message?: string;
					code?: string;
					fieldErrors?: Record<string, string[]>;
				};
				this.publish({
					error:
						details.code === 'auto_linking_disabled'
							? 'Automatic linking is disabled. Use Review Card mentions to choose links.'
							: [
									...new Set(
										[
											details.message || 'Unable to detect Card mentions.',
											...Object.values(details.fieldErrors ?? {}).flat()
										]
											.map((message) => message.trim())
											.filter(Boolean)
									)
								].join(' ')
				});
			}
		} finally {
			if (generation === this.generation) this.publish({ busy: false });
		}
	}
	accept(match: MentionMatch, candidate: MentionCandidate) {
		this.cancel();
		const current = this.state.matches.find(
			(item) =>
				item.range.start === match.range.start &&
				item.range.end === match.range.end &&
				item.matchedText === match.matchedText &&
				item.candidates.some((value) => value.cardId === candidate.cardId)
		);
		if (
			!this.options.canScan() ||
			(this.options.scope
				? this.scope !== this.options.scope()
				: this.identity !== this.options.identity?.()) ||
			this.options.editor.view.composing ||
			this.snapshot !== JSON.stringify(this.options.editor.getJSON()) ||
			!current ||
			!this.allowed(match)
		) {
			this.publish({ error: 'This suggestion changed. Review Card mentions again.', matches: [] });
			return;
		}
		applyMentionMatches(this.options.editor, [{ match, candidate }]);
	}
	dismiss(match: MentionMatch) {
		this.cancel();
		const current = this.state.matches.find(
			(item) =>
				item.range.start === match.range.start &&
				item.range.end === match.range.end &&
				item.matchedText === match.matchedText
		);
		if (!current) return;
		const span = mapMentionMatch(this.options.editor.state.doc, current);
		if (span) this.suppressed.push({ ...span, text: current.matchedText });
		this.publish({ matches: this.state.matches.filter((item) => item !== current) });
	}
	suppress(from: number, text: string) {
		this.suppressed.push({ from, to: from + text.length, text });
	}
	destroy() {
		this.destroyed = true;
		this.cancel();
	}
}
