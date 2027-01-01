<script lang="ts">
	import type { Snippet } from 'svelte';

	interface Props {
		id: string;
		open: boolean;
		title: string;
		description?: string;
		onclose: () => void;
		children: Snippet;
		footer?: Snippet;
	}

	let { id, open, title, description, onclose, children, footer }: Props = $props();

	let panel = $state<HTMLDivElement | null>(null);

	$effect(() => {
		if (open && panel) {
			const previousFocus = document.activeElement;
			panel.focus();
			return () => {
				if (previousFocus instanceof HTMLElement && previousFocus.isConnected)
					previousFocus.focus();
			};
		}
	});

	function handleKeydown(event: KeyboardEvent) {
		if (event.key === 'Escape' && open) {
			event.preventDefault();
			onclose();
		}
		if (event.key === 'Tab' && open && panel) {
			const controls = [
				...panel.querySelectorAll<HTMLElement>(
					'a[href], button:not([disabled]), input:not([disabled]), select:not([disabled]), textarea:not([disabled]), [tabindex="0"]'
				)
			].filter((control) => control.getClientRects().length > 0);
			const first = controls[0];
			const last = controls.at(-1);
			if (!first) {
				event.preventDefault();
				panel.focus();
			} else if (
				event.shiftKey &&
				(document.activeElement === first || document.activeElement === panel)
			) {
				event.preventDefault();
				last?.focus();
			} else if (
				!event.shiftKey &&
				(document.activeElement === last || document.activeElement === panel)
			) {
				event.preventDefault();
				first.focus();
			}
		}
	}
</script>

<svelte:window onkeydown={handleKeydown} />

{#if open}
	<div class="fixed inset-0 z-50 flex items-center justify-center p-4">
		<button
			type="button"
			class="absolute inset-0 cursor-default bg-[var(--rs-overlay)]"
			aria-label="Close dialog"
			onclick={onclose}
		></button>
		<div
			bind:this={panel}
			role="dialog"
			aria-modal="true"
			aria-labelledby={`${id}-title`}
			aria-describedby={description ? `${id}-description` : undefined}
			tabindex="-1"
			class="rs-panel-elevated relative z-10 max-h-[90vh] w-full max-w-lg overflow-y-auto p-6 shadow-[var(--rs-shadow-lg)] outline-none"
		>
			<div class="flex items-start justify-between gap-4">
				<div>
					<h2 id={`${id}-title`} class="text-lg font-semibold text-foreground">{title}</h2>
					{#if description}
						<p id={`${id}-description`} class="mt-1 text-sm text-muted-foreground">
							{description}
						</p>
					{/if}
				</div>
				<button
					type="button"
					class="rs-control px-2 py-1 text-sm text-muted-foreground hover:text-foreground"
					aria-label="Close"
					onclick={onclose}
				>
					✕
				</button>
			</div>
			<div class="mt-5">{@render children()}</div>
			{#if footer}
				<div class="mt-6 flex flex-wrap justify-end gap-2">{@render footer()}</div>
			{/if}
		</div>
	</div>
{/if}
