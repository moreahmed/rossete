import type { Editor, JSONContent } from '@tiptap/core';
import type { Transaction } from '@tiptap/pm/state';
import {
	applyMentionMatches,
	mapMentionMatch,
	mentionProjection,
	type MentionMatch
} from './auto-mentions.ts';

export interface EntityRange {
	start: number;
	end: number;
	unit: 'unicodeCodePoint';
}
export interface EntityCard {
	cardId: string;
	name: string;
}
export interface EntitySuggestion {
	id: string;
	label: string;
	kind: 'person' | 'place' | 'organization' | 'event' | 'creature' | 'object' | 'other';
	confidence: 'high' | 'medium' | 'low';
	resolution: 'new' | 'existing_match' | 'ambiguous_existing_match';
	occurrences: EntityRange[];
	existingCards: EntityCard[];
	sourceExcerpt?: string;
}
export interface EntityDetection {
	blockId: string;
	snapshotHash: string;
	entityDetectionEnabled: boolean;
	suggestions: EntitySuggestion[];
}
export interface EntityDetectionState {
	busy: boolean;
	error: string;
	notice: string;
	suggestions: EntitySuggestion[];
}
const kinds = new Set(['person', 'place', 'organization', 'event', 'creature', 'object', 'other']);
const uuid = /^[\da-f]{8}-[\da-f]{4}-[\da-f]{4}-[\da-f]{4}-[\da-f]{12}$/i;
function record(value: unknown): value is Record<string, unknown> {
	return !!value && typeof value === 'object' && !Array.isArray(value);
}
function bounded(value: unknown, maximum: number): value is string {
	return typeof value === 'string' && !!value.trim() && Array.from(value).length <= maximum;
}

// Validate the whole response before exposing any suggestion or action.
export function validEntityDetection(value: unknown, blockId: string): value is EntityDetection {
	if (
		!record(value) ||
		value.blockId !== blockId ||
		!bounded(value.snapshotHash, 256) ||
		typeof value.entityDetectionEnabled !== 'boolean' ||
		!Array.isArray(value.suggestions) ||
		value.suggestions.length > 100
	)
		return false;
	const ids = new Set<string>();
	return value.suggestions.every((item: unknown) => {
		if (
			!record(item) ||
			!bounded(item.id, 128) ||
			ids.has(item.id) ||
			!bounded(item.label, 200) ||
			!kinds.has(String(item.kind)) ||
			!['high', 'medium', 'low'].includes(String(item.confidence)) ||
			!['new', 'existing_match', 'ambiguous_existing_match'].includes(String(item.resolution)) ||
			!Array.isArray(item.occurrences) ||
			item.occurrences.length < 1 ||
			item.occurrences.length > 20 ||
			!Array.isArray(item.existingCards) ||
			item.existingCards.length > 10 ||
			(item.sourceExcerpt !== undefined &&
				(typeof item.sourceExcerpt !== 'string' || Array.from(item.sourceExcerpt).length > 500))
		)
			return false;
		ids.add(item.id);
		if (
			(item.resolution === 'new' && item.existingCards.length !== 0) ||
			(item.resolution === 'existing_match' && item.existingCards.length !== 1) ||
			(item.resolution === 'ambiguous_existing_match' && item.existingCards.length < 2)
		)
			return false;
		const cardIds = new Set<string>();
		const ranges = new Set<string>();
		return (
			item.existingCards.every((card: unknown) => {
				if (
					!record(card) ||
					typeof card.cardId !== 'string' ||
					!uuid.test(card.cardId) ||
					cardIds.has(card.cardId) ||
					!bounded(card.name, 200)
				)
					return false;
				cardIds.add(card.cardId);
				return true;
			}) &&
			item.occurrences.every((range: unknown) => {
				if (!record(range)) return false;
				const key = `${String(range.start)}:${String(range.end)}`;
				if (ranges.has(key)) return false;
				ranges.add(key);
				return (
					range.unit === 'unicodeCodePoint' &&
					Number.isSafeInteger(range.start) &&
					Number.isSafeInteger(range.end) &&
					Number(range.start) >= 0 &&
					Number(range.end) > Number(range.start) &&
					Number(range.end) - Number(range.start) <= 200
				);
			})
		);
	});
}

export function entityErrorText(error: unknown): string {
	const details =
		record(error) || error instanceof Error
			? (error as {
					message?: unknown;
					fieldErrors?: unknown;
					retryAfterSeconds?: unknown;
					status?: unknown;
				})
			: {};
	const fields = record(details.fieldErrors)
		? Object.values(details.fieldErrors).flatMap((value) =>
				Array.isArray(value)
					? value.map((message: unknown) =>
							typeof message === 'string'
								? message
								: 'The service returned incomplete validation details.'
						)
					: ['The service returned incomplete validation details.']
			)
		: [];
	const messages = [
		typeof details.message === 'string' ? details.message : 'Unable to find entities. Try again.',
		...fields,
		details.status === 503
			? 'Entity detection is temporarily unavailable. You can keep writing and saving, then retry.'
			: '',
		typeof details.retryAfterSeconds === 'number'
			? `Try again in ${details.retryAfterSeconds} seconds.`
			: ''
	];
	return [...new Set(messages.map((message) => message.trim()).filter(Boolean))].join(' ');
}

interface Options {
	editor: Editor;
	identity: () => string;
	scope: () => string;
	blockId: () => string;
	canScan: () => boolean;
	preference: (signal: AbortSignal) => Promise<boolean>;
	detect: (content: JSONContent, signal: AbortSignal) => Promise<EntityDetection>;
	readCard: (
		cardId: string,
		signal: AbortSignal
	) => Promise<{ id: string; name: string; active: boolean }>;
	changed: (state: EntityDetectionState) => void;
}

export class EntityDetectionCoordinator {
	private options: Options;
	private state: EntityDetectionState = { busy: false, error: '', notice: '', suggestions: [] };
	private timer?: ReturnType<typeof setTimeout>;
	private request?: AbortController;
	private generation = 0;
	private destroyed = false;
	private snapshot = '';
	private scope = '';
	private snapshotHash = '';
	private successful = '';
	private dismissed = new Set<string>();
	private created = new Map<string, EntityCard>();
	constructor(options: Options) {
		this.options = options;
	}
	private publish(update: Partial<EntityDetectionState>) {
		this.state = { ...this.state, ...update };
		this.options.changed(this.state);
	}
	private key() {
		return `${this.options.scope()}:${JSON.stringify(this.options.editor.getJSON())}`;
	}
	private current() {
		return (
			!this.destroyed &&
			this.options.canScan() &&
			!this.options.editor.view.composing &&
			!!this.snapshotHash &&
			this.scope === this.options.scope() &&
			this.snapshot === JSON.stringify(this.options.editor.getJSON())
		);
	}
	cancel() {
		clearTimeout(this.timer);
		this.request?.abort();
		this.generation++;
		this.publish({ busy: false });
	}
	schedule() {
		this.cancel();
		if (
			this.scope !== this.options.scope() ||
			this.snapshot !== JSON.stringify(this.options.editor.getJSON())
		) {
			const stale = this.state.suggestions.length > 0;
			this.dismissed.clear();
			this.created.clear();
			this.snapshotHash = '';
			this.publish({
				suggestions: [],
				notice: stale ? 'The text changed. Find entities again to review fresh suggestions.' : ''
			});
		}
		if (this.destroyed || !this.options.canScan() || this.successful === this.key()) return;
		this.timer = setTimeout(() => void this.scan(), 850);
	}
	transaction(transaction: Transaction) {
		if (transaction.docChanged) this.schedule();
	}
	async scan(explicit = false) {
		this.cancel();
		if (this.destroyed || !this.options.canScan() || this.options.editor.view.composing) return;
		if (typeof navigator !== 'undefined' && navigator.onLine === false) {
			this.publish({
				notice: 'You are offline. Reconnect to find entities. Your draft is preserved.'
			});
			return;
		}
		if (!explicit && this.successful === this.key()) return;
		const request = (this.request = new AbortController());
		const generation = this.generation;
		const identity = this.options.identity();
		const scope = this.options.scope();
		const content = this.options.editor.getJSON();
		const snapshot = JSON.stringify(content);
		const stillCurrent = () =>
			!this.destroyed &&
			!request.signal.aborted &&
			generation === this.generation &&
			identity === this.options.identity() &&
			this.options.canScan() &&
			!this.options.editor.view.composing &&
			snapshot === JSON.stringify(this.options.editor.getJSON());
		this.publish({ busy: true, error: '', notice: '' });
		try {
			const enabled = await this.options.preference(request.signal);
			if (!stillCurrent()) return;
			if (!enabled) {
				this.publish({
					suggestions: [],
					notice: 'Entity detection is disabled in this World’s AI preferences.'
				});
				return;
			}
			const result = await this.options.detect(content, request.signal);
			if (!stillCurrent()) return;
			if (
				!validEntityDetection(result, this.options.blockId()) ||
				!result.entityDetectionEnabled ||
				result.suggestions.some((suggestion) =>
					suggestion.occurrences.some((range) => !this.match(range))
				)
			)
				throw new Error(
					'The service returned invalid entity suggestions. Your text has been preserved.'
				);
			if (scope !== this.scope || snapshot !== this.snapshot) {
				this.dismissed.clear();
				this.created.clear();
			}
			this.scope = scope;
			this.snapshot = snapshot;
			this.snapshotHash = result.snapshotHash;
			this.successful = this.key();
			const suggestions = result.suggestions.filter(
				(suggestion) => !this.dismissed.has(this.signature(suggestion))
			);
			this.publish({
				suggestions,
				notice: suggestions.length
					? `${suggestions.length} AI-generated entity suggestions to review.`
					: 'No entity suggestions to review.'
			});
		} catch (error) {
			if (stillCurrent()) this.publish({ error: entityErrorText(error) });
		} finally {
			if (generation === this.generation) this.publish({ busy: false });
		}
	}
	private signature(suggestion: EntitySuggestion) {
		return JSON.stringify([suggestion.label, suggestion.kind, suggestion.occurrences]);
	}
	private match(range: EntityRange, candidate?: EntityCard): MentionMatch | undefined {
		const points = mentionProjection(this.options.editor.state.doc);
		const matchedText = points
			.slice(range.start, range.end)
			.map((point) => point.text)
			.join('');
		const match: MentionMatch = {
			range,
			matchedText,
			resolution: 'unique',
			candidates: candidate
				? [{ cardId: candidate.cardId, label: candidate.name, matchKind: 'name' }]
				: []
		};
		if (!mapMentionMatch(this.options.editor.state.doc, match)) return;
		// Plain URL tokens retain offsets but must not become entity mentions.
		const text = points.map((point) => point.text).join('');
		for (const url of text.matchAll(/(?:https?:\/\/|www\.)\S+|\S+@\S+\.\S+/giu)) {
			const start = Array.from(text.slice(0, url.index)).length;
			const end = start + Array.from(url[0]).length;
			if (range.start < end && start < range.end) return;
		}
		return match;
	}
	private find(suggestion: EntitySuggestion) {
		return this.state.suggestions.find(
			(item) => item.id === suggestion.id && this.signature(item) === this.signature(suggestion)
		);
	}
	dismiss(suggestion: EntitySuggestion) {
		if (!this.current() || !this.find(suggestion)) return;
		this.dismissed.add(this.signature(suggestion));
		this.publish({
			suggestions: this.state.suggestions.filter((item) => item.id !== suggestion.id),
			notice: `Dismissed ${suggestion.label} for this text snapshot.`
		});
	}
	show(suggestion: EntitySuggestion, index: number) {
		const range = suggestion.occurrences[index];
		const match = range && this.current() && this.find(suggestion) ? this.match(range) : undefined;
		const span = match && mapMentionMatch(this.options.editor.state.doc, match);
		if (!span) {
			this.publish({ error: 'This suggestion is stale. Find entities again.' });
			return;
		}
		this.options.editor.chain().focus().setTextSelection(span).scrollIntoView().run();
	}
	registerCreated(suggestion: EntitySuggestion, card: EntityCard) {
		if (this.current() && this.find(suggestion)) this.created.set(suggestion.id, card);
	}
	async accept(
		suggestion: EntitySuggestion,
		index: number,
		candidate: EntityCard
	): Promise<boolean> {
		const allowed = () =>
			this.current() &&
			!!this.find(suggestion) &&
			(suggestion.existingCards.some((item) => item.cardId === candidate.cardId) ||
				this.created.get(suggestion.id)?.cardId === candidate.cardId);
		if (!allowed()) {
			this.publish({ error: 'This suggestion is stale. Find entities again.' });
			return false;
		}
		this.cancel();
		const generation = this.generation;
		const request = (this.request = new AbortController());
		this.publish({ busy: true, error: '' });
		try {
			const card = await this.options.readCard(candidate.cardId, request.signal);
			if (generation !== this.generation || request.signal.aborted || !allowed()) return false;
			if (!card.active || card.id !== candidate.cardId)
				throw new Error(
					'This Card is no longer available. Choose another Card or find entities again.'
				);
			const range = suggestion.occurrences[index];
			const match = range ? this.match(range, candidate) : undefined;
			if (
				!match ||
				!applyMentionMatches(this.options.editor, [{ match, candidate: match.candidates[0] }])
			)
				throw new Error(
					'This source range changed or overlaps another mention. Find entities again.'
				);
			this.publish({
				suggestions: [],
				notice:
					'Card mention inserted in your draft. Use the document save controls to retry if synchronization fails.'
			});
			return true;
		} catch (error) {
			if (!request.signal.aborted && generation === this.generation)
				this.publish({ error: entityErrorText(error) });
			return false;
		} finally {
			if (generation === this.generation) this.publish({ busy: false });
		}
	}
	destroy() {
		this.destroyed = true;
		this.cancel();
	}
}
