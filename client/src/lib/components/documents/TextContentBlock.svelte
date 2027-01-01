<script lang="ts">
	import { Editor } from '@tiptap/core';
	import { createQuery, QueryClient } from '@tanstack/svelte-query';
	import { untrack } from 'svelte';
	import { resolve } from '$app/paths';
	import { CardApiError, listCards, type Card } from '#lib/api/cards.ts';
	import { cachedMention, readCardResource, subscribeCardReads } from '#lib/cards/read-cache.ts';
	import {
		CardMention,
		mentionTrigger,
		type MentionTrigger
	} from '#lib/documents/card-mentions.ts';
	import { emptyText, safeLink, serializeText, textExtensions } from '#lib/documents/block-text.ts';
	import type { BlockInput, TextBlockData } from '#lib/documents/content-blocks.ts';
	import { documentBlocksApi } from '#lib/api/content-blocks.ts';
	import { getWorldPreferences } from '#lib/api/worlds.ts';
	import { AutoMentionCoordinator, type AutoMentionState } from '#lib/documents/auto-mentions.ts';
	import { NodeSelection } from '@tiptap/pm/state';
	import EntitySuggestions from './EntitySuggestions.svelte';

	interface Props {
		id: string;
		worldId: string;
		accountId?: string;
		documentId?: string;
		blockId?: string;
		contentEtag?: string;
		data: BlockInput['data'];
		disabled?: boolean;
		errors?: Record<string, string[]>;
		onchange?: (data: BlockInput['data']) => void;
	}

	let {
		id,
		worldId,
		accountId,
		documentId,
		blockId,
		contentEtag,
		data,
		disabled = false,
		errors = {},
		onchange
	}: Props = $props();
	let autoMentions: AutoMentionCoordinator | undefined;
	let detection = $state.raw<AutoMentionState>({ busy: false, error: '', notice: '', matches: [] });
	let selectedMention = $state(false);
	let mentionNotice = $state('');

	function reviewMentions() {
		if (!blockId || !contentEtag) {
			mentionNotice = 'Save this block before reviewing Card mentions.';
			return;
		}
		mentionNotice = '';
		void autoMentions?.scan('review');
	}

	function removeMention(replace = false) {
		if (
			!editor ||
			disabled ||
			!(editor.state.selection instanceof NodeSelection) ||
			editor.state.selection.node.type.name !== 'cardMention'
		)
			return;
		const { from, to, node } = editor.state.selection;
		const label = String(node.attrs.label);
		editor.commands.insertContentAt(
			{ from, to },
			{ type: 'text', text: replace ? `@${label}` : label }
		);
		if (!replace) autoMentions?.suppress(from, label);
		editor.commands.focus();
	}
	let editor = $state.raw<Editor>();
	let active = $state<string[]>([]);
	let failed = $state(false);
	let showLink = $state(false);
	let href = $state('');
	let linkError = $state('');
	let contentErrors = $derived(errors['data.content'] ?? []);
	const queryClient = new QueryClient();
	let trigger = $state.raw<MentionTrigger>();
	let settled = $state('');
	let selected = $state(0);
	let position = $state({ left: 0, top: 0 });
	let timer: ReturnType<typeof setTimeout> | undefined;
	let dismissed = '';
	let triggerKey = $derived(trigger ? JSON.stringify(trigger) : '');
	const candidates = createQuery(
		() => ({
			queryKey: ['card-mentions', accountId, worldId, settled] as const,
			queryFn: async ({ signal, queryKey: [, account, world, range] }) => {
				const current = JSON.parse(range) as MentionTrigger;
				const { value, cached } = await readCardResource(
					account,
					world,
					['cards', { query: current.query.trim(), limit: 20 }],
					() => listCards(world, { query: current.query.trim(), limit: 20 }, signal)
				);
				if (cached) throw new Error('You are offline. Reconnect to search Cards.');
				return value.page.items.filter(
					(card) => card.worldId === world && card.status === 'active'
				);
			},
			enabled: !!settled && settled === triggerKey && !disabled,
			networkMode: 'always',
			retry: false,
			staleTime: 0,
			refetchOnWindowFocus: false
		}),
		() => queryClient
	);
	let results = $derived(
		settled === triggerKey && !candidates.isFetching && !candidates.isError
			? (candidates.data ?? [])
			: []
	);
	let searchError = $derived(
		candidates.error instanceof CardApiError
			? [
					candidates.error.message,
					...candidates.error.fieldErrors.map((error) => error.message)
				].join(' ')
			: candidates.error?.message
	);

	function closePicker() {
		clearTimeout(timer);
		dismissed = triggerKey;
		trigger = undefined;
		settled = '';
	}

	// Workspace panels create fixed-position containing blocks. Mount the popup at
	// the document root so selection coordinates stay relative to the viewport.
	function mountPicker(element: HTMLElement) {
		document.body.append(element);
		return () => element.remove();
	}

	function syncTrigger(instance: Editor) {
		const next = mentionTrigger(instance);
		const key = next ? JSON.stringify(next) : '';
		if (!next || key === dismissed) {
			if (!next) dismissed = '';
			clearTimeout(timer);
			trigger = undefined;
			settled = '';
			return;
		}
		if (key === triggerKey) return;
		clearTimeout(timer);
		trigger = next;
		selected = 0;
		const coords = instance.view.coordsAtPos(next.to);
		position = {
			left: Math.max(8, Math.min(coords.left, window.innerWidth - 328)),
			top: Math.min(coords.bottom + 6, Math.max(8, window.innerHeight - 280))
		};
		settled = '';
		if (next.query.trim())
			timer = setTimeout(() => {
				settled = key;
			}, 180);
	}

	function choose(card: Card) {
		if (!editor || disabled || !trigger || !results.includes(card)) return;
		const current = mentionTrigger(editor);
		if (!current || JSON.stringify(current) !== triggerKey) {
			closePicker();
			return;
		}
		const range = { from: current.from, to: current.to };
		const label = Array.from(card.name.trim()).slice(0, 200).join('');
		closePicker();
		editor
			.chain()
			.focus()
			.insertContentAt(range, [
				{ type: 'cardMention', attrs: { cardId: card.id, label } },
				{ type: 'text', text: ' ' }
			])
			.run();
	}

	function pickerKey(event: KeyboardEvent): boolean {
		if (!trigger || event.isComposing) return false;
		if (event.key === 'Escape') {
			closePicker();
			return true;
		}
		if ((event.key === 'ArrowDown' || event.key === 'ArrowUp') && results.length) {
			selected =
				(selected + (event.key === 'ArrowDown' ? 1 : -1) + results.length) % results.length;
			document.getElementById(`${id}-mention-${selected}`)?.scrollIntoView({ block: 'nearest' });
			return true;
		}
		if ((event.key === 'Enter' || event.key === 'Tab') && results[selected]) {
			choose(results[selected]);
			return true;
		}
		return false;
	}

	const formats = [
		{ label: 'Bold', name: 'bold', run: (e: Editor) => e.chain().focus().toggleBold().run() },
		{ label: 'Italic', name: 'italic', run: (e: Editor) => e.chain().focus().toggleItalic().run() },
		{
			label: 'Underline',
			name: 'underline',
			run: (e: Editor) => e.chain().focus().toggleUnderline().run()
		},
		{
			label: 'Heading',
			name: 'heading',
			run: (e: Editor) => e.chain().focus().toggleHeading({ level: 2 }).run()
		},
		{
			label: 'Bullets',
			name: 'bulletList',
			run: (e: Editor) => e.chain().focus().toggleBulletList().run()
		},
		{
			label: 'Numbered list',
			name: 'orderedList',
			run: (e: Editor) => e.chain().focus().toggleOrderedList().run()
		},
		{
			label: 'Quote',
			name: 'blockquote',
			run: (e: Editor) => e.chain().focus().toggleBlockquote().run()
		},
		{
			label: 'Code block',
			name: 'codeBlock',
			run: (e: Editor) => e.chain().focus().toggleCodeBlock().run()
		}
	];

	function mountEditor(element: HTMLElement) {
		return untrack(() => {
			const content = (data as TextBlockData).content;
			try {
				const instance = new Editor({
					element,
					extensions: textExtensions.map((extension) =>
						extension.name === 'cardMention'
							? CardMention.configure({
									worldId,
									cardHref: (cardId) =>
										resolve('/worlds/[worldId]/cards/[cardId]', { worldId, cardId }),
									present: (cardId, label) => cachedMention(accountId, worldId, cardId, label),
									subscribe: subscribeCardReads
								})
							: extension
					),
					content: content.content?.length ? content : emptyText,
					enableContentCheck: true,
					editable: !!onchange && !disabled,
					editorProps: {
						handleClickOn: (view, _pos, node, nodePos, event, direct) => {
							if (!direct || !onchange || disabled || node.type.name !== 'cardMention')
								return false;
							event.preventDefault();
							view.dispatch(
								view.state.tr.setSelection(NodeSelection.create(view.state.doc, nodePos))
							);
							return true;
						},
						handleKeyDown: (_view, event) => pickerKey(event),
						handleDOMEvents: {
							compositionstart: () => {
								closePicker();
								autoMentions?.cancel();
								return false;
							},
							compositionend: () => {
								timer = setTimeout(() => syncTrigger(instance), 0);
								autoMentions?.schedule();
								return false;
							},
							blur: (_view, event) => {
								if (
									!(event.relatedTarget instanceof Element) ||
									!event.relatedTarget.closest('[data-mention-picker]')
								)
									closePicker();
								return false;
							}
						},
						attributes: onchange
							? { role: 'textbox', 'aria-label': 'Text block content', 'aria-multiline': 'true' }
							: {}
					},
					onUpdate: ({ editor }) => onchange?.({ content: serializeText(editor.getJSON()) }),
					onTransaction: ({ editor, transaction }) => {
						autoMentions?.transaction(transaction);
						selectedMention =
							editor.state.selection instanceof NodeSelection &&
							editor.state.selection.node.type.name === 'cardMention';
						if (onchange) syncTrigger(editor);
						if (onchange)
							active = formats.filter(({ name }) => editor.isActive(name)).map(({ name }) => name);
					}
				});
				editor = instance;
				autoMentions = new AutoMentionCoordinator({
					editor: instance,
					identity: () => JSON.stringify([accountId, worldId, documentId, blockId, contentEtag]),
					scope: () => JSON.stringify([accountId, worldId, documentId, blockId]),
					canScan: () =>
						!!onchange && !disabled && !trigger && !!documentId && !!blockId && !!contentEtag,
					preference: async (signal) =>
						(await getWorldPreferences(worldId, signal)).preferences.ai.autoLinkingEnabled,
					detect: (content, mode, signal) =>
						documentBlocksApi(worldId, documentId!).detectMentions(
							blockId!,
							content,
							mode,
							contentEtag!,
							signal
						),
					changed: (state) => {
						detection = state;
					}
				});
				autoMentions.schedule();
				return () => {
					autoMentions?.destroy();
					clearTimeout(timer);
					queryClient.clear();
					instance.destroy();
				};
			} catch {
				failed = true;
			}
		});
	}

	$effect(() => {
		const editable = !!onchange && !disabled;
		if (editor && editor.isEditable !== editable) editor.setEditable(editable, false);
		if (disabled) untrack(closePicker);
		if (disabled) autoMentions?.cancel();
	});

	$effect(() => {
		if (editor && onchange && !disabled && documentId && blockId && contentEtag)
			untrack(() => autoMentions?.schedule());
	});

	$effect(() => {
		if (!editor || !onchange) return;
		const element = editor.view.dom;
		element.setAttribute('role', trigger ? 'combobox' : 'textbox');
		if (trigger) {
			element.setAttribute('aria-autocomplete', 'list');
			element.setAttribute('aria-expanded', 'true');
			element.removeAttribute('aria-multiline');
		} else {
			element.removeAttribute('aria-autocomplete');
			element.removeAttribute('aria-expanded');
			element.setAttribute('aria-multiline', 'true');
		}
		if (trigger) element.setAttribute('aria-controls', `${id}-mentions`);
		else element.removeAttribute('aria-controls');
		if (trigger && results[selected])
			element.setAttribute('aria-activedescendant', `${id}-mention-${selected}`);
		else element.removeAttribute('aria-activedescendant');
	});

	$effect(() => {
		if (!editor || !onchange) return;
		const element = editor.view.dom;
		element.setAttribute('aria-invalid', String(contentErrors.length > 0));
		if (contentErrors.length) element.setAttribute('aria-describedby', `${id}-content-error`);
		else element.removeAttribute('aria-describedby');
	});

	function applyLink() {
		if (!editor) return;
		if (href.trim() && !safeLink(href)) {
			linkError = 'Enter a valid HTTP, HTTPS, email, or relative link.';
			return;
		}
		const chain = editor.chain().focus().extendMarkRange('link');
		if (href.trim()) chain.setLink({ href: href.trim() }).run();
		else chain.unsetLink().run();
		showLink = false;
		linkError = '';
	}
</script>

{#if onchange && editor && documentId && accountId && !failed}
	<EntitySuggestions
		{editor}
		{worldId}
		{accountId}
		{documentId}
		{blockId}
		{contentEtag}
		{disabled}
	/>
{/if}

{#if onchange && !failed}
	<div role="group" aria-label="Text formatting" class="mb-2 flex flex-wrap gap-1">
		{#each formats as format (format.name)}
			<button
				type="button"
				class="rs-control px-2 py-1 text-xs aria-pressed:bg-surface-hover"
				{disabled}
				aria-pressed={active.includes(format.name)}
				onclick={() => editor && format.run(editor)}
			>
				{format.label}
			</button>
		{/each}
		<button
			type="button"
			class="rs-control px-2 py-1 text-xs"
			{disabled}
			aria-expanded={showLink}
			onclick={() => {
				const currentHref: unknown = editor?.getAttributes('link').href;
				href = typeof currentHref === 'string' ? currentHref : '';
				linkError = '';
				showLink = !showLink;
			}}
		>
			Link
		</button>
		<button type="button" class="rs-control px-2 py-1 text-xs" {disabled} onclick={reviewMentions}>
			Review Card mentions
		</button>
		{#if selectedMention}
			<button
				type="button"
				class="rs-control px-2 py-1 text-xs"
				{disabled}
				onclick={() => removeMention()}
			>
				Remove Card mention
			</button>
			<button
				type="button"
				class="rs-control px-2 py-1 text-xs"
				{disabled}
				onclick={() => removeMention(true)}
			>
				Replace Card mention
			</button>
		{/if}
	</div>
	{#if detection.busy}<p role="status" class="mb-2 text-xs text-muted-foreground">
			Checking Card mentions…
		</p>{/if}
	{#if detection.error}<p role="alert" class="mb-2 text-sm text-danger">{detection.error}</p>{/if}
	{#if mentionNotice || detection.notice}<p
			role="status"
			class="mb-2 text-xs text-muted-foreground"
		>
			{mentionNotice || detection.notice}
		</p>{/if}
	{#if detection.matches.length}
		<section
			aria-label="Review Card mentions"
			class="mb-2 space-y-2 rounded-md border border-border p-3"
		>
			{#each detection.matches as match (`${match.range.start}:${match.range.end}`)}
				<div class="flex flex-wrap items-center gap-2 text-sm">
					<span>
						“{match.matchedText}”{match.resolution === 'ambiguous' ? ' — choose a Card:' : ':'}
					</span>
					{#each match.candidates as candidate (candidate.cardId)}
						<button
							type="button"
							class="rs-control px-2 py-1 text-xs"
							{disabled}
							onclick={() => autoMentions?.accept(match, candidate)}
						>
							Link to {candidate.label}
						</button>
					{/each}
					<button
						type="button"
						class="rs-control px-2 py-1 text-xs"
						{disabled}
						aria-label={`Dismiss ${match.matchedText}`}
						onclick={() => autoMentions?.dismiss(match)}
					>
						Dismiss
					</button>
				</div>
			{/each}
		</section>
	{/if}
	{#if showLink}
		<div class="mb-2 flex flex-wrap items-end gap-2">
			<label class="flex min-w-48 flex-1 flex-col gap-1 text-sm">
				Link URL
				<input
					class="rs-control px-2 py-1"
					bind:value={href}
					{disabled}
					aria-invalid={!!linkError}
					aria-describedby={linkError ? `${id}-link-error` : undefined}
				/>
			</label>
			<button type="button" class="rs-control px-2 py-1 text-sm" {disabled} onclick={applyLink}>
				{href.trim() ? 'Apply link' : 'Remove link'}
			</button>
			{#if linkError}<p id={`${id}-link-error`} role="alert" class="w-full text-sm text-danger">
					{linkError}
				</p>{/if}
		</div>
	{/if}
{/if}
<div
	class={['block-text break-words', onchange && 'rs-control px-3 py-2']}
	{@attach mountEditor}
></div>
{#if trigger && !disabled}
	<div
		data-mention-picker
		{@attach mountPicker}
		class="fixed z-50 max-h-64 w-80 max-w-[calc(100vw-1rem)] overflow-y-auto rounded-md border border-border bg-surface-2 p-2 shadow-md"
		style:left={`${position.left}px`}
		style:top={`${position.top}px`}
	>
		<p class="px-2 pb-1 text-xs text-muted-foreground">
			Mention a Card · ↑ ↓ to browse, Enter to insert
		</p>
		<div
			id={`${id}-mentions`}
			role="listbox"
			aria-label="Card mentions"
			aria-busy={candidates.isFetching}
		>
			{#each results as card, index (card.id)}
				<button
					id={`${id}-mention-${index}`}
					type="button"
					role="option"
					tabindex="-1"
					aria-selected={selected === index}
					class="flex min-h-10 w-full flex-col items-start rounded-sm px-2 py-2 text-left text-sm hover:bg-surface-hover aria-selected:bg-surface-hover"
					onpointerdown={(event) => event.preventDefault()}
					onclick={() => choose(card)}
				>
					<span>{card.name}</span>
					<span class="text-xs text-muted-foreground">
						{card.aliases.join(', ') || (card.typeId ? 'Card' : 'Untyped Card')}
					</span>
				</button>
			{/each}
		</div>
		{#if !trigger.query.trim()}
			<p role="status" class="p-2 text-sm text-muted-foreground">Type a Card name or alias.</p>
		{:else if settled !== triggerKey || candidates.isFetching || candidates.isPending}
			<p role="status" class="p-2 text-sm text-muted-foreground">Searching Cards…</p>
		{:else if candidates.isError}
			<p role="alert" class="p-2 text-sm text-danger">
				Unable to search Cards. {searchError}
			</p>
			<button
				type="button"
				class="rs-control px-3 py-2 text-sm"
				onclick={() => void candidates.refetch()}
			>
				Retry Card search
			</button>
		{:else if !results.length}
			<p role="status" class="p-2 text-sm text-muted-foreground">
				No matching Cards in this World.
			</p>
		{/if}
		<button
			type="button"
			class="rs-control mt-1 px-3 py-2 text-xs"
			onclick={() => {
				closePicker();
				editor?.commands.focus();
			}}
		>
			Close mentions
		</button>
	</div>
{/if}
{#if failed}
	<p role="alert" class="text-sm text-danger">This text block could not be opened.</p>
{/if}
{#if contentErrors.length}
	<p id={`${id}-content-error`} role="alert" class="mt-1 text-sm text-danger">
		{contentErrors.join(' ')}
	</p>
{/if}

<style>
	.block-text :global(.tiptap) {
		line-height: 1.65;
	}
	.block-text :global(.tiptap[contenteditable='true']) {
		min-height: 6rem;
		outline-offset: 3px;
	}
	.block-text :global(.tiptap > * + *) {
		margin-top: 0.65em;
	}
	.block-text :global(.tiptap :is(h1, h2, h3, h4, h5, h6)) {
		font-weight: 600;
		font-size: 1.125em;
	}
	.block-text :global(.tiptap ul) {
		list-style: disc;
		padding-inline-start: 1.5em;
	}
	.block-text :global(.tiptap ol) {
		list-style: decimal;
		padding-inline-start: 1.5em;
	}
	.block-text :global(.tiptap ol[type='a']) {
		list-style: lower-alpha;
	}
	.block-text :global(.tiptap ol[type='A']) {
		list-style: upper-alpha;
	}
	.block-text :global(.tiptap ol[type='i']) {
		list-style: lower-roman;
	}
	.block-text :global(.tiptap ol[type='I']) {
		list-style: upper-roman;
	}
	.block-text :global(.tiptap blockquote) {
		border-inline-start: 2px solid var(--rs-border);
		padding-inline-start: 0.75em;
	}
	.block-text :global(.tiptap pre) {
		padding: 0.5em;
		overflow: auto;
		background: var(--rs-surface-2);
	}
	.block-text :global(.tiptap a) {
		color: var(--rs-primary);
		text-decoration: underline;
	}
	.block-text :global(.card-mention) {
		border-radius: var(--rs-radius-sm);
		background: var(--rs-primary-soft);
		padding: 0.05em 0.25em;
		text-decoration: none;
		cursor: pointer;
	}
	.block-text :global(.card-mention:focus-visible) {
		outline: 2px solid var(--rs-focus);
		outline-offset: 2px;
	}
	.block-text :global(.card-mention[data-mention-state='unavailable']),
	.block-text :global(.card-mention[data-mention-state='deleted']) {
		color: var(--rs-muted-foreground);
	}
</style>
