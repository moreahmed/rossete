<script lang="ts">
	import { afterNavigate, goto } from '$app/navigation';
	import { resolve } from '$app/paths';
	import { page } from '$app/state';
	import type { PageProps } from './$types';
	import Modal from '#lib/components/Modal.svelte';
	import {
		WorldApiError,
		deleteWorld,
		etagForWorld,
		getWorld,
		updateWorld,
		type World
	} from '#lib/api/worlds.ts';
	import {
		buildWorldPatch,
		colorModeLabel,
		emptyWorldForm,
		formatWorldTimestamp,
		mapWorldFieldErrors,
		validateWorldForm,
		worldToForm,
		type WorldFormValues
	} from '#lib/worlds/form.ts';
	import { dispatchWorldsChanged } from '#lib/worlds/events.ts';

	let { data }: PageProps = $props();

	interface SettingsErrorState {
		title: string;
		message: string;
		status: number;
	}

	let world = $state<World | null>(null);
	let etag = $state<string | null>(null);
	let form = $state<WorldFormValues>(emptyWorldForm());
	let loading = $state(true);
	let loadError = $state<SettingsErrorState | null>(null);
	let requestSeq = 0;
	let loadedId: string | null = null;

	let saving = $state(false);
	let saveErrors = $state<Record<string, string>>({});
	let saveGeneralError = $state<string | null>(null);
	let saveSuccess = $state<string | null>(null);
	let conflictMessage = $state<string | null>(null);
	let conflictReloadError = $state<string | null>(null);
	let reloadingLatest = $state(false);
	let draftCopied = $state(false);
	let draftCopyError = $state<string | null>(null);

	let deleteOpen = $state(false);
	let deleteError = $state<string | null>(null);
	let deleteConflict = $state(false);
	let deleteSubmitting = $state(false);

	let worldId = $derived(page.params.worldId ?? '');
	let canDelete = $derived(
		Boolean(
			world && (data.session.isSuperAdmin || data.session.account?.id === world.ownerAccountId)
		)
	);
	let isDeleted = $derived(world?.status === 'deleted');

	function errorText(error: unknown): string {
		if (error instanceof WorldApiError) {
			if (error.status === 0) return error.message;
			if (error.retryAfterSeconds !== null) {
				return `${error.message} Try again in ${error.retryAfterSeconds} seconds.`;
			}
			return error.message;
		}
		return 'An unexpected error occurred. Try again.';
	}

	function toSettingsError(error: unknown): SettingsErrorState {
		if (error instanceof WorldApiError) {
			let title = 'Unable to load World settings';
			if (error.status === 0) title = 'Connection problem';
			else if (error.status === 401) title = 'Authentication required';
			else if (error.status === 403) title = 'Permission denied';
			else if (error.status === 404) title = 'World not found';
			else if (error.status === 503 || error.code === 'service_unavailable') {
				title = 'World service temporarily unavailable';
			}
			return { title, message: errorText(error), status: error.status };
		}
		return {
			title: 'Unable to load World settings',
			message: 'An unexpected error occurred. Try again.',
			status: 500
		};
	}

	async function loadWorld(id: string) {
		const seq = ++requestSeq;
		loading = true;
		loadError = null;
		try {
			const result = await getWorld(id);
			if (seq !== requestSeq) return;
			world = result.world;
			etag = result.etag;
			form = worldToForm(result.world);
			saveErrors = {};
			saveGeneralError = null;
			saveSuccess = null;
			conflictMessage = null;
			conflictReloadError = null;
			draftCopied = false;
			draftCopyError = null;
			deleteOpen = false;
			deleteError = null;
			deleteConflict = false;
		} catch (error) {
			if (seq !== requestSeq) return;
			const state = toSettingsError(error);
			loadError = state;
			if (state.status === 404 || state.status === 403 || state.status === 401) {
				world = null;
			}
		} finally {
			if (seq === requestSeq) loading = false;
		}
	}

	afterNavigate(() => {
		const id = page.params.worldId;
		if (!id || id === loadedId) return;
		loadedId = id;
		void loadWorld(id);
	});

	async function saveSettings(event: SubmitEvent) {
		event.preventDefault();
		if (!world || saving) return;

		saveSuccess = null;
		saveGeneralError = null;
		conflictMessage = null;
		conflictReloadError = null;
		draftCopied = false;
		draftCopyError = null;
		deleteError = null;

		const clientErrors = validateWorldForm(form);
		saveErrors = clientErrors;
		if (Object.keys(clientErrors).length > 0) return;

		const patch = buildWorldPatch(form, world);
		if (Object.keys(patch).length === 0) {
			saveGeneralError = 'Change at least one field before saving.';
			return;
		}

		saving = true;
		try {
			const result = await updateWorld(world.id, patch, etagForWorld(world, etag));
			world = result.world;
			etag = result.etag;
			form = worldToForm(result.world);
			saveErrors = {};
			saveGeneralError = null;
			conflictMessage = null;
			conflictReloadError = null;
			draftCopied = false;
			draftCopyError = null;
			saveSuccess = 'World settings saved. Updated metadata is now used across the World.';
			dispatchWorldsChanged();
		} catch (error) {
			if (error instanceof WorldApiError) {
				const { mapped, unmapped } = mapWorldFieldErrors(error.fieldErrors);
				saveErrors = mapped;
				const isConflict =
					error.status === 409 ||
					error.status === 412 ||
					error.status === 428 ||
					error.code === 'stale_version' ||
					error.code === 'version_conflict';
				if (isConflict) {
					conflictMessage = errorText(error);
					if (unmapped.length > 0) saveGeneralError = unmapped.join(' ');
				} else if (
					Object.keys(mapped).length === 0 ||
					unmapped.length > 0 ||
					error.status === 0 ||
					error.status === 401 ||
					error.status === 403 ||
					error.status === 503
				) {
					saveGeneralError = [errorText(error), ...unmapped].join(' ');
				}
			} else {
				saveGeneralError = 'An unexpected error occurred. Try again.';
			}
		} finally {
			saving = false;
		}
	}

	async function reloadLatest() {
		if (!world || reloadingLatest) return;
		reloadingLatest = true;
		conflictReloadError = null;
		try {
			const result = await getWorld(world.id);
			world = result.world;
			etag = result.etag;
			form = worldToForm(result.world);
			saveErrors = {};
			saveGeneralError = null;
			conflictMessage = null;
			conflictReloadError = null;
			saveSuccess = 'Latest World version loaded. Review your settings and save again.';
			draftCopied = false;
			draftCopyError = null;
			dispatchWorldsChanged();
		} catch (error) {
			conflictReloadError = errorText(error);
		} finally {
			reloadingLatest = false;
		}
	}

	function resetChanges() {
		if (!world || saving) return;
		form = worldToForm(world);
		saveErrors = {};
		saveGeneralError = null;
		conflictMessage = null;
		conflictReloadError = null;
		draftCopied = false;
		draftCopyError = null;
		saveSuccess = 'Unsaved changes discarded.';
	}

	async function copyDraft() {
		draftCopied = false;
		draftCopyError = null;
		const draft = {
			name: form.name,
			description: form.description,
			genre: form.genre,
			theme: {
				colorMode: form.colorMode,
				accentColor: form.accentColor
			}
		};
		try {
			if (!navigator.clipboard?.writeText) {
				throw new Error('Clipboard unavailable');
			}
			await navigator.clipboard.writeText(JSON.stringify(draft, null, 2));
			draftCopied = true;
		} catch {
			draftCopyError = 'Unable to copy automatically. Select the values in the form to copy them.';
		}
	}

	function openDelete() {
		deleteOpen = true;
		deleteError = null;
		deleteConflict = false;
	}

	function closeDelete() {
		if (deleteSubmitting) return;
		deleteOpen = false;
		deleteError = null;
		deleteConflict = false;
	}

	async function confirmDelete(event: SubmitEvent) {
		event.preventDefault();
		if (!world || deleteSubmitting) return;

		deleteSubmitting = true;
		deleteError = null;
		deleteConflict = false;
		try {
			await deleteWorld(world.id, etagForWorld(world, etag));
			deleteOpen = false;
			dispatchWorldsChanged();
			await goto(resolve('/worlds?view=deleted&notice=deleted'));
		} catch (error) {
			deleteError = errorText(error);
			if (
				error instanceof WorldApiError &&
				(error.status === 409 ||
					error.status === 412 ||
					error.status === 428 ||
					error.code === 'stale_version' ||
					error.code === 'version_conflict')
			) {
				deleteConflict = true;
			}
		} finally {
			deleteSubmitting = false;
		}
	}

	function reviewDeleteConflict() {
		conflictMessage = deleteError;
		deleteOpen = false;
		deleteError = null;
		deleteConflict = false;
	}
</script>

<svelte:head>
	<title>{world ? `${world.name} settings · Worlds` : 'World settings'} · Rossete</title>
</svelte:head>

<div class="space-y-6">
	<nav aria-label="Breadcrumb" class="text-xs text-muted-foreground">
		<a href={resolve('/worlds')} class="hover:text-foreground">Worlds</a>
		<span aria-hidden="true"> / </span>
		{#if world}
			<a href={resolve('/worlds/[worldId]', { worldId: world.id })} class="hover:text-foreground">
				{world.name}
			</a>
			<span aria-hidden="true"> / </span>
		{/if}
		<span aria-current="page">Settings</span>
	</nav>

	{#if loading && world}
		<div
			role="status"
			class="rounded-lg border border-border bg-surface-2 px-4 py-3 text-sm text-muted-foreground"
		>
			Loading World settings…
		</div>
	{/if}

	{#if loadError}
		<div
			role="alert"
			class="rs-panel flex flex-wrap items-center justify-between gap-4 border-danger/50 p-5"
		>
			<div>
				<h1 class="text-lg font-semibold text-danger">{loadError.title}</h1>
				<p class="mt-1 text-sm leading-6 text-muted-foreground">{loadError.message}</p>
				{#if loadError.status === 404 || loadError.status === 403}
					<p class="mt-1 text-sm leading-6 text-muted-foreground">
						The World may have been deleted or your access may have changed. Return to the World
						list to choose an available World.
					</p>
				{/if}
			</div>
			<div class="flex flex-wrap items-center gap-2">
				{#if loadError.status !== 404 && loadError.status !== 403 && loadError.status !== 401}
					<button
						type="button"
						class="inline-flex min-h-9 items-center justify-center rounded-md border border-border bg-surface-2 px-3.5 py-2 text-sm font-medium text-foreground hover:bg-surface-hover disabled:opacity-60"
						disabled={loading}
						onclick={() => void loadWorld(worldId)}
					>
						Retry
					</button>
				{/if}
				<a
					href={resolve('/worlds')}
					class="inline-flex min-h-9 items-center justify-center rounded-md bg-secondary px-3.5 py-2 text-sm font-medium text-secondary-foreground hover:bg-surface-hover"
				>
					Back to Worlds
				</a>
			</div>
		</div>
	{:else if loading && !world}
		<div class="rs-panel space-y-4 p-6" aria-busy="true" aria-live="polite">
			<div class="h-5 w-1/3 animate-pulse rounded bg-surface-3"></div>
			<div class="h-10 w-full animate-pulse rounded bg-surface-2"></div>
			<div class="h-24 w-full animate-pulse rounded bg-surface-2"></div>
			<span class="sr-only">Loading World settings…</span>
		</div>
	{:else if world}
		<header class="flex flex-wrap items-start justify-between gap-4">
			<div class="max-w-2xl">
				<p class="text-xs font-semibold tracking-[0.18em] text-primary uppercase">World</p>
				<h1 class="mt-2 text-3xl font-semibold tracking-tight text-foreground">World settings</h1>
				<p class="mt-2 text-sm leading-6 text-muted-foreground">
					Update metadata and supported theme settings for
					<span class="font-medium text-foreground">{world.name}</span>. Changes apply to the same
					World record and do not copy or alter documents and Cards.
				</p>
			</div>
			<div class="flex flex-wrap items-center gap-2">
				<a
					href={resolve('/worlds/[worldId]', { worldId: world.id })}
					class="inline-flex min-h-9 items-center justify-center rounded-md border border-border bg-surface-2 px-3.5 py-2 text-sm font-medium text-foreground hover:bg-surface-hover"
				>
					View World
				</a>
				<a
					href={resolve('/worlds')}
					class="inline-flex min-h-9 items-center justify-center rounded-md border border-border bg-surface-2 px-3.5 py-2 text-sm font-medium text-foreground hover:bg-surface-hover"
				>
					All Worlds
				</a>
			</div>
		</header>

		{#if isDeleted}
			<div
				role="status"
				class="flex flex-wrap items-center justify-between gap-3 rounded-lg border border-warning/40 bg-warning/10 px-4 py-3 text-sm text-warning"
			>
				<span>
					This World is deleted. Restore it from Deleted Worlds before changing its settings.
				</span>
				<a
					href={resolve('/worlds?view=deleted')}
					class="inline-flex min-h-8 items-center justify-center rounded-md border border-warning/40 px-3 py-1.5 text-xs font-medium hover:bg-warning/10"
				>
					Open Deleted Worlds
				</a>
			</div>
		{/if}

		{#if saveSuccess}
			<div
				role="status"
				class="rounded-lg border border-success/40 bg-success/10 px-4 py-3 text-sm text-success"
			>
				{saveSuccess}
			</div>
		{/if}

		{#if conflictMessage}
			<div
				role="alert"
				class="rounded-lg border border-warning/50 bg-warning/10 px-4 py-3 text-sm text-warning"
			>
				<p>{conflictMessage}</p>
				<p class="mt-1 text-warning/90">
					Your draft is still in the form. Reload the latest version only when you are ready to
					replace it, or copy your changes first.
				</p>
				{#if conflictReloadError}
					<p class="mt-2 text-danger">{conflictReloadError}</p>
				{/if}
				<div class="mt-3 flex flex-wrap items-center gap-2">
					<button
						type="button"
						class="inline-flex min-h-8 items-center justify-center rounded-md border border-warning/50 bg-surface-2 px-3 py-1.5 text-xs font-medium text-warning hover:bg-warning/10 disabled:opacity-60"
						disabled={reloadingLatest || saving}
						onclick={() => void reloadLatest()}
					>
						{reloadingLatest ? 'Reloading…' : 'Reload latest version'}
					</button>
					<button
						type="button"
						class="inline-flex min-h-8 items-center justify-center rounded-md border border-border px-3 py-1.5 text-xs font-medium text-foreground hover:bg-surface-hover"
						onclick={() => {
							conflictMessage = null;
							conflictReloadError = null;
						}}
					>
						Keep my draft
					</button>
					<button
						type="button"
						class="inline-flex min-h-8 items-center justify-center rounded-md border border-border px-3 py-1.5 text-xs font-medium text-foreground hover:bg-surface-hover"
						onclick={() => void copyDraft()}
					>
						Copy draft
					</button>
				</div>
				{#if draftCopied}
					<p class="mt-2 text-xs text-warning/90" role="status">Draft copied to the clipboard.</p>
				{/if}
				{#if draftCopyError}
					<p class="mt-2 text-xs text-danger">{draftCopyError}</p>
				{/if}
			</div>
		{/if}

		{#if saveGeneralError}
			<div
				role="alert"
				class="rounded-md border border-danger/50 bg-danger/10 px-3.5 py-3 text-sm text-danger"
			>
				{saveGeneralError}
			</div>
		{/if}

		<form class="rs-panel space-y-5 p-5" novalidate onsubmit={saveSettings}>
			<div class="flex flex-wrap items-center justify-between gap-2">
				<h2 class="text-base font-semibold text-foreground">Metadata and theme</h2>
				<p class="text-xs text-muted-foreground">
					Version {world.version} · Updated {formatWorldTimestamp(world.updatedAt)}
				</p>
			</div>

			<div>
				<label for="settings-world-name" class="block text-xs font-medium text-muted-foreground">
					World name
				</label>
				<input
					id="settings-world-name"
					type="text"
					class="rs-control mt-1 w-full px-3 py-2 text-sm"
					autocomplete="off"
					maxlength="120"
					required
					disabled={saving || reloadingLatest || isDeleted}
					bind:value={form.name}
					aria-invalid={Boolean(saveErrors.name)}
					aria-describedby={saveErrors.name ? 'settings-world-name-error' : undefined}
				/>
				{#if saveErrors.name}
					<p id="settings-world-name-error" class="mt-1 text-xs text-danger">
						{saveErrors.name}
					</p>
				{/if}
			</div>

			<div>
				<label
					for="settings-world-description"
					class="block text-xs font-medium text-muted-foreground"
				>
					Description <span class="font-normal">(optional)</span>
				</label>
				<textarea
					id="settings-world-description"
					class="rs-control mt-1 min-h-28 w-full px-3 py-2 text-sm"
					maxlength="2000"
					disabled={saving || reloadingLatest || isDeleted}
					bind:value={form.description}
					aria-invalid={Boolean(saveErrors.description)}
					aria-describedby={saveErrors.description
						? 'settings-world-description-error'
						: 'settings-world-description-hint'}></textarea>
				{#if saveErrors.description}
					<p id="settings-world-description-error" class="mt-1 text-xs text-danger">
						{saveErrors.description}
					</p>
				{:else}
					<p id="settings-world-description-hint" class="mt-1 text-xs text-muted-foreground">
						Clear the field to remove the description. Up to 2,000 characters.
					</p>
				{/if}
			</div>

			<div>
				<label for="settings-world-genre" class="block text-xs font-medium text-muted-foreground">
					Genre <span class="font-normal">(optional)</span>
				</label>
				<input
					id="settings-world-genre"
					type="text"
					class="rs-control mt-1 w-full px-3 py-2 text-sm"
					autocomplete="off"
					maxlength="100"
					disabled={saving || reloadingLatest || isDeleted}
					bind:value={form.genre}
					aria-invalid={Boolean(saveErrors.genre)}
					aria-describedby={saveErrors.genre ? 'settings-world-genre-error' : undefined}
				/>
				{#if saveErrors.genre}
					<p id="settings-world-genre-error" class="mt-1 text-xs text-danger">
						{saveErrors.genre}
					</p>
				{/if}
			</div>

			<fieldset class="space-y-3 rounded-md border border-border p-3">
				<legend class="px-1 text-xs font-medium text-muted-foreground">Theme</legend>
				{#if saveErrors.theme}
					<p class="text-xs text-danger">{saveErrors.theme}</p>
				{/if}
				<div class="grid gap-4 sm:grid-cols-2">
					<div>
						<label
							for="settings-world-color-mode"
							class="block text-xs font-medium text-muted-foreground"
						>
							Color mode
						</label>
						<select
							id="settings-world-color-mode"
							class="rs-control mt-1 w-full px-3 py-2 text-sm"
							disabled={saving || reloadingLatest || isDeleted}
							bind:value={form.colorMode}
							aria-invalid={Boolean(saveErrors.colorMode)}
							aria-describedby={saveErrors.colorMode
								? 'settings-world-color-mode-error'
								: 'settings-world-color-mode-hint'}
						>
							<option value="light">Light</option>
							<option value="dark">Dark</option>
							<option value="system">System</option>
						</select>
						{#if saveErrors.colorMode}
							<p id="settings-world-color-mode-error" class="mt-1 text-xs text-danger">
								{saveErrors.colorMode}
							</p>
						{:else}
							<p id="settings-world-color-mode-hint" class="mt-1 text-xs text-muted-foreground">
								Currently {colorModeLabel(world.theme?.colorMode)}.
							</p>
						{/if}
					</div>
					<div>
						<label
							for="settings-world-accent-color"
							class="block text-xs font-medium text-muted-foreground"
						>
							Accent color <span class="font-normal">(optional)</span>
						</label>
						<div class="mt-1 flex items-center gap-2">
							<input
								id="settings-world-accent-color"
								type="text"
								class="rs-control w-full px-3 py-2 font-mono text-sm"
								placeholder="#4A88A0"
								maxlength="7"
								autocomplete="off"
								disabled={saving || reloadingLatest || isDeleted}
								bind:value={form.accentColor}
								aria-invalid={Boolean(saveErrors.accentColor)}
								aria-describedby={saveErrors.accentColor
									? 'settings-world-accent-color-error'
									: 'settings-world-accent-color-hint'}
							/>
							<span
								class="h-8 w-8 shrink-0 rounded-md border border-border-strong bg-surface-2"
								style={/^#[0-9A-Fa-f]{6}$/.test(form.accentColor.trim())
									? `background-color: ${form.accentColor.trim()}`
									: undefined}
								aria-hidden="true"
							></span>
						</div>
						{#if saveErrors.accentColor}
							<p id="settings-world-accent-color-error" class="mt-1 text-xs text-danger">
								{saveErrors.accentColor}
							</p>
						{:else}
							<p id="settings-world-accent-color-hint" class="mt-1 text-xs text-muted-foreground">
								Optional six-digit hex color. Leave blank to keep the current accent.
							</p>
						{/if}
					</div>
				</div>
			</fieldset>

			<div class="flex flex-wrap items-center justify-between gap-3 border-t border-border pt-4">
				<p class="max-w-md text-xs leading-5 text-muted-foreground">
					Only World owners and World admins can save World-level settings. The server verifies your
					role on every request.
				</p>
				<div class="flex flex-wrap items-center gap-2">
					<button
						type="button"
						class="inline-flex min-h-9 items-center justify-center rounded-md border border-border bg-surface-2 px-3.5 py-2 text-sm font-medium text-foreground hover:bg-surface-hover disabled:opacity-60"
						disabled={saving || reloadingLatest || isDeleted}
						onclick={resetChanges}
					>
						Reset changes
					</button>
					<button
						type="submit"
						class="inline-flex min-h-9 items-center justify-center rounded-md bg-primary px-3.5 py-2 text-sm font-medium text-primary-foreground hover:bg-primary-hover disabled:cursor-not-allowed disabled:opacity-60"
						disabled={saving || reloadingLatest || isDeleted}
					>
						{saving ? 'Saving…' : 'Save changes'}
					</button>
				</div>
			</div>
		</form>

		{#if canDelete && !isDeleted}
			<section
				class="rs-panel flex flex-wrap items-center justify-between gap-4 border-danger/40 p-5"
				aria-labelledby="delete-world-heading"
			>
				<div class="max-w-2xl">
					<h2 id="delete-world-heading" class="text-base font-semibold text-danger">
						Delete World
					</h2>
					<p class="mt-1 text-sm leading-6 text-muted-foreground">
						Deletion is a reversible soft removal. The World is hidden from normal navigation, but
						its documents, Cards, authorship, and World references are retained. You can restore it
						later from Deleted Worlds.
					</p>
				</div>
				<button
					type="button"
					class="inline-flex min-h-9 items-center justify-center rounded-md border border-danger/60 bg-danger/15 px-3.5 py-2 text-sm font-medium text-danger hover:bg-danger/25"
					onclick={openDelete}
				>
					Delete World
				</button>
			</section>
		{:else if !canDelete && !isDeleted}
			<p class="text-xs leading-5 text-muted-foreground">
				Only the World owner can delete or restore this World. You can still view its details and
				update settings if your World role permits.
			</p>
		{/if}
	{/if}
</div>

<Modal
	id="delete-world-settings-dialog"
	open={deleteOpen}
	title="Delete World"
	description="This is a reversible soft deletion. The World is removed from normal navigation, but its content is retained."
	onclose={closeDelete}
>
	{#if world}
		<form class="space-y-4" novalidate onsubmit={confirmDelete}>
			<div class="rounded-md border border-border bg-surface-2 px-3 py-2 text-sm">
				<p class="font-medium text-foreground">{world.name}</p>
				{#if world.genre}
					<p class="text-xs text-muted-foreground">{world.genre}</p>
				{/if}
			</div>

			{#if deleteError}
				<div
					role="alert"
					class="rounded-md border border-danger/50 bg-danger/10 px-3 py-2 text-sm text-danger"
				>
					{deleteError}
				</div>
			{/if}

			<p class="text-sm leading-6 text-muted-foreground">
				Deleting removes this World from active lists and navigation. Its documents, Cards,
				authorship, and World references are kept intact. You can restore it later from Deleted
				Worlds.
			</p>

			<div class="flex flex-wrap justify-end gap-2 pt-2">
				{#if deleteConflict}
					<button
						type="button"
						class="inline-flex min-h-9 items-center justify-center rounded-md border border-warning/50 bg-surface-2 px-3.5 py-2 text-sm font-medium text-warning hover:bg-warning/10"
						onclick={reviewDeleteConflict}
					>
						Review conflict
					</button>
				{/if}
				<button
					type="button"
					class="inline-flex min-h-9 items-center justify-center rounded-md border border-border bg-surface-2 px-3.5 py-2 text-sm font-medium text-foreground hover:bg-surface-hover disabled:opacity-60"
					disabled={deleteSubmitting}
					onclick={closeDelete}
				>
					Cancel
				</button>
				<button
					type="submit"
					class="inline-flex min-h-9 items-center justify-center rounded-md border border-danger/60 bg-danger/15 px-3.5 py-2 text-sm font-medium text-danger hover:bg-danger/25 disabled:cursor-not-allowed disabled:opacity-60"
					disabled={deleteSubmitting}
				>
					{deleteSubmitting ? 'Deleting…' : 'Delete World'}
				</button>
			</div>
		</form>
	{/if}
</Modal>
