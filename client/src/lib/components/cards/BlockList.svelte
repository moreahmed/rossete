<script lang="ts">
	import { resolve } from '$app/paths';
	import type { ContentBlock } from '#lib/api/cards.ts';
	import {
		blockDataString,
		blockSummary,
		blockTypeLabel,
		canEditBlock
	} from '#lib/cards/blocks.ts';
	import type { CardReferenceInfo } from '#lib/cards/form.ts';

	interface Props {
		blocks: ContentBlock[];
		worldId?: string;
		references?: Record<string, CardReferenceInfo>;
	}

	let { blocks, worldId = '', references = {} }: Props = $props();
</script>

{#snippet referenceValue(cardId: string)}
	{@const info = references[cardId]}
	{#if info?.status === 'available' && worldId}
		<a
			href={resolve('/worlds/[worldId]/cards/[cardId]', { worldId, cardId })}
			class="text-primary underline decoration-primary/40 underline-offset-2 hover:text-primary-hover"
		>
			{info.name}
		</a>
	{:else if info && info.status !== 'available'}
		<span class="text-muted-foreground">
			Unavailable or deleted Card reference
			<code class="rounded bg-surface px-1.5 py-0.5 font-mono text-xs text-foreground">
				{cardId}
			</code>
		</span>
	{:else if worldId}
		<a
			href={resolve('/worlds/[worldId]/cards/[cardId]', { worldId, cardId })}
			class="text-primary underline decoration-primary/40 underline-offset-2 hover:text-primary-hover"
		>
			Card {cardId}
		</a>
	{:else}
		<code class="rounded bg-surface px-1.5 py-0.5 font-mono text-xs text-foreground">
			{cardId}
		</code>
	{/if}
{/snippet}

{#if blocks.length > 0}
	<ol class="space-y-3">
		{#each blocks as block, index (block.id)}
			<li class="rounded-lg border border-border bg-surface-2 p-4">
				<div class="flex flex-wrap items-center justify-between gap-2">
					<p class="text-xs font-semibold tracking-wide text-muted-foreground uppercase">
						Block {index + 1}
					</p>
					<span
						class="rounded-full border border-border bg-surface px-2 py-0.5 text-xs text-muted-foreground"
					>
						{blockTypeLabel(block.type)}
					</span>
				</div>
				<div class="mt-3 text-sm leading-6 text-foreground">
					{#if !canEditBlock(block)}
						<p class="text-muted-foreground">
							Unsupported block type or schema version. This block is preserved read-only.
						</p>
					{:else if block.type === 'text' || block.type === 'note' || block.type === 'notes'}
						<p class="whitespace-pre-wrap">
							{blockDataString(block.data?.text ?? block.data?.content)}
						</p>
					{:else if block.type === 'media'}
						<div class="space-y-1">
							<p class="text-muted-foreground">Media reference</p>
							<code class="rounded bg-surface px-1.5 py-0.5 font-mono text-xs">
								{blockDataString(block.data?.mediaId)}
							</code>
						</div>
					{:else if block.type === 'cardReference'}
						<div class="space-y-1">
							<p class="text-muted-foreground">Card reference</p>
							{@render referenceValue(blockDataString(block.data?.cardId))}
						</div>
					{:else if block.type === 'embed'}
						<div class="space-y-1">
							<p class="text-muted-foreground">Embed URL</p>
							<code class="rounded bg-surface px-1.5 py-0.5 font-mono text-xs break-all">
								{blockDataString(block.data?.url)}
							</code>
						</div>
					{:else if block.type === 'table' && Array.isArray(block.data?.rows)}
						<div class="overflow-x-auto">
							<table class="min-w-full text-left text-xs">
								<tbody class="divide-y divide-border">
									{#each block.data.rows as row, rowIndex (rowIndex)}
										<tr>
											{#if Array.isArray(row)}
												{#each row as cell, cellIndex (cellIndex)}
													<td class="px-2 py-1.5 text-foreground">{blockDataString(cell)}</td>
												{/each}
											{:else}
												<td class="px-2 py-1.5 text-foreground">{blockDataString(row)}</td>
											{/if}
										</tr>
									{/each}
								</tbody>
							</table>
						</div>
					{:else}
						<pre
							class="overflow-x-auto rounded-md bg-surface p-3 font-mono text-xs whitespace-pre-wrap">{blockSummary(
								block
							)}</pre>
					{/if}
				</div>
			</li>
		{/each}
	</ol>
{/if}
