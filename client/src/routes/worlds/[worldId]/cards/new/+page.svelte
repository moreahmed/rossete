<script lang="ts">
	import { afterNavigate, goto } from '$app/navigation';
	import { resolve } from '$app/paths';
	import { page } from '$app/state';
	import { onMount } from 'svelte';
	import type { PageProps } from './$types';
	import {
		CardApiError,
		applyCardTemplate,
		applySystemCardTemplate,
		createCard,
		createCardTemplate,
		generateUuid,
		listCardTemplates,
		listCardTypes,
		listSystemCardTemplates,
		type CardTemplate,
		type CreateCardRequest,
		type CardType,
		type SystemCardTemplate
	} from '#lib/api/cards.ts';
	import { getWorld, type World } from '#lib/api/worlds.ts';
	import {
		cardCreateDraftKey,
		readCardDraft,
		removeCardDraft,
		writeCardDraft
	} from '#lib/cards/drafts.ts';
	import {
		cardErrorText,
		isCardConflict,
		isCardOfflineError,
		operationErrorMessage,
		toCardPageError,
		type PageErrorState
	} from '#lib/cards/errors.ts';
	import {
		buildDuplicateSystemCardTemplateRequest,
		cardTemplateSelectionKey,
		cloneContentBlocks,
		templatePropertyValueToForm,
		type CardTemplateSelection
	} from '#lib/cards/templates.ts';
	import {
		buildCreateCardInput,
		emptyCardForm,
		isCardFormPristine,
		mapCardFieldErrors,
		normalizeCardForm,
		validateCardForm,
		type CardFormValues
	} from '#lib/cards/form.ts';
	import { readCardResource } from '#lib/cards/read-cache.ts';
	import { formatCardTimestamp } from '#lib/cards/util.ts';
	import CardFormFields from '#lib/components/cards/CardFormFields.svelte';
	import CardTemplateChooser from '#lib/components/cards/CardTemplateChooser.svelte';

	let { data }: PageProps = $props();
	let accountId = $derived(data.session.account?.id);
	let worldId = $derived(page.params.worldId ?? '');
	let world = $state<World | null>(null);
	let cardTypes = $state<CardType[]>([]);
	let loading = $state(true);
	let loadError = $state<PageErrorState | null>(null);
	let loadedKey: string | null = null;
	let requestSeq = 0;

	let templates = $state<CardTemplate[]>([]);
	let templatesLoading = $state(false);
	let templateLoadError = $state<string | null>(null);
	let cachedTemplates = $state(false);
	let cachedSystemTemplates = $state(false);
	let systemTemplates = $state<SystemCardTemplate[]>([]);
	let systemTemplatesLoading = $state(false);
	let systemTemplateLoadError = $state<string | null>(null);
	let selectedTemplateId = $state('');
	let appliedTemplateId = $state('');
	let appliedTemplateName = $state('');
	let applyingTemplateId = $state<string | null>(null);
	let applyError = $state<string | null>(null);
	let applyErrorRetryable = $state(false);
	let lastAttemptedSelection = $state<CardTemplateSelection | null>(null);
	let applyNotice = $state<string | null>(null);
	let duplicatingSystemTemplateId = $state<string | null>(null);
	let duplicateError = $state<string | null>(null);

	let form = $state<CardFormValues>(emptyCardForm());
	let errors = $state<Record<string, string>>({});
	let generalError = $state<string | null>(null);
	let conflictMessage = $state<string | null>(null);
	let saving = $state(false);
	let canCreate = $state<boolean | null>(null);
	let canManageTemplates = $state(false);
	let replayOnReconnect: CreateCardRequest | null = null;
	let busy = $derived(saving || Boolean(applyingTemplateId || duplicatingSystemTemplateId));
	let permissionDenied = $state(false);

	let draftReady = $state(false);
	let draftRestored = $state(false);
	let draftPending = $state(false);
	let draftUpdatedAt = $state<string | null>(null);
	let idempotencyKey = $state(generateUuid());
	let draftCopied = $state(false);
	let draftCopyError = $state<string | null>(null);

	let selectedType = $derived(cardTypes.find((type) => type.id === form.typeId) ?? null);

	function formSnapshot(): CardFormValues {
		return JSON.parse(JSON.stringify(form)) as CardFormValues;
	}

	async function persistDraft(pending = draftPending) {
		if (!worldId || !draftReady) return;
		const now = new Date().toISOString();
		await writeCardDraft({
			key: cardCreateDraftKey(worldId),
			updatedAt: now,
			data: formSnapshot(),
			pending,
			idempotencyKey,
			templateId: appliedTemplateId || null
		});
	}

	function syncDraft() {
		if (!draftReady || !worldId) return;
		const serialized = JSON.stringify(form);
		void idempotencyKey;
		void selectedTemplateId;
		if (isCardFormPristine(form)) {
			void removeCardDraft(cardCreateDraftKey(worldId));
			return;
		}
		const data = JSON.parse(serialized) as CardFormValues;
		void writeCardDraft({
			key: cardCreateDraftKey(worldId),
			updatedAt: new Date().toISOString(),
			data,
			pending: draftPending,
			idempotencyKey,
			templateId: appliedTemplateId || null
		});
	}

	$effect(syncDraft);

	function clearTemplateSelectionState() {
		selectedTemplateId = '';
		appliedTemplateId = '';
		appliedTemplateName = '';
		applyingTemplateId = null;
		applyError = null;
		applyErrorRetryable = false;
		lastAttemptedSelection = null;
		applyNotice = null;
		duplicateError = null;
	}

	function resolveAppliedTemplateName() {
		if (!appliedTemplateId || appliedTemplateName) return;
		if (appliedTemplateId.startsWith('system:')) {
			const id = appliedTemplateId.slice('system:'.length);
			const match = systemTemplates.find((template) => template.id === id);
			if (match) appliedTemplateName = match.name;
			return;
		}
		const match = templates.find((template) => template.id === appliedTemplateId);
		if (match) appliedTemplateName = match.name;
	}

	async function loadTemplates(id: string, seq = requestSeq) {
		templatesLoading = true;
		templateLoadError = null;
		try {
			const { value, cached } = await readCardResource(accountId, id, ['templates'], () =>
				listCardTemplates(id)
			);
			if (seq !== requestSeq) return;
			cachedTemplates = cached;
			templates = value.items;
			templateLoadError = null;
			resolveAppliedTemplateName();
		} catch (error) {
			if (seq !== requestSeq) return;
			templates = [];
			templateLoadError = `Unable to load Card templates. ${cardErrorText(error)}`;
		} finally {
			if (seq === requestSeq) templatesLoading = false;
		}
	}

	async function loadSystemTemplates(id: string, seq = requestSeq) {
		if (!id) return;
		systemTemplatesLoading = true;
		systemTemplateLoadError = null;
		try {
			const { value, cached } = await readCardResource(
				accountId,
				id,
				['system-templates'],
				listSystemCardTemplates
			);
			if (seq !== requestSeq) return;
			cachedSystemTemplates = cached;
			systemTemplates = value.items;
			systemTemplateLoadError = null;
			resolveAppliedTemplateName();
		} catch (error) {
			if (seq !== requestSeq) return;
			systemTemplates = [];
			systemTemplateLoadError = `Unable to load system Card templates. ${cardErrorText(error)}`;
		} finally {
			if (seq === requestSeq) systemTemplatesLoading = false;
		}
	}

	async function applyTemplate(selection: CardTemplateSelection) {
		if (!worldId || applyingTemplateId || saving) return;
		const seq = requestSeq;
		const id = worldId;
		const selectionKey = cardTemplateSelectionKey(selection);
		const template = selection.template;
		const sourceLabel = selection.source === 'system' ? 'System' : 'World';
		applyError = null;
		applyErrorRetryable = false;
		applyNotice = null;
		lastAttemptedSelection = selection;
		selectedTemplateId = selectionKey;
		applyingTemplateId = selectionKey;
		try {
			const result =
				selection.source === 'system'
					? await applySystemCardTemplate(template.id, { worldId: id })
					: await applyCardTemplate(id, template.id);
			if (seq !== requestSeq) return;
			const apply = result.apply;
			let targetType = cardTypes.find((type) => type.id === apply.typeId);
			if (
				apply.typeId &&
				(!targetType ||
					(apply.subtypeId &&
						!targetType.subtypes.some((subtype) => subtype.id === apply.subtypeId)))
			) {
				const refreshed = await listCardTypes(id);
				if (seq !== requestSeq) return;
				cardTypes = refreshed.items;
				targetType = cardTypes.find((type) => type.id === apply.typeId);
				if (
					!targetType ||
					(apply.subtypeId &&
						!targetType.subtypes.some((subtype) => subtype.id === apply.subtypeId))
				) {
					throw new CardApiError(
						409,
						'system_template_unresolved',
						'The template’s Card type or subtype is unavailable.'
					);
				}
			}
			const nextProperties: Record<string, string> = {};
			if (apply.typeId) {
				for (const definition of targetType?.propertyDefinitions ?? []) {
					nextProperties[definition.key] = '';
				}
				for (const [key, value] of Object.entries(apply.properties ?? {})) {
					nextProperties[key] = templatePropertyValueToForm(value);
				}
			}
			form = {
				...form,
				typeId: apply.typeId ?? '',
				subtypeId: apply.subtypeId ?? '',
				properties: nextProperties,
				contentBlocks: cloneContentBlocks(apply.contentBlocks ?? [])
			};
			errors = {};
			appliedTemplateId = selectionKey;
			selectedTemplateId = selectionKey;
			appliedTemplateName = template.name;
			applyNotice = `Template "${template.name}" applied to this Card draft. ${sourceLabel} template. Review and edit the values before creating the Card.`;
			await persistDraft(draftPending);
		} catch (error) {
			if (seq !== requestSeq) return;
			selectedTemplateId = appliedTemplateId;
			applyError = `Template could not be applied. ${cardErrorText(error)} Your Card draft is unchanged.`;
			if (error instanceof CardApiError && error.code === 'system_template_unresolved') {
				applyError += ' Choose another template or continue with the current draft.';
			}
			applyErrorRetryable =
				isCardOfflineError(error) || (error instanceof CardApiError && error.status >= 500);
		} finally {
			if (seq === requestSeq) applyingTemplateId = null;
		}
	}

	function handleTemplateSelect(selection: CardTemplateSelection | null) {
		if (!selection) {
			selectedTemplateId = '';
			appliedTemplateId = '';
			appliedTemplateName = '';
			applyError = null;
			applyErrorRetryable = false;
			applyNotice = null;
			lastAttemptedSelection = null;
			return;
		}
		void applyTemplate(selection);
	}

	function retryApplyTemplate() {
		if (lastAttemptedSelection) void applyTemplate(lastAttemptedSelection);
	}

	async function duplicateSystemTemplate(template: SystemCardTemplate) {
		if (!worldId || busy || !canManageTemplates) return;
		const id = worldId;
		const seq = requestSeq;
		duplicatingSystemTemplateId = template.id;
		duplicateError = null;
		try {
			const result = await createCardTemplate(
				id,
				buildDuplicateSystemCardTemplateRequest(template, template.name)
			);
			if (seq !== requestSeq) return;
			await persistDraft();
			if (seq !== requestSeq) return;
			await goto(
				resolve(
					`/worlds/[worldId]/cards/types?editTemplate=${encodeURIComponent(result.template.id)}`,
					{
						worldId: id
					}
				)
			);
		} catch (error) {
			if (seq !== requestSeq) return;
			duplicateError = `System template "${template.name}" could not be duplicated to this World. ${cardErrorText(error)} Your Card draft is unchanged.`;
		} finally {
			if (seq === requestSeq) duplicatingSystemTemplateId = null;
		}
	}

	function handleDuplicateSystemTemplate(template: SystemCardTemplate) {
		void duplicateSystemTemplate(template);
	}

	function retryLoadTemplates() {
		if (!worldId) return;
		void loadTemplates(worldId);
	}

	function retryLoadSystemTemplates() {
		if (!worldId) return;
		void loadSystemTemplates(worldId);
	}

	function resetMessages() {
		generalError = null;
		conflictMessage = null;
		draftCopied = false;
		draftCopyError = null;
		duplicateError = null;
	}

	async function loadPage(id: string) {
		const seq = ++requestSeq;
		loading = true;
		saving = false;
		loadError = null;
		draftReady = false;
		draftRestored = false;
		draftPending = false;
		draftUpdatedAt = null;
		permissionDenied = false;
		canCreate = null;
		canManageTemplates = false;
		cachedTemplates = false;
		cachedSystemTemplates = false;
		replayOnReconnect = null;
		world = null;
		cardTypes = [];
		templates = [];
		templatesLoading = true;
		templateLoadError = null;
		systemTemplates = [];
		systemTemplatesLoading = true;
		systemTemplateLoadError = null;
		duplicatingSystemTemplateId = null;
		clearTemplateSelectionState();
		form = emptyCardForm();
		errors = {};
		resetMessages();
		idempotencyKey = generateUuid();
		void loadTemplates(id, seq);
		void loadSystemTemplates(id, seq);
		try {
			const [worldResult, typesResult] = await Promise.all([getWorld(id), listCardTypes(id)]);
			if (seq !== requestSeq) return;
			world = worldResult.world;
			cardTypes = typesResult.items;
			canCreate = typesResult.capabilities.canCreate;
			canManageTemplates =
				typesResult.capabilities.canManageTypes ??
				(data.session.isSuperAdmin || accountId === world.ownerAccountId);

			const saved = await readCardDraft<CardFormValues>(cardCreateDraftKey(id));
			if (seq !== requestSeq) return;
			if (saved && saved.data) {
				const restored = normalizeCardForm(saved.data);
				if (!isCardFormPristine(restored)) {
					form = restored;
					draftRestored = true;
					draftPending = Boolean(saved.pending);
					draftUpdatedAt = saved.updatedAt ?? null;
					if (saved.idempotencyKey) idempotencyKey = saved.idempotencyKey;
					if (saved.templateId) {
						selectedTemplateId = saved.templateId;
						appliedTemplateId = saved.templateId;
						resolveAppliedTemplateName();
					}
					if (draftPending) {
						generalError =
							'Draft pending — not saved to the server. Retry create sends the same idempotency key so a duplicate Card is not created.';
					}
				}
			}
			draftReady = true;
		} catch (error) {
			if (seq !== requestSeq) return;
			loadError = toCardPageError(error, 'Unable to load Card creation', 'World not found');
		} finally {
			if (seq === requestSeq) loading = false;
		}
	}

	function syncPage() {
		const id = page.params.worldId;
		if (!id || id === loadedKey) return;
		loadedKey = id;
		void loadPage(id);
	}

	onMount(() => {
		syncPage();
	});

	afterNavigate(() => {
		syncPage();
	});

	async function discardDraft() {
		if (busy) return;
		replayOnReconnect = null;
		draftReady = false;
		form = emptyCardForm();
		errors = {};
		resetMessages();
		clearTemplateSelectionState();
		draftRestored = false;
		draftPending = false;
		draftUpdatedAt = null;
		idempotencyKey = generateUuid();
		await removeCardDraft(cardCreateDraftKey(worldId));
		draftReady = true;
	}

	async function copyDraft() {
		draftCopied = false;
		draftCopyError = null;
		const draft = {
			worldId,
			...formSnapshot()
		};
		try {
			if (!navigator.clipboard?.writeText) throw new Error('Clipboard unavailable');
			await navigator.clipboard.writeText(JSON.stringify(draft, null, 2));
			draftCopied = true;
		} catch {
			draftCopyError = 'Unable to copy automatically. Select the values in the form to copy them.';
		}
	}

	async function submitCreate(event?: SubmitEvent) {
		event?.preventDefault();
		if (busy || permissionDenied || canCreate === false || !worldId) return;
		const id = worldId;
		const seq = requestSeq;
		replayOnReconnect = null;

		generalError = null;
		conflictMessage = null;
		draftCopied = false;
		draftCopyError = null;

		const activeType = selectedType;
		const clientErrors = validateCardForm(form, activeType, 'create');
		errors = clientErrors;
		if (Object.keys(clientErrors).length > 0) {
			await persistDraft(draftPending);
			return;
		}
		const payload = buildCreateCardInput(form, activeType);
		const key = idempotencyKey;
		saving = true;
		try {
			await persistDraft(true);
			const result = await createCard(id, payload, key);
			if (seq === requestSeq) draftReady = false;
			await removeCardDraft(cardCreateDraftKey(id));
			if (seq !== requestSeq) return;
			await goto(
				resolve('/worlds/[worldId]/cards/[cardId]?notice=created', {
					worldId,
					cardId: result.card.id
				})
			);
		} catch (error) {
			if (seq !== requestSeq) return;
			if (error instanceof CardApiError) {
				const { mapped, unmapped } = mapCardFieldErrors(
					error.fieldErrors,
					activeType?.propertyDefinitions ?? [],
					form,
					'create'
				);
				errors = mapped;
				if (isCardConflict(error)) {
					conflictMessage = cardErrorText(error);
					if (unmapped.length > 0) generalError = unmapped.join(' ');
				} else if (isCardOfflineError(error)) {
					draftPending = true;
					if (error.status === 0 && !navigator.onLine) replayOnReconnect = payload;
					generalError = `${operationErrorMessage(error, unmapped)} Your draft is pending and has not been saved to the server. Retry create sends the same idempotency key so a duplicate Card is not created.`;
				} else if (
					Object.keys(mapped).length === 0 ||
					unmapped.length > 0 ||
					error.status === 401 ||
					error.status === 403
				) {
					generalError = operationErrorMessage(error, unmapped);
				} else {
					generalError = unmapped.length > 0 ? unmapped.join(' ') : null;
				}
				if (error.status === 401 || error.status === 403) permissionDenied = true;
				await persistDraft(draftPending);
			} else {
				generalError = 'An unexpected error occurred. Try again.';
				await persistDraft(draftPending);
			}
		} finally {
			if (seq === requestSeq) saving = false;
		}
	}

	function reconnect() {
		if (cachedTemplates) retryLoadTemplates();
		if (cachedSystemTemplates) retryLoadSystemTemplates();
		const payload = replayOnReconnect;
		replayOnReconnect = null;
		if (
			payload &&
			JSON.stringify(payload) === JSON.stringify(buildCreateCardInput(form, selectedType))
		) {
			void submitCreate();
		}
	}
</script>

<svelte:window ononline={reconnect} />

<svelte:head>
	<title>Create Card · {world?.name ?? 'World'} · Rossete</title>
</svelte:head>

<div class="space-y-6">
	<nav aria-label="Breadcrumb" class="text-xs text-muted-foreground">
		<a href={resolve('/worlds')} class="hover:text-foreground">Worlds</a>
		<span aria-hidden="true"> / </span>
		<a href={resolve('/worlds/[worldId]', { worldId })} class="hover:text-foreground">
			{world?.name ?? 'World'}
		</a>
		<span aria-hidden="true"> / </span>
		<a href={resolve('/worlds/[worldId]/cards', { worldId })} class="hover:text-foreground">
			Cards
		</a>
		<span aria-hidden="true"> / </span>
		<span aria-current="page">New Card</span>
	</nav>

	<header class="flex flex-wrap items-start justify-between gap-4">
		<div class="max-w-3xl">
			<p class="text-xs font-semibold tracking-[0.18em] text-primary uppercase">Cards</p>
			<h1 class="mt-2 text-3xl font-semibold tracking-tight text-foreground">Create Card</h1>
			<p class="mt-2 text-sm leading-6 text-muted-foreground">
				Create a canonical, typed or untyped Card in {world?.name ?? 'this World'}. Fields are
				validated against the selected Card type's property definitions (when a type is selected)
				and the registered content block schemas.
			</p>
		</div>
		<a
			href={resolve('/worlds/[worldId]/cards', { worldId })}
			class="inline-flex min-h-9 items-center justify-center rounded-md border border-border bg-surface-2 px-3.5 py-2 text-sm font-medium text-foreground hover:bg-surface-hover"
		>
			Back to Cards
		</a>
	</header>

	{#if loading && !world && !loadError}
		<div class="rs-panel space-y-4 p-6" aria-busy="true" aria-live="polite">
			<div class="h-5 w-1/3 animate-pulse rounded bg-surface-3"></div>
			<div class="h-4 w-2/3 animate-pulse rounded bg-surface-2"></div>
			<div class="h-24 w-full animate-pulse rounded bg-surface-2"></div>
			<span class="sr-only">Loading Card creation…</span>
		</div>
	{:else if loadError}
		<div
			role="alert"
			class="rs-panel flex flex-wrap items-center justify-between gap-4 border-danger/50 p-5"
		>
			<div>
				<h2 class="text-lg font-semibold text-danger">{loadError.title}</h2>
				<p class="mt-1 text-sm leading-6 text-muted-foreground">{loadError.message}</p>
			</div>
			<div class="flex flex-wrap items-center gap-2">
				{#if loadError.status !== 404 && loadError.status !== 403 && loadError.status !== 401}
					<button
						type="button"
						class="inline-flex min-h-9 items-center justify-center rounded-md border border-border bg-surface-2 px-3.5 py-2 text-sm font-medium text-foreground hover:bg-surface-hover disabled:opacity-60"
						disabled={loading}
						onclick={() => void loadPage(worldId)}
					>
						Retry
					</button>
				{/if}
				<a
					href={resolve('/worlds/[worldId]/cards', { worldId })}
					class="inline-flex min-h-9 items-center justify-center rounded-md bg-secondary px-3.5 py-2 text-sm font-medium text-secondary-foreground hover:bg-surface-hover"
				>
					Back to Cards
				</a>
			</div>
		</div>
	{:else if canCreate === false}
		<div
			role="alert"
			class="rs-panel flex flex-wrap items-center justify-between gap-4 border-danger/50 p-5"
		>
			<div>
				<h2 class="text-lg font-semibold text-danger">Permission denied</h2>
				<p class="mt-1 text-sm leading-6 text-muted-foreground">
					You do not have permission to create Cards in this World. Ask a World owner or
					administrator if you need access.
				</p>
			</div>
			<a
				href={resolve('/worlds/[worldId]/cards', { worldId })}
				class="inline-flex min-h-9 items-center justify-center rounded-md bg-secondary px-3.5 py-2 text-sm font-medium text-secondary-foreground hover:bg-surface-hover"
			>
				Back to Cards
			</a>
		</div>
	{:else}
		<form class="space-y-5" onsubmit={submitCreate} novalidate>
			{#if draftRestored}
				<div
					role="status"
					class="flex flex-wrap items-center justify-between gap-3 rounded-lg border border-info/40 bg-info/10 px-4 py-3 text-sm text-info"
				>
					<span>
						Draft restored from this browser{draftUpdatedAt
							? ` (saved ${formatCardTimestamp(draftUpdatedAt)})`
							: ''}.
					</span>
					<button
						type="button"
						class="rounded-md border border-info/40 px-2.5 py-1 text-xs font-medium hover:bg-info/10 disabled:opacity-60"
						disabled={busy}
						onclick={() => void discardDraft()}
					>
						Discard draft
					</button>
				</div>
			{/if}

			{#if draftPending}
				<div
					role="status"
					class="rounded-lg border border-warning/40 bg-warning/10 px-4 py-3 text-sm text-warning"
				>
					Pending — this Card has not been saved to the server. Retry create sends the same
					idempotency key so a duplicate Card is not created.
				</div>
			{/if}

			{#if conflictMessage}
				<div
					role="alert"
					class="rounded-lg border border-danger/50 bg-danger/10 px-4 py-3 text-sm text-danger"
				>
					<p class="font-medium">{conflictMessage}</p>
					<p class="mt-1">Your Card draft is still in the form.</p>
					<div class="mt-3 flex flex-wrap items-center gap-2">
						<button
							type="button"
							class="rounded-md border border-danger/50 px-2.5 py-1 text-xs font-medium hover:bg-danger/10"
							onclick={() => void copyDraft()}
						>
							Copy Card draft
						</button>
						<button
							type="button"
							class="rounded-md border border-danger/50 px-2.5 py-1 text-xs font-medium hover:bg-danger/10"
							onclick={() => (conflictMessage = null)}
						>
							Keep my draft
						</button>
					</div>
				</div>
			{/if}

			{#if draftCopied}
				<p role="status" class="text-xs text-success">Card draft copied to the clipboard.</p>
			{/if}
			{#if draftCopyError}
				<p role="alert" class="text-xs text-danger">{draftCopyError}</p>
			{/if}

			{#if generalError}
				<div
					role="alert"
					class="rounded-lg border border-danger/50 bg-danger/10 px-4 py-3 text-sm text-danger"
				>
					<p>{generalError}</p>
					{#if permissionDenied}
						<a
							href={resolve('/worlds/[worldId]/cards', { worldId })}
							class="mt-2 inline-flex rounded-md border border-danger/50 px-2.5 py-1 text-xs font-medium hover:bg-danger/10"
						>
							Back to Cards
						</a>
					{/if}
				</div>
			{/if}

			{#if applyNotice}
				<div
					role="status"
					class="rounded-lg border border-info/40 bg-info/10 px-4 py-3 text-sm text-info"
				>
					{applyNotice}
					{#if appliedTemplateName}
						<span class="block text-xs text-muted-foreground">
							Applied template: {appliedTemplateName}. Changing the Card type clears this selection;
							the subtype remains editable.
						</span>
					{/if}
				</div>
			{/if}

			{#if cachedTemplates || cachedSystemTemplates}
				<p role="status" class="text-sm text-warning">
					Connection unavailable. Showing previously loaded templates.
				</p>
			{/if}

			<CardTemplateChooser
				{cardTypes}
				{templates}
				{systemTemplates}
				selectedTypeId={form.typeId}
				{selectedTemplateId}
				loading={templatesLoading}
				systemLoading={systemTemplatesLoading}
				loadError={templateLoadError}
				systemLoadError={systemTemplateLoadError}
				applyingId={applyingTemplateId}
				{applyError}
				{applyErrorRetryable}
				duplicating={Boolean(duplicatingSystemTemplateId)}
				{duplicateError}
				disabled={saving || permissionDenied}
				onRetryLoad={retryLoadTemplates}
				onRetrySystemLoad={retryLoadSystemTemplates}
				onRetryApply={retryApplyTemplate}
				onSelect={handleTemplateSelect}
				onDuplicateSystemTemplate={canManageTemplates ? handleDuplicateSystemTemplate : undefined}
			/>

			<fieldset class="contents" disabled={busy || permissionDenied}>
				<CardFormFields
					bind:values={form}
					bind:errors
					{cardTypes}
					mode="create"
					disabled={busy || permissionDenied}
					{worldId}
					onTypeChange={clearTemplateSelectionState}
				/>
			</fieldset>

			<div class="flex flex-wrap items-center gap-2">
				{#if !permissionDenied}
					<button
						type="submit"
						class="inline-flex min-h-9 items-center justify-center rounded-md bg-primary px-3.5 py-2 text-sm font-medium text-primary-foreground hover:bg-primary-hover disabled:cursor-not-allowed disabled:opacity-60"
						disabled={busy}
					>
						{saving ? 'Creating Card…' : draftPending ? 'Retry create' : 'Create Card'}
					</button>
				{/if}
				<a
					href={resolve('/worlds/[worldId]/cards', { worldId })}
					class="inline-flex min-h-9 items-center justify-center rounded-md border border-border bg-surface-2 px-3.5 py-2 text-sm font-medium text-foreground hover:bg-surface-hover"
				>
					Cancel
				</a>
				{#if draftRestored && !permissionDenied}
					<button
						type="button"
						class="inline-flex min-h-9 items-center justify-center rounded-md px-3 py-2 text-sm font-medium text-muted-foreground hover:text-foreground disabled:opacity-60"
						disabled={saving}
						onclick={() => void discardDraft()}
					>
						Discard draft
					</button>
				{/if}
			</div>
		</form>
	{/if}
</div>
