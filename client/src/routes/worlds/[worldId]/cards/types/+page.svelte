<script lang="ts">
	import { readCardResource } from '#lib/cards/read-cache.ts';
	import { afterNavigate } from '$app/navigation';
	import { resolve } from '$app/paths';
	import { page } from '$app/state';
	import { onMount } from 'svelte';
	import {
		CardApiError,
		archiveCardTemplate,
		archiveCardType,
		createCardTemplate,
		createCardType,
		etagForCardTemplate,
		etagForCardType,
		getCardTemplate,
		getCardType,
		listCardTemplates,
		listCardTypes,
		listSystemCardTemplates,
		reactivateCardTemplate,
		reactivateCardType,
		updateCardTemplate,
		updateCardType,
		type CardCapabilities,
		type CardSubtype,
		type CardTemplate,
		type CardType,
		type SystemCardTemplate
	} from '#lib/api/cards.ts';
	import { getWorld as fetchWorld, type World } from '#lib/api/worlds.ts';
	import {
		cardTemplateCreateDraftKey,
		cardTemplateEditDraftKey,
		cardTypeCreateDraftKey,
		cardTypeEditDraftKey,
		readCardDraft,
		removeCardDraft,
		writeCardDraft
	} from '#lib/cards/drafts.ts';
	import { cardPropertyDisplay } from '#lib/cards/form.ts';
	import {
		buildCardTemplatePatch,
		buildCreateCardTemplateRequest,
		buildDuplicateSystemCardTemplateRequest,
		cardTemplateToForm,
		duplicateTemplateForm,
		emptyCardTemplateForm,
		isCardTemplateFormPristine,
		mapCardTemplateFieldErrors,
		normalizeCardTemplateForm,
		systemTemplateType,
		validateCardTemplateForm,
		type CardTemplateFormValues
	} from '#lib/cards/templates.ts';
	import {
		cardErrorText,
		isCardConflict,
		isCardOfflineError,
		operationErrorMessage,
		toCardPageError,
		type PageErrorState
	} from '#lib/cards/errors.ts';
	import {
		buildCardTypePatch,
		cardTypeFormToRequest,
		cardTypeToForm,
		emptyCardTypeForm,
		emptyPropertyDefinitionFormValue,
		emptySubtypeFormValue,
		isCardTypeFormPristine,
		mapCardTypeFieldErrors,
		normalizeCardTypeForm,
		PROPERTY_KINDS,
		propertyKindLabel,
		validateCardTypeForm,
		type CardTypeFormValues
	} from '#lib/cards/types.ts';
	import { formatCardTimestamp, stableStringify } from '#lib/cards/util.ts';
	import type { PageProps } from './$types';
	import BlockList from '#lib/components/cards/BlockList.svelte';
	import CardTemplateFormFields from '#lib/components/cards/CardTemplateFormFields.svelte';
	import Modal from '#lib/components/Modal.svelte';

	let { data }: PageProps = $props();

	let worldId = $derived(page.params.worldId ?? '');
	let world = $state<World | null>(null);
	let types = $state<CardType[]>([]);
	let loading = $state(true);
	let loadError = $state<PageErrorState | null>(null);
	let loadedKey: string | null = null;
	let requestSeq = 0;

	let templates = $state<CardTemplate[]>([]);
	let templatesLoading = $state(false);
	let cachedCatalog = $state(false);
	let templateLoadError = $state<string | null>(null);
	let reactivatingTemplateId = $state<string | null>(null);

	let systemTemplates = $state<SystemCardTemplate[]>([]);
	let systemTemplatesLoading = $state(false);
	let systemTemplateLoadError = $state<string | null>(null);
	let duplicatingSystemTemplateId = $state<string | null>(null);
	let systemTemplateActionError = $state<{
		templateId: string;
		message: string;
	} | null>(null);

	let systemTemplateViewOpen = $state(false);
	let systemTemplateView = $state<SystemCardTemplate | null>(null);

	let templateFormOpen = $state(false);
	let templateFormMode = $state<'create' | 'edit'>('create');
	let templateFormTypeId = $state('');
	let templateEditingId = $state<string | null>(null);
	let templateEditing = $state<CardTemplate | null>(null);
	let templateForm = $state<CardTemplateFormValues>(emptyCardTemplateForm());
	let templateBaselineJson = $state('');
	let templateFieldErrors = $state<Record<string, string>>({});
	let templateGeneralError = $state<string | null>(null);
	let templateConflictMessage = $state<string | null>(null);
	let templateSaving = $state(false);
	let templateLoadingForm = $state(false);
	let templateDraftReady = $state(false);
	let templateDraftKey = $state('');
	let templateDraftRestored = $state(false);
	let templateDraftPending = $state(false);
	let templateDraftUpdatedAt = $state<string | null>(null);
	let templateCapturedEtag = $state('');
	let templateDraftCopied = $state(false);
	let templateDraftCopyError = $state<string | null>(null);
	let templateFormNotice = $state<string | null>(null);

	let templateViewOpen = $state(false);
	let templateView = $state<CardTemplate | null>(null);
	let templateViewLoading = $state(false);
	let templateViewError = $state<string | null>(null);
	let templateViewSeq = 0;

	let archiveTemplateOpen = $state(false);
	let archiveTemplateTarget = $state<CardTemplate | null>(null);
	let archiveTemplateEtag = $state('');
	let archiveTemplateError = $state<string | null>(null);
	let archiveTemplateConflict = $state(false);
	let archiveTemplateArchiving = $state(false);

	let capabilities = $state<CardCapabilities>({
		canCreate: null,
		canUpdate: null,
		canDelete: null,
		canManageTypes: null
	});
	let permissionDenied = $state(false);
	let pageAlert = $state<string | null>(null);
	let pageStatus = $state<string | null>(null);

	let formOpen = $state(false);
	let formMode = $state<'create' | 'edit'>('create');
	let editingTypeId = $state<string | null>(null);
	let editingType = $state<CardType | null>(null);
	let form = $state<CardTypeFormValues>(emptyCardTypeForm());
	let baselineJson = $state('');
	let fieldErrors = $state<Record<string, string>>({});
	let generalError = $state<string | null>(null);
	let conflictMessage = $state<string | null>(null);
	let saving = $state(false);
	let loadingForm = $state(false);

	let draftReady = $state(false);
	let draftKey = $state('');
	let draftRestored = $state(false);
	let draftPending = $state(false);
	let draftUpdatedAt = $state<string | null>(null);
	let capturedEtag = $state('');
	let draftCopied = $state(false);
	let draftCopyError = $state<string | null>(null);
	let formNotice = $state<string | null>(null);

	let archiveTarget = $state<CardType | null>(null);
	let archiveEtag = $state('');
	let archiveOpen = $state(false);
	let archiving = $state(false);
	let archiveError = $state<string | null>(null);
	let archiveConflict = $state(false);

	let subtypeArchiveTarget = $state<{ type: CardType; subtype: CardSubtype } | null>(null);
	let subtypeArchiveEtag = $state('');
	let subtypeArchiveOpen = $state(false);
	let subtypeArchiving = $state(false);
	let subtypeArchiveError = $state<string | null>(null);
	let subtypeArchiveConflict = $state(false);
	let subtypeReactivatingId = $state<string | null>(null);
	let reactivatingTypeId = $state<string | null>(null);

	let canManage = $derived(
		!cachedCatalog &&
			!permissionDenied &&
			(capabilities.canManageTypes ??
				(Boolean(world) &&
					(data.session.isSuperAdmin || data.session.account?.id === world?.ownerAccountId)))
	);
	let activeTypes = $derived(types.filter((type) => type.status !== 'archived'));
	let archivedTypes = $derived(
		canManage ? types.filter((type) => type.scope !== 'system' && type.status === 'archived') : []
	);
	let activeFormSubtypeCount = $derived(
		form.subtypes.filter((subtype) => subtype.status !== 'archived').length
	);
	let archivedFormSubtypeCount = $derived(
		form.subtypes.filter((subtype) => subtype.status === 'archived').length
	);
	let typeActionBusy = $derived(
		Boolean(
			loadingForm ||
			saving ||
			archiving ||
			subtypeArchiving ||
			subtypeReactivatingId ||
			reactivatingTypeId
		)
	);
	let activeTemplates = $derived(
		templates.filter(
			(template) =>
				template.status === 'active' &&
				types.some((type) => type.id === template.typeId && type.status !== 'archived')
		)
	);
	let activeUntypedTemplates = $derived(
		templates.filter((template) => template.status === 'active' && template.typeId === null)
	);
	let archivedTemplates = $derived(
		canManage ? templates.filter((template) => template.status === 'archived') : []
	);
	let templateFormType = $derived(
		types.find((type) => type.id === templateForm.typeId.trim()) ?? null
	);
	let templateActionBusy = $derived(
		Boolean(
			templateLoadingForm || templateSaving || archiveTemplateArchiving || reactivatingTemplateId
		)
	);
	function activeTypeTemplates(typeId: string): CardTemplate[] {
		return activeTemplates.filter((template) => template.typeId === typeId);
	}

	function subtypeName(type: CardType | undefined, subtypeId: string | null | undefined): string {
		if (!type || !subtypeId) return 'No subtype';
		const subtype = type.subtypes.find((entry) => entry.id === subtypeId);
		return subtype ? subtype.name : 'Unavailable subtype';
	}

	function templateTypeName(template: CardTemplate): string {
		if (template.typeId === null) return 'Untyped';
		return types.find((type) => type.id === template.typeId)?.name ?? 'Unavailable type';
	}

	function templateSubtypeLabel(template: CardTemplate): string {
		if (!template.typeId || !template.subtypeId) return 'No subtype';
		const type = types.find((entry) => entry.id === template.typeId);
		return subtypeName(type, template.subtypeId);
	}

	function templatePropertyEntries(template: CardTemplate): {
		key: string;
		label: string;
		value: string;
	}[] {
		const type =
			template.typeId === null
				? null
				: (types.find((entry) => entry.id === template.typeId) ?? null);
		const definitions = type?.propertyDefinitions ?? [];
		const entries = definitions.map((definition) => ({
			key: definition.key,
			label: definition.label,
			value: cardPropertyDisplay(template.propertyValues?.[definition.key])
		}));
		const known = new Set(definitions.map((definition) => definition.key));
		for (const [key, value] of Object.entries(template.propertyValues ?? {})) {
			if (!known.has(key)) {
				entries.push({ key, label: key, value: cardPropertyDisplay(value) });
			}
		}
		return entries;
	}

	function systemTemplateTypeLabel(template: SystemCardTemplate): string {
		if (template.typeKey === null) return 'Untyped';
		return systemTemplateType(types, template.typeKey)?.name ?? template.typeKey;
	}

	function systemTemplateSubtypeLabel(template: SystemCardTemplate): string {
		if (template.typeKey === null) return 'No subtype';
		return template.subtypeKey ?? 'No subtype';
	}

	function systemTemplatePropertyEntries(template: SystemCardTemplate): {
		key: string;
		label: string;
		value: string;
	}[] {
		const type = systemTemplateType(types, template.typeKey);
		const definitions = type?.propertyDefinitions ?? [];
		const entries = definitions.map((definition) => ({
			key: definition.key,
			label: definition.label,
			value: cardPropertyDisplay(template.propertyValues?.[definition.key])
		}));
		const known = new Set(definitions.map((definition) => definition.key));
		for (const [key, value] of Object.entries(template.propertyValues ?? {})) {
			if (!known.has(key)) {
				entries.push({ key, label: key, value: cardPropertyDisplay(value) });
			}
		}
		return entries;
	}

	function mergeCapabilities(current: CardCapabilities, next: CardCapabilities): CardCapabilities {
		return {
			canCreate: next.canCreate ?? current.canCreate,
			canUpdate: next.canUpdate ?? current.canUpdate,
			canDelete: next.canDelete ?? current.canDelete,
			canManageTypes: next.canManageTypes ?? current.canManageTypes
		};
	}

	function formSnapshot(): CardTypeFormValues {
		return JSON.parse(JSON.stringify(form)) as CardTypeFormValues;
	}

	function syncDraft() {
		if (!draftReady || !draftKey) return;
		const serialized = JSON.stringify(form);
		void capturedEtag;
		const pendingValue = draftPending;
		if (serialized === baselineJson) {
			void removeCardDraft(draftKey);
			return;
		}
		const dataValue = JSON.parse(serialized) as CardTypeFormValues;
		void writeCardDraft({
			key: draftKey,
			updatedAt: new Date().toISOString(),
			data: dataValue,
			pending: pendingValue,
			baseEtag: capturedEtag
		});
	}

	$effect(syncDraft);

	function templateFormSnapshot(): CardTemplateFormValues {
		return JSON.parse(JSON.stringify(templateForm)) as CardTemplateFormValues;
	}

	function syncTemplateDraft() {
		if (!templateDraftReady || !templateDraftKey) return;
		const serialized = JSON.stringify(templateForm);
		void templateCapturedEtag;
		const pendingValue = templateDraftPending;
		if (serialized === templateBaselineJson) {
			void removeCardDraft(templateDraftKey);
			return;
		}
		const dataValue = JSON.parse(serialized) as CardTemplateFormValues;
		void writeCardDraft({
			key: templateDraftKey,
			updatedAt: new Date().toISOString(),
			data: dataValue,
			pending: pendingValue,
			baseEtag: templateCapturedEtag
		});
	}

	$effect(syncTemplateDraft);

	async function persistTemplateDraft() {
		if (!templateDraftReady || !templateDraftKey) return;
		await writeCardDraft({
			key: templateDraftKey,
			updatedAt: new Date().toISOString(),
			data: templateFormSnapshot(),
			pending: templateDraftPending,
			baseEtag: templateCapturedEtag
		});
	}

	async function persistFormDraft() {
		if (!draftReady || !draftKey) return;
		await writeCardDraft({
			key: draftKey,
			updatedAt: new Date().toISOString(),
			data: formSnapshot(),
			pending: draftPending,
			baseEtag: capturedEtag
		});
	}

	async function refreshTypes(id: string, seq = requestSeq) {
		const result = await listCardTypes(id, { includeArchived: true });
		if (seq !== requestSeq) return;
		types = result.items;
		capabilities = mergeCapabilities(capabilities, result.capabilities);
	}

	async function restoreDraftOnLoad(
		id: string,
		seq: number,
		loadedTypes: CardType[],
		loadedTemplates: CardTemplate[]
	) {
		const createKey = cardTypeCreateDraftKey(id);
		const createDraft = await readCardDraft<CardTypeFormValues>(createKey);
		if (seq !== requestSeq) return;
		if (createDraft && createDraft.data) {
			const normalized = normalizeCardTypeForm(createDraft.data);
			if (!isCardTypeFormPristine(normalized)) {
				formMode = 'create';
				editingTypeId = null;
				editingType = null;
				form = normalized;
				baselineJson = JSON.stringify(emptyCardTypeForm());
				capturedEtag = '';
				draftKey = createKey;
				draftRestored = true;
				draftPending = Boolean(createDraft.pending);
				draftUpdatedAt = createDraft.updatedAt ?? null;
				fieldErrors = {};
				generalError = createDraft.pending
					? 'Pending Card type draft restored from this browser — it has not been saved to the server.'
					: null;
				conflictMessage = null;
				formOpen = true;
				draftReady = true;
				return;
			}
		}
		for (const type of loadedTypes) {
			if (type.scope === 'system') continue;
			const key = cardTypeEditDraftKey(id, type.id);
			const draft = await readCardDraft<CardTypeFormValues>(key);
			if (seq !== requestSeq) return;
			if (!draft || !draft.data) continue;
			const serverForm = cardTypeToForm(type);
			const normalized = normalizeCardTypeForm(draft.data);
			if (stableStringify(normalized) === stableStringify(serverForm)) continue;
			formMode = 'edit';
			editingTypeId = type.id;
			editingType = type;
			form = normalized;
			baselineJson = JSON.stringify(serverForm);
			capturedEtag = draft.baseEtag || etagForCardType(type);
			draftKey = key;
			draftRestored = true;
			draftPending = Boolean(draft.pending);
			draftUpdatedAt = draft.updatedAt ?? null;
			fieldErrors = {};
			generalError = draft.pending
				? 'Pending Card type draft restored from this browser — it has not been saved to the server.'
				: null;
			conflictMessage = null;
			formOpen = true;
			draftReady = true;
			return;
		}

		for (const type of loadedTypes) {
			const key = cardTemplateCreateDraftKey(id, type.id);
			const draft = await readCardDraft<CardTemplateFormValues>(key);
			if (seq !== requestSeq) return;
			if (!draft || !draft.data) continue;
			const normalized = normalizeCardTemplateForm(draft.data);
			if (isCardTemplateFormPristine(normalized)) continue;
			if (!normalized.typeId && type.id) normalized.typeId = type.id;
			if (!canManage || type.status === 'archived') continue;
			resetTemplateFormState();
			templateFormMode = 'create';
			templateFormTypeId = type.id;
			templateEditingId = null;
			templateEditing = null;
			templateForm = normalized;
			templateBaselineJson = JSON.stringify({ ...emptyCardTemplateForm(), typeId: type.id });
			templateCapturedEtag = '';
			templateDraftKey = key;
			templateDraftRestored = true;
			templateDraftPending = Boolean(draft.pending);
			templateDraftUpdatedAt = draft.updatedAt ?? null;
			templateFieldErrors = {};
			templateGeneralError = draft.pending
				? 'Pending Card template draft restored from this browser — it has not been saved to the server.'
				: null;
			templateConflictMessage = null;
			templateFormOpen = true;
			templateDraftReady = true;
			formOpen = false;
			return;
		}
		if (canManage) {
			const key = cardTemplateCreateDraftKey(id, null);
			const draft = await readCardDraft<CardTemplateFormValues>(key);
			if (seq !== requestSeq) return;
			if (draft && draft.data) {
				const normalized = normalizeCardTemplateForm(draft.data);
				if (!isCardTemplateFormPristine(normalized)) {
					resetTemplateFormState();
					templateFormMode = 'create';
					templateFormTypeId = '';
					templateEditingId = null;
					templateEditing = null;
					templateForm = { ...normalized, typeId: '' };
					templateBaselineJson = JSON.stringify(emptyCardTemplateForm());
					templateCapturedEtag = '';
					templateDraftKey = key;
					templateDraftRestored = true;
					templateDraftPending = Boolean(draft.pending);
					templateDraftUpdatedAt = draft.updatedAt ?? null;
					templateFieldErrors = {};
					templateGeneralError = draft.pending
						? 'Pending Card template draft restored from this browser — it has not been saved to the server.'
						: null;
					templateConflictMessage = null;
					templateFormOpen = true;
					templateDraftReady = true;
					formOpen = false;
					return;
				}
			}
		}
		for (const template of loadedTemplates) {
			if (!canManage || template.status !== 'active') continue;
			const type =
				template.typeId === null
					? null
					: (loadedTypes.find((entry) => entry.id === template.typeId) ?? null);
			if (template.typeId !== null && !type) continue;
			const key = cardTemplateEditDraftKey(id, template.id);
			const draft = await readCardDraft<CardTemplateFormValues>(key);
			if (seq !== requestSeq) return;
			if (!draft || !draft.data) continue;
			const serverForm = cardTemplateToForm(template, type);
			const normalized = normalizeCardTemplateForm(draft.data);
			if (stableStringify(normalized) === stableStringify(serverForm)) continue;
			resetTemplateFormState();
			templateFormMode = 'edit';
			templateFormTypeId = type?.id ?? '';
			templateEditingId = template.id;
			templateEditing = template;
			templateForm = normalized;
			templateBaselineJson = JSON.stringify(serverForm);
			const serverEtag = etagForCardTemplate(template);
			templateCapturedEtag = draft.baseEtag || serverEtag;
			templateDraftKey = key;
			templateDraftRestored = true;
			templateDraftPending = Boolean(draft.pending);
			templateDraftUpdatedAt = draft.updatedAt ?? null;
			templateFieldErrors = {};
			templateGeneralError = draft.pending
				? 'Pending Card template draft restored from this browser — it has not been saved to the server.'
				: templateCapturedEtag !== serverEtag
					? 'Draft restored from this browser against an older server version. Saving uses the captured version and reports a conflict instead of overwriting newer changes.'
					: null;
			templateConflictMessage = null;
			templateFormOpen = true;
			templateDraftReady = true;
			formOpen = false;
			return;
		}
	}

	async function loadPage(id: string) {
		const seq = ++requestSeq;
		loading = true;
		cachedCatalog = false;
		loadError = null;
		permissionDenied = false;
		pageAlert = null;
		pageStatus = null;
		world = null;
		types = [];
		templates = [];
		templatesLoading = true;
		templateLoadError = null;
		systemTemplates = [];
		systemTemplatesLoading = true;
		systemTemplateLoadError = null;
		duplicatingSystemTemplateId = null;
		systemTemplateActionError = null;
		systemTemplateViewOpen = false;
		systemTemplateView = null;
		resetTemplateFormState();
		templateViewSeq += 1;
		templateViewOpen = false;
		templateView = null;
		archiveTemplateOpen = false;
		archiveTemplateTarget = null;
		formOpen = false;
		draftReady = false;
		draftKey = '';
		capabilities = {
			canCreate: null,
			canUpdate: null,
			canDelete: null,
			canManageTypes: null
		};
		try {
			const account = data.session.account?.id;
			const [worldRead, typeRead, templateOutcome, systemTemplateOutcome] = await Promise.all([
				readCardResource(account, id, ['world'], () => fetchWorld(id)),
				readCardResource(account, id, ['types', 'with-archived'], () =>
					listCardTypes(id, { includeArchived: true })
				),
				readCardResource(account, id, ['templates', 'with-archived'], () =>
					listCardTemplates(id, { includeArchived: true })
				).then(
					(read) => ({ read, error: null }),
					(error: unknown) => ({ read: null, error })
				),
				readCardResource(account, id, ['system-templates'], listSystemCardTemplates).then(
					(read) => ({ read, error: null }),
					(error: unknown) => ({ read: null, error })
				)
			]);
			const worldResult = worldRead.value;
			const typesResult = typeRead.value;
			if (seq !== requestSeq) return;
			cachedCatalog = Boolean(
				worldRead.cached ||
				typeRead.cached ||
				templateOutcome.read?.cached ||
				systemTemplateOutcome.read?.cached
			);
			world = worldResult.world;
			types = typesResult.items;
			capabilities = mergeCapabilities(capabilities, typesResult.capabilities);
			if (templateOutcome.read) {
				templates = templateOutcome.read.value.items;
				capabilities = mergeCapabilities(capabilities, templateOutcome.read.value.capabilities);
			} else {
				templates = [];
				templateLoadError = `Unable to load Card templates. ${cardErrorText(templateOutcome.error)}`;
			}
			if (systemTemplateOutcome.read) {
				systemTemplates = systemTemplateOutcome.read.value.items;
				systemTemplateLoadError = null;
			} else {
				systemTemplates = [];
				systemTemplateLoadError = `Unable to load system Card templates. ${cardErrorText(systemTemplateOutcome.error)}`;
			}
			if (!cachedCatalog) {
				const editTemplateId = page.url.searchParams.get('editTemplate');
				if (!editTemplateId) {
					await restoreDraftOnLoad(id, seq, types, templates);
				} else {
					const template = templates.find((entry) => entry.id === editTemplateId);
					if (template && canManage) {
						await openEditTemplateForm(template);
					} else {
						pageAlert = 'The requested Card template editor is unavailable.';
					}
				}
			}
		} catch (error) {
			if (seq !== requestSeq) return;
			loadError = toCardPageError(error, 'Unable to load Card types', 'World not found');
		} finally {
			if (seq === requestSeq) {
				loading = false;
				templatesLoading = false;
				systemTemplatesLoading = false;
			}
		}
	}

	async function reloadSystemTemplates() {
		if (systemTemplatesLoading) return;
		const seq = requestSeq;
		systemTemplatesLoading = true;
		systemTemplateLoadError = null;
		try {
			const result = await listSystemCardTemplates();
			if (seq !== requestSeq) return;
			systemTemplates = result.items;
		} catch (error) {
			if (seq !== requestSeq) return;
			systemTemplateLoadError = `Unable to load system Card templates. ${cardErrorText(error)}`;
		} finally {
			if (seq === requestSeq) systemTemplatesLoading = false;
		}
	}

	async function reloadTemplates() {
		if (!worldId || templatesLoading) return;
		const seq = requestSeq;
		templatesLoading = true;
		templateLoadError = null;
		try {
			const result = await listCardTemplates(worldId, { includeArchived: true });
			if (seq !== requestSeq) return;
			templates = result.items;
			capabilities = mergeCapabilities(capabilities, result.capabilities);
		} catch (error) {
			if (seq !== requestSeq) return;
			templateLoadError = `Unable to load Card templates. ${cardErrorText(error)}`;
		} finally {
			if (seq === requestSeq) templatesLoading = false;
		}
	}

	async function refreshTemplates(id: string, seq = requestSeq) {
		const result = await listCardTemplates(id, { includeArchived: true });
		if (seq !== requestSeq) return;
		templates = result.items;
		capabilities = mergeCapabilities(capabilities, result.capabilities);
		templateLoadError = null;
	}

	function syncRoute() {
		const id = page.params.worldId;
		if (!id || id === loadedKey) return;
		loadedKey = id;
		void loadPage(id);
	}

	onMount(() => {
		syncRoute();
	});

	afterNavigate(() => {
		syncRoute();
	});

	function describedBy(...ids: (string | false | null | undefined)[]): string | undefined {
		const present = ids.filter((value): value is string => Boolean(value));
		return present.length > 0 ? present.join(' ') : undefined;
	}

	function resetFormState() {
		draftReady = false;
		draftKey = '';
		formOpen = false;
		formMode = 'create';
		editingTypeId = null;
		editingType = null;
		form = emptyCardTypeForm();
		baselineJson = '';
		fieldErrors = {};
		generalError = null;
		conflictMessage = null;
		draftRestored = false;
		draftPending = false;
		draftUpdatedAt = null;
		draftCopied = false;
		draftCopyError = null;
		formNotice = null;
		capturedEtag = '';
	}

	function closeForm() {
		if (saving) return;
		resetFormState();
	}

	async function openCreateForm() {
		if (!canManage || loadingForm) return;
		pageAlert = null;
		pageStatus = null;
		loadingForm = true;
		try {
			closeForm();
			formMode = 'create';
			editingTypeId = null;
			editingType = null;
			form = emptyCardTypeForm();
			baselineJson = JSON.stringify(emptyCardTypeForm());
			capturedEtag = '';
			draftKey = cardTypeCreateDraftKey(worldId);
			const saved = await readCardDraft<CardTypeFormValues>(draftKey);
			if (saved && saved.data) {
				const normalized = normalizeCardTypeForm(saved.data);
				if (!isCardTypeFormPristine(normalized)) {
					form = normalized;
					draftRestored = true;
					draftPending = Boolean(saved.pending);
					draftUpdatedAt = saved.updatedAt ?? null;
					if (draftPending) {
						generalError =
							'Pending Card type draft restored from this browser — it has not been saved to the server.';
					}
				}
			}
			formOpen = true;
			draftReady = true;
		} finally {
			loadingForm = false;
		}
	}

	async function openEditForm(type: CardType) {
		if (!canManage || type.scope === 'system' || loadingForm || saving) return;
		pageAlert = null;
		pageStatus = null;
		loadingForm = true;
		try {
			const result = await getCardType(worldId, type.id);
			capabilities = mergeCapabilities(capabilities, result.capabilities);
			const latest = result.cardType;
			const serverEtag = etagForCardType(latest, result.etag);
			draftReady = false;
			draftKey = '';
			formMode = 'edit';
			editingTypeId = latest.id;
			editingType = latest;
			form = cardTypeToForm(latest);
			baselineJson = JSON.stringify(form);
			capturedEtag = serverEtag;
			fieldErrors = {};
			generalError = null;
			conflictMessage = null;
			draftRestored = false;
			draftPending = false;
			draftUpdatedAt = null;
			draftCopied = false;
			draftCopyError = null;
			formNotice = null;
			draftKey = cardTypeEditDraftKey(worldId, latest.id);
			const saved = await readCardDraft<CardTypeFormValues>(draftKey);
			if (saved && saved.data) {
				const normalized = normalizeCardTypeForm(saved.data);
				if (stableStringify(normalized) !== stableStringify(cardTypeToForm(latest))) {
					form = normalized;
					capturedEtag = saved.baseEtag || serverEtag;
					draftRestored = true;
					draftPending = Boolean(saved.pending);
					draftUpdatedAt = saved.updatedAt ?? null;
					if (draftPending) {
						generalError =
							'Pending Card type draft restored from this browser — it has not been saved to the server.';
					} else if (capturedEtag !== serverEtag) {
						generalError =
							'Draft restored from this browser against an older server version. Saving uses the captured version and reports a conflict instead of overwriting newer changes.';
					}
				}
			}
			formOpen = true;
			draftReady = true;
		} catch (error) {
			pageAlert = cardErrorText(error);
			if (error instanceof CardApiError && error.status === 403) permissionDenied = true;
		} finally {
			loadingForm = false;
		}
	}

	function clearSubtypeErrors() {
		const next: Record<string, string> = {};
		for (const [key, message] of Object.entries(fieldErrors)) {
			if (key === 'subtypes' || key.startsWith('subtype.')) continue;
			next[key] = message;
		}
		fieldErrors = next;
	}

	function addSubtype() {
		if (activeFormSubtypeCount >= 100) return;
		clearSubtypeErrors();
		const firstArchived = form.subtypes.findIndex((subtype) => subtype.status === 'archived');
		if (firstArchived === -1) {
			form.subtypes = [...form.subtypes, emptySubtypeFormValue()];
		} else {
			form.subtypes = [
				...form.subtypes.slice(0, firstArchived),
				emptySubtypeFormValue(),
				...form.subtypes.slice(firstArchived)
			];
		}
	}

	function removeSubtype(index: number) {
		if (form.subtypes[index]?.status === 'archived') return;
		clearSubtypeErrors();
		form.subtypes = form.subtypes.filter((_, current) => current !== index);
	}

	function reactivateSubtypeRow(index: number) {
		const row = form.subtypes[index];
		if (!row || row.status !== 'archived') return;
		if (activeFormSubtypeCount >= 100) {
			fieldErrors = {
				...fieldErrors,
				subtypes: 'A Card type may define at most 100 active subtypes.'
			};
			return;
		}
		clearSubtypeErrors();
		const remaining = form.subtypes.filter((_, current) => current !== index);
		const reactivated = { ...row, status: 'active' as const };
		const firstArchived = remaining.findIndex((subtype) => subtype.status === 'archived');
		if (firstArchived === -1) {
			form.subtypes = [...remaining, reactivated];
		} else {
			form.subtypes = [
				...remaining.slice(0, firstArchived),
				reactivated,
				...remaining.slice(firstArchived)
			];
		}
	}

	function addProperty() {
		if (form.propertyDefinitions.length >= 200) return;
		form.propertyDefinitions = [...form.propertyDefinitions, emptyPropertyDefinitionFormValue()];
	}

	function removeProperty(index: number) {
		form.propertyDefinitions = form.propertyDefinitions.filter((_, current) => current !== index);
	}

	async function discardFormDraft() {
		if (saving || !formOpen || !draftKey) return;
		if (formMode === 'edit' && editingType) {
			const serverForm = cardTypeToForm(editingType);
			draftReady = false;
			form = serverForm;
			baselineJson = JSON.stringify(serverForm);
			capturedEtag = etagForCardType(editingType);
			fieldErrors = {};
			generalError = null;
			conflictMessage = null;
			draftRestored = false;
			draftPending = false;
			draftUpdatedAt = null;
			draftCopied = false;
			draftCopyError = null;
			formNotice = 'Local draft discarded. The form shows the last loaded server version.';
			await removeCardDraft(draftKey);
			draftReady = true;
		} else {
			draftReady = false;
			form = emptyCardTypeForm();
			baselineJson = JSON.stringify(form);
			fieldErrors = {};
			generalError = null;
			conflictMessage = null;
			draftRestored = false;
			draftPending = false;
			draftUpdatedAt = null;
			draftCopied = false;
			draftCopyError = null;
			capturedEtag = '';
			formNotice = 'Local draft discarded.';
			await removeCardDraft(draftKey);
			draftReady = true;
		}
	}

	async function copyFormDraft() {
		draftCopied = false;
		draftCopyError = null;
		const draft = {
			worldId,
			mode: formMode,
			typeId: editingTypeId,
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

	async function reloadFormLatest() {
		if (!editingTypeId || saving) return;
		try {
			const result = await getCardType(worldId, editingTypeId);
			capabilities = mergeCapabilities(capabilities, result.capabilities);
			const latest = result.cardType;
			draftReady = false;
			editingType = latest;
			types = types.map((entry) => (entry.id === latest.id ? latest : entry));
			const serverForm = cardTypeToForm(latest);
			form = serverForm;
			baselineJson = JSON.stringify(serverForm);
			capturedEtag = etagForCardType(latest, result.etag);
			fieldErrors = {};
			generalError = null;
			conflictMessage = null;
			draftRestored = false;
			draftPending = false;
			draftUpdatedAt = null;
			draftCopied = false;
			draftCopyError = null;
			await removeCardDraft(draftKey);
			formNotice = 'Loaded the latest server version and discarded the local draft.';
			draftReady = true;
		} catch (error) {
			generalError = cardErrorText(error);
		}
	}

	function dismissFormConflict() {
		conflictMessage = null;
	}

	async function submitForm(event: SubmitEvent) {
		event.preventDefault();
		if (saving || !worldId || editingType?.scope === 'system') return;

		generalError = null;
		conflictMessage = null;
		draftCopied = false;
		draftCopyError = null;
		formNotice = null;

		const validation = validateCardTypeForm(form);
		fieldErrors = validation;
		if (Object.keys(validation).length > 0) {
			await persistFormDraft();
			return;
		}

		await persistFormDraft();
		saving = true;
		try {
			if (formMode === 'create') {
				const result = await createCardType(worldId, cardTypeFormToRequest(form));
				draftReady = false;
				await removeCardDraft(draftKey);
				types = [...types.filter((entry) => entry.id !== result.cardType.id), result.cardType];
				capabilities = mergeCapabilities(capabilities, result.capabilities);
				const createdName = result.cardType.name;
				resetFormState();
				pageStatus = `Card type "${createdName}" created.`;
			} else if (editingTypeId && editingType) {
				const patch = buildCardTypePatch(form, editingType);
				if (Object.keys(patch).length === 0) {
					generalError = 'No changes to save. Edit the Card type before saving.';
					return;
				}
				const result = await updateCardType(
					worldId,
					editingTypeId,
					patch,
					capturedEtag || etagForCardType(editingType)
				);
				draftReady = false;
				await removeCardDraft(draftKey);
				types = types.map((entry) => (entry.id === result.cardType.id ? result.cardType : entry));
				capabilities = mergeCapabilities(capabilities, result.capabilities);
				const updatedName = result.cardType.name;
				resetFormState();
				pageStatus = `Card type "${updatedName}" updated.`;
			}
		} catch (error) {
			if (error instanceof CardApiError) {
				const { mapped, unmapped } = mapCardTypeFieldErrors(error.fieldErrors);
				fieldErrors = mapped;
				if (isCardConflict(error)) {
					conflictMessage = cardErrorText(error);
					if (unmapped.length > 0) generalError = unmapped.join(' ');
				} else if (isCardOfflineError(error)) {
					draftPending = true;
					generalError = `${operationErrorMessage(error, unmapped)} The Card type draft is pending and has not been saved to the server. Retry when the connection returns.`;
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
				await persistFormDraft();
			} else {
				generalError = 'An unexpected error occurred. Try again.';
				await persistFormDraft();
			}
		} finally {
			saving = false;
		}
	}

	async function openArchive(type: CardType) {
		if (!canManage || type.scope === 'system' || archiving) return;
		pageAlert = null;
		pageStatus = null;
		archiveError = null;
		archiveConflict = false;
		try {
			const result = await getCardType(worldId, type.id);
			capabilities = mergeCapabilities(capabilities, result.capabilities);
			archiveTarget = result.cardType;
			archiveEtag = etagForCardType(result.cardType, result.etag);
			archiveOpen = true;
		} catch (error) {
			pageAlert = cardErrorText(error);
			if (error instanceof CardApiError && error.status === 403) permissionDenied = true;
		}
	}

	function closeArchiveDialog() {
		if (archiving) return;
		archiveOpen = false;
		archiveTarget = null;
		archiveEtag = '';
		archiveError = null;
		archiveConflict = false;
	}

	async function reloadArchiveTarget() {
		if (!archiveTarget || archiving) return;
		try {
			const result = await getCardType(worldId, archiveTarget.id);
			capabilities = mergeCapabilities(capabilities, result.capabilities);
			archiveTarget = result.cardType;
			archiveEtag = etagForCardType(result.cardType, result.etag);
			types = types.map((entry) => (entry.id === result.cardType.id ? result.cardType : entry));
			archiveError = null;
			archiveConflict = false;
		} catch (error) {
			archiveError = cardErrorText(error);
		}
	}

	async function confirmArchive() {
		if (!archiveTarget || archiving) return;
		archiving = true;
		archiveError = null;
		archiveConflict = false;
		try {
			await archiveCardType(worldId, archiveTarget.id, archiveEtag);
			const archivedName = archiveTarget.name;
			archiveOpen = false;
			archiveTarget = null;
			archiveEtag = '';
			await refreshTypes(worldId);
			pageStatus = `Card type "${archivedName}" archived. Existing Cards keep their values and classification; reactivate it from Archived Card types to make it selectable again.`;
		} catch (error) {
			if (isCardConflict(error)) {
				archiveConflict = true;
				archiveError = `${cardErrorText(error)} The Card type was not archived. Reload the latest type and try again.`;
			} else {
				archiveError = `${cardErrorText(error)} The Card type was not archived.`;
			}
			if (error instanceof CardApiError && error.status === 403) permissionDenied = true;
		} finally {
			archiving = false;
		}
	}

	function replaceType(updated: CardType) {
		types = types.map((entry) => (entry.id === updated.id ? updated : entry));
		if (editingType?.id === updated.id) editingType = updated;
	}

	async function reactivateType(type: CardType) {
		if (!canManage || type.scope === 'system' || typeActionBusy) return;
		pageAlert = null;
		pageStatus = null;
		reactivatingTypeId = type.id;
		try {
			const latestResult = await getCardType(worldId, type.id);
			capabilities = mergeCapabilities(capabilities, latestResult.capabilities);
			const latest = latestResult.cardType;
			if (latest.status === 'active') {
				replaceType(latest);
				return;
			}
			const result = await reactivateCardType(
				worldId,
				type.id,
				etagForCardType(latest, latestResult.etag)
			);
			capabilities = mergeCapabilities(capabilities, result.capabilities);
			replaceType(result.cardType);
			pageStatus = `Card type "${result.cardType.name}" reactivated. Its active subtypes are selectable again.`;
		} catch (error) {
			pageAlert = `${cardErrorText(error)} The Card type was not reactivated.`;
			if (error instanceof CardApiError && error.status === 403) permissionDenied = true;
			if (
				error instanceof CardApiError &&
				(error.status === 404 || error.status === 409 || error.status === 412)
			) {
				await refreshTypes(worldId).catch(() => undefined);
			}
		} finally {
			reactivatingTypeId = null;
		}
	}

	async function openArchiveSubtype(type: CardType, subtype: CardSubtype) {
		if (!canManage || type.scope === 'system' || typeActionBusy) return;
		pageAlert = null;
		pageStatus = null;
		subtypeArchiveError = null;
		subtypeArchiveConflict = false;
		try {
			const result = await getCardType(worldId, type.id);
			capabilities = mergeCapabilities(capabilities, result.capabilities);
			const latest = result.cardType;
			const latestSubtype = latest.subtypes.find((entry) => entry.id === subtype.id) ?? null;
			if (!latestSubtype) {
				await refreshTypes(worldId);
				pageAlert = 'That subtype was not found on the latest Card type.';
				return;
			}
			if (latestSubtype.status === 'archived') {
				replaceType(latest);
				pageAlert = `Subtype "${latestSubtype.name}" is already archived.`;
				return;
			}
			subtypeArchiveTarget = { type: latest, subtype: latestSubtype };
			subtypeArchiveEtag = etagForCardType(latest, result.etag);
			subtypeArchiveOpen = true;
		} catch (error) {
			pageAlert = cardErrorText(error);
			if (error instanceof CardApiError && error.status === 403) permissionDenied = true;
		}
	}

	function closeSubtypeArchiveDialog() {
		if (subtypeArchiving) return;
		subtypeArchiveOpen = false;
		subtypeArchiveTarget = null;
		subtypeArchiveEtag = '';
		subtypeArchiveError = null;
		subtypeArchiveConflict = false;
	}

	async function reloadSubtypeArchiveTarget() {
		if (!subtypeArchiveTarget || subtypeArchiving) return;
		try {
			const result = await getCardType(worldId, subtypeArchiveTarget.type.id);
			capabilities = mergeCapabilities(capabilities, result.capabilities);
			const latest = result.cardType;
			const latestSubtype =
				latest.subtypes.find((entry) => entry.id === subtypeArchiveTarget?.subtype.id) ?? null;
			if (!latestSubtype || latestSubtype.status === 'archived') {
				replaceType(latest);
				await refreshTypes(worldId);
				subtypeArchiveOpen = false;
				subtypeArchiveTarget = null;
				pageAlert = 'The subtype is already archived in the latest version.';
				return;
			}
			replaceType(latest);
			subtypeArchiveTarget = { type: latest, subtype: latestSubtype };
			subtypeArchiveEtag = etagForCardType(latest, result.etag);
			subtypeArchiveError = null;
			subtypeArchiveConflict = false;
		} catch (error) {
			subtypeArchiveError = cardErrorText(error);
		}
	}

	async function confirmArchiveSubtype() {
		if (!subtypeArchiveTarget || subtypeArchiving) return;
		subtypeArchiving = true;
		subtypeArchiveError = null;
		subtypeArchiveConflict = false;
		try {
			const { type, subtype } = subtypeArchiveTarget;
			const nextSubtypes = type.subtypes
				.filter((entry) => entry.status !== 'archived' && entry.id !== subtype.id)
				.map((entry) => ({ id: entry.id, name: entry.name }));
			const result = await updateCardType(
				worldId,
				type.id,
				{ subtypes: nextSubtypes },
				subtypeArchiveEtag
			);
			capabilities = mergeCapabilities(capabilities, result.capabilities);
			replaceType(result.cardType);
			subtypeArchiveOpen = false;
			subtypeArchiveTarget = null;
			subtypeArchiveEtag = '';
			pageStatus = `Subtype "${subtype.name}" archived. Existing Cards keep their subtype; new assignments cannot use it until it is reactivated.`;
		} catch (error) {
			if (isCardConflict(error)) {
				subtypeArchiveConflict = true;
				subtypeArchiveError = `${cardErrorText(error)} The subtype was not archived. Reload the latest type and try again.`;
			} else {
				subtypeArchiveError = `${cardErrorText(error)} The subtype was not archived.`;
			}
			if (error instanceof CardApiError && error.status === 403) permissionDenied = true;
		} finally {
			subtypeArchiving = false;
		}
	}

	async function reactivateSubtype(type: CardType, subtype: CardSubtype) {
		if (!canManage || type.scope === 'system' || typeActionBusy) return;
		pageAlert = null;
		pageStatus = null;
		subtypeReactivatingId = subtype.id;
		try {
			const latestResult = await getCardType(worldId, type.id);
			capabilities = mergeCapabilities(capabilities, latestResult.capabilities);
			const latest = latestResult.cardType;
			const latestSubtype = latest.subtypes.find((entry) => entry.id === subtype.id) ?? null;
			if (!latestSubtype) {
				await refreshTypes(worldId);
				pageAlert = 'That subtype was not found on the latest Card type.';
				return;
			}
			if (latestSubtype.status !== 'archived') {
				replaceType(latest);
				return;
			}
			const nextSubtypes = [
				...latest.subtypes
					.filter((entry) => entry.status !== 'archived')
					.map((entry) => ({ id: entry.id, name: entry.name })),
				{ id: latestSubtype.id, name: latestSubtype.name }
			];
			const result = await updateCardType(
				worldId,
				type.id,
				{ subtypes: nextSubtypes },
				etagForCardType(latest, latestResult.etag)
			);
			capabilities = mergeCapabilities(capabilities, result.capabilities);
			replaceType(result.cardType);
			pageStatus = `Subtype "${latestSubtype.name}" reactivated and is available for new assignments.`;
		} catch (error) {
			pageAlert = `${cardErrorText(error)} The subtype was not reactivated.`;
			if (error instanceof CardApiError && error.status === 403) permissionDenied = true;
			if (
				error instanceof CardApiError &&
				(error.status === 404 || error.status === 409 || error.status === 412)
			) {
				await refreshTypes(worldId).catch(() => undefined);
			}
		} finally {
			subtypeReactivatingId = null;
		}
	}

	function resetTemplateFormState() {
		templateDraftReady = false;
		templateDraftKey = '';
		templateFormOpen = false;
		templateFormMode = 'create';
		templateFormTypeId = '';
		templateEditingId = null;
		templateEditing = null;
		templateForm = emptyCardTemplateForm();
		templateBaselineJson = '';
		templateFieldErrors = {};
		templateGeneralError = null;
		templateConflictMessage = null;
		templateDraftRestored = false;
		templateDraftPending = false;
		templateDraftUpdatedAt = null;
		templateDraftCopied = false;
		templateDraftCopyError = null;
		templateFormNotice = null;
		templateCapturedEtag = '';
	}

	function closeTemplateForm() {
		if (templateSaving) return;
		resetTemplateFormState();
	}

	async function openCreateTemplateForm(
		type: CardType | null,
		prefill: CardTemplateFormValues | null = null
	) {
		if (!canManage || templateLoadingForm || templateSaving) return;
		pageAlert = null;
		pageStatus = null;
		templateLoadingForm = true;
		try {
			const typeId = type?.id ?? '';
			resetTemplateFormState();
			templateFormMode = 'create';
			templateFormTypeId = typeId;
			templateEditingId = null;
			templateEditing = null;
			templateForm = prefill
				? normalizeCardTemplateForm(prefill, typeId)
				: { ...emptyCardTemplateForm(), typeId };
			templateBaselineJson = JSON.stringify({ ...emptyCardTemplateForm(), typeId });
			templateCapturedEtag = '';
			templateDraftKey = cardTemplateCreateDraftKey(worldId, type?.id ?? null);
			if (!prefill) {
				const saved = await readCardDraft<CardTemplateFormValues>(templateDraftKey);
				if (saved && saved.data) {
					const normalized = normalizeCardTemplateForm(saved.data, typeId);
					if (!normalized.typeId && type) normalized.typeId = type.id;
					if (!isCardTemplateFormPristine(normalized)) {
						templateForm = normalized;
						templateDraftRestored = true;
						templateDraftPending = Boolean(saved.pending);
						templateDraftUpdatedAt = saved.updatedAt ?? null;
						if (templateDraftPending) {
							templateGeneralError =
								'Pending Card template draft restored from this browser — it has not been saved to the server.';
						}
					}
				}
			}
			templateFormOpen = true;
			templateDraftReady = true;
		} finally {
			templateLoadingForm = false;
		}
	}

	async function openEditTemplateForm(template: CardTemplate) {
		if (!canManage || templateLoadingForm || templateSaving) return;
		pageAlert = null;
		pageStatus = null;
		templateLoadingForm = true;
		try {
			const result = await getCardTemplate(worldId, template.id);
			capabilities = mergeCapabilities(capabilities, result.capabilities);
			const latest = result.template;
			templates = templates.map((entry) => (entry.id === latest.id ? latest : entry));
			if (latest.status !== 'active') {
				pageAlert = 'Archived Card templates must be reactivated before editing.';
				return;
			}
			const type =
				latest.typeId === null ? null : (types.find((entry) => entry.id === latest.typeId) ?? null);
			if (latest.typeId !== null && !type) {
				pageAlert = 'The Card type for this template is unavailable.';
				return;
			}
			resetTemplateFormState();
			templateFormMode = 'edit';
			templateFormTypeId = type?.id ?? '';
			templateEditingId = latest.id;
			templateEditing = latest;
			const serverForm = cardTemplateToForm(latest, type);
			templateForm = serverForm;
			templateBaselineJson = JSON.stringify(serverForm);
			const serverEtag = etagForCardTemplate(latest, result.etag);
			templateCapturedEtag = serverEtag;
			templateDraftKey = cardTemplateEditDraftKey(worldId, latest.id);
			const saved = await readCardDraft<CardTemplateFormValues>(templateDraftKey);
			if (saved && saved.data) {
				const normalized = normalizeCardTemplateForm(saved.data);
				if (stableStringify(normalized) !== stableStringify(serverForm)) {
					templateForm = normalized;
					templateCapturedEtag = saved.baseEtag || serverEtag;
					templateDraftRestored = true;
					templateDraftPending = Boolean(saved.pending);
					templateDraftUpdatedAt = saved.updatedAt ?? null;
					if (templateDraftPending) {
						templateGeneralError =
							'Pending Card template draft restored from this browser — it has not been saved to the server.';
					} else if (templateCapturedEtag !== serverEtag) {
						templateGeneralError =
							'Draft restored from this browser against an older server version. Saving uses the captured version and reports a conflict instead of overwriting newer changes.';
					}
				}
			}
			templateFormOpen = true;
			templateDraftReady = true;
		} catch (error) {
			pageAlert = cardErrorText(error);
			if (error instanceof CardApiError && error.status === 403) permissionDenied = true;
		} finally {
			templateLoadingForm = false;
		}
	}

	async function duplicateTemplate(template: CardTemplate) {
		if (!canManage || templateLoadingForm || templateSaving) return;
		if (template.status !== 'active') return;
		const type =
			template.typeId === null
				? null
				: (types.find((entry) => entry.id === template.typeId) ?? null);
		if (template.typeId !== null && (!type || type.status === 'archived')) {
			pageAlert = 'Card templates can only be duplicated within an active Card type.';
			return;
		}
		await openCreateTemplateForm(type, duplicateTemplateForm(template, type));
		if (templateFormOpen) {
			templateFormNotice = `Duplicated from "${template.name}". Save to create the new template.`;
		}
	}

	async function discardTemplateDraft() {
		if (templateSaving || !templateFormOpen || !templateDraftKey) return;
		if (templateFormMode === 'edit' && templateEditing) {
			const serverForm = cardTemplateToForm(templateEditing, templateFormType);
			templateDraftReady = false;
			templateForm = serverForm;
			templateBaselineJson = JSON.stringify(serverForm);
			templateCapturedEtag = etagForCardTemplate(templateEditing);
			templateFieldErrors = {};
			templateGeneralError = null;
			templateConflictMessage = null;
			templateDraftRestored = false;
			templateDraftPending = false;
			templateDraftUpdatedAt = null;
			templateDraftCopied = false;
			templateDraftCopyError = null;
			templateFormNotice =
				'Local template draft discarded. The form shows the last loaded server version.';
			await removeCardDraft(templateDraftKey);
			templateDraftReady = true;
		} else {
			templateDraftReady = false;
			const resetForm = { ...emptyCardTemplateForm(), typeId: templateFormTypeId };
			templateForm = resetForm;
			templateBaselineJson = JSON.stringify(resetForm);
			templateFieldErrors = {};
			templateGeneralError = null;
			templateConflictMessage = null;
			templateDraftRestored = false;
			templateDraftPending = false;
			templateDraftUpdatedAt = null;
			templateDraftCopied = false;
			templateDraftCopyError = null;
			templateCapturedEtag = '';
			templateFormNotice = 'Local template draft discarded.';
			await removeCardDraft(templateDraftKey);
			templateDraftReady = true;
		}
	}

	async function copyTemplateDraft() {
		templateDraftCopied = false;
		templateDraftCopyError = null;
		const draft = {
			worldId,
			mode: templateFormMode,
			templateId: templateEditingId,
			baseEtag: templateCapturedEtag,
			...templateFormSnapshot()
		};
		try {
			if (!navigator.clipboard?.writeText) throw new Error('Clipboard unavailable');
			await navigator.clipboard.writeText(JSON.stringify(draft, null, 2));
			templateDraftCopied = true;
		} catch {
			templateDraftCopyError =
				'Unable to copy automatically. Select the values in the form to copy them.';
		}
	}

	async function reloadTemplateLatest() {
		if (!templateEditingId || templateSaving) return;
		try {
			const result = await getCardTemplate(worldId, templateEditingId);
			capabilities = mergeCapabilities(capabilities, result.capabilities);
			const latest = result.template;
			templates = templates.map((entry) => (entry.id === latest.id ? latest : entry));
			const type =
				latest.typeId === null ? null : (types.find((entry) => entry.id === latest.typeId) ?? null);
			if (latest.typeId !== null && !type) {
				templateGeneralError = 'The Card type for this template is unavailable.';
				return;
			}
			templateDraftReady = false;
			templateEditing = latest;
			templateFormTypeId = type?.id ?? '';
			const serverForm = cardTemplateToForm(latest, type);
			templateForm = serverForm;
			templateBaselineJson = JSON.stringify(serverForm);
			templateCapturedEtag = etagForCardTemplate(latest, result.etag);
			templateFieldErrors = {};
			templateGeneralError = null;
			templateConflictMessage = null;
			templateDraftRestored = false;
			templateDraftPending = false;
			templateDraftUpdatedAt = null;
			templateDraftCopied = false;
			templateDraftCopyError = null;
			await removeCardDraft(templateDraftKey);
			templateFormNotice = 'Loaded the latest server version and discarded the local draft.';
			templateDraftReady = true;
		} catch (error) {
			templateGeneralError = cardErrorText(error);
		}
	}

	function dismissTemplateConflict() {
		templateConflictMessage = null;
	}

	async function submitTemplateForm(event: SubmitEvent) {
		event.preventDefault();
		if (templateSaving || !worldId || !canManage) return;

		templateGeneralError = null;
		templateConflictMessage = null;
		templateDraftCopied = false;
		templateDraftCopyError = null;
		templateFormNotice = null;

		const type = templateFormType;
		const validation = validateCardTemplateForm(
			templateForm,
			type,
			templateFormMode === 'edit' ? templateEditing : null
		);
		templateFieldErrors = validation;
		if (Object.keys(validation).length > 0) {
			await persistTemplateDraft();
			return;
		}

		templateSaving = true;
		try {
			await persistTemplateDraft();
			if (templateFormMode === 'create') {
				const result = await createCardTemplate(
					worldId,
					buildCreateCardTemplateRequest(templateForm, type)
				);
				templateDraftReady = false;
				await removeCardDraft(templateDraftKey);
				templates = [
					...templates.filter((entry) => entry.id !== result.template.id),
					result.template
				];
				capabilities = mergeCapabilities(capabilities, result.capabilities);
				const createdName = result.template.name;
				const typeName = type?.name;
				resetTemplateFormState();
				pageStatus = typeName
					? `Card template "${createdName}" created for ${typeName}.`
					: `Card template "${createdName}" created as an untyped template.`;
			} else if (templateEditingId && templateEditing) {
				const patch = buildCardTemplatePatch(templateForm, templateEditing, type);
				if (Object.keys(patch).length === 0) {
					templateGeneralError = 'No changes to save. Edit the template before saving.';
					return;
				}
				const result = await updateCardTemplate(
					worldId,
					templateEditingId,
					patch,
					templateCapturedEtag || etagForCardTemplate(templateEditing)
				);
				templateDraftReady = false;
				await removeCardDraft(templateDraftKey);
				templates = templates.map((entry) =>
					entry.id === result.template.id ? result.template : entry
				);
				capabilities = mergeCapabilities(capabilities, result.capabilities);
				const updatedName = result.template.name;
				resetTemplateFormState();
				pageStatus = `Card template "${updatedName}" updated.`;
			}
		} catch (error) {
			if (error instanceof CardApiError) {
				const { mapped, unmapped } = mapCardTemplateFieldErrors(
					error.fieldErrors,
					type?.propertyDefinitions ?? [],
					templateForm.contentBlocks.length
				);
				templateFieldErrors = mapped;
				if (isCardConflict(error)) {
					templateConflictMessage = cardErrorText(error);
					templateGeneralError = unmapped.join(' ') || null;
				} else if (isCardOfflineError(error)) {
					templateDraftPending = true;
					templateGeneralError = `${operationErrorMessage(error, unmapped)} The Card template draft is pending and has not been saved to the server. Retry when the connection returns.`;
				} else if (
					Object.keys(mapped).length === 0 ||
					unmapped.length > 0 ||
					error.status === 401 ||
					error.status === 403
				) {
					templateGeneralError = operationErrorMessage(error, unmapped);
				} else {
					templateGeneralError = unmapped.length > 0 ? unmapped.join(' ') : null;
				}
				if (error.status === 401 || error.status === 403) permissionDenied = true;
				await persistTemplateDraft();
			} else {
				templateGeneralError = 'An unexpected error occurred. Try again.';
				await persistTemplateDraft();
			}
		} finally {
			templateSaving = false;
		}
	}

	async function openTemplateView(template: CardTemplate) {
		templateViewSeq += 1;
		const seq = templateViewSeq;
		templateViewOpen = true;
		templateView = template;
		templateViewLoading = !cachedCatalog;
		templateViewError = null;
		if (cachedCatalog) return;
		try {
			const result = await getCardTemplate(worldId, template.id);
			if (seq !== templateViewSeq) return;
			templateView = result.template;
			capabilities = mergeCapabilities(capabilities, result.capabilities);
			templates = templates.map((entry) =>
				entry.id === result.template.id ? result.template : entry
			);
		} catch (error) {
			if (seq !== templateViewSeq) return;
			templateView = null;
			templateViewError = cardErrorText(error);
		} finally {
			if (seq === templateViewSeq) templateViewLoading = false;
		}
	}

	function closeTemplateView() {
		templateViewSeq += 1;
		templateViewOpen = false;
		templateView = null;
		templateViewLoading = false;
		templateViewError = null;
	}

	function openSystemTemplateView(template: SystemCardTemplate) {
		systemTemplateView = template;
		systemTemplateViewOpen = true;
	}

	function closeSystemTemplateView() {
		systemTemplateViewOpen = false;
		systemTemplateView = null;
	}

	async function duplicateSystemTemplate(template: SystemCardTemplate) {
		if (!canManage || templateActionBusy || duplicatingSystemTemplateId) return;
		systemTemplateActionError = null;
		duplicatingSystemTemplateId = template.id;
		try {
			const result = await createCardTemplate(
				worldId,
				buildDuplicateSystemCardTemplateRequest(template, template.name)
			);
			templates = [
				...templates.filter((entry) => entry.id !== result.template.id),
				result.template
			];
			capabilities = mergeCapabilities(capabilities, result.capabilities);
			const created = result.template;
			const type =
				created.typeId === null
					? null
					: (types.find((entry) => entry.id === created.typeId) ?? null);
			resetTemplateFormState();
			const serverForm = cardTemplateToForm(created, type);
			templateFormMode = 'edit';
			templateEditingId = created.id;
			templateEditing = created;
			templateFormTypeId = created.typeId ?? '';
			templateForm = serverForm;
			templateBaselineJson = JSON.stringify(serverForm);
			templateCapturedEtag = etagForCardTemplate(created, result.etag);
			templateDraftKey = cardTemplateEditDraftKey(worldId, created.id);
			templateDraftReady = true;
			templateDraftRestored = false;
			templateDraftPending = false;
			templateFormOpen = true;
			formOpen = false;
			templateFormNotice = `Duplicated from system template "${template.name}". Edit the World template and save to customize it.`;
			pageStatus = `System template "${template.name}" duplicated as "${created.name}" in this World.`;
		} catch (error) {
			systemTemplateActionError = {
				templateId: template.id,
				message: `Unable to duplicate system template "${template.name}". ${cardErrorText(error)}`
			};
			if (error instanceof CardApiError && error.status === 403) permissionDenied = true;
		} finally {
			duplicatingSystemTemplateId = null;
		}
	}

	async function openArchiveTemplate(template: CardTemplate) {
		if (!canManage || archiveTemplateArchiving) return;
		pageAlert = null;
		pageStatus = null;
		archiveTemplateError = null;
		archiveTemplateConflict = false;
		try {
			const result = await getCardTemplate(worldId, template.id);
			capabilities = mergeCapabilities(capabilities, result.capabilities);
			archiveTemplateTarget = result.template;
			archiveTemplateEtag = etagForCardTemplate(result.template, result.etag);
			archiveTemplateOpen = true;
		} catch (error) {
			pageAlert = cardErrorText(error);
			if (error instanceof CardApiError && error.status === 403) permissionDenied = true;
		}
	}

	function closeArchiveTemplateDialog() {
		if (archiveTemplateArchiving) return;
		archiveTemplateOpen = false;
		archiveTemplateTarget = null;
		archiveTemplateEtag = '';
		archiveTemplateError = null;
		archiveTemplateConflict = false;
	}

	async function reloadArchiveTemplateTarget() {
		if (!archiveTemplateTarget || archiveTemplateArchiving) return;
		try {
			const result = await getCardTemplate(worldId, archiveTemplateTarget.id);
			capabilities = mergeCapabilities(capabilities, result.capabilities);
			archiveTemplateTarget = result.template;
			archiveTemplateEtag = etagForCardTemplate(result.template, result.etag);
			templates = templates.map((entry) =>
				entry.id === result.template.id ? result.template : entry
			);
			archiveTemplateError = null;
			archiveTemplateConflict = false;
		} catch (error) {
			archiveTemplateError = cardErrorText(error);
		}
	}

	async function confirmArchiveTemplate() {
		if (!archiveTemplateTarget || archiveTemplateArchiving) return;
		archiveTemplateArchiving = true;
		archiveTemplateError = null;
		archiveTemplateConflict = false;
		try {
			await archiveCardTemplate(worldId, archiveTemplateTarget.id, archiveTemplateEtag);
			const archivedName = archiveTemplateTarget.name;
			archiveTemplateOpen = false;
			archiveTemplateTarget = null;
			archiveTemplateEtag = '';
			await refreshTemplates(worldId);
			pageStatus = `Card template "${archivedName}" archived. Existing Cards and subtypes keep their values; reactivate the template from Archived Card templates to make it selectable again.`;
		} catch (error) {
			if (isCardConflict(error)) {
				archiveTemplateConflict = true;
				archiveTemplateError = `${cardErrorText(error)} The Card template was not archived. Reload the latest template and try again.`;
			} else {
				archiveTemplateError = `${cardErrorText(error)} The Card template was not archived.`;
			}
			if (error instanceof CardApiError && error.status === 403) permissionDenied = true;
		} finally {
			archiveTemplateArchiving = false;
		}
	}

	async function reactivateTemplate(template: CardTemplate) {
		if (!canManage || templateActionBusy) return;
		pageAlert = null;
		pageStatus = null;
		reactivatingTemplateId = template.id;
		try {
			const result = await reactivateCardTemplate(
				worldId,
				template.id,
				etagForCardTemplate(template)
			);
			capabilities = mergeCapabilities(capabilities, result.capabilities);
			templates = templates.map((entry) =>
				entry.id === result.template.id ? result.template : entry
			);
			pageStatus = `Card template "${result.template.name}" reactivated and is available for new Card drafts.`;
		} catch (error) {
			pageAlert = `${cardErrorText(error)} The Card template was not reactivated.`;
			if (error instanceof CardApiError && error.status === 403) permissionDenied = true;
			if (
				error instanceof CardApiError &&
				(error.status === 404 || error.status === 409 || error.status === 412)
			) {
				await refreshTemplates(worldId).catch(() => undefined);
				if (error.status === 409) await refreshTypes(worldId).catch(() => undefined);
			}
		} finally {
			reactivatingTemplateId = null;
		}
	}

	function subtypeError(index: number): string | undefined {
		return fieldErrors[`subtype.${index}`];
	}

	function propertyError(index: number, key: string): string | undefined {
		return fieldErrors[`property.${index}.${key}`];
	}
</script>

<svelte:head>
	<title>Card types · Cards · {world?.name ?? 'World'} · Rossete</title>
</svelte:head>

<svelte:window
	ononline={() => {
		if (cachedCatalog) void loadPage(worldId);
	}}
/>

{#if cachedCatalog}
	<p role="status" class="mb-4 text-sm text-warning">
		Connection unavailable. Showing previously loaded Card types and templates.
	</p>
{/if}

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
		<span aria-current="page">Card types</span>
	</nav>

	<header class="flex flex-wrap items-start justify-between gap-4">
		<div class="max-w-3xl">
			<p class="text-xs font-semibold tracking-[0.18em] text-primary uppercase">Cards</p>
			<h1 class="mt-2 text-3xl font-semibold tracking-tight text-foreground">Card types</h1>
			<p class="mt-2 text-sm leading-6 text-muted-foreground">
				System types are shared across Worlds. World managers can configure this World’s own types.
			</p>
		</div>
		<div class="flex flex-wrap items-center gap-2">
			{#if canManage && !loading && !loadError}
				<button
					type="button"
					class="inline-flex min-h-9 items-center justify-center rounded-md bg-primary px-3.5 py-2 text-sm font-medium text-primary-foreground hover:bg-primary-hover disabled:opacity-60"
					disabled={loadingForm || saving}
					onclick={() => void openCreateForm()}
				>
					Create Card type
				</button>
			{/if}
			<a
				href={resolve('/worlds/[worldId]/cards', { worldId })}
				class="inline-flex min-h-9 items-center justify-center rounded-md border border-border bg-surface-2 px-3.5 py-2 text-sm font-medium text-foreground hover:bg-surface-hover"
			>
				Back to Cards
			</a>
		</div>
	</header>

	{#if pageStatus}
		<div
			role="status"
			class="rounded-lg border border-success/40 bg-success/10 px-4 py-3 text-sm text-success"
		>
			{pageStatus}
		</div>
	{/if}

	{#if pageAlert}
		<div
			role="alert"
			class="flex flex-wrap items-center justify-between gap-3 rounded-lg border border-danger/50 bg-danger/10 px-4 py-3 text-sm text-danger"
		>
			<span>{pageAlert}</span>
			<button
				type="button"
				class="rounded-md border border-danger/50 px-2.5 py-1 text-xs font-medium hover:bg-danger/10"
				onclick={() => (pageAlert = null)}
			>
				Dismiss
			</button>
		</div>
	{/if}

	{#if templateLoadError}
		<div
			role="alert"
			class="flex flex-wrap items-center justify-between gap-3 rounded-lg border border-danger/50 bg-danger/10 px-4 py-3 text-sm text-danger"
		>
			<span>{templateLoadError}</span>
			<button
				type="button"
				class="rounded-md border border-danger/50 px-2.5 py-1 text-xs font-medium hover:bg-danger/10 disabled:opacity-60"
				disabled={templatesLoading}
				onclick={() => void reloadTemplates()}
			>
				Retry templates
			</button>
		</div>
	{/if}

	{#if loading && !loadError}
		<div class="rs-panel space-y-4 p-6" aria-busy="true" aria-live="polite">
			<div class="h-5 w-1/3 animate-pulse rounded bg-surface-3"></div>
			<div class="h-4 w-2/3 animate-pulse rounded bg-surface-2"></div>
			<div class="h-24 w-full animate-pulse rounded bg-surface-2"></div>
			<span class="sr-only">Loading Card types…</span>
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
	{:else}
		{#if !canManage}
			<p
				role="status"
				class="rounded-lg border border-border bg-surface-2 px-4 py-3 text-sm text-muted-foreground"
			>
				You can view active Card types. World type changes require Card-type management permission.
			</p>
		{/if}

		{#if formOpen && canManage}
			<section class="rs-panel space-y-5 p-5" aria-labelledby="card-type-form-heading">
				<div class="flex flex-wrap items-start justify-between gap-3">
					<div>
						<h2 id="card-type-form-heading" class="text-lg font-semibold text-foreground">
							{formMode === 'create'
								? 'Create Card type'
								: `Edit ${editingType?.name ?? 'Card type'}`}
						</h2>
						<p class="mt-1 text-sm text-muted-foreground">
							{formMode === 'create'
								? 'Define a new World-scoped type, its subtypes, and typed property definitions.'
								: `Editing version ${editingType?.version ?? 'unknown'} with base version ${capturedEtag || 'unknown'}.`}
						</p>
					</div>
					<button
						type="button"
						class="inline-flex min-h-8 items-center justify-center rounded-md border border-border bg-surface-2 px-3 py-1.5 text-xs font-medium text-foreground hover:bg-surface-hover disabled:opacity-60"
						disabled={saving}
						onclick={closeForm}
					>
						Close form
					</button>
				</div>

				{#if loadingForm}
					<div role="status" class="text-sm text-muted-foreground">Loading Card type…</div>
				{/if}

				{#if formNotice}
					<div
						role="status"
						class="rounded-lg border border-info/40 bg-info/10 px-4 py-3 text-sm text-info"
					>
						{formNotice}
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
								: ''}.{formMode === 'edit' && capturedEtag
								? ` Saving checks base version ${capturedEtag}.`
								: ''}
						</span>
						<button
							type="button"
							class="rounded-md border border-info/40 px-2.5 py-1 text-xs font-medium hover:bg-info/10 disabled:opacity-60"
							disabled={saving}
							onclick={() => void discardFormDraft()}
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
						Pending — this Card type draft has not been saved to the server.
					</div>
				{/if}

				{#if conflictMessage}
					<div
						role="alert"
						class="rounded-lg border border-danger/50 bg-danger/10 px-4 py-3 text-sm text-danger"
					>
						<p class="font-medium">Conflict: {conflictMessage}</p>
						<p class="mt-1">
							The server changed this Card type after version {capturedEtag || 'unknown'} was loaded.
							Your local draft is still in the form. Property-definition changes can also be rejected
							when existing Cards still use affected keys.
						</p>
						<div class="mt-3 flex flex-wrap items-center gap-2">
							{#if formMode === 'edit'}
								<button
									type="button"
									class="rounded-md border border-danger/50 px-2.5 py-1 text-xs font-medium hover:bg-danger/10 disabled:opacity-60"
									disabled={saving}
									onclick={() => void reloadFormLatest()}
								>
									Reload latest
								</button>
							{/if}
							<button
								type="button"
								class="rounded-md border border-danger/50 px-2.5 py-1 text-xs font-medium hover:bg-danger/10"
								onclick={() => void copyFormDraft()}
							>
								Copy type draft
							</button>
							<button
								type="button"
								class="rounded-md border border-danger/50 px-2.5 py-1 text-xs font-medium hover:bg-danger/10"
								onclick={dismissFormConflict}
							>
								Keep my draft
							</button>
						</div>
					</div>
				{/if}

				{#if draftCopied}
					<p role="status" class="text-xs text-success">Card type draft copied to the clipboard.</p>
				{/if}
				{#if draftCopyError}
					<p role="alert" class="text-xs text-danger">{draftCopyError}</p>
				{/if}

				{#if generalError}
					<div
						role="alert"
						class="rounded-lg border border-danger/50 bg-danger/10 px-4 py-3 text-sm text-danger"
					>
						{generalError}
					</div>
				{/if}

				<form class="space-y-5" onsubmit={submitForm} novalidate>
					<div>
						<label for="card-type-name" class="block text-xs font-medium text-muted-foreground">
							Card type name<span class="text-danger" aria-hidden="true"> *</span>
						</label>
						<input
							id="card-type-name"
							type="text"
							class="rs-control mt-1 w-full px-3 py-2 text-sm"
							maxlength="120"
							disabled={saving}
							value={form.name}
							oninput={(event) => (form.name = event.currentTarget.value)}
							aria-invalid={fieldErrors.name ? 'true' : undefined}
							aria-describedby={describedBy(fieldErrors.name && 'card-type-name-error')}
						/>
						{#if fieldErrors.name}
							<p id="card-type-name-error" class="mt-1 text-xs text-danger">
								{fieldErrors.name}
							</p>
						{/if}
					</div>

					<fieldset class="space-y-3" aria-labelledby="card-type-subtypes-heading">
						<legend id="card-type-subtypes-heading" class="text-sm font-semibold text-foreground">
							Subtypes
						</legend>
						<p class="text-xs text-muted-foreground">
							Active subtypes are available for new Cards. Removing an existing active subtype
							archives it when you save, while existing Cards keep their stored subtype reference.
							Reactivate an archived subtype to include it in the active set again.
						</p>
						{#if fieldErrors.subtypes}
							<p class="text-xs text-danger">{fieldErrors.subtypes}</p>
						{/if}
						<div class="space-y-2">
							<h3 class="text-xs font-semibold tracking-wide text-muted-foreground uppercase">
								Active subtypes
							</h3>
							{#if activeFormSubtypeCount === 0}
								<p class="text-sm text-muted-foreground">No active subtypes defined.</p>
							{:else}
								<ul class="space-y-2">
									{#each form.subtypes as subtype, index (subtype.id || `new-${index}-${subtype.status}`)}
										{#if subtype.status !== 'archived'}
											{@const error = subtypeError(index)}
											<li class="flex flex-wrap items-end gap-2">
												<div class="min-w-[14rem] flex-1">
													<label
														for={`subtype-name-${index}`}
														class="block text-xs text-muted-foreground"
													>
														Subtype {index + 1} name
													</label>
													<input
														id={`subtype-name-${index}`}
														type="text"
														class="rs-control mt-1 w-full px-3 py-2 text-sm"
														maxlength="120"
														disabled={saving}
														value={subtype.name}
														oninput={(event) => (subtype.name = event.currentTarget.value)}
														aria-invalid={error ? 'true' : undefined}
														aria-describedby={describedBy(error && `subtype-name-${index}-error`)}
													/>
													{#if subtype.id}
														<p class="mt-1 font-mono text-[0.68rem] break-all text-subtle">
															ID {subtype.id}
														</p>
													{/if}
													{#if error}
														<p id={`subtype-name-${index}-error`} class="mt-1 text-xs text-danger">
															{error}
														</p>
													{/if}
												</div>
												<button
													type="button"
													class="inline-flex min-h-9 items-center justify-center rounded-md border border-danger/40 bg-danger/10 px-3 py-2 text-xs font-medium text-danger hover:bg-danger/20 disabled:opacity-60"
													aria-label={`Remove subtype ${index + 1}`}
													disabled={saving}
													onclick={() => removeSubtype(index)}
												>
													Remove
												</button>
											</li>
										{/if}
									{/each}
								</ul>
							{/if}
						</div>
						{#if archivedFormSubtypeCount > 0}
							<div class="space-y-2">
								<h3 class="text-xs font-semibold tracking-wide text-muted-foreground uppercase">
									Archived subtypes
								</h3>
								<p class="text-xs text-muted-foreground">
									Archived subtypes stay reserved with their stable IDs and remain on existing
									Cards. Reactivate one to add it back to the active subtype set.
								</p>
								<ul class="space-y-2">
									{#each form.subtypes as subtype, index (subtype.id || `archived-${index}`)}
										{#if subtype.status === 'archived'}
											<li
												class="flex flex-wrap items-center justify-between gap-2 rounded-md border border-border bg-surface-2 px-3 py-2"
											>
												<div class="min-w-0">
													<div class="flex flex-wrap items-center gap-2">
														<span class="text-sm text-foreground">
															{subtype.name || 'Unnamed subtype'}
														</span>
														<span
															class="rounded-full border border-border bg-surface px-2 py-0.5 text-xs text-muted-foreground"
														>
															Archived
														</span>
													</div>
													{#if subtype.id}
														<p class="mt-1 font-mono text-[0.68rem] break-all text-subtle">
															ID {subtype.id}
														</p>
													{/if}
												</div>
												<button
													type="button"
													class="inline-flex min-h-8 items-center justify-center rounded-md border border-border bg-surface px-3 py-1.5 text-xs font-medium text-foreground hover:bg-surface-hover disabled:opacity-60"
													aria-label={`Reactivate subtype ${subtype.name}`}
													disabled={saving}
													onclick={() => reactivateSubtypeRow(index)}
												>
													Reactivate
												</button>
											</li>
										{/if}
									{/each}
								</ul>
							</div>
						{/if}
						<button
							type="button"
							class="inline-flex min-h-8 items-center justify-center rounded-md border border-border bg-surface-2 px-3 py-1.5 text-xs font-medium text-foreground hover:bg-surface-hover disabled:opacity-60"
							disabled={saving || activeFormSubtypeCount >= 100}
							onclick={addSubtype}
						>
							Add subtype
						</button>
					</fieldset>

					<fieldset class="space-y-3" aria-labelledby="card-type-properties-heading">
						<legend id="card-type-properties-heading" class="text-sm font-semibold text-foreground">
							Property definitions
						</legend>
						<p class="text-xs text-muted-foreground">
							Each property defines a stable key, display label, value kind, and whether it is
							required. Option properties accept one option per line.
						</p>
						{#if fieldErrors.propertyDefinitions}
							<p class="text-xs text-danger">{fieldErrors.propertyDefinitions}</p>
						{/if}
						{#if form.propertyDefinitions.length === 0}
							<p class="text-sm text-muted-foreground">No property definitions yet.</p>
						{:else}
							<ol class="space-y-3">
								{#each form.propertyDefinitions as definition, index (`prop-${index}`)}
									{@const keyError = propertyError(index, 'key')}
									{@const labelError = propertyError(index, 'label')}
									{@const kindError = propertyError(index, 'kind')}
									{@const optionsError = propertyError(index, 'options')}
									<li class="space-y-3 rounded-lg border border-border bg-surface-2 p-4">
										<div class="flex flex-wrap items-center justify-between gap-2">
											<p
												class="text-xs font-semibold tracking-wide text-muted-foreground uppercase"
											>
												Property {index + 1}
											</p>
											<button
												type="button"
												class="inline-flex min-h-8 items-center justify-center rounded-md border border-danger/40 bg-danger/10 px-2.5 py-1 text-xs font-medium text-danger hover:bg-danger/20 disabled:opacity-60"
												aria-label={`Remove property ${index + 1}`}
												disabled={saving}
												onclick={() => removeProperty(index)}
											>
												Remove
											</button>
										</div>
										<div class="grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
											<div>
												<label
													for={`property-key-${index}`}
													class="block text-xs text-muted-foreground"
												>
													Property {index + 1} key
												</label>
												<input
													id={`property-key-${index}`}
													type="text"
													class="rs-control mt-1 w-full px-3 py-2 font-mono text-sm"
													maxlength="100"
													disabled={saving}
													value={definition.key}
													oninput={(event) => (definition.key = event.currentTarget.value)}
													aria-invalid={keyError ? 'true' : undefined}
													aria-describedby={describedBy(keyError && `property-key-${index}-error`)}
												/>
												{#if keyError}
													<p id={`property-key-${index}-error`} class="mt-1 text-xs text-danger">
														{keyError}
													</p>
												{/if}
											</div>
											<div>
												<label
													for={`property-label-${index}`}
													class="block text-xs text-muted-foreground"
												>
													Property {index + 1} label
												</label>
												<input
													id={`property-label-${index}`}
													type="text"
													class="rs-control mt-1 w-full px-3 py-2 text-sm"
													maxlength="120"
													disabled={saving}
													value={definition.label}
													oninput={(event) => (definition.label = event.currentTarget.value)}
													aria-invalid={labelError ? 'true' : undefined}
													aria-describedby={describedBy(
														labelError && `property-label-${index}-error`
													)}
												/>
												{#if labelError}
													<p id={`property-label-${index}-error`} class="mt-1 text-xs text-danger">
														{labelError}
													</p>
												{/if}
											</div>
											<div>
												<label
													for={`property-kind-${index}`}
													class="block text-xs text-muted-foreground"
												>
													Property {index + 1} kind
												</label>
												<select
													id={`property-kind-${index}`}
													class="rs-control mt-1 w-full px-3 py-2 text-sm"
													disabled={saving}
													value={definition.kind}
													onchange={(event) =>
														(definition.kind = event.currentTarget
															.value as CardTypeFormValues['propertyDefinitions'][number]['kind'])}
													aria-invalid={kindError ? 'true' : undefined}
													aria-describedby={describedBy(
														kindError && `property-kind-${index}-error`
													)}
												>
													{#each PROPERTY_KINDS as kind (kind.value)}
														<option value={kind.value}>{kind.label}</option>
													{/each}
												</select>
												{#if kindError}
													<p id={`property-kind-${index}-error`} class="mt-1 text-xs text-danger">
														{kindError}
													</p>
												{/if}
											</div>
											<div class="flex items-end">
												<label
													class="inline-flex min-h-9 items-center gap-2 text-sm text-foreground"
												>
													<input
														type="checkbox"
														class="h-4 w-4 rounded border-border"
														disabled={saving}
														checked={definition.required}
														onchange={(event) =>
															(definition.required = event.currentTarget.checked)}
													/>
													Property {index + 1} required
												</label>
											</div>
										</div>
										{#if definition.kind === 'option'}
											<div>
												<label
													for={`property-options-${index}`}
													class="block text-xs text-muted-foreground"
												>
													Property {index + 1} options (one per line)
												</label>
												<textarea
													id={`property-options-${index}`}
													rows="3"
													class="rs-control mt-1 w-full px-3 py-2 text-sm"
													disabled={saving}
													value={definition.optionsText}
													oninput={(event) => (definition.optionsText = event.currentTarget.value)}
													aria-invalid={optionsError ? 'true' : undefined}
													aria-describedby={describedBy(
														optionsError && `property-options-${index}-error`
													)}></textarea>
												{#if optionsError}
													<p
														id={`property-options-${index}-error`}
														class="mt-1 text-xs text-danger"
													>
														{optionsError}
													</p>
												{/if}
											</div>
										{/if}
									</li>
								{/each}
							</ol>
						{/if}
						<button
							type="button"
							class="inline-flex min-h-8 items-center justify-center rounded-md border border-border bg-surface-2 px-3 py-1.5 text-xs font-medium text-foreground hover:bg-surface-hover disabled:opacity-60"
							disabled={saving || form.propertyDefinitions.length >= 200}
							onclick={addProperty}
						>
							Add property
						</button>
					</fieldset>

					<div class="flex flex-wrap items-center gap-2">
						<button
							type="submit"
							class="inline-flex min-h-9 items-center justify-center rounded-md bg-primary px-3.5 py-2 text-sm font-medium text-primary-foreground hover:bg-primary-hover disabled:cursor-not-allowed disabled:opacity-60"
							disabled={saving}
						>
							{saving
								? formMode === 'create'
									? 'Creating Card type…'
									: 'Saving Card type…'
								: formMode === 'create'
									? draftPending
										? 'Retry create'
										: 'Create Card type'
									: draftPending
										? 'Retry save'
										: 'Save Card type'}
						</button>
						<button
							type="button"
							class="inline-flex min-h-9 items-center justify-center rounded-md border border-border bg-surface-2 px-3.5 py-2 text-sm font-medium text-foreground hover:bg-surface-hover disabled:opacity-60"
							disabled={saving}
							onclick={closeForm}
						>
							Cancel
						</button>
						{#if draftRestored}
							<button
								type="button"
								class="inline-flex min-h-9 items-center justify-center rounded-md px-3 py-2 text-sm font-medium text-muted-foreground hover:text-foreground disabled:opacity-60"
								disabled={saving}
								onclick={() => void discardFormDraft()}
							>
								Discard draft
							</button>
						{/if}
					</div>
				</form>
			</section>
		{/if}

		{#if templateFormOpen && canManage}
			<section class="rs-panel space-y-5 p-5" aria-labelledby="card-template-form-heading">
				<div class="flex flex-wrap items-start justify-between gap-3">
					<div>
						<h2 id="card-template-form-heading" class="text-lg font-semibold text-foreground">
							{templateFormMode === 'create'
								? 'Create Card template'
								: `Edit ${templateEditing?.name ?? 'Card template'}`}
						</h2>
						<p class="mt-1 text-sm text-muted-foreground">
							{templateFormMode === 'create'
								? templateFormType
									? `Create a reusable template for the ${templateFormType.name} Card type.`
									: 'Create a reusable untyped template for this World.'
								: templateFormType
									? `Editing version ${templateEditing?.version ?? 'unknown'} with base version ${templateCapturedEtag || 'unknown'} for ${templateFormType.name}.`
									: `Editing version ${templateEditing?.version ?? 'unknown'} with base version ${templateCapturedEtag || 'unknown'} for an untyped template.`}
						</p>
					</div>
					<button
						type="button"
						class="inline-flex min-h-8 items-center justify-center rounded-md border border-border bg-surface-2 px-3 py-1.5 text-xs font-medium text-foreground hover:bg-surface-hover disabled:opacity-60"
						disabled={templateSaving}
						onclick={closeTemplateForm}
					>
						Close form
					</button>
				</div>

				{#if templateLoadingForm}
					<div role="status" class="text-sm text-muted-foreground">Loading Card template…</div>
				{/if}

				{#if templateFormNotice}
					<div
						role="status"
						class="rounded-lg border border-info/40 bg-info/10 px-4 py-3 text-sm text-info"
					>
						{templateFormNotice}
					</div>
				{/if}

				{#if templateDraftRestored}
					<div
						role="status"
						class="flex flex-wrap items-center justify-between gap-3 rounded-lg border border-info/40 bg-info/10 px-4 py-3 text-sm text-info"
					>
						<span>
							Draft restored from this browser{templateDraftUpdatedAt
								? ` (saved ${formatCardTimestamp(templateDraftUpdatedAt)})`
								: ''}.{templateFormMode === 'edit' && templateCapturedEtag
								? ` Saving checks base version ${templateCapturedEtag}.`
								: ''}
						</span>
						<button
							type="button"
							class="rounded-md border border-info/40 px-2.5 py-1 text-xs font-medium hover:bg-info/10 disabled:opacity-60"
							disabled={templateSaving}
							onclick={() => void discardTemplateDraft()}
						>
							Discard draft
						</button>
					</div>
				{/if}

				{#if templateDraftPending}
					<div
						role="status"
						class="rounded-lg border border-warning/40 bg-warning/10 px-4 py-3 text-sm text-warning"
					>
						Pending — this Card template draft has not been saved to the server.
					</div>
				{/if}

				{#if templateConflictMessage}
					<div
						role="alert"
						class="rounded-lg border border-danger/50 bg-danger/10 px-4 py-3 text-sm text-danger"
					>
						<p class="font-medium">Conflict: {templateConflictMessage}</p>
						<p class="mt-1">
							The server rejected this Card template change. Property values and blocks are
							validated against the current Card type, and subtype/template names may conflict with
							newer changes. Your local template draft is still in the form.
						</p>
						<div class="mt-3 flex flex-wrap items-center gap-2">
							{#if templateFormMode === 'edit'}
								<button
									type="button"
									class="rounded-md border border-danger/50 px-2.5 py-1 text-xs font-medium hover:bg-danger/10 disabled:opacity-60"
									disabled={templateSaving}
									onclick={() => void reloadTemplateLatest()}
								>
									Reload latest
								</button>
							{/if}
							<button
								type="button"
								class="rounded-md border border-danger/50 px-2.5 py-1 text-xs font-medium hover:bg-danger/10"
								onclick={() => void copyTemplateDraft()}
							>
								Copy template draft
							</button>
							<button
								type="button"
								class="rounded-md border border-danger/50 px-2.5 py-1 text-xs font-medium hover:bg-danger/10"
								onclick={dismissTemplateConflict}
							>
								Keep my draft
							</button>
						</div>
					</div>
				{/if}

				{#if templateDraftCopied}
					<p role="status" class="text-xs text-success">
						Card template draft copied to the clipboard.
					</p>
				{/if}
				{#if templateDraftCopyError}
					<p role="alert" class="text-xs text-danger">{templateDraftCopyError}</p>
				{/if}

				{#if templateGeneralError}
					<div
						role="alert"
						class="rounded-lg border border-danger/50 bg-danger/10 px-4 py-3 text-sm text-danger"
					>
						{templateGeneralError}
					</div>
				{/if}

				<form class="space-y-5" onsubmit={submitTemplateForm} novalidate>
					<CardTemplateFormFields
						bind:values={templateForm}
						bind:errors={templateFieldErrors}
						cardType={templateFormType}
						cardTypes={types}
						{worldId}
						disabled={templateSaving}
						originalTemplate={templateEditing}
					/>

					<div class="flex flex-wrap items-center gap-2">
						<button
							type="submit"
							class="inline-flex min-h-9 items-center justify-center rounded-md bg-primary px-3.5 py-2 text-sm font-medium text-primary-foreground hover:bg-primary-hover disabled:cursor-not-allowed disabled:opacity-60"
							disabled={templateSaving}
						>
							{templateSaving
								? templateFormMode === 'create'
									? 'Creating template…'
									: 'Saving template…'
								: templateFormMode === 'create'
									? templateDraftPending
										? 'Retry create'
										: 'Create Card template'
									: templateDraftPending
										? 'Retry save'
										: 'Save Card template'}
						</button>
						<button
							type="button"
							class="inline-flex min-h-9 items-center justify-center rounded-md border border-border bg-surface-2 px-3.5 py-2 text-sm font-medium text-foreground hover:bg-surface-hover disabled:opacity-60"
							disabled={templateSaving}
							onclick={closeTemplateForm}
						>
							Cancel
						</button>
						{#if templateDraftRestored}
							<button
								type="button"
								class="inline-flex min-h-9 items-center justify-center rounded-md px-3 py-2 text-sm font-medium text-muted-foreground hover:text-foreground disabled:opacity-60"
								disabled={templateSaving}
								onclick={() => void discardTemplateDraft()}
							>
								Discard draft
							</button>
						{/if}
					</div>
				</form>
			</section>
		{/if}

		<section class="rs-panel overflow-hidden" aria-labelledby="system-card-templates-heading">
			<div class="border-b border-border px-4 py-3">
				<h2 id="system-card-templates-heading" class="text-base font-semibold text-foreground">
					System Card templates
				</h2>
				<p class="mt-1 text-xs text-muted-foreground">
					Platform-owned, immutable templates available to every World. Duplicate one into this
					World to customize its content blocks.
				</p>
				<p class="mt-1 text-xs text-muted-foreground">
					{systemTemplates.length} system {systemTemplates.length === 1 ? 'template' : 'templates'}
				</p>
			</div>
			{#if systemTemplateLoadError}
				<div
					role="alert"
					class="m-4 flex flex-wrap items-center justify-between gap-3 rounded-lg border border-danger/50 bg-danger/10 px-4 py-3 text-sm text-danger"
				>
					<span>{systemTemplateLoadError}</span>
					<button
						type="button"
						class="rounded-md border border-danger/50 px-2.5 py-1 text-xs font-medium hover:bg-danger/10 disabled:opacity-60"
						disabled={systemTemplatesLoading}
						onclick={() => void reloadSystemTemplates()}
					>
						Retry system templates
					</button>
				</div>
			{/if}
			{#if systemTemplatesLoading && systemTemplates.length === 0}
				<p role="status" class="p-4 text-sm text-muted-foreground">
					Loading system Card templates…
				</p>
			{:else if systemTemplates.length === 0}
				<div class="p-4">
					<p class="text-sm text-muted-foreground">No system Card templates are available.</p>
				</div>
			{:else}
				<ul class="divide-y divide-border">
					{#each systemTemplates as template (template.id)}
						{@const typeLabel = systemTemplateTypeLabel(template)}
						{@const subtypeLabel = systemTemplateSubtypeLabel(template)}
						<li class="p-4">
							<div class="flex flex-wrap items-start justify-between gap-4">
								<div class="min-w-0 flex-1">
									<div class="flex flex-wrap items-center gap-2">
										<h3 class="text-base font-semibold text-foreground">{template.name}</h3>
										<span
											class="rounded-full border border-border bg-surface-2 px-2 py-0.5 text-xs text-muted-foreground"
										>
											System
										</span>
										<span class="text-xs text-muted-foreground">Version {template.version}</span>
									</div>
									<div
										class="mt-2 flex flex-wrap items-center gap-1.5 text-xs text-muted-foreground"
									>
										<span>Type: {typeLabel}</span>
										<span aria-hidden="true">·</span>
										<span>Subtype: {subtypeLabel}</span>
										<span aria-hidden="true">·</span>
										<span>
											{Object.keys(template.propertyValues ?? {}).length} property values ·
											{template.contentBlocks?.length ?? 0} content blocks
										</span>
									</div>
								</div>
								<div class="flex flex-wrap items-center gap-2">
									<button
										type="button"
										class="inline-flex min-h-9 items-center justify-center rounded-md border border-border bg-surface-2 px-3.5 py-2 text-sm font-medium text-foreground hover:bg-surface-hover disabled:opacity-60"
										aria-label={`View system template ${template.name}`}
										onclick={() => openSystemTemplateView(template)}
									>
										View
									</button>
									{#if canManage}
										<button
											type="button"
											class="inline-flex min-h-9 items-center justify-center rounded-md border border-border bg-surface-2 px-3.5 py-2 text-sm font-medium text-foreground hover:bg-surface-hover disabled:opacity-60"
											aria-label={`Duplicate system template ${template.name} to this World`}
											disabled={templateActionBusy ||
												duplicatingSystemTemplateId !== null ||
												!canManage}
											onclick={() => void duplicateSystemTemplate(template)}
										>
											{duplicatingSystemTemplateId === template.id
												? 'Duplicating…'
												: 'Duplicate to this World'}
										</button>
									{/if}
								</div>
							</div>
							{#if systemTemplateActionError?.templateId === template.id}
								<div
									role="alert"
									class="mt-3 rounded-lg border border-danger/50 bg-danger/10 px-3 py-2.5 text-sm text-danger"
								>
									{systemTemplateActionError.message}
								</div>
							{/if}
						</li>
					{/each}
				</ul>
			{/if}
		</section>

		<section class="rs-panel overflow-hidden" aria-labelledby="active-card-types-heading">
			<div class="border-b border-border px-4 py-3">
				<h2 id="active-card-types-heading" class="text-base font-semibold text-foreground">
					Active Card types
				</h2>
				<p class="mt-1 text-xs text-muted-foreground">
					{activeTypes.length} active {activeTypes.length === 1 ? 'type' : 'types'}
				</p>
			</div>
			{#if activeTypes.length === 0}
				<div class="p-6">
					<h3 class="text-base font-semibold text-foreground">
						{types.length > 0 ? 'No active Card types' : 'No Card types yet'}
					</h3>
					<p class="mt-1 max-w-xl text-sm leading-6 text-muted-foreground">
						{#if canManage}
							{#if types.length > 0}
								All Card types are archived. Reactivate one below or create a Card type.
							{:else}
								Card types define which subtypes and typed properties are available in this World.
							{/if}
						{:else}
							This World has no active Card types. You can still create an untyped Card.
						{/if}
					</p>
				</div>
			{:else}
				<ul class="divide-y divide-border">
					{#each activeTypes as type (type.id)}
						{@const activeSubtypes = type.subtypes.filter(
							(subtype) => subtype.status !== 'archived'
						)}
						{@const canManageType = canManage && type.scope !== 'system'}
						{@const archivedSubtypes = canManageType
							? type.subtypes.filter((subtype) => subtype.status === 'archived')
							: []}
						<li class="p-4">
							<div class="flex flex-wrap items-start justify-between gap-4">
								<div class="min-w-0 flex-1">
									<div class="flex flex-wrap items-center gap-2">
										<h3 class="text-base font-semibold text-foreground">{type.name}</h3>
										{#if type.scope === 'system'}
											<span class="text-xs text-muted-foreground">System · Read-only</span>
										{:else if type.systemKey}
											<span class="text-xs text-muted-foreground">World</span>
										{/if}
										<span
											class="rounded-full border border-border bg-surface-2 px-2 py-0.5 text-xs text-muted-foreground"
										>
											Active
										</span>
										<span class="text-xs text-muted-foreground">Version {type.version}</span>
									</div>
									{#if activeSubtypes.length > 0 || archivedSubtypes.length > 0}
										<div class="mt-2 space-y-2 text-xs text-muted-foreground">
											{#if activeSubtypes.length > 0}
												<div class="flex flex-wrap items-center gap-1.5">
													<span>Active subtypes:</span>
													{#each activeSubtypes as subtype (subtype.id)}
														<span
															class="inline-flex items-center gap-1.5 rounded-full border border-border bg-surface px-2 py-0.5"
														>
															<span>{subtype.name}</span>
															{#if canManageType}
																<button
																	type="button"
																	class="rounded px-1 text-[0.68rem] font-medium text-danger underline decoration-danger/50 underline-offset-2 hover:no-underline disabled:opacity-60"
																	aria-label={`Archive subtype ${subtype.name}`}
																	disabled={typeActionBusy}
																	onclick={() => void openArchiveSubtype(type, subtype)}
																>
																	Archive
																</button>
															{/if}
														</span>
													{/each}
												</div>
											{/if}
											{#if archivedSubtypes.length > 0}
												<div class="flex flex-wrap items-center gap-1.5">
													<span>Archived subtypes:</span>
													{#each archivedSubtypes as subtype (subtype.id)}
														<span
															class="inline-flex items-center gap-1.5 rounded-full border border-border bg-surface-2 px-2 py-0.5"
														>
															<span>{subtype.name} (archived)</span>
															{#if canManageType}
																<button
																	type="button"
																	class="rounded px-1 text-[0.68rem] font-medium text-primary underline decoration-primary/50 underline-offset-2 hover:no-underline disabled:opacity-60"
																	aria-label={`Reactivate subtype ${subtype.name}`}
																	disabled={typeActionBusy}
																	onclick={() => void reactivateSubtype(type, subtype)}
																>
																	{subtypeReactivatingId === subtype.id
																		? 'Reactivating…'
																		: 'Reactivate'}
																</button>
															{/if}
														</span>
													{/each}
												</div>
											{/if}
										</div>
									{:else}
										<p class="mt-2 text-xs text-subtle">No subtypes defined.</p>
									{/if}
									{#if type.propertyDefinitions.length > 0}
										<dl class="mt-3 grid gap-2 text-xs sm:grid-cols-2 lg:grid-cols-3">
											{#each type.propertyDefinitions as definition (definition.key)}
												<div class="rounded-md border border-border bg-surface-2 px-3 py-2">
													<dt class="font-medium text-foreground">
														{definition.label}
														<span class="font-mono text-[0.68rem] text-subtle">
															({definition.key})
														</span>
													</dt>
													<dd class="mt-1 text-muted-foreground">
														{propertyKindLabel(definition.kind)}{definition.required
															? ' · required'
															: ' · optional'}
														{#if definition.kind === 'option' && definition.options?.length}
															· {definition.options.join(', ')}
														{/if}
													</dd>
												</div>
											{/each}
										</dl>
									{:else}
										<p class="mt-2 text-xs text-subtle">No property definitions.</p>
									{/if}

									<div
										class="mt-4 rounded-lg border border-border bg-surface-2 p-3"
										aria-label={`Templates for ${type.name}`}
									>
										<div class="flex flex-wrap items-center justify-between gap-2">
											<div>
												<h4 class="text-sm font-semibold text-foreground">Templates</h4>
												<p class="mt-0.5 text-xs text-muted-foreground">
													Reusable templates for {type.name}. Templates can be created for every
													active type, including types without starter templates.
												</p>
											</div>
											{#if canManage}
												<button
													type="button"
													class="inline-flex min-h-8 items-center justify-center rounded-md border border-border bg-surface px-3 py-1.5 text-xs font-medium text-foreground hover:bg-surface-hover disabled:opacity-60"
													aria-label={`Create a new template for ${type.name}`}
													disabled={templateActionBusy || templateFormOpen}
													onclick={() => void openCreateTemplateForm(type)}
												>
													Create a new template
												</button>
											{/if}
										</div>

										{#if templatesLoading && templates.length === 0}
											<p role="status" class="mt-3 text-sm text-muted-foreground">
												Loading templates…
											</p>
										{:else if templateLoadError}
											<p class="mt-3 text-xs text-danger">
												Templates are unavailable until template loading succeeds.
											</p>
										{:else}
											{@const typeActiveTemplates = activeTypeTemplates(type.id)}
											{#if typeActiveTemplates.length === 0}
												{#if type.name.toLowerCase() === 'species' && activeSubtypes.length === 0}
													<p class="mt-3 text-sm text-muted-foreground">
														Species has no starter subtypes or templates yet. Create a new template
														to define reusable Species content.
													</p>
												{:else}
													<p class="mt-3 text-sm text-muted-foreground">
														No active templates for this type yet.{#if canManage}
															Create a new template to prepare reusable property values and content
															blocks.{/if}
													</p>
												{/if}
											{:else}
												<ul class="mt-3 space-y-2">
													{#each typeActiveTemplates as template (template.id)}
														<li class="rounded-md border border-border bg-surface px-3 py-2">
															<div class="flex flex-wrap items-start justify-between gap-2">
																<div class="min-w-0">
																	<div class="flex flex-wrap items-center gap-2">
																		<h5 class="text-sm font-medium text-foreground">
																			{template.name}
																		</h5>
																		<span
																			class="rounded-full border border-border bg-surface-2 px-2 py-0.5 text-xs text-muted-foreground"
																		>
																			Active
																		</span>
																		<span class="text-xs text-muted-foreground">
																			Version {template.version}
																		</span>
																	</div>
																	<p class="mt-1 text-xs text-muted-foreground">
																		Default subtype: {subtypeName(type, template.subtypeId)} · {Object.keys(
																			template.propertyValues ?? {}
																		).length} property values · {template.contentBlocks?.length ??
																			0} content blocks
																	</p>
																</div>
																<div class="flex flex-wrap items-center gap-1.5">
																	<button
																		type="button"
																		class="inline-flex min-h-8 items-center justify-center rounded-md border border-border bg-surface-2 px-2.5 py-1 text-xs font-medium text-foreground hover:bg-surface-hover disabled:opacity-60"
																		aria-label={`View template ${template.name}`}
																		onclick={() => void openTemplateView(template)}
																	>
																		View
																	</button>
																	{#if canManage}
																		<button
																			type="button"
																			class="inline-flex min-h-8 items-center justify-center rounded-md border border-border bg-surface-2 px-2.5 py-1 text-xs font-medium text-foreground hover:bg-surface-hover disabled:opacity-60"
																			aria-label={`Edit template ${template.name}`}
																			disabled={templateActionBusy}
																			onclick={() => void openEditTemplateForm(template)}
																		>
																			Edit
																		</button>
																		<button
																			type="button"
																			class="inline-flex min-h-8 items-center justify-center rounded-md border border-border bg-surface-2 px-2.5 py-1 text-xs font-medium text-foreground hover:bg-surface-hover disabled:opacity-60"
																			aria-label={`Duplicate template ${template.name}`}
																			disabled={templateActionBusy}
																			onclick={() => void duplicateTemplate(template)}
																		>
																			Duplicate
																		</button>
																		<button
																			type="button"
																			class="inline-flex min-h-8 items-center justify-center rounded-md border border-danger/40 bg-danger/10 px-2.5 py-1 text-xs font-medium text-danger hover:bg-danger/20 disabled:opacity-60"
																			aria-label={`Archive template ${template.name}`}
																			disabled={templateActionBusy}
																			onclick={() => void openArchiveTemplate(template)}
																		>
																			Archive
																		</button>
																	{/if}
																</div>
															</div>
														</li>
													{/each}
												</ul>
											{/if}
										{/if}
									</div>
								</div>
								{#if canManageType}
									<div class="flex flex-wrap items-center gap-2">
										<button
											type="button"
											class="inline-flex min-h-9 items-center justify-center rounded-md border border-border bg-surface-2 px-3.5 py-2 text-sm font-medium text-foreground hover:bg-surface-hover disabled:opacity-60"
											aria-label={`Edit ${type.name}`}
											disabled={typeActionBusy}
											onclick={() => void openEditForm(type)}
										>
											Edit
										</button>
										<button
											type="button"
											class="inline-flex min-h-9 items-center justify-center rounded-md border border-danger/50 bg-danger/10 px-3.5 py-2 text-sm font-medium text-danger hover:bg-danger/20 disabled:opacity-60"
											aria-label={`Archive ${type.name}`}
											disabled={typeActionBusy}
											onclick={() => void openArchive(type)}
										>
											Archive
										</button>
									</div>
								{/if}
							</div>
						</li>
					{/each}
				</ul>
			{/if}
		</section>

		<section class="rs-panel overflow-hidden" aria-labelledby="untyped-card-templates-heading">
			<div
				class="flex flex-wrap items-start justify-between gap-3 border-b border-border px-4 py-3"
			>
				<div>
					<h2 id="untyped-card-templates-heading" class="text-base font-semibold text-foreground">
						Untyped Card templates
					</h2>
					<p class="mt-1 text-xs text-muted-foreground">
						World custom templates without a Card type. Untyped templates store content blocks and
						can be applied to untyped Cards. {activeUntypedTemplates.length} active untyped
						{activeUntypedTemplates.length === 1 ? 'template' : 'templates'}.
					</p>
				</div>
				{#if canManage}
					<button
						type="button"
						class="inline-flex min-h-8 items-center justify-center rounded-md border border-border bg-surface px-3 py-1.5 text-xs font-medium text-foreground hover:bg-surface-hover disabled:opacity-60"
						aria-label="Create a new untyped Card template"
						disabled={templateActionBusy || templateFormOpen}
						onclick={() => void openCreateTemplateForm(null)}
					>
						Create a new template
					</button>
				{/if}
			</div>
			{#if templatesLoading && templates.length === 0}
				<p role="status" class="p-4 text-sm text-muted-foreground">Loading templates…</p>
			{:else if templateLoadError}
				<p class="p-4 text-xs text-danger">
					Templates are unavailable until template loading succeeds.
				</p>
			{:else if activeUntypedTemplates.length === 0}
				<div class="p-4">
					<p class="text-sm text-muted-foreground">
						No active untyped templates yet.{#if canManage}
							Create a new template to prepare reusable content blocks for untyped Cards.{/if}
					</p>
				</div>
			{:else}
				<ul class="divide-y divide-border">
					{#each activeUntypedTemplates as template (template.id)}
						<li class="p-4">
							<div class="flex flex-wrap items-start justify-between gap-4">
								<div class="min-w-0 flex-1">
									<div class="flex flex-wrap items-center gap-2">
										<h3 class="text-base font-semibold text-foreground">{template.name}</h3>
										<span
											class="rounded-full border border-border bg-surface-2 px-2 py-0.5 text-xs text-muted-foreground"
										>
											World
										</span>
										<span class="text-xs text-muted-foreground">Version {template.version}</span>
									</div>
									<div
										class="mt-2 flex flex-wrap items-center gap-1.5 text-xs text-muted-foreground"
									>
										<span>Type: {templateTypeName(template)}</span>
										<span aria-hidden="true">·</span>
										<span>Default subtype: {templateSubtypeLabel(template)}</span>
										<span aria-hidden="true">·</span>
										<span>
											{Object.keys(template.propertyValues ?? {}).length} property values ·
											{template.contentBlocks?.length ?? 0} content blocks
										</span>
									</div>
								</div>
								<div class="flex flex-wrap items-center gap-2">
									<button
										type="button"
										class="inline-flex min-h-9 items-center justify-center rounded-md border border-border bg-surface-2 px-3.5 py-2 text-sm font-medium text-foreground hover:bg-surface-hover disabled:opacity-60"
										aria-label={`View template ${template.name}`}
										onclick={() => void openTemplateView(template)}
									>
										View
									</button>
									{#if canManage}
										<button
											type="button"
											class="inline-flex min-h-9 items-center justify-center rounded-md border border-border bg-surface-2 px-3.5 py-2 text-sm font-medium text-foreground hover:bg-surface-hover disabled:opacity-60"
											aria-label={`Edit template ${template.name}`}
											disabled={templateActionBusy}
											onclick={() => void openEditTemplateForm(template)}
										>
											Edit
										</button>
										<button
											type="button"
											class="inline-flex min-h-9 items-center justify-center rounded-md border border-border bg-surface-2 px-3.5 py-2 text-sm font-medium text-foreground hover:bg-surface-hover disabled:opacity-60"
											aria-label={`Duplicate template ${template.name}`}
											disabled={templateActionBusy}
											onclick={() => void duplicateTemplate(template)}
										>
											Duplicate
										</button>
										<button
											type="button"
											class="inline-flex min-h-9 items-center justify-center rounded-md border border-danger/50 bg-danger/10 px-3.5 py-2 text-sm font-medium text-danger hover:bg-danger/20 disabled:opacity-60"
											aria-label={`Archive template ${template.name}`}
											disabled={templateActionBusy}
											onclick={() => void openArchiveTemplate(template)}
										>
											Archive
										</button>
									{/if}
								</div>
							</div>
						</li>
					{/each}
				</ul>
			{/if}
		</section>

		{#if canManage && archivedTypes.length > 0}
			<section class="rs-panel overflow-hidden" aria-labelledby="archived-card-types-heading">
				<div class="border-b border-border px-4 py-3">
					<h2 id="archived-card-types-heading" class="text-base font-semibold text-foreground">
						Archived Card types
					</h2>
					<p class="mt-1 text-xs text-muted-foreground">
						{archivedTypes.length} archived {archivedTypes.length === 1 ? 'type' : 'types'}.
						Archived definitions remain reserved and render on existing Cards.
					</p>
				</div>
				<ul class="divide-y divide-border">
					{#each archivedTypes as type (type.id)}
						{@const activeSubtypes = type.subtypes.filter(
							(subtype) => subtype.status !== 'archived'
						)}
						{@const archivedSubtypes = type.subtypes.filter(
							(subtype) => subtype.status === 'archived'
						)}
						<li class="p-4">
							<div class="flex flex-wrap items-start justify-between gap-4">
								<div class="min-w-0 flex-1">
									<div class="flex flex-wrap items-center gap-2">
										<h3 class="text-base font-semibold text-foreground">{type.name}</h3>
										<span
											class="rounded-full border border-border bg-surface-2 px-2 py-0.5 text-xs text-muted-foreground"
										>
											Archived
										</span>
										<span class="text-xs text-muted-foreground">Version {type.version}</span>
									</div>
									{#if type.subtypes.length > 0}
										<div class="mt-2 space-y-2 text-xs text-muted-foreground">
											{#if activeSubtypes.length > 0}
												<div class="flex flex-wrap items-center gap-1.5">
													<span>Subtypes still active when the type is reactivated:</span>
													{#each activeSubtypes as subtype (subtype.id)}
														<span class="rounded-full border border-border bg-surface px-2 py-0.5">
															{subtype.name}
														</span>
													{/each}
												</div>
											{/if}
											{#if archivedSubtypes.length > 0}
												<div class="flex flex-wrap items-center gap-1.5">
													<span>Archived subtypes:</span>
													{#each archivedSubtypes as subtype (subtype.id)}
														<span
															class="rounded-full border border-border bg-surface-2 px-2 py-0.5"
														>
															{subtype.name} (archived)
														</span>
													{/each}
												</div>
											{/if}
										</div>
									{:else}
										<p class="mt-2 text-xs text-subtle">No subtypes defined.</p>
									{/if}
									{#if type.propertyDefinitions.length > 0}
										<dl class="mt-3 grid gap-2 text-xs sm:grid-cols-2 lg:grid-cols-3">
											{#each type.propertyDefinitions as definition (definition.key)}
												<div class="rounded-md border border-border bg-surface-2 px-3 py-2">
													<dt class="font-medium text-foreground">
														{definition.label}
														<span class="font-mono text-[0.68rem] text-subtle">
															({definition.key})
														</span>
													</dt>
													<dd class="mt-1 text-muted-foreground">
														{propertyKindLabel(definition.kind)}{definition.required
															? ' · required'
															: ' · optional'}
													</dd>
												</div>
											{/each}
										</dl>
									{/if}
								</div>
								<div class="flex flex-wrap items-center gap-2">
									<button
										type="button"
										class="inline-flex min-h-9 items-center justify-center rounded-md bg-primary px-3.5 py-2 text-sm font-medium text-primary-foreground hover:bg-primary-hover disabled:opacity-60"
										aria-label={`Reactivate ${type.name}`}
										disabled={typeActionBusy}
										onclick={() => void reactivateType(type)}
									>
										{reactivatingTypeId === type.id ? 'Reactivating…' : 'Reactivate type'}
									</button>
								</div>
							</div>
						</li>
					{/each}
				</ul>
			</section>
		{/if}

		{#if canManage && archivedTemplates.length > 0}
			<section class="rs-panel overflow-hidden" aria-labelledby="archived-card-templates-heading">
				<div class="border-b border-border px-4 py-3">
					<h2 id="archived-card-templates-heading" class="text-base font-semibold text-foreground">
						Archived Card templates
					</h2>
					<p class="mt-1 text-xs text-muted-foreground">
						{archivedTemplates.length} archived {archivedTemplates.length === 1
							? 'template'
							: 'templates'}. Archived templates stay available for reference and can be reactivated
						for new Card drafts.
					</p>
				</div>
				<ul class="divide-y divide-border">
					{#each archivedTemplates as template (template.id)}
						<li class="p-4">
							<div class="flex flex-wrap items-start justify-between gap-4">
								<div class="min-w-0 flex-1">
									<div class="flex flex-wrap items-center gap-2">
										<h3 class="text-base font-semibold text-foreground">{template.name}</h3>
										<span
											class="rounded-full border border-border bg-surface-2 px-2 py-0.5 text-xs text-muted-foreground"
										>
											Archived
										</span>
										<span class="text-xs text-muted-foreground">Version {template.version}</span>
									</div>
									<div
										class="mt-2 flex flex-wrap items-center gap-1.5 text-xs text-muted-foreground"
									>
										<span>Type: {templateTypeName(template)}</span>
										<span aria-hidden="true">·</span>
										<span>Default subtype: {templateSubtypeLabel(template)}</span>
										<span aria-hidden="true">·</span>
										<span>
											{Object.keys(template.propertyValues ?? {}).length} property values ·
											{template.contentBlocks?.length ?? 0} content blocks
										</span>
									</div>
								</div>
								<div class="flex flex-wrap items-center gap-2">
									<button
										type="button"
										class="inline-flex min-h-9 items-center justify-center rounded-md border border-border bg-surface-2 px-3.5 py-2 text-sm font-medium text-foreground hover:bg-surface-hover disabled:opacity-60"
										aria-label={`View archived template ${template.name}`}
										onclick={() => void openTemplateView(template)}
									>
										View
									</button>
									<button
										type="button"
										class="inline-flex min-h-9 items-center justify-center rounded-md bg-primary px-3.5 py-2 text-sm font-medium text-primary-foreground hover:bg-primary-hover disabled:opacity-60"
										aria-label={`Reactivate template ${template.name}`}
										disabled={templateActionBusy}
										onclick={() => void reactivateTemplate(template)}
									>
										{reactivatingTemplateId === template.id ? 'Reactivating…' : 'Reactivate'}
									</button>
								</div>
							</div>
						</li>
					{/each}
				</ul>
			</section>
		{/if}
	{/if}

	<Modal
		id="archive-card-type"
		open={archiveOpen}
		title="Archive Card type"
		description="Archive a Card type without rewriting existing Cards."
		onclose={closeArchiveDialog}
	>
		{#if archiveTarget}
			<div class="space-y-4 text-sm text-muted-foreground">
				<p>
					Archive <strong class="text-foreground">{archiveTarget.name}</strong> to prevent it from being
					selected for new Cards. Archiving does not delete the type or rewrite existing Cards that use
					it.
				</p>
				<p>
					Existing Cards that use this type stay readable and editable, keep their stored values,
					and retain this archived type and subtype assignment. Archiving preserves the definition
					and its stable IDs, so you can reactivate it later from Archived Card types.
				</p>
				<p>
					New Cards cannot select this type or archive-only subtypes while it is archived. Editing
					an existing Card may keep the archived classification while changing unrelated fields.
				</p>
				{#if archiveError}
					<div
						role="alert"
						class="rounded-lg border border-danger/50 bg-danger/10 px-3 py-2.5 text-sm text-danger"
					>
						<p>{archiveError}</p>
						{#if archiveConflict}
							<div class="mt-3 flex flex-wrap items-center gap-2">
								<button
									type="button"
									class="rounded-md border border-danger/50 px-2.5 py-1 text-xs font-medium hover:bg-danger/10 disabled:opacity-60"
									disabled={archiving}
									onclick={() => void reloadArchiveTarget()}
								>
									Reload latest
								</button>
								<button
									type="button"
									class="rounded-md border border-danger/50 px-2.5 py-1 text-xs font-medium hover:bg-danger/10"
									disabled={archiving}
									onclick={closeArchiveDialog}
								>
									Keep Card type
								</button>
							</div>
						{/if}
					</div>
				{/if}
			</div>
		{/if}
		{#snippet footer()}
			<button
				type="button"
				class="inline-flex min-h-9 items-center justify-center rounded-md border border-border bg-surface-2 px-3.5 py-2 text-sm font-medium text-foreground hover:bg-surface-hover disabled:opacity-60"
				disabled={archiving}
				onclick={closeArchiveDialog}
			>
				Cancel
			</button>
			{#if !archiveConflict}
				<button
					type="button"
					class="text-danger-foreground inline-flex min-h-9 items-center justify-center rounded-md bg-danger px-3.5 py-2 text-sm font-medium hover:bg-danger/90 disabled:opacity-60"
					disabled={archiving}
					onclick={() => void confirmArchive()}
				>
					{archiving ? 'Archiving Card type…' : 'Archive Card type'}
				</button>
			{/if}
		{/snippet}
	</Modal>

	<Modal
		id="archive-card-subtype"
		open={subtypeArchiveOpen}
		title="Archive subtype"
		description="Archive a subtype. Existing Cards keep their subtype and labels."
		onclose={closeSubtypeArchiveDialog}
	>
		{#if subtypeArchiveTarget}
			<div class="space-y-4 text-sm text-muted-foreground">
				<p>
					Archive
					<strong class="text-foreground">{subtypeArchiveTarget.subtype.name}</strong> under
					<strong class="text-foreground">{subtypeArchiveTarget.type.name}</strong> to prevent it from
					being selected for new Cards.
				</p>
				<p>
					Existing Cards that use this subtype keep their stored assignment and label. The subtype
					ID is preserved, no Card data is rewritten, and an authorized manager can reactivate the
					subtype by ID later.
				</p>
				{#if subtypeArchiveError}
					<div
						role="alert"
						class="rounded-lg border border-danger/50 bg-danger/10 px-3 py-2.5 text-sm text-danger"
					>
						<p>{subtypeArchiveError}</p>
						{#if subtypeArchiveConflict}
							<div class="mt-3 flex flex-wrap items-center gap-2">
								<button
									type="button"
									class="rounded-md border border-danger/50 px-2.5 py-1 text-xs font-medium hover:bg-danger/10 disabled:opacity-60"
									disabled={subtypeArchiving}
									onclick={() => void reloadSubtypeArchiveTarget()}
								>
									Reload latest
								</button>
								<button
									type="button"
									class="rounded-md border border-danger/50 px-2.5 py-1 text-xs font-medium hover:bg-danger/10"
									disabled={subtypeArchiving}
									onclick={closeSubtypeArchiveDialog}
								>
									Keep subtype
								</button>
							</div>
						{/if}
					</div>
				{/if}
			</div>
		{/if}
		{#snippet footer()}
			<button
				type="button"
				class="inline-flex min-h-9 items-center justify-center rounded-md border border-border bg-surface-2 px-3.5 py-2 text-sm font-medium text-foreground hover:bg-surface-hover disabled:opacity-60"
				disabled={subtypeArchiving}
				onclick={closeSubtypeArchiveDialog}
			>
				Cancel
			</button>
			{#if !subtypeArchiveConflict}
				<button
					type="button"
					class="text-danger-foreground inline-flex min-h-9 items-center justify-center rounded-md bg-danger px-3.5 py-2 text-sm font-medium hover:bg-danger/90 disabled:opacity-60"
					disabled={subtypeArchiving}
					onclick={() => void confirmArchiveSubtype()}
				>
					{subtypeArchiving ? 'Archiving subtype…' : 'Archive subtype'}
				</button>
			{/if}
		{/snippet}
	</Modal>

	<Modal
		id="view-card-template"
		open={templateViewOpen}
		title={templateView?.name ?? 'Card template'}
		description="Reusable template details for new Card drafts."
		onclose={closeTemplateView}
	>
		{#if templateViewLoading && !templateView}
			<p role="status" class="text-sm text-muted-foreground">Loading Card template…</p>
		{:else if templateViewError}
			<div
				role="alert"
				class="rounded-lg border border-danger/50 bg-danger/10 px-3 py-2.5 text-sm text-danger"
			>
				{templateViewError}
			</div>
		{:else if templateView}
			<div class="space-y-4 text-sm">
				<div class="flex flex-wrap items-center gap-2 text-xs text-muted-foreground">
					<span class="rounded-full border border-border bg-surface-2 px-2 py-0.5 text-foreground">
						{templateView.status === 'archived' ? 'Archived' : 'Active'}
					</span>
					<span>Version {templateView.version}</span>
					<span aria-hidden="true">·</span>
					<span>Type: {templateTypeName(templateView)}</span>
					<span aria-hidden="true">·</span>
					<span>Default subtype: {templateSubtypeLabel(templateView)}</span>
				</div>

				{#if templateViewLoading}
					<p role="status" class="text-xs text-muted-foreground">Refreshing template…</p>
				{/if}

				<div>
					<h3 class="text-xs font-semibold tracking-wide text-muted-foreground uppercase">
						Property values
					</h3>
					{#if templatePropertyEntries(templateView).length === 0}
						<p class="mt-1.5 text-muted-foreground">No property values stored.</p>
					{:else}
						<dl class="mt-2 space-y-1.5">
							{#each templatePropertyEntries(templateView) as entry (entry.key)}
								<div
									class="flex items-start justify-between gap-4 rounded-md bg-surface-2 px-3 py-2"
								>
									<dt class="text-muted-foreground">
										{entry.label}
										<span class="font-mono text-[0.68rem] text-subtle">({entry.key})</span>
									</dt>
									<dd class="text-right text-foreground">{entry.value}</dd>
								</div>
							{/each}
						</dl>
					{/if}
				</div>

				<div>
					<h3 class="text-xs font-semibold tracking-wide text-muted-foreground uppercase">
						Content blocks
					</h3>
					<div class="mt-2">
						{#if (templateView.contentBlocks?.length ?? 0) === 0}
							<p class="text-muted-foreground">No content blocks stored.</p>
						{:else}
							<BlockList blocks={templateView.contentBlocks} {worldId} />
						{/if}
					</div>
				</div>

				<p class="text-xs text-muted-foreground">
					Created {formatCardTimestamp(templateView.createdAt)} · Updated
					{formatCardTimestamp(templateView.updatedAt)}
				</p>
			</div>
		{/if}
		{#snippet footer()}
			<button
				type="button"
				class="inline-flex min-h-9 items-center justify-center rounded-md border border-border bg-surface-2 px-3.5 py-2 text-sm font-medium text-foreground hover:bg-surface-hover"
				onclick={closeTemplateView}
			>
				Close
			</button>
		{/snippet}
	</Modal>

	<Modal
		id="view-system-card-template"
		open={systemTemplateViewOpen}
		title={systemTemplateView?.name ?? 'System Card template'}
		description="Platform-owned system template details. Duplicate it into this World to customize it."
		onclose={closeSystemTemplateView}
	>
		{#if systemTemplateView}
			<div class="space-y-4 text-sm">
				<div class="flex flex-wrap items-center gap-2 text-xs text-muted-foreground">
					<span class="rounded-full border border-border bg-surface-2 px-2 py-0.5 text-foreground">
						System
					</span>
					<span>Version {systemTemplateView.version}</span>
					<span aria-hidden="true">·</span>
					<span>Type: {systemTemplateTypeLabel(systemTemplateView)}</span>
					<span aria-hidden="true">·</span>
					<span>Subtype: {systemTemplateSubtypeLabel(systemTemplateView)}</span>
				</div>

				<div>
					<h3 class="text-xs font-semibold tracking-wide text-muted-foreground uppercase">
						Property values
					</h3>
					{#if systemTemplatePropertyEntries(systemTemplateView).length === 0}
						<p class="mt-1.5 text-muted-foreground">No property values stored.</p>
					{:else}
						<dl class="mt-2 space-y-1.5">
							{#each systemTemplatePropertyEntries(systemTemplateView) as entry (entry.key)}
								<div
									class="flex items-start justify-between gap-4 rounded-md bg-surface-2 px-3 py-2"
								>
									<dt class="text-muted-foreground">
										{entry.label}
										<span class="font-mono text-[0.68rem] text-subtle">({entry.key})</span>
									</dt>
									<dd class="text-right text-foreground">{entry.value}</dd>
								</div>
							{/each}
						</dl>
					{/if}
				</div>

				<div>
					<h3 class="text-xs font-semibold tracking-wide text-muted-foreground uppercase">
						Content blocks
					</h3>
					<div class="mt-2">
						{#if (systemTemplateView.contentBlocks?.length ?? 0) === 0}
							<p class="text-muted-foreground">No content blocks stored.</p>
						{:else}
							<BlockList blocks={systemTemplateView.contentBlocks} {worldId} />
						{/if}
					</div>
				</div>
			</div>
		{/if}
		{#snippet footer()}
			<button
				type="button"
				class="inline-flex min-h-9 items-center justify-center rounded-md border border-border bg-surface-2 px-3.5 py-2 text-sm font-medium text-foreground hover:bg-surface-hover"
				onclick={closeSystemTemplateView}
			>
				Close
			</button>
		{/snippet}
	</Modal>

	<Modal
		id="archive-card-template"
		open={archiveTemplateOpen}
		title="Archive Card template"
		description="Archive a template without changing existing Cards."
		onclose={closeArchiveTemplateDialog}
	>
		{#if archiveTemplateTarget}
			<div class="space-y-4 text-sm text-muted-foreground">
				<p>
					Archive <strong class="text-foreground">{archiveTemplateTarget.name}</strong> so it can no longer
					be selected for new Card drafts. Existing Cards created from it keep their values and content
					blocks.
				</p>
				<p>
					The template and its stable ID are preserved, so an authorized manager can reactivate it
					later from Archived Card templates when its Card type is active.
				</p>
				{#if archiveTemplateError}
					<div
						role="alert"
						class="rounded-lg border border-danger/50 bg-danger/10 px-3 py-2.5 text-sm text-danger"
					>
						<p>{archiveTemplateError}</p>
						{#if archiveTemplateConflict}
							<div class="mt-3 flex flex-wrap items-center gap-2">
								<button
									type="button"
									class="rounded-md border border-danger/50 px-2.5 py-1 text-xs font-medium hover:bg-danger/10 disabled:opacity-60"
									disabled={archiveTemplateArchiving}
									onclick={() => void reloadArchiveTemplateTarget()}
								>
									Reload latest
								</button>
								<button
									type="button"
									class="rounded-md border border-danger/50 px-2.5 py-1 text-xs font-medium hover:bg-danger/10"
									disabled={archiveTemplateArchiving}
									onclick={closeArchiveTemplateDialog}
								>
									Keep template
								</button>
							</div>
						{/if}
					</div>
				{/if}
			</div>
		{/if}
		{#snippet footer()}
			<button
				type="button"
				class="inline-flex min-h-9 items-center justify-center rounded-md border border-border bg-surface-2 px-3.5 py-2 text-sm font-medium text-foreground hover:bg-surface-hover disabled:opacity-60"
				disabled={archiveTemplateArchiving}
				onclick={closeArchiveTemplateDialog}
			>
				Cancel
			</button>
			{#if !archiveTemplateConflict}
				<button
					type="button"
					class="text-danger-foreground inline-flex min-h-9 items-center justify-center rounded-md bg-danger px-3.5 py-2 text-sm font-medium hover:bg-danger/90 disabled:opacity-60"
					disabled={archiveTemplateArchiving}
					onclick={() => void confirmArchiveTemplate()}
				>
					{archiveTemplateArchiving ? 'Archiving template…' : 'Archive template'}
				</button>
			{/if}
		{/snippet}
	</Modal>
</div>
