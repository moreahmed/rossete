<script lang="ts">
	import { onMount, tick } from 'svelte';
	import { afterNavigate, goto } from '$app/navigation';
	import { resolve } from '$app/paths';
	import { page } from '$app/state';
	import type { PageProps } from './$types';
	import Modal from '#lib/components/Modal.svelte';
	import {
		WorldApiError,
		deleteWorld,
		etagForPreferences,
		etagForWorld,
		getWorld,
		getWorldPreferences,
		resetWorldPreferences,
		type World,
		type WorldPreferences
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
	import { appearancePreviewStyle, normalizeAccentColor } from '#lib/worlds/appearance.ts';
	import { dispatchWorldPreferencesChanged, dispatchWorldsChanged } from '#lib/worlds/events.ts';
	import {
		buildPreferencesPatch,
		defaultPreferencesForm,
		formToAppearancePreferences,
		isPreferencesDirty,
		mapPreferenceFieldErrors,
		preferencesDraftSnapshot,
		preferencesToForm,
		validatePreferencesForm,
		type PreferencesFormValues
	} from '#lib/worlds/preferences.ts';
	import SyncStatusIndicator from '#lib/components/sync/SyncStatusIndicator.svelte';
	import {
		resourceKey as makeResourceKey,
		SyncStorageError,
		syncCoordinator,
		WORLD_RESOURCE_TYPE,
		type AckEvent,
		type PendingOperationRow
	} from '#lib/sync/index.ts';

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

	let preferences = $state<WorldPreferences | null>(null);
	let preferencesEtag = $state<string | null>(null);
	let preferencesForm = $state<PreferencesFormValues>(defaultPreferencesForm());
	let preferencesLoading = $state(false);
	let preferencesLoadError = $state<SettingsErrorState | null>(null);
	let preferencesRequestSeq = 0;
	let preferencesCanUpdate = $state<boolean | null>(null);
	let preferencesPermissionDenied = $state(false);
	let preferencesSaving = $state(false);
	let preferencesResetting = $state(false);
	let preferencesErrors = $state<Record<string, string>>({});
	let preferencesGeneralError = $state<string | null>(null);
	let preferencesSuccess = $state<string | null>(null);
	let preferencesConflictMessage = $state<string | null>(null);
	let preferencesConflictReloadError = $state<string | null>(null);
	let preferencesReloadingLatest = $state(false);
	let preferencesDraftCopied = $state(false);
	let preferencesDraftCopyError = $state<string | null>(null);

	let resetPreferencesOpen = $state(false);
	let resetPreferencesError = $state<string | null>(null);
	let resetPreferencesConflict = $state(false);

	let worldId = $derived(page.params.worldId ?? '');
	let settingsAccountId = $derived(data.session.account?.id ?? '');
	let worldSyncKey = $derived(
		world && settingsAccountId
			? makeResourceKey(settingsAccountId, world.id, WORLD_RESOURCE_TYPE, world.id)
			: ''
	);
	let isOwnerOrAdmin = $derived(
		Boolean(
			world && (data.session.isSuperAdmin || data.session.account?.id === world.ownerAccountId)
		)
	);
	let canDelete = $derived(isOwnerOrAdmin);
	let isDeleted = $derived(world?.status === 'deleted');
	let canManagePreferences = $derived(
		Boolean(
			world &&
			world.status === 'active' &&
			!preferencesPermissionDenied &&
			(preferencesCanUpdate ?? isOwnerOrAdmin)
		)
	);
	let preferencesDirty = $derived(
		preferences ? isPreferencesDirty(preferencesForm, preferences) : false
	);
	let previewAppearance = $derived.by(() => {
		if (preferences && preferencesDirty) return formToAppearancePreferences(preferencesForm);
		if (preferences) return preferences.appearance;
		return formToAppearancePreferences(defaultPreferencesForm());
	});
	let previewAppearanceStyle = $derived(appearancePreviewStyle(previewAppearance));
	let savedAccentColor = $derived(normalizeAccentColor(preferences?.appearance.accentColor));

	// Retain incomplete input separately from replayable operations. Invalid drafts
	// must survive reload without being submitted by reconnect or navigation flushes.
	type SettingsDraftKind = 'metadata' | 'preferences';
	let localWrites: Promise<void> = Promise.resolve();
	const scheduledDraftSnapshots: Record<string, string | undefined> = {};
	function settingsDraftKey(id: string, kind: SettingsDraftKind) {
		return makeResourceKey(settingsAccountId, id, 'world-settings-draft', kind);
	}

	async function restoreSettingsDraft(id: string, kind: SettingsDraftKind) {
		if (!settingsAccountId) return;
		let row;
		try {
			row = await syncCoordinator().store.getResource(settingsDraftKey(id, kind));
		} catch {
			if (kind === 'metadata')
				saveGeneralError =
					'Local settings drafts could not be loaded. Keep this page open while editing.';
			else
				preferencesGeneralError =
					'Local preference drafts could not be loaded. Keep this page open while editing.';
			return;
		}
		if (!row || row.accountId !== settingsAccountId || world?.id !== id) return;
		// A replay can finish before this route mounts. Do not restore its captured
		// version after the saved server values already match the recovery copy.
		const current = kind === 'metadata' ? worldToForm(world) : preferencesToForm(preferences);
		if (JSON.stringify(row.localPayload) === JSON.stringify(current)) return;
		if (kind === 'metadata') {
			form = row.localPayload as WorldFormValues;
			etag = row.baseVersion;
		} else {
			preferencesForm = row.localPayload as PreferencesFormValues;
			preferencesEtag = row.baseVersion;
		}
	}

	async function discardSettingsDraft(kind: SettingsDraftKind) {
		await localWrites;
		const type = kind === 'metadata' ? 'update' : 'preferences-update';
		const pending = syncCoordinator()
			.getOperationsForResource(worldSyncKey)
			.filter((operation) => operation.operationType === type);
		if (pending.some((operation) => operation.status === 'sending')) {
			throw new SyncStorageError(
				'Wait for the current save to finish before discarding this draft.'
			);
		}
		for (const operation of pending) await syncCoordinator().cancelOperation(operation.operationId);
		await syncCoordinator().store.deleteResource(settingsDraftKey(worldId, kind));
		delete scheduledDraftSnapshots[settingsDraftKey(worldId, kind)];
	}

	async function queueSettingsDraft(kind: SettingsDraftKind) {
		await tick();
		if (!world || loading || !settingsAccountId || isDeleted) return;
		if (kind === 'metadata' ? !isOwnerOrAdmin : !canManagePreferences || !preferences) return;
		const id = world.id;
		const account = settingsAccountId;
		const worldValues = JSON.parse(JSON.stringify(form)) as WorldFormValues;
		const preferenceValues = JSON.parse(JSON.stringify(preferencesForm)) as PreferencesFormValues;
		const values = kind === 'metadata' ? worldValues : preferenceValues;
		const baseVersion =
			kind === 'metadata'
				? etagForWorld(world, etag)
				: etagForPreferences(preferences!, preferencesEtag);
		const key = makeResourceKey(account, id, WORLD_RESOURCE_TYPE, id);
		const draftKey = settingsDraftKey(id, kind);
		const snapshot = JSON.stringify(values);
		// Text controls emit both input and change. An unchanged blur must not
		// append another mutation behind an edit of the other settings section.
		if (scheduledDraftSnapshots[draftKey] === snapshot) return;
		scheduledDraftSnapshots[draftKey] = snapshot;
		const errors =
			kind === 'metadata'
				? validateWorldForm(worldValues)
				: validatePreferencesForm(preferenceValues);
		const changed =
			kind === 'metadata'
				? Object.keys(buildWorldPatch(worldValues, world)).length > 0
				: Object.keys(buildPreferencesPatch(preferenceValues, preferences!)).length > 0;
		const operationType = kind === 'metadata' ? 'update' : 'preferences-update';
		// A complete editable snapshot also records a field reverted while an earlier
		// request is in flight. The captured ETag still protects remote changes.
		const patch =
			kind === 'metadata'
				? {
						name: worldValues.name.trim(),
						description: worldValues.description.trim() || null,
						genre: worldValues.genre.trim() || null,
						theme: {
							colorMode: worldValues.colorMode || world.theme?.colorMode || 'system',
							...(worldValues.accentColor.trim() || world.theme?.accentColor
								? { accentColor: worldValues.accentColor.trim() || world.theme?.accentColor }
								: {})
						}
					}
				: preferencesDraftSnapshot(preferenceValues);
		if (kind === 'metadata') {
			saveErrors = errors;
			saveSuccess = null;
		} else {
			preferencesErrors = errors;
			preferencesSuccess = null;
		}
		localWrites = localWrites
			.catch(() => undefined)
			.then(async () => {
				await syncCoordinator().store.putResource({
					key: draftKey,
					accountId: account,
					worldId: id,
					resourceType: 'world-settings-draft',
					resourceId: kind,
					localPayload: values,
					baseVersion,
					serverVersion: null,
					localVersion: Date.now(),
					updatedAt: new Date().toISOString(),
					status: 'local_pending'
				});
				const pending = syncCoordinator()
					.getOperationsForResource(key)
					.some((operation) => operation.operationType === operationType);
				if (Object.keys(errors).length || (!changed && !pending)) return;
				await syncCoordinator().queueLocalChange({
					accountId: account,
					worldId: id,
					resourceType: WORLD_RESOURCE_TYPE,
					resourceId: id,
					operationType,
					payload: patch,
					localPayload: { settingsDraftKind: kind, form: values },
					baseVersion
				});
			})
			.catch((error) => {
				if (scheduledDraftSnapshots[draftKey] === snapshot)
					delete scheduledDraftSnapshots[draftKey];
				if (world?.id !== id || settingsAccountId !== account) return;
				const message =
					error instanceof SyncStorageError
						? error.message
						: 'Changes could not be saved on this device. Copy your draft before closing this page.';
				if (kind === 'metadata') saveGeneralError = message;
				else preferencesGeneralError = message;
			});
		await localWrites;
	}

	function acknowledgeSettings(event: AckEvent) {
		if (
			event.accountId !== settingsAccountId ||
			event.worldId !== world?.id ||
			event.resourceType !== WORLD_RESOURCE_TYPE ||
			!event.ack.canonicalPayload
		)
			return;
		const kind = event.operationType === 'preferences-update' ? 'preferences' : 'metadata';
		if (event.operationType !== 'update' && event.operationType !== 'preferences-update') return;
		if (kind === 'metadata') {
			world = event.ack.canonicalPayload as World;
			etag = event.ack.serverVersion;
			if (preferences) {
				preferences = { ...preferences, version: world.version };
				preferencesEtag = event.ack.serverVersion;
			}
			saveGeneralError = null;
			saveSuccess = 'World settings saved.';
			dispatchWorldsChanged();
		} else {
			preferences = event.ack.canonicalPayload as WorldPreferences;
			preferencesEtag = event.ack.serverVersion;
			world = { ...world, version: preferences.version };
			etag = event.ack.serverVersion;
			preferencesGeneralError = null;
			preferencesSuccess = 'World preferences saved.';
			dispatchWorldPreferencesChanged({ worldId: world.id, preferences });
		}
		const local = event.localPayload as { settingsDraftKind?: SettingsDraftKind; form?: unknown };
		const submittedForm = local?.settingsDraftKind ? local.form : event.localPayload;
		const currentForm = kind === 'metadata' ? form : preferencesForm;
		const draftKey = settingsDraftKey(event.worldId, kind);
		const matches = JSON.stringify(submittedForm) === JSON.stringify(currentForm);
		localWrites = localWrites
			.catch(() => undefined)
			.then(async () => {
				if (matches) await syncCoordinator().store.deleteResource(draftKey);
				else {
					const draft = await syncCoordinator().store.getResource(draftKey);
					if (draft)
						await syncCoordinator().store.putResource({
							...draft,
							baseVersion: event.ack.serverVersion
						});
				}
			})
			.catch(() => {
				if (kind === 'metadata')
					saveGeneralError =
						'The server saved your changes, but local recovery data could not be updated.';
				else
					preferencesGeneralError =
						'The server saved your changes, but local recovery data could not be updated.';
			});
	}

	onMount(() => {
		const coordinator = syncCoordinator();
		const unsubscribeAck = coordinator.onAcknowledged(acknowledgeSettings);
		const unsubscribeStatus = coordinator.subscribe((snapshot) => {
			const failed = snapshot.operations.find(
				(operation) => operation.resourceKey === worldSyncKey && operation.lastErrorCode
			);
			if (!failed) return;
			const error = pageErrorFromOperation(failed);
			if (failed.operationType === 'preferences-update') {
				const { mapped, unmapped } = mapPreferenceFieldErrors(error.fieldErrors);
				preferencesErrors = mapped;
				preferencesGeneralError = [errorText(error), ...unmapped].join(' ');
				if (failed.status === 'conflict') preferencesConflictMessage = errorText(error);
			} else applyWorldSaveError(error);
		});
		return () => {
			unsubscribeAck();
			unsubscribeStatus();
		};
	});

	function errorText(error: unknown): string {
		if (error instanceof SyncStorageError) return error.message;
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

	function clearPreferencesMessages() {
		preferencesErrors = {};
		preferencesGeneralError = null;
		preferencesSuccess = null;
		preferencesConflictMessage = null;
		preferencesConflictReloadError = null;
		preferencesDraftCopied = false;
		preferencesDraftCopyError = null;
		resetPreferencesError = null;
		resetPreferencesConflict = false;
	}

	function resetPreferencesState() {
		preferencesRequestSeq += 1;
		preferences = null;
		preferencesEtag = null;
		preferencesForm = defaultPreferencesForm();
		preferencesLoading = false;
		preferencesLoadError = null;
		preferencesCanUpdate = null;
		preferencesPermissionDenied = false;
		preferencesSaving = false;
		preferencesResetting = false;
		preferencesReloadingLatest = false;
		resetPreferencesOpen = false;
		clearPreferencesMessages();
	}

	function toPreferencesError(error: unknown): SettingsErrorState {
		if (error instanceof WorldApiError) {
			let title = 'Unable to load preferences';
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
			title: 'Unable to load preferences',
			message: 'An unexpected error occurred. Try again.',
			status: 500
		};
	}

	async function loadPreferences(id: string) {
		const seq = ++preferencesRequestSeq;
		preferencesLoading = true;
		preferencesLoadError = null;
		preferencesPermissionDenied = false;
		try {
			const result = await getWorldPreferences(id);
			if (seq !== preferencesRequestSeq) return;
			let loadedPreferences = result.preferences;
			let loadedEtag = result.etag;
			if (world && world.id === id) {
				if (loadedPreferences.version > world.version) {
					world = { ...world, version: loadedPreferences.version };
					etag = loadedEtag ?? etagForWorld(world);
				} else if (loadedPreferences.version < world.version) {
					loadedPreferences = { ...loadedPreferences, version: world.version };
					loadedEtag = etag ?? etagForWorld(world);
				}
			}
			preferences = loadedPreferences;
			preferencesEtag = loadedEtag;
			preferencesCanUpdate = result.canUpdate;
			preferencesForm = preferencesToForm(loadedPreferences);
			clearPreferencesMessages();
			await restoreSettingsDraft(id, 'preferences');
			await restoreSettingsDraft(id, 'metadata');
			if (seq !== preferencesRequestSeq) return;
			preferencesErrors = validatePreferencesForm(preferencesForm);
			saveErrors = validateWorldForm(form);
			dispatchWorldPreferencesChanged({ worldId: id, preferences: loadedPreferences });
		} catch (error) {
			if (seq !== preferencesRequestSeq) return;
			const state = toPreferencesError(error);
			preferencesLoadError = state;
			preferences = null;
			preferencesEtag = null;
			preferencesCanUpdate = null;
			preferencesPermissionDenied = state.status === 403;
		} finally {
			if (seq === preferencesRequestSeq) {
				preferencesLoading = false;
				if (preferences && isPreferencesDirty(preferencesForm, preferences)) {
					void queueSettingsDraft('preferences');
				}
			}
		}
	}

	async function loadWorld(id: string) {
		const seq = ++requestSeq;
		loading = true;
		loadError = null;
		resetPreferencesState();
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
			await restoreSettingsDraft(id, 'metadata');
			if (seq !== requestSeq) return;
			saveErrors = validateWorldForm(form);
			if (result.world.status === 'active') {
				void loadPreferences(id);
			}
		} catch (error) {
			if (seq !== requestSeq) return;
			const state = toSettingsError(error);
			loadError = state;
			if (state.status === 404 || state.status === 403 || state.status === 401) {
				world = null;
			}
		} finally {
			if (seq === requestSeq) {
				loading = false;
				if (world && Object.keys(buildWorldPatch(form, world)).length > 0) {
					void queueSettingsDraft('metadata');
				}
			}
		}
	}

	afterNavigate(() => {
		const id = page.params.worldId;
		if (!id || id === loadedId) return;
		loadedId = id;
		void loadWorld(id);
	});

	async function flushSettings() {
		await localWrites;
		if (worldSyncKey) await syncCoordinator().flushResource(worldSyncKey);
	}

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
			if (!settingsAccountId || !worldSyncKey) {
				throw new SyncStorageError('Sign in again to save World settings.');
			}
			await localWrites;
			const baseVersion = etagForWorld(world, etag);
			const { operation } = await syncCoordinator().queueLocalChange({
				accountId: settingsAccountId,
				worldId: world.id,
				resourceType: WORLD_RESOURCE_TYPE,
				resourceId: world.id,
				operationType: 'update',
				payload: patch,
				localPayload: JSON.parse(JSON.stringify(form)),
				baseVersion,
				autoFlush: false,
				retryConflict: true
			});
			await syncCoordinator().flushResource(worldSyncKey, { force: true });
			const unresolved = syncCoordinator().getOperation(operation.operationId);
			if (unresolved) {
				applyWorldSaveError(pageErrorFromOperation(unresolved));
				return;
			}
			const ack = syncCoordinator().getLastAck(worldSyncKey);
			const acknowledgedWorld =
				ack?.ack.canonicalPayload && typeof ack.ack.canonicalPayload === 'object'
					? (ack.ack.canonicalPayload as World)
					: null;
			if (acknowledgedWorld) {
				world = acknowledgedWorld;
				etag = ack?.ack.serverVersion ?? etagForWorld(acknowledgedWorld);
				form = worldToForm(acknowledgedWorld);
				if (preferences && preferences.worldId === acknowledgedWorld.id) {
					preferences = { ...preferences, version: acknowledgedWorld.version };
					preferencesEtag = ack?.ack.serverVersion ?? etagForWorld(acknowledgedWorld);
				}
			}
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
				applyWorldSaveError(error);
			} else if (error instanceof SyncStorageError) {
				saveGeneralError = error.message;
			} else {
				saveGeneralError = 'An unexpected error occurred. Try again.';
			}
		} finally {
			saving = false;
		}
	}

	function pageErrorFromOperation(operation: PendingOperationRow): WorldApiError {
		const status = typeof operation.lastErrorStatus === 'number' ? operation.lastErrorStatus : 503;
		const fieldErrors = Object.entries(operation.lastFieldErrors ?? {}).flatMap(
			([field, messages]) => messages.map((message) => ({ field, message }))
		);
		return new WorldApiError(
			status,
			operation.lastErrorCode ?? 'dependency_unavailable',
			operation.lastErrorMessage ?? 'The World change could not be saved. Try again.',
			fieldErrors,
			operation.lastRetryAfterSeconds ?? null
		);
	}

	function applyWorldSaveError(error: WorldApiError) {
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
			if (preferences) {
				preferences = { ...preferences, version: result.world.version };
				preferencesEtag = result.etag;
			}
			saveErrors = {};
			saveGeneralError = null;
			conflictMessage = null;
			conflictReloadError = null;
			saveSuccess = 'Latest World version loaded. Review your settings and save again.';
			draftCopied = false;
			draftCopyError = null;
			await discardSettingsDraft('metadata');
			dispatchWorldsChanged();
		} catch (error) {
			conflictReloadError = errorText(error);
		} finally {
			reloadingLatest = false;
		}
	}

	async function resetChanges() {
		if (!world || saving) return;
		form = worldToForm(world);
		saveErrors = {};
		saveGeneralError = null;
		conflictMessage = null;
		conflictReloadError = null;
		draftCopied = false;
		draftCopyError = null;
		try {
			await discardSettingsDraft('metadata');
		} catch {
			saveGeneralError = 'The local draft could not be discarded. Try again.';
			return;
		}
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

	async function savePreferences(event: SubmitEvent) {
		event.preventDefault();
		if (!world || !preferences || preferencesSaving || preferencesResetting) return;
		if (!canManagePreferences) return;

		clearPreferencesMessages();
		const clientErrors = validatePreferencesForm(preferencesForm);
		preferencesErrors = clientErrors;
		if (Object.keys(clientErrors).length > 0) return;

		const patch = buildPreferencesPatch(preferencesForm, preferences);
		if (Object.keys(patch).length === 0) {
			preferencesGeneralError = 'Change at least one preference before saving.';
			return;
		}

		preferencesSaving = true;
		try {
			await localWrites;
			const { operation } = await syncCoordinator().queueLocalChange({
				accountId: settingsAccountId,
				worldId: world.id,
				resourceType: WORLD_RESOURCE_TYPE,
				resourceId: world.id,
				operationType: 'preferences-update',
				payload: patch,
				localPayload: {
					settingsDraftKind: 'preferences',
					form: JSON.parse(JSON.stringify(preferencesForm)) as PreferencesFormValues
				},
				baseVersion: etagForPreferences(preferences, preferencesEtag),
				retryConflict: true
			});
			await syncCoordinator().flushResource(worldSyncKey, { force: true });
			const unresolved = syncCoordinator().getOperation(operation.operationId);
			if (unresolved) throw pageErrorFromOperation(unresolved);
			const acknowledged = syncCoordinator().getLastAck(worldSyncKey);
			const result = {
				preferences: acknowledged?.ack.canonicalPayload as WorldPreferences,
				etag: acknowledged?.ack.serverVersion ?? null,
				canUpdate: null as boolean | null
			};
			if (!result.preferences)
				throw new SyncStorageError(
					'No saved preferences were returned. Your local draft is preserved.'
				);
			const updated = result.preferences;
			preferences = updated;
			preferencesEtag = result.etag;
			if (result.canUpdate !== null) preferencesCanUpdate = result.canUpdate;
			preferencesForm = preferencesToForm(updated);
			preferencesErrors = {};
			preferencesGeneralError = null;
			preferencesConflictMessage = null;
			preferencesConflictReloadError = null;
			preferencesDraftCopied = false;
			preferencesDraftCopyError = null;
			preferencesSuccess = 'World preferences saved. Appearance is now applied across this World.';
			world = { ...world, version: updated.version };
			etag = result.etag ?? etagForPreferences(updated);
			dispatchWorldPreferencesChanged({ worldId: world.id, preferences: updated });
		} catch (error) {
			if (error instanceof WorldApiError) {
				const { mapped, unmapped } = mapPreferenceFieldErrors(error.fieldErrors);
				preferencesErrors = mapped;
				const isConflict =
					error.status === 409 ||
					error.status === 412 ||
					error.status === 428 ||
					error.code === 'stale_version' ||
					error.code === 'version_conflict';
				if (error.status === 403) {
					preferencesPermissionDenied = true;
					preferencesGeneralError = [errorText(error), ...unmapped].filter(Boolean).join(' ');
				} else if (isConflict) {
					preferencesConflictMessage = errorText(error);
					if (unmapped.length > 0) preferencesGeneralError = unmapped.join(' ');
				} else if (
					Object.keys(mapped).length === 0 ||
					unmapped.length > 0 ||
					error.status === 0 ||
					error.status === 400 ||
					error.status === 401 ||
					error.status === 404 ||
					error.status === 503
				) {
					preferencesGeneralError = [errorText(error), ...unmapped].join(' ');
				}
			} else {
				preferencesGeneralError =
					error instanceof SyncStorageError
						? error.message
						: 'An unexpected error occurred. Try again.';
			}
		} finally {
			preferencesSaving = false;
		}
	}

	async function reloadLatestPreferences() {
		if (!world || preferencesReloadingLatest) return;
		preferencesReloadingLatest = true;
		preferencesConflictReloadError = null;
		try {
			const result = await getWorldPreferences(world.id);
			preferences = result.preferences;
			preferencesEtag = result.etag;
			if (result.canUpdate !== null) preferencesCanUpdate = result.canUpdate;
			preferencesForm = preferencesToForm(result.preferences);
			preferencesErrors = {};
			preferencesGeneralError = null;
			preferencesConflictMessage = null;
			preferencesConflictReloadError = null;
			preferencesDraftCopied = false;
			preferencesDraftCopyError = null;
			await discardSettingsDraft('preferences');
			preferencesSuccess = 'Latest preferences loaded. Review your preferences and save again.';
			world = { ...world, version: result.preferences.version };
			etag = result.etag ?? etagForPreferences(result.preferences);
			dispatchWorldPreferencesChanged({ worldId: world.id, preferences: result.preferences });
		} catch (error) {
			preferencesConflictReloadError = errorText(error);
		} finally {
			preferencesReloadingLatest = false;
		}
	}

	async function discardPreferencesDraft() {
		if (!preferences || preferencesSaving || preferencesResetting) return;
		preferencesForm = preferencesToForm(preferences);
		preferencesErrors = {};
		preferencesGeneralError = null;
		preferencesConflictMessage = null;
		preferencesConflictReloadError = null;
		preferencesDraftCopied = false;
		preferencesDraftCopyError = null;
		try {
			await discardSettingsDraft('preferences');
		} catch {
			preferencesGeneralError = 'The local preference draft could not be discarded. Try again.';
			return;
		}
		preferencesSuccess = 'Unsaved preference changes discarded.';
	}

	async function copyPreferencesDraft() {
		preferencesDraftCopied = false;
		preferencesDraftCopyError = null;
		const draft = preferencesDraftSnapshot(preferencesForm);
		try {
			if (!navigator.clipboard?.writeText) {
				throw new Error('Clipboard unavailable');
			}
			await navigator.clipboard.writeText(JSON.stringify(draft, null, 2));
			preferencesDraftCopied = true;
		} catch {
			preferencesDraftCopyError =
				'Unable to copy automatically. Select the values in the form to copy them.';
		}
	}

	function openResetPreferences() {
		if (!canManagePreferences || preferencesSaving || preferencesResetting) return;
		resetPreferencesOpen = true;
		resetPreferencesError = null;
		resetPreferencesConflict = false;
	}

	function closeResetPreferences() {
		if (preferencesResetting) return;
		resetPreferencesOpen = false;
		resetPreferencesError = null;
		resetPreferencesConflict = false;
	}

	async function confirmResetPreferences(event: SubmitEvent) {
		event.preventDefault();
		if (!world || !preferences || preferencesResetting || preferencesSaving) return;

		preferencesResetting = true;
		resetPreferencesError = null;
		resetPreferencesConflict = false;
		try {
			await flushSettings();
			if (syncCoordinator().getOperationsForResource(worldSyncKey).length > 0) {
				throw new SyncStorageError(
					'Resolve pending settings changes before resetting preferences. Your draft is preserved.'
				);
			}
			const previousVersion = preferences.version;
			const result = await resetWorldPreferences(
				world.id,
				etagForPreferences(preferences, preferencesEtag)
			);
			await discardSettingsDraft('preferences');
			resetPreferencesOpen = false;
			resetPreferencesError = null;
			resetPreferencesConflict = false;
			preferences = result.preferences;
			preferencesEtag = result.etag;
			if (result.canUpdate !== null) preferencesCanUpdate = result.canUpdate;
			preferencesForm = preferencesToForm(result.preferences);
			preferencesErrors = {};
			preferencesGeneralError = null;
			preferencesConflictMessage = null;
			preferencesConflictReloadError = null;
			preferencesDraftCopied = false;
			preferencesDraftCopyError = null;
			preferencesSuccess =
				result.preferences.version === previousVersion
					? 'World preferences are already at defaults.'
					: 'World preferences reset to defaults. Default AI and appearance behavior are restored.';
			world = { ...world, version: result.preferences.version };
			etag = result.etag ?? etagForPreferences(result.preferences);
			dispatchWorldPreferencesChanged({ worldId: world.id, preferences: result.preferences });
		} catch (error) {
			if (error instanceof WorldApiError) {
				if (error.status === 403) {
					preferencesPermissionDenied = true;
					resetPreferencesOpen = false;
					resetPreferencesError = null;
					resetPreferencesConflict = false;
					preferencesGeneralError = errorText(error);
				} else {
					resetPreferencesError = errorText(error);
					if (
						error.status === 409 ||
						error.status === 412 ||
						error.status === 428 ||
						error.code === 'stale_version' ||
						error.code === 'version_conflict'
					) {
						resetPreferencesConflict = true;
					}
				}
			} else {
				resetPreferencesError = errorText(error);
			}
		} finally {
			preferencesResetting = false;
		}
	}

	async function reloadPreferencesFromResetConflict() {
		const conflictText = resetPreferencesError;
		resetPreferencesOpen = false;
		resetPreferencesError = null;
		resetPreferencesConflict = false;
		preferencesConflictMessage =
			conflictText ?? 'These preferences changed in another session. Reload and try again.';
		await reloadLatestPreferences();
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
			await flushSettings();
			if (syncCoordinator().getOperationsForResource(worldSyncKey).length > 0) {
				throw new SyncStorageError(
					'Resolve pending settings changes before deleting this World. Your draft is preserved.'
				);
			}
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

		<form
			class="rs-panel space-y-5 p-5"
			novalidate
			onsubmit={saveSettings}
			oninput={() => void queueSettingsDraft('metadata')}
			onchange={() => void queueSettingsDraft('metadata')}
			onfocusout={() => void flushSettings()}
		>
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
						{#if settingsAccountId && worldSyncKey && Object.keys(saveErrors).length === 0}
							<SyncStatusIndicator
								accountId={settingsAccountId}
								worldId={world.id}
								resourceType={WORLD_RESOURCE_TYPE}
								resourceId={world.id}
								class="mr-2 inline-block"
							/>
						{/if}
						{saving ? 'Saving…' : 'Save changes'}
					</button>
				</div>
			</div>
		</form>

		<section class="rs-panel space-y-5 p-5" aria-labelledby="preferences-heading">
			<div class="flex flex-wrap items-start justify-between gap-3">
				<div class="max-w-2xl">
					<h2 id="preferences-heading" class="text-base font-semibold text-foreground">
						Preferences
					</h2>
					<p class="mt-1 text-sm leading-6 text-muted-foreground">
						Configure World-level AI behavior gates and workspace appearance for
						<span class="font-medium text-foreground">{world.name}</span>. Preferences are shared by
						active members of this World and remain separate from World metadata.
					</p>
				</div>
				{#if preferences}
					<p class="text-xs text-muted-foreground">
						Version {preferences.version} · Updated {formatWorldTimestamp(preferences.updatedAt)}
					</p>
				{/if}
			</div>

			{#if isDeleted}
				<div
					role="status"
					class="flex flex-wrap items-center justify-between gap-3 rounded-lg border border-warning/40 bg-warning/10 px-4 py-3 text-sm text-warning"
				>
					<p>
						Preferences are unavailable because this World is deleted. Restore the World before
						viewing or changing its preferences.
					</p>
					<a
						href={resolve('/worlds')}
						class="inline-flex min-h-8 items-center justify-center rounded-md border border-warning/40 px-3 py-1.5 text-xs font-medium hover:bg-warning/10"
					>
						Back to active Worlds
					</a>
				</div>
			{:else if preferencesLoading && !preferences}
				<div class="space-y-3" aria-busy="true" aria-live="polite">
					<div class="h-4 w-1/3 animate-pulse rounded bg-surface-3"></div>
					<div class="h-28 w-full animate-pulse rounded bg-surface-2"></div>
					<span class="sr-only">Loading preferences…</span>
				</div>
			{:else if preferencesLoadError}
				<div
					role="alert"
					class="flex flex-wrap items-center justify-between gap-4 rounded-lg border border-danger/50 bg-danger/10 p-4"
				>
					<div class="max-w-2xl">
						<h3 class="text-base font-semibold text-danger">{preferencesLoadError.title}</h3>
						<p class="mt-1 text-sm leading-6 text-muted-foreground">
							{preferencesLoadError.message}
						</p>
						{#if preferencesLoadError.status === 403}
							<p class="mt-1 text-sm leading-6 text-muted-foreground">
								You do not have permission to view or change preferences for this World.
							</p>
						{:else if preferencesLoadError.status === 404}
							<p class="mt-1 text-sm leading-6 text-muted-foreground">
								The World may have been deleted or your access may have changed. Return to the
								active Worlds list to choose an available World.
							</p>
						{/if}
					</div>
					<div class="flex flex-wrap items-center gap-2">
						{#if preferencesLoadError.status !== 404 && preferencesLoadError.status !== 403 && preferencesLoadError.status !== 401}
							<button
								type="button"
								class="inline-flex min-h-9 items-center justify-center rounded-md border border-border bg-surface-2 px-3.5 py-2 text-sm font-medium text-foreground hover:bg-surface-hover disabled:opacity-60"
								disabled={preferencesLoading}
								onclick={() => void loadPreferences(worldId)}
							>
								Retry
							</button>
						{/if}
						<a
							href={resolve('/worlds')}
							class="inline-flex min-h-9 items-center justify-center rounded-md bg-secondary px-3.5 py-2 text-sm font-medium text-secondary-foreground hover:bg-surface-hover"
						>
							Back to active Worlds
						</a>
					</div>
				</div>
			{:else if preferences}
				{#if preferencesLoading}
					<div
						role="status"
						class="rounded-lg border border-border bg-surface-2 px-4 py-3 text-sm text-muted-foreground"
					>
						Loading preferences…
					</div>
				{/if}

				{#if preferencesSuccess}
					<div
						role="status"
						class="rounded-lg border border-success/40 bg-success/10 px-4 py-3 text-sm text-success"
					>
						{preferencesSuccess}
					</div>
				{/if}

				{#if preferencesConflictMessage}
					<div
						role="alert"
						class="rounded-lg border border-warning/50 bg-warning/10 px-4 py-3 text-sm text-warning"
					>
						<p>{preferencesConflictMessage}</p>
						<p class="mt-1 text-warning/90">
							Your preference draft is still in the form. Reload the latest preferences only when
							you are ready to replace it, or copy your changes first.
						</p>
						{#if preferencesConflictReloadError}
							<p class="mt-2 text-danger">{preferencesConflictReloadError}</p>
						{/if}
						<div class="mt-3 flex flex-wrap items-center gap-2">
							<button
								type="button"
								class="inline-flex min-h-8 items-center justify-center rounded-md border border-warning/50 bg-surface-2 px-3 py-1.5 text-xs font-medium text-warning hover:bg-warning/10 disabled:opacity-60"
								disabled={preferencesReloadingLatest || preferencesSaving || preferencesResetting}
								onclick={() => void reloadLatestPreferences()}
							>
								{preferencesReloadingLatest ? 'Reloading…' : 'Reload latest preferences'}
							</button>
							<button
								type="button"
								class="inline-flex min-h-8 items-center justify-center rounded-md border border-border px-3 py-1.5 text-xs font-medium text-foreground hover:bg-surface-hover"
								onclick={() => {
									preferencesConflictMessage = null;
									preferencesConflictReloadError = null;
								}}
							>
								Keep my draft
							</button>
							<button
								type="button"
								class="inline-flex min-h-8 items-center justify-center rounded-md border border-border px-3 py-1.5 text-xs font-medium text-foreground hover:bg-surface-hover"
								onclick={() => void copyPreferencesDraft()}
							>
								Copy preference draft
							</button>
						</div>
						{#if preferencesDraftCopied}
							<p class="mt-2 text-xs text-warning/90" role="status">
								Preference draft copied to the clipboard.
							</p>
						{/if}
						{#if preferencesDraftCopyError}
							<p class="mt-2 text-xs text-danger">{preferencesDraftCopyError}</p>
						{/if}
					</div>
				{/if}

				{#if preferencesGeneralError}
					<div
						role="alert"
						class="rounded-md border border-danger/50 bg-danger/10 px-3.5 py-3 text-sm text-danger"
					>
						{preferencesGeneralError}
					</div>
				{/if}

				<div
					class="rs-pref-preview"
					data-preview-theme={previewAppearance.colorMode}
					data-preview-dirty={preferencesDirty ? 'true' : 'false'}
					style={previewAppearanceStyle || undefined}
					role="img"
					aria-label={`Appearance preview: ${colorModeLabel(previewAppearance.colorMode)} theme${
						previewAppearance.accentColor
							? ` with accent ${previewAppearance.accentColor}`
							: ' with default accent'
					}${preferencesDirty ? ' (unsaved preview)' : ''}`}
				>
					<div class="rs-pref-preview-topbar">
						<span class="rs-pref-preview-dot" aria-hidden="true"></span>
						<span>Appearance preview</span>
						<span class="rs-pref-preview-badge">
							{preferencesDirty ? 'Unsaved preview' : 'Saved appearance'}
						</span>
					</div>
					<div class="rs-pref-preview-body">
						<div class="rs-pref-preview-rail" aria-hidden="true">
							<span></span><span></span><span></span>
						</div>
						<div class="rs-pref-preview-main">
							<div class="rs-pref-preview-heading">World overview</div>
							<div class="rs-pref-preview-line"></div>
							<div class="rs-pref-preview-line rs-pref-preview-line-short"></div>
							<div class="rs-pref-preview-actions">
								<span class="rs-pref-preview-button">Primary action</span>
								<span class="rs-pref-preview-pill">Accent</span>
							</div>
						</div>
					</div>
				</div>

				{#if canManagePreferences}
					<form
						class="space-y-5"
						novalidate
						onsubmit={savePreferences}
						oninput={() => void queueSettingsDraft('preferences')}
						onchange={() => void queueSettingsDraft('preferences')}
						onfocusout={() => void flushSettings()}
					>
						{#if Object.keys(preferencesErrors).length === 0}
							<SyncStatusIndicator
								accountId={settingsAccountId}
								worldId={world.id}
								resourceType={WORLD_RESOURCE_TYPE}
								resourceId={world.id}
							/>
						{:else}
							<p role="status" class="text-xs text-muted-foreground">
								Correct highlighted fields to sync this draft.
							</p>
						{/if}
						<fieldset class="space-y-3 rounded-md border border-border p-3">
							<legend class="px-1 text-xs font-medium text-muted-foreground">Appearance</legend>
							{#if preferencesErrors.appearance}
								<p class="text-xs text-danger">{preferencesErrors.appearance}</p>
							{/if}
							<div class="grid gap-4 lg:grid-cols-2">
								<div>
									<p id="preferences-theme-label" class="text-xs font-medium text-muted-foreground">
										Theme mode
									</p>
									<div
										class="mt-2 grid gap-2 sm:grid-cols-3"
										role="radiogroup"
										aria-labelledby="preferences-theme-label"
										aria-describedby={preferencesErrors.colorMode
											? 'preferences-colorMode-error'
											: 'preferences-colorMode-hint'}
									>
										{#each [{ value: 'light', title: 'Light', description: 'Bright surfaces' }, { value: 'dark', title: 'Dark', description: 'Low-light surfaces' }, { value: 'system', title: 'System', description: 'Follow device' }] as option (option.value)}
											<label
												class="rs-theme-option"
												data-selected={preferencesForm.colorMode === option.value
													? 'true'
													: 'false'}
											>
												<input
													type="radio"
													name="preferences-color-mode"
													value={option.value}
													bind:group={preferencesForm.colorMode}
													disabled={preferencesSaving || preferencesResetting}
												/>
												<span class="block text-sm font-medium text-foreground">
													{option.title}
												</span>
												<span class="mt-0.5 block text-xs leading-5 text-muted-foreground">
													{option.description}
												</span>
											</label>
										{/each}
									</div>
									{#if preferencesErrors.colorMode}
										<p id="preferences-colorMode-error" class="mt-1 text-xs text-danger">
											{preferencesErrors.colorMode}
										</p>
									{:else}
										<p id="preferences-colorMode-hint" class="mt-1 text-xs text-muted-foreground">
											System follows your device's light or dark setting.
										</p>
									{/if}
								</div>
								<div>
									<label
										for="preferences-accent-color"
										class="block text-xs font-medium text-muted-foreground"
									>
										Custom accent (hex) <span class="font-normal">(optional)</span>
									</label>
									<div class="mt-1 flex items-center gap-2">
										<input
											id="preferences-accent-color"
											type="text"
											class="rs-control w-full px-3 py-2 font-mono text-sm"
											placeholder="#4A88A0"
											maxlength="7"
											autocomplete="off"
											disabled={preferencesSaving || preferencesResetting}
											bind:value={preferencesForm.accentColor}
											aria-invalid={Boolean(preferencesErrors.accentColor)}
											aria-describedby={preferencesErrors.accentColor
												? 'preferences-accent-color-error'
												: 'preferences-accent-color-hint'}
										/>
										<span
											class="rs-accent-swatch"
											data-has-accent={/^#[0-9A-Fa-f]{6}$/.test(preferencesForm.accentColor.trim())
												? 'true'
												: 'false'}
											style={/^#[0-9A-Fa-f]{6}$/.test(preferencesForm.accentColor.trim())
												? `background-color: ${preferencesForm.accentColor.trim()}`
												: undefined}
											aria-hidden="true"
										></span>
									</div>
									{#if preferencesErrors.accentColor}
										<p id="preferences-accent-color-error" class="mt-1 text-xs text-danger">
											{preferencesErrors.accentColor}
										</p>
									{:else}
										<p
											id="preferences-accent-color-hint"
											class="mt-1 text-xs text-muted-foreground"
										>
											Six-digit hex color. Leave blank to use the product default accent.
										</p>
									{/if}
								</div>
							</div>
						</fieldset>

						<fieldset class="space-y-3 rounded-md border border-border p-3">
							<legend class="px-1 text-xs font-medium text-muted-foreground">AI controls</legend>
							<p class="text-xs leading-5 text-muted-foreground">
								These gates control future World behavior. Disabling a gate never removes existing
								Cards, documents, links, or lore.
							</p>
							{#if preferencesErrors.ai}
								<p class="text-xs text-danger">{preferencesErrors.ai}</p>
							{/if}
							<div class="space-y-2">
								<div
									class="flex items-start gap-3 rounded-md border border-border/70 bg-surface-2/40 p-3"
								>
									<input
										id="preferences-ai-assistant"
										type="checkbox"
										class="mt-0.5 h-4 w-4 shrink-0 accent-[var(--rs-primary)]"
										bind:checked={preferencesForm.assistantEnabled}
										disabled={preferencesSaving || preferencesResetting}
										aria-invalid={Boolean(preferencesErrors.assistantEnabled)}
										aria-describedby={preferencesErrors.assistantEnabled
											? 'preferences-ai-assistant-error'
											: 'preferences-ai-assistant-hint'}
									/>
									<div>
										<label
											for="preferences-ai-assistant"
											class="block text-sm font-medium text-foreground"
										>
											Contextual AI assistant
										</label>
										<p
											id="preferences-ai-assistant-hint"
											class="mt-0.5 text-xs leading-5 text-muted-foreground"
										>
											Controls the contextual AI assistant entry point for this World.
										</p>
										{#if preferencesErrors.assistantEnabled}
											<p id="preferences-ai-assistant-error" class="mt-1 text-xs text-danger">
												{preferencesErrors.assistantEnabled}
											</p>
										{/if}
									</div>
								</div>

								<div
									class="flex items-start gap-3 rounded-md border border-border/70 bg-surface-2/40 p-3"
								>
									<input
										id="preferences-ai-entity-detection"
										type="checkbox"
										class="mt-0.5 h-4 w-4 shrink-0 accent-[var(--rs-primary)]"
										bind:checked={preferencesForm.entityDetectionEnabled}
										disabled={preferencesSaving || preferencesResetting}
										aria-invalid={Boolean(preferencesErrors.entityDetectionEnabled)}
										aria-describedby={preferencesErrors.entityDetectionEnabled
											? 'preferences-ai-entity-detection-error'
											: 'preferences-ai-entity-detection-hint'}
									/>
									<div>
										<label
											for="preferences-ai-entity-detection"
											class="block text-sm font-medium text-foreground"
										>
											Entity Detection
										</label>
										<p
											id="preferences-ai-entity-detection-hint"
											class="mt-0.5 text-xs leading-5 text-muted-foreground"
										>
											Enables recognition of possible entities for future suggestions.
										</p>
										{#if preferencesErrors.entityDetectionEnabled}
											<p
												id="preferences-ai-entity-detection-error"
												class="mt-1 text-xs text-danger"
											>
												{preferencesErrors.entityDetectionEnabled}
											</p>
										{/if}
									</div>
								</div>

								<div
									class="flex items-start gap-3 rounded-md border border-border/70 bg-surface-2/40 p-3"
								>
									<input
										id="preferences-ai-auto-linking"
										type="checkbox"
										class="mt-0.5 h-4 w-4 shrink-0 accent-[var(--rs-primary)]"
										bind:checked={preferencesForm.autoLinkingEnabled}
										disabled={preferencesSaving || preferencesResetting}
										aria-invalid={Boolean(preferencesErrors.autoLinkingEnabled)}
										aria-describedby={preferencesErrors.autoLinkingEnabled
											? 'preferences-ai-auto-linking-error'
											: 'preferences-ai-auto-linking-hint'}
									/>
									<div>
										<label
											for="preferences-ai-auto-linking"
											class="block text-sm font-medium text-foreground"
										>
											Auto-linking
										</label>
										<p
											id="preferences-ai-auto-linking-hint"
											class="mt-0.5 text-xs leading-5 text-muted-foreground"
										>
											Enables automatic links for recognized existing Cards in future actions.
										</p>
										{#if preferencesErrors.autoLinkingEnabled}
											<p id="preferences-ai-auto-linking-error" class="mt-1 text-xs text-danger">
												{preferencesErrors.autoLinkingEnabled}
											</p>
										{/if}
									</div>
								</div>
							</div>
						</fieldset>

						<div
							class="flex flex-wrap items-center justify-between gap-3 border-t border-border pt-4"
						>
							<p class="max-w-md text-xs leading-5 text-muted-foreground">
								Only World owners and World admins can save or reset preferences. The server
								verifies your role on every request. Draft changes preview locally and apply to the
								World shell only after a successful save.
							</p>
							<div class="flex flex-wrap items-center gap-2">
								<button
									type="button"
									class="inline-flex min-h-9 items-center justify-center rounded-md border border-border bg-surface-2 px-3.5 py-2 text-sm font-medium text-foreground hover:bg-surface-hover disabled:opacity-60"
									disabled={!preferencesDirty || preferencesSaving || preferencesResetting}
									onclick={discardPreferencesDraft}
								>
									Discard changes
								</button>
								<button
									type="button"
									class="inline-flex min-h-9 items-center justify-center rounded-md border border-border bg-surface-2 px-3.5 py-2 text-sm font-medium text-foreground hover:bg-surface-hover disabled:opacity-60"
									disabled={preferencesSaving || preferencesResetting}
									onclick={openResetPreferences}
								>
									Reset to defaults
								</button>
								<button
									type="submit"
									class="inline-flex min-h-9 items-center justify-center rounded-md bg-primary px-3.5 py-2 text-sm font-medium text-primary-foreground hover:bg-primary-hover disabled:cursor-not-allowed disabled:opacity-60"
									disabled={preferencesSaving || preferencesResetting}
								>
									{preferencesSaving ? 'Saving preferences…' : 'Save preferences'}
								</button>
							</div>
						</div>
					</form>
				{:else}
					<div class="space-y-4">
						<dl class="grid gap-4 text-sm sm:grid-cols-2 lg:grid-cols-3">
							<div>
								<dt class="text-xs text-muted-foreground">Contextual AI assistant</dt>
								<dd class="mt-1 text-foreground">
									{preferences.ai.assistantEnabled ? 'Enabled' : 'Disabled'}
								</dd>
							</div>
							<div>
								<dt class="text-xs text-muted-foreground">Entity Detection</dt>
								<dd class="mt-1 text-foreground">
									{preferences.ai.entityDetectionEnabled ? 'Enabled' : 'Disabled'}
								</dd>
							</div>
							<div>
								<dt class="text-xs text-muted-foreground">Auto-linking</dt>
								<dd class="mt-1 text-foreground">
									{preferences.ai.autoLinkingEnabled ? 'Enabled' : 'Disabled'}
								</dd>
							</div>
							<div>
								<dt class="text-xs text-muted-foreground">Theme mode</dt>
								<dd class="mt-1 text-foreground">
									{colorModeLabel(preferences.appearance.colorMode)}
								</dd>
							</div>
							<div>
								<dt class="text-xs text-muted-foreground">Custom accent</dt>
								<dd class="mt-1 flex items-center gap-2 text-foreground">
									{#if savedAccentColor}
										<span
											class="h-3.5 w-3.5 rounded-full border border-border-strong"
											style={`background-color: ${savedAccentColor}`}
											aria-hidden="true"
										></span>
										<span class="font-mono text-xs">{savedAccentColor}</span>
									{:else}
										Product default
									{/if}
								</dd>
							</div>
						</dl>
						<p
							class="rounded-md border border-border bg-surface-2 px-3 py-2 text-xs leading-5 text-muted-foreground"
						>
							{preferencesPermissionDenied
								? 'You do not have permission to change preferences for this World. The effective settings are unavailable for editing.'
								: 'You can view these preferences, but only World owners and World admins can change them.'}
						</p>
					</div>
				{/if}
			{/if}
		</section>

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

<Modal
	id="reset-preferences-dialog"
	open={resetPreferencesOpen}
	title="Reset preferences to defaults"
	description="World preference overrides are removed and default AI and appearance behavior is restored."
	onclose={closeResetPreferences}
>
	{#if world}
		<form class="space-y-4" novalidate onsubmit={confirmResetPreferences}>
			<div class="rounded-md border border-border bg-surface-2 px-3 py-2 text-sm">
				<p class="font-medium text-foreground">{world.name}</p>
				<p class="text-xs text-muted-foreground">World preferences</p>
			</div>

			{#if resetPreferencesError}
				<div
					role="alert"
					class="rounded-md border border-danger/50 bg-danger/10 px-3 py-2 text-sm text-danger"
				>
					{resetPreferencesError}
				</div>
			{/if}

			<p class="text-sm leading-6 text-muted-foreground">
				Resetting removes the World's preference overrides and restores the documented defaults:
				Contextual AI assistant, Entity Detection, and Auto-linking enabled, System theme mode, and
				the product default accent. Existing Cards, documents, links, and lore are not changed.
			</p>

			<div class="flex flex-wrap justify-end gap-2 pt-2">
				{#if resetPreferencesConflict}
					<button
						type="button"
						class="inline-flex min-h-9 items-center justify-center rounded-md border border-warning/50 bg-surface-2 px-3.5 py-2 text-sm font-medium text-warning hover:bg-warning/10"
						onclick={() => void reloadPreferencesFromResetConflict()}
					>
						Reload latest preferences
					</button>
				{/if}
				<button
					type="button"
					class="inline-flex min-h-9 items-center justify-center rounded-md border border-border bg-surface-2 px-3.5 py-2 text-sm font-medium text-foreground hover:bg-surface-hover disabled:opacity-60"
					disabled={preferencesResetting}
					onclick={closeResetPreferences}
				>
					Cancel
				</button>
				<button
					type="submit"
					class="inline-flex min-h-9 items-center justify-center rounded-md border border-warning/50 bg-warning/15 px-3.5 py-2 text-sm font-medium text-warning hover:bg-warning/25 disabled:cursor-not-allowed disabled:opacity-60"
					disabled={preferencesResetting || preferencesSaving}
				>
					{preferencesResetting ? 'Resetting…' : 'Reset preferences'}
				</button>
			</div>
		</form>
	{/if}
</Modal>

<style>
	.rs-pref-preview {
		--pv-bg: #07131f;
		--pv-panel: #0f1f2e;
		--pv-rail: #091725;
		--pv-border: rgb(206 220 232 / 18%);
		--pv-text: #f2f5f8;
		--pv-muted: #9ba8b5;
		--pv-accent: #c8d8e6;
		--pv-accent-hover: #e2edf5;
		--pv-accent-foreground: #111c26;
		--pv-accent-soft: rgb(136 171 198 / 16%);
		display: flex;
		flex-direction: column;
		overflow: hidden;
		border: 1px solid var(--pv-border);
		border-radius: 0.75rem;
		background: var(--pv-bg);
		color: var(--pv-text);
	}

	.rs-pref-preview[data-preview-theme='light'] {
		--pv-bg: #eef2f5;
		--pv-panel: #ffffff;
		--pv-rail: #e3eaef;
		--pv-border: #c8d5df;
		--pv-text: #202d38;
		--pv-muted: #526575;
		--pv-accent: #356f8d;
		--pv-accent-hover: #285f7b;
		--pv-accent-foreground: #ffffff;
		--pv-accent-soft: #dcebf2;
	}

	@media (prefers-color-scheme: light) {
		.rs-pref-preview[data-preview-theme='system'] {
			--pv-bg: #eef2f5;
			--pv-panel: #ffffff;
			--pv-rail: #e3eaef;
			--pv-border: #c8d5df;
			--pv-text: #202d38;
			--pv-muted: #526575;
			--pv-accent: #356f8d;
			--pv-accent-hover: #285f7b;
			--pv-accent-foreground: #ffffff;
			--pv-accent-soft: #dcebf2;
		}
	}

	.rs-pref-preview[data-preview-dirty='true'] {
		border-color: var(--pv-accent);
	}

	.rs-pref-preview-topbar {
		display: flex;
		align-items: center;
		gap: 0.5rem;
		border-bottom: 1px solid var(--pv-border);
		padding: 0.5rem 0.75rem;
		font-size: 0.7rem;
		color: var(--pv-muted);
	}

	.rs-pref-preview-dot {
		height: 0.45rem;
		width: 0.45rem;
		border-radius: 999px;
		background: var(--pv-accent);
	}

	.rs-pref-preview-badge {
		margin-left: auto;
		border: 1px solid var(--pv-border);
		border-radius: 999px;
		background: var(--pv-panel);
		padding: 0.15rem 0.5rem;
		color: var(--pv-text);
		font-size: 0.65rem;
	}

	.rs-pref-preview-body {
		display: flex;
		min-height: 7.5rem;
	}

	.rs-pref-preview-rail {
		display: flex;
		width: 2.75rem;
		flex-direction: column;
		align-items: center;
		gap: 0.45rem;
		border-right: 1px solid var(--pv-border);
		background: var(--pv-rail);
		padding: 0.75rem 0;
	}

	.rs-pref-preview-rail span {
		height: 1rem;
		width: 1rem;
		border-radius: 0.35rem;
		background: var(--pv-panel);
		border: 1px solid var(--pv-border);
	}

	.rs-pref-preview-rail span:first-child {
		border-color: var(--pv-accent);
		background: var(--pv-accent-soft);
	}

	.rs-pref-preview-main {
		flex: 1;
		padding: 0.75rem 0.9rem;
	}

	.rs-pref-preview-heading {
		font-size: 0.8rem;
		font-weight: 600;
		color: var(--pv-text);
	}

	.rs-pref-preview-line {
		margin-top: 0.55rem;
		height: 0.4rem;
		width: 72%;
		border-radius: 999px;
		background: var(--pv-border);
	}

	.rs-pref-preview-line-short {
		width: 46%;
	}

	.rs-pref-preview-actions {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 0.5rem;
		margin-top: 0.85rem;
	}

	.rs-pref-preview-button,
	.rs-pref-preview-pill {
		display: inline-flex;
		align-items: center;
		border-radius: 0.45rem;
		padding: 0.25rem 0.55rem;
		font-size: 0.65rem;
		font-weight: 600;
	}

	.rs-pref-preview-button {
		background: var(--pv-accent);
		color: var(--pv-accent-foreground);
	}

	.rs-pref-preview-pill {
		border: 1px solid var(--pv-border);
		background: var(--pv-accent-soft);
		color: var(--pv-text);
	}

	.rs-theme-option {
		position: relative;
		display: flex;
		cursor: pointer;
		flex-direction: column;
		border: 1px solid var(--rs-border);
		border-radius: 0.75rem;
		background: var(--rs-surface-2);
		padding: 0.75rem;
		transition:
			border-color 140ms ease,
			background-color 140ms ease;
	}

	.rs-theme-option:hover {
		border-color: var(--rs-border-strong);
	}

	.rs-theme-option[data-selected='true'] {
		border-color: var(--rs-primary);
		background: var(--rs-primary-soft);
	}

	.rs-theme-option:focus-within {
		outline: 2px solid var(--rs-focus);
		outline-offset: 2px;
	}

	.rs-theme-option input {
		position: absolute;
		height: 1px;
		width: 1px;
		margin: -1px;
		overflow: hidden;
		clip: rect(0, 0, 0, 0);
		white-space: nowrap;
		border: 0;
	}

	.rs-accent-swatch {
		height: 2rem;
		width: 2rem;
		flex-shrink: 0;
		border: 1px solid var(--rs-border-strong);
		border-radius: var(--rs-radius-md);
		background-color: var(--rs-surface-2);
		background-image: linear-gradient(
			135deg,
			transparent 44%,
			var(--rs-border-strong) 44%,
			var(--rs-border-strong) 56%,
			transparent 56%
		);
	}

	.rs-accent-swatch[data-has-accent='true'] {
		background-image: none;
	}
</style>
