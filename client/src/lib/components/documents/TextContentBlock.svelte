<script lang="ts">
	import { Editor } from '@tiptap/core';
	import { untrack } from 'svelte';
	import { emptyText, safeLink, serializeText, textExtensions } from '#lib/documents/block-text.ts';
	import type { BlockInput, TextBlockData } from '#lib/documents/content-blocks.ts';

	interface Props {
		id: string;
		data: BlockInput['data'];
		disabled?: boolean;
		errors?: Record<string, string[]>;
		onchange?: (data: BlockInput['data']) => void;
	}

	let { id, data, disabled = false, errors = {}, onchange }: Props = $props();
	let editor = $state.raw<Editor>();
	let active = $state<string[]>([]);
	let failed = $state(false);
	let showLink = $state(false);
	let href = $state('');
	let linkError = $state('');
	let contentErrors = $derived(errors['data.content'] ?? []);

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
					extensions: textExtensions,
					content: content.content?.length ? content : emptyText,
					enableContentCheck: true,
					editable: !!onchange && !disabled,
					editorProps: {
						attributes: onchange
							? { role: 'textbox', 'aria-label': 'Text block content', 'aria-multiline': 'true' }
							: {}
					},
					onUpdate: ({ editor }) => onchange?.({ content: serializeText(editor.getJSON()) }),
					onTransaction: ({ editor }) => {
						if (onchange)
							active = formats.filter(({ name }) => editor.isActive(name)).map(({ name }) => name);
					}
				});
				editor = instance;
				return () => instance.destroy();
			} catch {
				failed = true;
			}
		});
	}

	$effect(() => {
		editor?.setEditable(!!onchange && !disabled, false);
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
	</div>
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
</style>
