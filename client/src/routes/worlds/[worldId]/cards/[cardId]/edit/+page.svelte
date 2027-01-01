<script lang="ts">
	import { afterNavigate, beforeNavigate, goto } from '$app/navigation';
	import { resolve } from '$app/paths';
	import { page } from '$app/state';
	import { onMount } from 'svelte';
	import {
		CardApiError,
		etagForCard,
		getCard,
		getCardType,
		listCardTypes,
		type Card,
		type CardCapabilities,
		type CardType
	} from '#lib/api/cards.ts';
	import { getWorld as fetchWorld, type World } from '#lib/api/worlds.ts';
	import {
		cardEditDraftKey,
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
		buildUpdateCardPatch,
		cardToForm,
		emptyCardForm,
		mapCardFieldErrors,
		normalizeCardForm,
		validateCardForm,
		type CardFormValues
	} from '#lib/cards/form.ts';
	import { saveCardChanges } from '#lib/cards/save.ts';
	import { formatCardTimestamp, stableStringify } from '#lib/cards/util.ts';
	import CardFormFields from '#lib/components/cards/CardFormFields.svelte';
	import SyncStatusIndicator from '#lib/components/sync/SyncStatusIndicator.svelte';
	import {
		CARD_RESOURCE_TYPE,
		resourceKey as makeResourceKey,
		SyncStorageError,
		syncCoordinator,
		type AckEvent,
		type PendingOperationRow
	} from '#lib/sync/index.ts';

	let worldId = $derived(page.params.worldId ?? '');
	let cardId = $derived(page.params.cardId ?? '');
	let accountId = $derived(
		(
			page.data as {
				session?: { authenticated?: boolean; account?: { id?: string } | null };
			}
		).session?.account?.id ?? ''
	);
	let syncKey = $derived(
		accountId && worldId && cardId
			? makeResourceKey(accountId, worldId, CARD_RESOURCE_TYPE, cardId)
			: ''
	);

	let world = $state<World | null>(null);
	let card = $state<Card | null>(null);
	let etag = $state<string | null>(null);
	let cardTypes = $state<CardType[]>([]);
	let loading = $state(true);
	let loadError = $state<PageErrorState | null>(null);
	let loadedKey: string | null = null;
	let requestSeq = 0;

	let form = $state<CardFormValues>(emptyCardForm());
	let baselineJson = $state('');
	let errors = $state<Record<string, string>>({});
	let generalError = $state<string | null>(null);
	let conflictMessage = $state<string | null>(null);
	let saving = $state(false);
	let permissionDenied = $state(false);
	let capabilities = $state<CardCapabilities>({
		canCreate: null,
		canUpdate: null,
		canDelete: null,
		canManageTypes: null
	});

	let draftReady = $state(false);
	let draftRestored = $state(false);
	let draftPending = $state(false);
	let draftUpdatedAt = $state<string | null>(null);
	let localDraftSavedAt = $state<string | null>(null);
	let capturedEtag = $state('');
	let draftCopied = $state(false);
	let draftCopyError = $state<string | null>(null);
	let pageStatus = $state<string | null>(null);

	let selectedType = $derived(cardTypes.find((entry) => entry.id === form.typeId) ?? null);
	let canUpdate = $derived(
		Boolean(
			card && card.status === 'active' && !permissionDenied && (capabilities.canUpdate ?? true)
		)
	);
	let autosaveWrites = Promise.resolve();
	let lastQueuedDraft = '';
	let lastFailure = '';
	let lastSavedKey = '';
	let invalidDraft = $state(false);

	function formSnapshot(): CardFormValues {
		return JSON.parse(JSON.stringify(form)) as CardFormValues;
	}

	async function persistDraft(pending = draftPending) {
		if (!worldId || !cardId || !draftReady) return;
		const now = new Date().toISOString();
		try {
			await writeCardDraft(
				{
					key: cardEditDraftKey(worldId, cardId, accountId),
					updatedAt: now,
					data: formSnapshot(),
					pending,
					baseEtag: capturedEtag
				},
				true
			);
		} catch {
			throw new SyncStorageError(
				'Changes could not be saved on this device. Local storage may be full or unavailable. Copy your draft before closing this page.'
			);
		}
	}

	function syncDraft() {
		if (!draftReady || !worldId || !cardId) return;
		const serialized = JSON.stringify(form);
		void capturedEtag;
		const pendingValue = draftPending;
		if (serialized === baselineJson) {
			void removeCardDraft(cardEditDraftKey(worldId, cardId, accountId));
			return;
		}
		const data = JSON.parse(serialized) as CardFormValues;
		const now = new Date().toISOString();
		void writeCardDraft(
			{
				key: cardEditDraftKey(worldId, cardId, accountId),
				updatedAt: now,
				data,
				pending: pendingValue,
				baseEtag: capturedEtag
			},
			true
		)
			.then(() => {
				localDraftSavedAt = now;
			})
			.catch(() => {
				localDraftSavedAt = null;
				generalError =
					'Your draft could not be saved on this device. Copy your draft before closing this page.';
			});
	}

	$effect(syncDraft);

	// Capture the form immediately; only the network submission is debounced.
	$effect(() => {
		if (!draftReady || !canUpdate || saving || !card || !accountId || !syncKey) return;
		const data = formSnapshot();
		const serialized = JSON.stringify(data);
		const pending = syncCoordinator().getOperationsForResource(syncKey);
		if (serialized === baselineJson && pending.length === 0) {
			invalidDraft = false;
			lastQueuedDraft = '';
			return;
		}
		const clientErrors = validateCardForm(data, selectedType, 'edit', card);
		invalidDraft = Object.keys(clientErrors).length > 0;
		if (invalidDraft) {
			errors = clientErrors;
			return;
		}
		if (pending.at(-1)?.localPayload && JSON.stringify(pending.at(-1)?.localPayload) === serialized)
			return;
		const patch = buildUpdateCardPatch(data, card, selectedType);
		// A user can return a field to its loaded value while an earlier edit is
		// queued or sending. Include that field so the earlier edit is undone too.
		for (const operation of pending) {
			if (operation.operationType !== 'update') continue;
			for (const field of Object.keys(operation.payload as object)) {
				if (!(field in patch)) {
					(patch as Record<string, unknown>)[field] =
						(card as unknown as Record<string, unknown>)[field] ?? null;
				}
			}
		}
		if (Object.keys(patch).length === 0) return;
		const scope = { accountId, worldId, cardId, key: syncKey, baseVersion: capturedEtag };
		const fingerprint = `${scope.key}:${scope.baseVersion}:${serialized}`;
		if (fingerprint === lastQueuedDraft) return;
		lastQueuedDraft = fingerprint;
		autosaveWrites = autosaveWrites
			.then(async () => {
				if (scope.key !== syncKey || !draftReady || JSON.stringify(form) !== serialized) return;
				const coordinator = syncCoordinator();
				const pending = coordinator.getOperationsForResource(scope.key);
				// A conflict always needs an explicit recovery action.
				if (
					pending.some(
						(operation) => operation.status === 'blocked' || operation.status === 'conflict'
					)
				)
					return;
				await coordinator.queueLocalChange({
					accountId: scope.accountId,
					worldId: scope.worldId,
					resourceType: CARD_RESOURCE_TYPE,
					resourceId: scope.cardId,
					operationType: 'update',
					payload: patch,
					localPayload: data,
					baseVersion: capturedEtag
				});
			})
			.catch((error: unknown) => {
				if (scope.key !== syncKey) return;
				lastQueuedDraft = '';
				generalError =
					error instanceof Error
						? error.message
						: 'Your Card could not be saved on this device. Copy your draft before closing this page.';
			});
	});

	function handleAutosaveAck(event: AckEvent) {
		if (
			event.accountId !== accountId ||
			event.worldId !== worldId ||
			event.resourceId !== cardId ||
			event.resourceType !== CARD_RESOURCE_TYPE
		)
			return;
		const canonical = event.ack.canonicalPayload as Card | undefined;
		if (!canonical || !draftReady) return;
		card = canonical;
		etag = event.ack.serverVersion;
		capturedEtag = etagForCard(canonical, event.ack.serverVersion);
		// Use the submitted form as baseline so normalization never moves the caret.
		// Field acknowledgments must leave unsaved block edits dirty.
		baselineJson = JSON.stringify({
			...((event.localPayload as CardFormValues | undefined) ?? cardToForm(canonical)),
			contentBlocks: canonical.contentBlocks
		});
		lastSavedKey = syncKey;
		draftPending = false;
		lastFailure = '';
		generalError = null;
		conflictMessage = null;
		if (JSON.stringify(form) === baselineJson) {
			draftRestored = false;
			localDraftSavedAt = null;
			void removeCardDraft(cardEditDraftKey(worldId, cardId, accountId));
		}
	}

	async function flushAutosave() {
		const key = syncKey;
		await autosaveWrites;
		if (key) await syncCoordinator().flushResource(key);
	}

	function flushOnBlur(event: FocusEvent) {
		// A submit already flushes; starting both would retry a failed request twice.
		if (event.relatedTarget instanceof HTMLButtonElement && event.relatedTarget.type === 'submit')
			return;
		void flushAutosave();
	}

	beforeNavigate(() => {
		void flushAutosave();
	});

	function mergeCapabilities(current: CardCapabilities, next: CardCapabilities): CardCapabilities {
		return {
			canCreate: next.canCreate ?? current.canCreate,
			canUpdate: next.canUpdate ?? current.canUpdate,
			canDelete: next.canDelete ?? current.canDelete,
			canManageTypes: next.canManageTypes ?? current.canManageTypes
		};
	}

	async function ensureCardTypeDefinition(
		id: string,
		targetCard: Card,
		seq: number
	): Promise<void> {
		if (!targetCard.typeId) return;
		const listed = cardTypes.find((entry) => entry.id === targetCard.typeId);
		const missingSubtype =
			Boolean(targetCard.subtypeId) &&
			!listed?.subtypes.some((subtype) => subtype.id === targetCard.subtypeId);
		if (listed && !missingSubtype) return;
		try {
			const result = await getCardType(id, targetCard.typeId);
			if (seq !== requestSeq) return;
			cardTypes = [
				...cardTypes.filter((entry) => entry.id !== result.cardType.id),
				result.cardType
			];
			capabilities = mergeCapabilities(capabilities, result.capabilities);
		} catch {
			// The Card remains renderable with whatever definitions are available.
		}
	}

	function resetMessages() {
		generalError = null;
		conflictMessage = null;
		draftCopied = false;
		draftCopyError = null;
		pageStatus = null;
	}

	async function loadPage(id: string, targetCardId: string) {
		const seq = ++requestSeq;
		lastQueuedDraft = '';
		lastSavedKey = '';
		lastFailure = '';
		loading = true;
		loadError = null;
		draftReady = false;
		draftRestored = false;
		draftPending = false;
		draftUpdatedAt = null;
		localDraftSavedAt = null;
		permissionDenied = false;
		capabilities = {
			canCreate: null,
			canUpdate: null,
			canDelete: null,
			canManageTypes: null
		};
		world = null;
		card = null;
		etag = null;
		cardTypes = [];
		form = emptyCardForm();
		baselineJson = '';
		errors = {};
		resetMessages();
		capturedEtag = '';
		try {
			const [cardResult, typesResult, worldResult] = await Promise.all([
				getCard(id, targetCardId),
				listCardTypes(id),
				fetchWorld(id).catch(() => null)
			]);
			if (seq !== requestSeq) return;
			card = cardResult.card;
			etag = cardResult.etag;
			capabilities = mergeCapabilities(capabilities, cardResult.capabilities);
			cardTypes = typesResult.items;
			capabilities = mergeCapabilities(capabilities, typesResult.capabilities);
			world = worldResult ? worldResult.world : null;

			if (card.status === 'deleted') {
				loadError = {
					title: 'Card deleted',
					message:
						'This Card has been deleted and can no longer be edited. Existing references are kept as unavailable deleted references.',
					status: 404
				};
				card = null;
				return;
			}

			await ensureCardTypeDefinition(id, card, seq);
			if (seq !== requestSeq) return;
			const serverForm = cardToForm(card);
			const serverEtag = etagForCard(card, cardResult.etag);
			let saved = await readCardDraft<CardFormValues>(
				cardEditDraftKey(id, targetCardId, accountId)
			);
			if (!saved && accountId) {
				await syncCoordinator().prepareAccount(accountId);
				const key = makeResourceKey(accountId, id, CARD_RESOURCE_TYPE, targetCardId);
				const queued = syncCoordinator().getResourceState(key);
				if (queued && syncCoordinator().getOperationsForResource(key).length > 0) {
					saved = {
						key: cardEditDraftKey(id, targetCardId, accountId),
						data: normalizeCardForm(queued.localPayload),
						updatedAt: queued.updatedAt,
						baseEtag: queued.baseVersion,
						pending: true
					};
				}
			}
			if (seq !== requestSeq) return;
			let restored = false;
			if (saved && saved.data) {
				const normalized = normalizeCardForm(saved.data);
				if (stableStringify(normalized) !== stableStringify(serverForm)) {
					form = normalized;
					baselineJson = JSON.stringify(serverForm);
					capturedEtag = saved.baseEtag || serverEtag;
					draftRestored = true;
					draftPending = Boolean(saved.pending);
					draftUpdatedAt = saved.updatedAt ?? null;
					restored = true;
					if (draftPending) {
						generalError =
							'Draft pending — your changes have not been saved to the server. Saving retries with the captured base version so remote changes are not silently overwritten.';
					} else if (capturedEtag !== serverEtag) {
						generalError =
							'Draft restored from this browser against an older server version. Saving will check the captured version and report a conflict instead of overwriting newer changes.';
					}
				}
			}
			if (!restored) {
				form = serverForm;
				baselineJson = JSON.stringify(serverForm);
				capturedEtag = serverEtag;
			}
			draftReady = true;
		} catch (error) {
			if (seq !== requestSeq) return;
			loadError = toCardPageError(error, 'Unable to load Card editor', 'Card not found');
			card = null;
		} finally {
			if (seq === requestSeq) loading = false;
		}
	}

	function syncRoute() {
		const id = page.params.worldId;
		const targetCardId = page.params.cardId;
		if (!id || !targetCardId) return;
		const key = `${id}:${targetCardId}`;
		if (key === loadedKey) return;
		loadedKey = key;
		void loadPage(id, targetCardId);
	}

	onMount(() => {
		syncRoute();
		const coordinator = syncCoordinator();
		const unsubscribeAck = coordinator.onAcknowledged(handleAutosaveAck);
		const unsubscribeStatus = coordinator.subscribe(() => {
			if (!draftReady || saving || !syncKey) return;
			const operation = coordinator.getOperationsForResource(syncKey)[0];
			if (!operation?.lastErrorCode) return;
			const fingerprint = `${operation.operationId}:${operation.attemptCount}:${operation.lastErrorCode}`;
			if (lastFailure === fingerprint) return;
			lastFailure = fingerprint;
			void handleCardSubmitError(pageErrorFromOperation(operation), selectedType).catch(() => {
				generalError =
					'Your draft could not be saved on this device. Copy your draft before closing this page.';
			});
		});
		return () => {
			unsubscribeAck();
			unsubscribeStatus();
		};
	});

	afterNavigate(() => {
		syncRoute();
	});

	async function discardDraft() {
		if (saving || !card) return;
		draftReady = false;
		await autosaveWrites;
		lastQueuedDraft = '';
		form = cardToForm(card);
		baselineJson = JSON.stringify(form);
		capturedEtag = etagForCard(card, etag);
		errors = {};
		resetMessages();
		draftRestored = false;
		draftPending = false;
		draftUpdatedAt = null;
		localDraftSavedAt = null;
		await removeCardDraft(cardEditDraftKey(worldId, cardId, accountId));
		if (syncKey) await syncCoordinator().discardLocalDraft(syncKey);
		draftReady = true;
		pageStatus = 'Local draft discarded. The form shows the last loaded server version.';
	}

	async function copyDraft() {
		draftCopied = false;
		draftCopyError = null;
		const draft = {
			worldId,
			cardId,
			baseEtag: capturedEtag,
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

	async function reloadLatest() {
		if (!worldId || !cardId || saving) return;
		draftReady = false;
		await autosaveWrites;
		lastQueuedDraft = '';
		loadError = null;
		try {
			const result = await getCard(worldId, cardId);
			card = result.card;
			etag = result.etag;
			await ensureCardTypeDefinition(worldId, result.card, requestSeq);
			capabilities = mergeCapabilities(capabilities, result.capabilities);
			const serverForm = cardToForm(result.card);
			form = serverForm;
			baselineJson = JSON.stringify(serverForm);
			capturedEtag = etagForCard(result.card, result.etag);
			errors = {};
			resetMessages();
			draftRestored = false;
			draftPending = false;
			draftUpdatedAt = null;
			localDraftSavedAt = null;
			await removeCardDraft(cardEditDraftKey(worldId, cardId, accountId));
			permissionDenied = false;
			if (syncKey) await syncCoordinator().discardLocalDraft(syncKey);
			pageStatus = 'Loaded the latest server version and discarded the local draft.';
		} catch (error) {
			generalError = cardErrorText(error);
		} finally {
			draftReady = true;
		}
	}

	function dismissConflict() {
		conflictMessage = null;
	}

	function pageErrorFromOperation(operation: PendingOperationRow): CardApiError {
		const code = operation.lastErrorCode ?? 'dependency_unavailable';
		let status = typeof operation.lastErrorStatus === 'number' ? operation.lastErrorStatus : 503;
		let apiCode = code;
		if (code === 'validation_failed') {
			if (!status || status === 503) status = 422;
			apiCode = 'validation_error';
		} else if (code === 'stale_version') {
			if (status !== 409) status = 412;
			apiCode = 'precondition_failed';
		} else if (code === 'idempotency_conflict') {
			status = 409;
			apiCode = 'idempotency_key_reused';
		} else if (code === 'resource_not_found') {
			status = 404;
			apiCode = 'not_found';
		} else if (code === 'resource_access_denied' || code === 'world_access_denied') {
			status = 403;
			apiCode = 'forbidden';
		} else if (code === 'unauthenticated') {
			status = 401;
			apiCode = 'unauthorized';
		} else if (code === 'rate_limited') {
			status = 429;
			apiCode = 'rate_limited';
		} else if (
			operation.lastRetryAfterSeconds === null ||
			operation.lastRetryAfterSeconds === undefined
		) {
			if (status >= 500) {
				status = 0;
				apiCode = 'network_error';
			}
		} else {
			status = 503;
			apiCode = 'service_unavailable';
		}
		const fieldErrors = Object.entries(operation.lastFieldErrors ?? {}).flatMap(
			([field, messages]) => messages.map((message) => ({ field, message }))
		);
		return new CardApiError(
			status,
			apiCode,
			operation.lastErrorMessage ?? 'The Card change could not be saved. Try again.',
			fieldErrors,
			operation.lastRetryAfterSeconds ?? null
		);
	}

	async function handleCardSubmitError(error: CardApiError, activeType: CardType | null) {
		const { mapped, unmapped } = mapCardFieldErrors(
			error.fieldErrors,
			activeType?.propertyDefinitions ?? [],
			form
		);
		errors = mapped;
		if (isCardConflict(error)) {
			conflictMessage = cardErrorText(error);
			if (unmapped.length > 0) generalError = unmapped.join(' ');
		} else if (isCardOfflineError(error)) {
			draftPending = true;
			generalError = `${operationErrorMessage(error, unmapped)} Your draft is pending and has not been saved to the server. Retry save uses the same captured base version.`;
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
	}

	async function submitUpdate(event: SubmitEvent) {
		event.preventDefault();
		if (saving || !draftReady || !card || !worldId || !cardId) return;
		if (permissionDenied) return;

		generalError = null;
		pageStatus = null;
		draftCopied = false;
		draftCopyError = null;

		const activeType = selectedType;
		const clientErrors = validateCardForm(form, activeType, 'edit', card);
		errors = clientErrors;
		if (Object.keys(clientErrors).length > 0) {
			await persistDraft(draftPending);
			return;
		}

		const patch = buildUpdateCardPatch(form, card, activeType);
		if (
			Object.keys(patch).length === 0 &&
			stableStringify(form.contentBlocks) === stableStringify(card.contentBlocks) &&
			(!syncKey || syncCoordinator().getOperationsForResource(syncKey).length === 0)
		) {
			if (lastSavedKey === syncKey) {
				await goto(resolve('/worlds/[worldId]/cards/[cardId]?notice=updated', { worldId, cardId }));
				return;
			}
			generalError = 'No changes to save. Edit a field before saving.';
			return;
		}

		saving = true;
		try {
			await autosaveWrites;
			await persistDraft(draftPending);
			if (!accountId || !syncKey) {
				throw new SyncStorageError('Sign in again to save this Card.');
			}
			const pending = syncCoordinator().getOperationsForResource(syncKey).at(-1);
			const snapshot = formSnapshot();
			// Autosave may have completed while waiting for local writes.
			const fieldPatch = buildUpdateCardPatch(snapshot, card, activeType);
			let operation = pending;
			if (
				!(
					pending &&
					(pending.status === 'queued' || pending.status === 'sending') &&
					JSON.stringify(pending.localPayload) === JSON.stringify(snapshot)
				) &&
				(Object.keys(fieldPatch).length > 0 || pending)
			) {
				({ operation } = await syncCoordinator().queueLocalChange({
					accountId,
					worldId,
					resourceType: CARD_RESOURCE_TYPE,
					resourceId: cardId,
					operationType: 'update',
					payload: fieldPatch,
					localPayload: snapshot,
					baseVersion: capturedEtag,
					autoFlush: true,
					retryConflict: true
				}));
			}
			await syncCoordinator().flushResource(syncKey, { force: true });
			const unresolved = operation ? syncCoordinator().getOperation(operation.operationId) : null;
			if (unresolved) {
				const oldest = syncCoordinator().getOperationsForResource(syncKey)[0];
				await handleCardSubmitError(
					pageErrorFromOperation(oldest?.lastErrorCode ? oldest : unresolved),
					activeType
				);
			} else {
				// Blocks chain the version confirmed by field sync through their own endpoints.
				await saveCardChanges({
					worldId,
					card,
					etag: capturedEtag,
					patch: {},
					blocks: formSnapshot().contentBlocks,
					onConfirmed: async (result, blocks) => {
						card = result.card;
						etag = result.etag;
						capturedEtag = etagForCard(result.card, result.etag);
						capabilities = mergeCapabilities(capabilities, result.capabilities);
						form.contentBlocks = blocks;
						baselineJson = JSON.stringify(cardToForm(result.card));
						await persistDraft(true);
					}
				});
				draftReady = false;
				await removeCardDraft(cardEditDraftKey(worldId, cardId, accountId));
				await goto(resolve('/worlds/[worldId]/cards/[cardId]?notice=updated', { worldId, cardId }));
			}
		} catch (error) {
			if (error instanceof CardApiError) {
				await handleCardSubmitError(error, activeType);
			} else if (error instanceof SyncStorageError) {
				generalError = error.message;
			} else {
				generalError = 'An unexpected error occurred. Try again.';
				await persistDraft(draftPending);
			}
		} finally {
			saving = false;
		}
	}
</script>

<svelte:head>
	<title>Edit {card?.name ?? 'Card'} · Cards · {world?.name ?? 'World'} · Rossete</title>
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
		{#if card}
			<a
				href={resolve('/worlds/[worldId]/cards/[cardId]', { worldId, cardId: card.id })}
				class="hover:text-foreground"
			>
				{card.name}
			</a>
		{:else}
			<span>Card</span>
		{/if}
		<span aria-hidden="true"> / </span>
		<span aria-current="page">Edit</span>
	</nav>

	<header class="flex flex-wrap items-start justify-between gap-4">
		<div class="max-w-3xl">
			<p class="text-xs font-semibold tracking-[0.18em] text-primary uppercase">Cards</p>
			<h1 class="mt-2 text-3xl font-semibold tracking-tight text-foreground">
				{card ? `Edit ${card.name}` : 'Edit Card'}
			</h1>
			<p class="mt-2 text-sm leading-6 text-muted-foreground">
				Card changes save automatically on this device and synchronize with the server.
			</p>
		</div>
		<div class="flex flex-wrap items-center gap-2">
			{#if card}
				<a
					href={resolve('/worlds/[worldId]/cards/[cardId]', { worldId, cardId: card.id })}
					class="inline-flex min-h-9 items-center justify-center rounded-md border border-border bg-surface-2 px-3.5 py-2 text-sm font-medium text-foreground hover:bg-surface-hover"
				>
					Back to Card
				</a>
			{:else}
				<a
					href={resolve('/worlds/[worldId]/cards', { worldId })}
					class="inline-flex min-h-9 items-center justify-center rounded-md border border-border bg-surface-2 px-3.5 py-2 text-sm font-medium text-foreground hover:bg-surface-hover"
				>
					Back to Cards
				</a>
			{/if}
		</div>
	</header>

	{#if loading && !card && !loadError}
		<div class="rs-panel space-y-4 p-6" aria-busy="true" aria-live="polite">
			<div class="h-5 w-1/3 animate-pulse rounded bg-surface-3"></div>
			<div class="h-4 w-2/3 animate-pulse rounded bg-surface-2"></div>
			<div class="h-24 w-full animate-pulse rounded bg-surface-2"></div>
			<span class="sr-only">Loading Card editor…</span>
		</div>
	{:else if loadError}
		<div
			role="alert"
			class="rs-panel flex flex-wrap items-center justify-between gap-4 border-danger/50 p-5"
		>
			<div>
				<h2 class="text-lg font-semibold text-danger">{loadError.title}</h2>
				<p class="mt-1 text-sm leading-6 text-muted-foreground">{loadError.message}</p>
				{#if loadError.status === 404}
					<p class="mt-1 text-sm leading-6 text-muted-foreground">
						Deleted Cards cannot be edited. Return to the active Card list for available content.
					</p>
				{/if}
			</div>
			<div class="flex flex-wrap items-center gap-2">
				{#if loadError.status !== 404 && loadError.status !== 403 && loadError.status !== 401}
					<button
						type="button"
						class="inline-flex min-h-9 items-center justify-center rounded-md border border-border bg-surface-2 px-3.5 py-2 text-sm font-medium text-foreground hover:bg-surface-hover disabled:opacity-60"
						disabled={loading}
						onclick={() => void loadPage(worldId, cardId)}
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
	{:else if card}
		{#if pageStatus}
			<div
				role="status"
				class="rounded-lg border border-info/40 bg-info/10 px-4 py-3 text-sm text-info"
			>
				{pageStatus}
			</div>
		{/if}

		{#if draftRestored}
			<div
				role="status"
				class="flex flex-wrap items-center justify-between gap-3 rounded-lg border border-info/40 bg-info/10 px-4 py-3 text-sm text-info"
			>
				<span>
					Draft restored from this browser{draftUpdatedAt
						? ` (saved ${formatCardTimestamp(draftUpdatedAt)})`
						: ''}. Saving checks base version {capturedEtag || 'unknown'}.
				</span>
				<button
					type="button"
					class="rounded-md border border-info/40 px-2.5 py-1 text-xs font-medium hover:bg-info/10 disabled:opacity-60"
					disabled={saving}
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
				Pending — your changes have not been saved to the server. Retry save uses the captured base
				version {capturedEtag || 'unknown'}.
			</div>
		{/if}

		{#if localDraftSavedAt && !draftPending}
			<p role="status" class="text-xs text-subtle">
				Local draft saved in this browser at {formatCardTimestamp(localDraftSavedAt)}.
			</p>
		{/if}

		{#if conflictMessage}
			<div
				role="alert"
				class="rounded-lg border border-danger/50 bg-danger/10 px-4 py-3 text-sm text-danger"
			>
				<p class="font-medium">Conflict: {conflictMessage}</p>
				<p class="mt-1">
					The server changed this Card after version {capturedEtag || 'unknown'} was loaded. Your entire
					local draft is still in the form. Reload the latest server version (discarding this draft) or
					copy the draft before reloading.
				</p>
				<div class="mt-3 flex flex-wrap items-center gap-2">
					<button
						type="button"
						class="rounded-md border border-danger/50 px-2.5 py-1 text-xs font-medium hover:bg-danger/10 disabled:opacity-60"
						disabled={saving}
						onclick={() => void reloadLatest()}
					>
						Reload latest
					</button>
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
						onclick={dismissConflict}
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
					<div class="mt-2 flex flex-wrap items-center gap-2">
						<a
							href={resolve('/worlds/[worldId]/cards/[cardId]', { worldId, cardId: card.id })}
							class="inline-flex rounded-md border border-danger/50 px-2.5 py-1 text-xs font-medium hover:bg-danger/10"
						>
							Back to Card
						</a>
						<a
							href={resolve('/worlds/[worldId]/cards', { worldId })}
							class="inline-flex rounded-md border border-danger/50 px-2.5 py-1 text-xs font-medium hover:bg-danger/10"
						>
							Back to Cards
						</a>
					</div>
				{/if}
			</div>
		{/if}

		{#if permissionDenied}
			<div
				role="alert"
				class="rounded-lg border border-danger/50 bg-danger/10 px-4 py-3 text-sm text-danger"
			>
				<p>Permission denied to update this Card. Your draft values remain available below.</p>
			</div>
		{/if}

		{#if !canUpdate && !permissionDenied}
			<div
				role="status"
				class="rounded-lg border border-warning/40 bg-warning/10 px-4 py-3 text-sm text-warning"
			>
				You do not have permission to edit this Card. The values are shown read-only.
			</div>
		{/if}

		<form class="space-y-5" onsubmit={submitUpdate} onfocusout={flushOnBlur} novalidate>
			<CardFormFields
				bind:values={form}
				bind:errors
				{cardTypes}
				mode="edit"
				disabled={saving || permissionDenied || !canUpdate || !draftReady}
				{worldId}
				originalCard={card}
			/>

			<div class="flex flex-wrap items-center gap-2">
				{#if invalidDraft}
					<p role="status" class="text-xs text-warning">
						Fix the highlighted fields before these changes can sync.
					</p>
				{:else if accountId && syncKey}
					<SyncStatusIndicator
						{accountId}
						{worldId}
						resourceType={CARD_RESOURCE_TYPE}
						resourceId={cardId}
					/>
				{/if}
				{#if canUpdate}
					<button
						type="submit"
						class="inline-flex min-h-9 items-center justify-center rounded-md bg-primary px-3.5 py-2 text-sm font-medium text-primary-foreground hover:bg-primary-hover disabled:cursor-not-allowed disabled:opacity-60"
						disabled={saving || !draftReady}
					>
						{saving ? 'Saving changes…' : draftPending ? 'Retry save' : 'Save changes'}
					</button>
				{/if}
				<a
					href={resolve('/worlds/[worldId]/cards/[cardId]', { worldId, cardId: card.id })}
					class="inline-flex min-h-9 items-center justify-center rounded-md border border-border bg-surface-2 px-3.5 py-2 text-sm font-medium text-foreground hover:bg-surface-hover"
				>
					Cancel
				</a>
				{#if draftRestored && canUpdate}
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
