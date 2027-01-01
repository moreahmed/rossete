import { generateUuid } from '#lib/api/cards.ts';
import type { SyncStore } from './db.ts';
import { classifySyncError, SyncStorageError } from './errors.ts';
import {
	resourceKey as makeResourceKey,
	type LocalResourceStateRow,
	type PendingOperationRow,
	type QueueLocalChangeInput,
	type ResourceStatusSummary,
	type SyncAck,
	type SyncAdapter,
	type SyncCoordinatorSnapshot,
	type SyncState,
	type SyncLatestResource
} from './types.ts';

export interface CoordinatorOptions {
	store: SyncStore;
	adapters?: SyncAdapter[];
	now?: () => Date;
	random?: () => number;
	schedule?: (callback: () => void, delayMs: number) => ReturnType<typeof setTimeout>;
	cancelSchedule?: (handle: ReturnType<typeof setTimeout>) => void;
	online?: () => boolean;
}

export interface AckEvent {
	accountId: string;
	worldId: string;
	resourceType: string;
	resourceId: string;
	operationType: string;
	operationId: string;
	/** Version actually submitted, including any own-predecessor handoff. */
	baseVersion?: string | null;
	resourceKey: string;
	/** Resource id used locally before the server assigned/confirmed the canonical id. */
	previousResourceId: string;
	/** Durable local draft snapshot captured when the operation was queued. */
	localPayload?: unknown;
	/** Submitted domain payload for this acknowledged operation. */
	submittedPayload?: unknown;
	ack: SyncAck;
}

const DEFAULT_DEBOUNCE_MS = 700;
const DEFAULT_MAX_WAIT_MS = 5000;
const MAX_BACKOFF_MS = 60_000;
const MAX_PARALLEL_RESOURCES = 4;

function isConflictState(state: SyncState): boolean {
	return state === 'conflict' || state === 'blocked';
}

export class SyncCoordinator {
	readonly store: SyncStore;
	private readonly adapters = new Map<string, SyncAdapter>();
	private readonly now: () => Date;
	private readonly random: () => number;
	private readonly scheduleFn: (
		callback: () => void,
		delayMs: number
	) => ReturnType<typeof setTimeout>;
	private readonly cancelFn: (handle: ReturnType<typeof setTimeout>) => void;
	private readonly onlineFn: () => boolean;

	private accountId: string | null = null;
	private worldId: string | null = null;
	private resources = new Map<string, LocalResourceStateRow>();
	private operations = new Map<string, PendingOperationRow>();
	private storageFailure: string | null = null;
	private readonly listeners = new Set<(snapshot: SyncCoordinatorSnapshot) => void>();
	private readonly ackListeners = new Set<(event: AckEvent) => void>();
	private readonly debounceTimers = new Map<string, ReturnType<typeof setTimeout>>();
	private readonly retryTimers = new Map<string, ReturnType<typeof setTimeout>>();
	private readonly maxWaitStarted = new Map<string, number>();
	private readonly inFlight = new Map<string, Promise<void>>();
	private readonly controllers = new Map<string, AbortController>();
	private readonly lastAcks = new Map<string, AckEvent>();
	private readonly ownVersionSuccessors = new Map<string, Map<string, string>>();
	private globalListenersAttached = false;
	private activeReplayRunning = false;
	private loadingAccount: Promise<void> | null = null;
	private loadedAccountId: string | null = null;
	private paused = false;
	private scopeRevision = 0;
	private localMutation: Promise<unknown> = Promise.resolve();

	private mutateLocal<T>(action: () => Promise<T>): Promise<T> {
		const result = this.localMutation.then(action);
		this.localMutation = result.catch(() => undefined);
		return result;
	}

	constructor(options: CoordinatorOptions) {
		this.store = options.store;
		this.now = options.now ?? (() => new Date());
		this.random = options.random ?? (() => Math.random());
		this.scheduleFn = options.schedule ?? ((callback, delayMs) => setTimeout(callback, delayMs));
		this.cancelFn = options.cancelSchedule ?? ((handle) => clearTimeout(handle));
		this.onlineFn =
			options.online ??
			(() => (typeof navigator === 'undefined' ? true : navigator.onLine !== false));
		for (const adapter of options.adapters ?? []) this.registerAdapter(adapter);
	}

	registerAdapter(adapter: SyncAdapter): void {
		this.adapters.set(adapter.resourceType, adapter);
	}

	getAdapter(resourceType: string): SyncAdapter | undefined {
		return this.adapters.get(resourceType);
	}

	getOperation(operationId: string): PendingOperationRow | undefined {
		return this.operations.get(operationId);
	}

	getOperationsForResource(key: string): PendingOperationRow[] {
		return this.operationsForResource(key);
	}

	getLastAck(key: string): AckEvent | undefined {
		return this.lastAcks.get(key);
	}

	getResourceState(key: string): LocalResourceStateRow | undefined {
		return this.resources.get(key);
	}

	async prepareAccount(accountId: string): Promise<void> {
		await this.ensureAccountLoaded(accountId);
	}

	getSnapshot(): SyncCoordinatorSnapshot {
		const accountId = this.accountId;
		const operations = [...this.operations.values()]
			.filter((operation) => !accountId || operation.accountId === accountId)
			.sort((a, b) => a.createdAt.localeCompare(b.createdAt) || a.sequence - b.sequence);
		const resources = [...this.resources.values()]
			.filter((resource) => !accountId || resource.accountId === accountId)
			.sort((a, b) => a.updatedAt.localeCompare(b.updatedAt));
		return {
			accountId,
			worldId: this.worldId,
			operations,
			resources,
			online: this.onlineFn(),
			storageFailure: this.storageFailure,
			activeCount: operations.filter(
				(operation) =>
					operation.status !== 'acknowledged' &&
					(!this.worldId || operation.worldId === this.worldId)
			).length
		};
	}

	subscribe(listener: (snapshot: SyncCoordinatorSnapshot) => void): () => void {
		this.listeners.add(listener);
		return () => this.listeners.delete(listener);
	}

	onAcknowledged(listener: (event: AckEvent) => void): () => void {
		this.ackListeners.add(listener);
		return () => this.ackListeners.delete(listener);
	}

	private emit(): void {
		const snapshot = this.getSnapshot();
		for (const listener of this.listeners) listener(snapshot);
	}

	async start(accountId: string, worldId: string | null): Promise<void> {
		const revision = ++this.scopeRevision;
		const scopeChanged = this.accountId !== accountId;
		if (scopeChanged) {
			this.stop();
			await Promise.allSettled([...this.inFlight.values()]);
			await this.localMutation;
			if (revision !== this.scopeRevision) return;
			this.resources.clear();
			this.operations.clear();
			this.lastAcks.clear();
			this.ownVersionSuccessors.clear();
			this.loadedAccountId = null;
		}
		this.paused = false;
		this.accountId = accountId;
		this.worldId = worldId;
		this.attachGlobalListeners();
		await this.loadAccount(accountId);
		if (revision !== this.scopeRevision) return;
		if (scopeChanged) this.storageFailure = null;
		this.emit();
		if (worldId) await this.replayWorld(worldId, false);
	}

	async setActiveWorld(worldId: string | null): Promise<void> {
		if (this.worldId === worldId) return;
		this.worldId = worldId;
		this.emit();
		if (worldId) await this.replayWorld(worldId, false);
	}

	stop(): void {
		this.paused = true;
		this.worldId = null;
		this.detachGlobalListeners();
		for (const timer of this.debounceTimers.values()) this.cancelFn(timer);
		for (const timer of this.retryTimers.values()) this.cancelFn(timer);
		this.debounceTimers.clear();
		this.retryTimers.clear();
		this.maxWaitStarted.clear();
		for (const controller of this.controllers.values()) controller.abort();
		this.controllers.clear();
		this.emit();
	}

	private async loadAccount(accountId: string): Promise<void> {
		if (this.loadedAccountId === accountId && !this.loadingAccount) return;
		if (this.loadingAccount && this.loadedAccountId === accountId) {
			await this.loadingAccount;
			return;
		}
		const loading = (async () => {
			const [resources, operations] = await Promise.all([
				this.store.listResources(accountId),
				this.store.listOperations(accountId)
			]);
			this.resources = new Map(resources.map((resource) => [resource.key, resource]));
			this.operations = new Map(operations.map((operation) => [operation.operationId, operation]));

			// A tab closed while a request was in flight must not lose its operation.
			for (const operation of this.operations.values()) {
				if (operation.operationType === 'create' && !operation.idempotencyKey) {
					operation.idempotencyKey = generateUuid();
					await this.store.putOperation(operation);
				}
				if (operation.status === 'sending') {
					operation.status = 'queued';
					operation.nextAttemptAt = null;
					await this.store.putOperation(operation);
				}
			}
			this.loadedAccountId = accountId;
		})();
		this.loadingAccount = loading;
		this.loadedAccountId = accountId;
		try {
			await loading;
		} catch (error) {
			if (this.loadingAccount === loading) this.loadedAccountId = null;
			throw error;
		} finally {
			if (this.loadingAccount === loading) this.loadingAccount = null;
		}
	}

	private async ensureAccountLoaded(accountId: string): Promise<void> {
		if (this.loadedAccountId === accountId) {
			if (this.loadingAccount) await this.loadingAccount;
			return;
		}
		await this.loadAccount(accountId);
	}

	private attachGlobalListeners(): void {
		if (this.globalListenersAttached || typeof window === 'undefined') return;
		this.globalListenersAttached = true;
		window.addEventListener('online', this.handleOnline);
		window.addEventListener('offline', this.handleOffline);
		document.addEventListener('visibilitychange', this.handleVisibility);
		window.addEventListener('focus', this.handleFocus);
	}

	private detachGlobalListeners(): void {
		if (!this.globalListenersAttached || typeof window === 'undefined') return;
		this.globalListenersAttached = false;
		window.removeEventListener('online', this.handleOnline);
		window.removeEventListener('offline', this.handleOffline);
		document.removeEventListener('visibilitychange', this.handleVisibility);
		window.removeEventListener('focus', this.handleFocus);
	}

	private handleOnline = (): void => {
		this.emit();
		if (this.accountId && this.worldId) void this.replayWorld(this.worldId, true);
	};

	private handleOffline = (): void => {
		for (const [key, timer] of this.retryTimers) {
			this.cancelFn(timer);
			this.retryTimers.delete(key);
		}
		this.emit();
	};

	private handleVisibility = (): void => {
		if (typeof document !== 'undefined' && document.visibilityState === 'hidden' && this.worldId) {
			void this.flushWorld(this.worldId, { force: false });
		}
	};

	private handleFocus = (): void => {
		if (this.accountId && this.worldId) void this.replayWorld(this.worldId, false);
	};

	async queueLocalChange(input: QueueLocalChangeInput): Promise<{
		operation: PendingOperationRow;
		resource: LocalResourceStateRow;
	}> {
		return this.mutateLocal(() => this.commitLocalChange(input));
	}

	private async commitLocalChange(input: QueueLocalChangeInput): Promise<{
		operation: PendingOperationRow;
		resource: LocalResourceStateRow;
	}> {
		if (!input.accountId) throw new Error('An authenticated account is required to queue changes.');
		if (!input.worldId) throw new Error('A World is required to queue changes.');
		if (this.accountId && this.accountId !== input.accountId) {
			throw new Error('Cannot queue changes for a different authenticated account.');
		}
		const adapter = this.adapters.get(input.resourceType);
		if (!adapter) throw new Error(`No sync adapter is registered for ${input.resourceType}.`);
		await this.ensureAccountLoaded(input.accountId);

		const key = makeResourceKey(
			input.accountId,
			input.worldId,
			input.resourceType,
			input.resourceId
		);
		const existingResource = this.resources.get(key) ?? (await this.store.getResource(key));
		const existingOperations = this.operationsForResource(key);
		let baseVersion = input.baseVersion ?? existingResource?.baseVersion ?? null;
		// An edit can wait behind a local transaction while its own predecessor is
		// acknowledged. Follow only versions produced by this coordinator, never
		// a remote refresh, so delayed enqueue cannot conflict with its own save.
		if (adapter.chainLocalVersions && baseVersion) {
			const successors = this.ownVersionSuccessors.get(key);
			const visited = new Set<string>();
			while (baseVersion && successors?.has(baseVersion) && !visited.has(baseVersion)) {
				visited.add(baseVersion);
				baseVersion = successors.get(baseVersion)!;
			}
		}
		const now = this.now();
		const nowIso = now.toISOString();

		const candidate: PendingOperationRow = {
			operationId: '',
			accountId: input.accountId,
			worldId: input.worldId,
			resourceKey: key,
			resourceType: input.resourceType,
			resourceId: input.resourceId,
			sequence: 0,
			operationType: input.operationType,
			payload: input.payload,
			localPayload: input.localPayload !== undefined ? input.localPayload : input.payload,
			baseVersion,
			idempotencyKey: input.idempotencyKey ?? null,
			createdAt: nowIso,
			attemptCount: 0,
			nextAttemptAt: null,
			status: 'queued',
			lastErrorCode: null,
			lastErrorMessage: null,
			autoFlush: input.autoFlush ?? true,
			tempResourceId: input.operationType === 'create' ? input.resourceId : undefined
		};

		let replaceAll = false;
		let replacedOperationIds: string[] = [];
		const replaceableOperations = existingOperations.filter(
			(operation) => operation.status !== 'sending'
		);
		if (
			input.replaceExisting === true &&
			existingOperations.length > 0 &&
			replaceableOperations.length === existingOperations.length
		) {
			replaceAll = true;
			replacedOperationIds = existingOperations.map((operation) => operation.operationId);
		}

		const lastOperation = existingOperations.at(-1);
		if (
			lastOperation?.operationType === 'create' &&
			lastOperation.attemptCount > 0 &&
			input.operationType === 'create'
		) {
			if (JSON.stringify(lastOperation.payload) !== JSON.stringify(candidate.payload)) {
				throw new Error(
					'This creation may already be saved on the server. Retry the original creation before editing it, or copy your new draft for recovery.'
				);
			}
			// A lost response is a replay of the same immutable logical creation.
			return { operation: lastOperation, resource: existingResource! };
		}
		let coalescible: PendingOperationRow | undefined = replaceAll
			? existingOperations[0]
			: undefined;
		if (
			!replaceAll &&
			lastOperation &&
			(lastOperation.status === 'queued' || input.retryConflict === true) &&
			lastOperation.status !== 'sending' &&
			(lastOperation.operationType !== 'create' || lastOperation.attemptCount === 0) &&
			lastOperation.operationType === candidate.operationType &&
			(lastOperation.baseVersion ?? null) === (candidate.baseVersion ?? null)
		) {
			if (adapter.canCoalesce) {
				if (adapter.canCoalesce(lastOperation, candidate)) coalescible = lastOperation;
			}
		}
		if (!replaceAll && coalescible) {
			replacedOperationIds = [coalescible.operationId];
		}

		const sequence = coalescible
			? coalescible.sequence
			: existingOperations.reduce((max, operation) => Math.max(max, operation.sequence), 0) + 1;
		const idempotencyKey =
			candidate.idempotencyKey ??
			(!replaceAll || coalescible?.operationType === 'create'
				? coalescible?.idempotencyKey
				: null) ??
			(input.operationType === 'create' ? generateUuid() : null);
		const operation: PendingOperationRow = {
			...candidate,
			operationId: coalescible?.operationId ?? generateUuid(),
			sequence,
			idempotencyKey,
			createdAt: coalescible?.createdAt ?? nowIso,
			attemptCount: coalescible?.attemptCount ?? 0,
			status: 'queued',
			nextAttemptAt: null,
			lastErrorCode: null,
			lastErrorMessage: null,
			lastErrorStatus: null,
			lastFieldErrors: undefined,
			lastRetryAfterSeconds: null
		};

		const resource: LocalResourceStateRow = {
			key,
			accountId: input.accountId,
			worldId: input.worldId,
			resourceType: input.resourceType,
			resourceId: input.resourceId,
			localPayload: input.localPayload !== undefined ? input.localPayload : input.payload,
			baseVersion,
			localVersion: (existingResource?.localVersion ?? 0) + 1,
			serverVersion: existingResource?.serverVersion ?? null,
			updatedAt: nowIso,
			status: 'local_pending'
		};

		try {
			await this.store.commitLocalChange(resource, operation, replacedOperationIds);
			this.storageFailure = null;
		} catch {
			this.storageFailure =
				'Changes could not be saved on this device. Local storage may be full or unavailable. Copy your draft before closing this page.';
			this.emit();
			throw new SyncStorageError(this.storageFailure);
		}

		this.resources.set(key, resource);
		this.operations.set(operation.operationId, operation);
		for (const replacedId of replacedOperationIds) {
			if (replacedId !== operation.operationId) this.operations.delete(replacedId);
		}
		if (!this.maxWaitStarted.has(key)) this.maxWaitStarted.set(key, now.getTime());
		this.clearRetryTimer(key);
		this.emit();

		if (operation.autoFlush !== false) this.scheduleDebounce(key, adapter, input.debounceMs);

		return { operation, resource };
	}

	private scheduleDebounce(key: string, adapter: SyncAdapter, overrideDebounceMs?: number): void {
		const existing = this.debounceTimers.get(key);
		if (existing) this.cancelFn(existing);
		const nowMs = this.now().getTime();
		const first = this.maxWaitStarted.get(key) ?? nowMs;
		const debounce = Math.max(0, overrideDebounceMs ?? adapter.debounceMs ?? DEFAULT_DEBOUNCE_MS);
		const maxWait = Math.max(debounce, adapter.maxWaitMs ?? DEFAULT_MAX_WAIT_MS);
		const remainingMaxWait = Math.max(0, first + maxWait - nowMs);
		const delay = Math.min(debounce, remainingMaxWait);
		const timer = this.scheduleFn(() => {
			this.debounceTimers.delete(key);
			void this.flushResource(key);
		}, delay);
		this.debounceTimers.set(key, timer);
	}

	private clearRetryTimer(key: string): void {
		const timer = this.retryTimers.get(key);
		if (timer) this.cancelFn(timer);
		this.retryTimers.delete(key);
	}

	private scheduleRetry(key: string, delayMs: number): void {
		this.clearRetryTimer(key);
		if (!this.onlineFn()) return;
		const timer = this.scheduleFn(
			() => {
				this.retryTimers.delete(key);
				void this.flushResource(key, { force: true });
			},
			Math.max(0, delayMs)
		);
		this.retryTimers.set(key, timer);
	}

	private operationsForResource(key: string): PendingOperationRow[] {
		return [...this.operations.values()]
			.filter((operation) => operation.resourceKey === key)
			.sort((a, b) => a.sequence - b.sequence || a.createdAt.localeCompare(b.createdAt));
	}

	private operationsForWorld(worldId: string): PendingOperationRow[] {
		return [...this.operations.values()].filter(
			(operation) => operation.worldId === worldId && operation.status !== 'acknowledged'
		);
	}

	private async replayWorld(worldId: string, force: boolean): Promise<void> {
		if (!this.accountId || this.activeReplayRunning) return;
		this.activeReplayRunning = true;
		try {
			const keys = new Set(
				this.operationsForWorld(worldId)
					.filter(
						(operation) =>
							operation.status === 'queued' &&
							(force || operation.autoFlush !== false || operation.attemptCount > 0)
					)
					.map((operation) => operation.resourceKey)
			);
			const list = [...keys];
			for (let index = 0; index < list.length; index += MAX_PARALLEL_RESOURCES) {
				const batch = list.slice(index, index + MAX_PARALLEL_RESOURCES);
				// Reconnect includes explicit-submit recovery work, but never skips backoff.
				await Promise.all(batch.map((key) => this.flushResource(key, { force: false })));
			}
		} finally {
			this.activeReplayRunning = false;
		}
	}

	async flushWorld(worldId: string, options: { force?: boolean } = { force: true }): Promise<void> {
		const keys = new Set(
			this.operationsForWorld(worldId)
				.filter((operation) => operation.status === 'queued')
				.map((operation) => operation.resourceKey)
		);
		const list = [...keys];
		for (let index = 0; index < list.length; index += MAX_PARALLEL_RESOURCES) {
			const batch = list.slice(index, index + MAX_PARALLEL_RESOURCES);
			await Promise.all(batch.map((key) => this.flushResource(key, options)));
		}
	}

	flushResource(
		key: string,
		options: { force?: boolean; ignoreOffline?: boolean } = {}
	): Promise<void> {
		const running = this.inFlight.get(key);
		if (running) return running;
		const adapter = this.adapterForResourceKey(key);
		if (!adapter) return Promise.resolve();
		const operations = this.operationsForResource(key);
		const next = operations[0];
		if (!next) return Promise.resolve();
		if (this.paused || next.accountId !== (this.accountId ?? this.loadedAccountId))
			return Promise.resolve();
		if (this.accountId && next.worldId !== this.worldId) return Promise.resolve();
		if (next.status === 'conflict' || next.status === 'blocked') return Promise.resolve();
		if (next.status === 'sending') return Promise.resolve();
		if (!options.force && next.nextAttemptAt) {
			const retryAt = Date.parse(next.nextAttemptAt);
			if (Number.isFinite(retryAt) && retryAt > this.now().getTime()) {
				if (next.autoFlush !== false || next.attemptCount > 0)
					this.scheduleRetry(key, retryAt - this.now().getTime());
				return Promise.resolve();
			}
		}
		if (!this.onlineFn() && options.ignoreOffline !== true) {
			const resource = this.resources.get(key);
			if (resource && !isConflictState(resource.status)) {
				resource.status = 'offline';
				void this.store.putResource(resource).catch(() => undefined);
			}
			this.emit();
			return Promise.resolve();
		}

		const debounceTimer = this.debounceTimers.get(key);
		if (debounceTimer) {
			this.cancelFn(debounceTimer);
			this.debounceTimers.delete(key);
		}
		this.clearRetryTimer(key);
		this.maxWaitStarted.delete(key);
		const promise = this.runResource(key, adapter).finally(() => {
			this.inFlight.delete(key);
		});
		this.inFlight.set(key, promise);
		return promise;
	}

	private adapterForResourceKey(key: string): SyncAdapter | undefined {
		const resource = this.resources.get(key);
		if (resource) return this.adapters.get(resource.resourceType);
		const operation = [...this.operations.values()].find((entry) => entry.resourceKey === key);
		return operation ? this.adapters.get(operation.resourceType) : undefined;
	}

	private async runResource(key: string, initialAdapter: SyncAdapter): Promise<void> {
		let activeKey = key;
		for (let iteration = 0; iteration < 25; iteration += 1) {
			const operations = this.operationsForResource(activeKey);
			const operation = operations[0];
			if (!operation || operation.status !== 'queued') break;
			if (this.paused || operation.accountId !== (this.accountId ?? this.loadedAccountId)) break;
			if (this.accountId && operation.worldId !== this.worldId) break;
			const adapter = this.adapters.get(operation.resourceType) ?? initialAdapter;
			const resource = this.resources.get(activeKey);
			if (!resource) break;
			const now = this.now();
			const nowIso = now.toISOString();

			operation.status = 'sending';
			operation.attemptCount += 1;
			operation.nextAttemptAt = null;
			resource.status = 'syncing';
			resource.updatedAt = nowIso;
			try {
				await this.store.putOperation(operation);
				await this.store.putResource(resource);
			} catch {
				this.handleStorageFailure(operation, resource);
				return;
			}
			this.emit();

			// Account/World scope may change while IndexedDB commits the sending state.
			if (
				this.paused ||
				operation.accountId !== (this.accountId ?? this.loadedAccountId) ||
				(this.accountId && operation.worldId !== this.worldId)
			) {
				operation.status = 'queued';
				resource.status = 'local_pending';
				try {
					await this.store.putOperation(operation);
					await this.store.putResource(resource);
				} catch {
					this.handleStorageFailure(operation, resource);
				}
				this.emit();
				break;
			}

			const controller = new AbortController();
			this.controllers.set(activeKey, controller);
			try {
				const ack = await adapter.submit({ ...operation }, controller.signal);
				this.controllers.delete(activeKey);
				activeKey = await this.mutateLocal(() => this.applyAck(activeKey, operation, ack, adapter));
				// Continue to the next queued operation for this resource in order.
			} catch (error) {
				this.controllers.delete(activeKey);
				if (controller.signal.aborted) {
					operation.status = 'queued';
					operation.nextAttemptAt = null;
					await this.store.putOperation(operation).catch(() => undefined);
					this.emit();
					break;
				}
				if (error instanceof SyncStorageError) break;
				const classified = classifySyncError(error, operation.resourceType);
				const offline = !this.onlineFn() || classified.kind === 'offline';
				operation.lastErrorStatus = classified.status;
				if (classified.kind === 'conflict') {
					operation.status = 'conflict';
					operation.lastErrorCode = classified.code;
					operation.lastErrorMessage = classified.message;
					operation.lastFieldErrors = classified.fieldErrors;
					operation.lastRetryAfterSeconds = classified.retryAfterSeconds;
					operation.nextAttemptAt = null;
					resource.status = 'conflict';
				} else if (classified.kind === 'blocked') {
					operation.status = 'blocked';
					operation.lastErrorCode = classified.code;
					operation.lastErrorMessage = classified.message;
					operation.lastFieldErrors = classified.fieldErrors;
					operation.lastRetryAfterSeconds = classified.retryAfterSeconds;
					operation.nextAttemptAt = null;
					resource.status = 'blocked';
				} else {
					const delayMs = this.retryDelayMs(operation.attemptCount, classified.retryAfterSeconds);
					operation.status = 'queued';
					operation.lastErrorCode = classified.code;
					operation.lastErrorMessage = classified.message;
					operation.lastFieldErrors = classified.fieldErrors;
					operation.lastRetryAfterSeconds = classified.retryAfterSeconds;
					operation.nextAttemptAt = new Date(this.now().getTime() + delayMs).toISOString();
					resource.status = offline ? 'offline' : 'error';
					this.scheduleRetry(activeKey, delayMs);
				}
				resource.updatedAt = new Date().toISOString();
				try {
					await this.store.putOperation(operation);
					await this.store.putResource(resource);
				} catch {
					this.handleStorageFailure(operation, resource);
					return;
				}
				this.operations.set(operation.operationId, operation);
				this.resources.set(activeKey, resource);
				this.emit();
				break;
			}
		}
	}

	private handleStorageFailure(
		operation: PendingOperationRow,
		resource: LocalResourceStateRow
	): void {
		operation.status = 'blocked';
		operation.lastErrorCode = 'dependency_unavailable';
		operation.lastErrorStatus = 0;
		operation.lastErrorMessage =
			'Changes could not be persisted on this device. Copy your draft and try again.';
		resource.status = 'blocked';
		this.operations.set(operation.operationId, operation);
		this.resources.set(resource.key, resource);
		this.storageFailure =
			'Changes could not be saved on this device. Local storage may be full or unavailable. Copy your draft before closing this page.';
		this.emit();
	}

	private retryDelayMs(attempt: number, retryAfterSeconds: number | null | undefined): number {
		if (typeof retryAfterSeconds === 'number' && retryAfterSeconds >= 0) {
			return retryAfterSeconds * 1000;
		}
		const exponential = Math.min(MAX_BACKOFF_MS, 2000 * 2 ** Math.max(0, attempt - 1));
		const jitter = Math.floor(this.random() * Math.min(250, exponential * 0.25));
		return exponential + jitter;
	}

	private async applyAck(
		key: string,
		operation: PendingOperationRow,
		ack: SyncAck,
		adapter: SyncAdapter
	): Promise<string> {
		const nowIso = this.now().toISOString();
		const slotKey = operation.resourceKey || key;
		const initialResource = this.resources.get(slotKey);
		if (!initialResource) throw new SyncStorageError('The local recovery draft is unavailable.');
		const localPayload = operation.localPayload ?? initialResource.localPayload;
		const nextKey =
			ack.resourceId && ack.resourceId !== operation.resourceId
				? makeResourceKey(
						operation.accountId,
						operation.worldId,
						operation.resourceType,
						ack.resourceId
					)
				: slotKey;
		const remaining = this.operationsForResource(slotKey)
			.filter((pending) => pending.operationId !== operation.operationId)
			.map((pending) => ({
				...pending,
				resourceKey: nextKey,
				resourceId: ack.resourceId ?? pending.resourceId,
				baseVersion:
					adapter.chainLocalVersions &&
					pending.attemptCount === 0 &&
					pending.status === 'queued' &&
					pending.baseVersion === operation.baseVersion
						? ack.serverVersion
						: pending.baseVersion
			}));
		const resource: LocalResourceStateRow = {
			...initialResource,
			key: nextKey,
			resourceId: ack.resourceId ?? initialResource.resourceId,
			baseVersion: ack.serverVersion ?? initialResource.baseVersion,
			serverVersion: ack.serverVersion ?? initialResource.serverVersion,
			updatedAt: nowIso,
			status: remaining.length > 0 ? 'local_pending' : 'saved'
		};
		try {
			await this.store.commitAcknowledgement(operation.operationId, slotKey, resource, remaining);
		} catch {
			this.handleStorageFailure(operation, initialResource);
			throw new SyncStorageError(this.storageFailure!);
		}
		this.operations.delete(operation.operationId);
		if (
			adapter.chainLocalVersions &&
			operation.baseVersion &&
			ack.serverVersion &&
			operation.baseVersion !== ack.serverVersion
		) {
			const successors = this.ownVersionSuccessors.get(slotKey) ?? new Map<string, string>();
			successors.set(operation.baseVersion, ack.serverVersion);
			this.ownVersionSuccessors.set(nextKey, successors);
			if (nextKey !== slotKey) this.ownVersionSuccessors.delete(slotKey);
		}
		for (const pending of remaining) this.operations.set(pending.operationId, pending);
		if (nextKey !== slotKey) this.resources.delete(slotKey);
		this.resources.set(nextKey, resource);
		if (remaining.length === 0) this.maxWaitStarted.delete(slotKey);
		if (nextKey !== slotKey) {
			const timer = this.debounceTimers.get(slotKey);
			if (timer) this.cancelFn(timer);
			this.debounceTimers.delete(slotKey);
			this.clearRetryTimer(slotKey);
		}
		this.emit();
		const ackEvent: AckEvent = {
			accountId: operation.accountId,
			worldId: operation.worldId,
			resourceType: operation.resourceType,
			resourceId: ack.resourceId ?? operation.resourceId,
			operationType: operation.operationType,
			operationId: operation.operationId,
			baseVersion: operation.baseVersion,
			resourceKey: nextKey,
			previousResourceId: operation.resourceId,
			localPayload,
			submittedPayload: operation.payload,
			ack
		};
		this.lastAcks.set(nextKey, ackEvent);
		if (slotKey !== nextKey) this.lastAcks.set(slotKey, ackEvent);
		for (const listener of this.ackListeners) listener(ackEvent);
		if (typeof window !== 'undefined') {
			window.dispatchEvent(new CustomEvent('rossete:sync-acknowledged', { detail: ackEvent }));
		}
		return nextKey;
	}

	async retryResource(key: string): Promise<void> {
		const operations = this.operationsForResource(key);
		const oldest = operations[0];
		if (!oldest) return;
		if (oldest.status === 'conflict' || oldest.status === 'blocked') {
			oldest.status = 'queued';
			oldest.nextAttemptAt = null;
			oldest.lastErrorCode = null;
			oldest.lastErrorMessage = null;
			oldest.lastErrorStatus = null;
			oldest.lastFieldErrors = undefined;
			oldest.lastRetryAfterSeconds = null;
			await this.store.putOperation(oldest).catch(() => undefined);
			const resource = this.resources.get(key);
			if (resource) {
				resource.status = 'local_pending';
				resource.updatedAt = this.now().toISOString();
				this.resources.set(key, resource);
				await this.store.putResource(resource).catch(() => undefined);
			}
			this.emit();
		}
		await this.flushResource(key, { force: true });
	}

	async resolveUseServerVersion(key: string): Promise<SyncLatestResource> {
		const resource = this.resources.get(key);
		const operations = this.operationsForResource(key);
		const operation = operations[0];
		const adapter = resource
			? this.adapters.get(resource.resourceType)
			: operation
				? this.adapters.get(operation.resourceType)
				: undefined;
		if (!adapter || !operation) throw new Error('No pending change exists for this resource.');
		const controller = new AbortController();
		const latest = await adapter.fetchLatest({ ...operation }, controller.signal);
		const nowIso = this.now().toISOString();
		try {
			if (resource) {
				const updated: LocalResourceStateRow = {
					...resource,
					localPayload:
						latest.canonicalPayload !== undefined
							? latest.canonicalPayload
							: latest.serverPayload !== undefined
								? latest.serverPayload
								: resource.localPayload,
					baseVersion: latest.baseVersion,
					serverVersion: latest.baseVersion,
					updatedAt: nowIso,
					status: 'clean'
				};
				await this.store.replaceResourceState(key, updated);
				this.resources.set(key, updated);
			} else {
				await this.store.replaceResourceState(key, null);
			}
		} catch {
			this.storageFailure =
				'The server version was loaded, but local storage could not be updated. Copy your draft before closing this page.';
			this.emit();
			throw new SyncStorageError(this.storageFailure);
		}
		for (const pending of operations) this.operations.delete(pending.operationId);
		this.maxWaitStarted.delete(key);
		this.clearRetryTimer(key);
		this.emit();
		return latest;
	}

	async applyLatestToOperation(key: string): Promise<void> {
		const operations = this.operationsForResource(key);
		const operation = operations[0];
		if (!operation) return;
		const adapter = this.adapters.get(operation.resourceType);
		if (!adapter) throw new Error('No adapter exists for this resource.');
		const controller = new AbortController();
		const latest = await adapter.fetchLatest({ ...operation }, controller.signal);
		let rebased = {
			baseVersion: latest.baseVersion,
			payload: operation.payload,
			operationType: operation.operationType,
			resourceId: operation.resourceId
		};
		if (adapter.prepareApplyToLatest) {
			rebased = {
				...rebased,
				...(await adapter.prepareApplyToLatest({ ...operation }, latest))
			};
		}
		const resource = this.resources.get(key);
		const oldKey = operation.resourceKey;
		let newKey = oldKey;
		if (rebased.resourceId && rebased.resourceId !== operation.resourceId) {
			newKey = makeResourceKey(
				operation.accountId,
				operation.worldId,
				operation.resourceType,
				rebased.resourceId
			);
		}
		operation.baseVersion = rebased.baseVersion;
		operation.payload = rebased.payload ?? operation.payload;
		operation.operationType = rebased.operationType ?? operation.operationType;
		operation.resourceId = rebased.resourceId ?? operation.resourceId;
		operation.resourceKey = newKey;
		operation.status = 'queued';
		operation.attemptCount = 0;
		operation.nextAttemptAt = null;
		operation.lastErrorCode = null;
		operation.lastErrorMessage = null;
		operation.lastErrorStatus = null;
		operation.lastFieldErrors = undefined;
		operation.lastRetryAfterSeconds = null;
		try {
			if (newKey !== oldKey) {
				await this.store.deleteOperation(operation.operationId);
				await this.store.updateOperationsResource(
					oldKey,
					resource?.resourceId ?? operations[0].resourceId,
					operation.resourceId,
					newKey,
					rebased.baseVersion
				);
			}
			await this.store.putOperation(operation);
			if (resource) {
				const moved: LocalResourceStateRow = {
					...resource,
					key: newKey,
					resourceId: operation.resourceId,
					baseVersion: rebased.baseVersion,
					updatedAt: this.now().toISOString(),
					status: 'local_pending'
				};
				if (newKey !== oldKey) {
					await this.store.deleteResource(oldKey);
					this.resources.delete(oldKey);
				}
				await this.store.putResource(moved);
				this.resources.set(newKey, moved);
			}
		} catch {
			this.storageFailure =
				'The latest version was fetched, but local storage could not be updated. Copy your draft before closing this page.';
			this.emit();
			throw new SyncStorageError(this.storageFailure);
		}
		this.operations.set(operation.operationId, operation);
		this.clearRetryTimer(oldKey);
		this.emit();
		await this.flushResource(newKey, { force: true });
	}

	/** Explicitly drop one preserved local operation (for example, discarding a block draft). */
	async cancelOperation(operationId: string): Promise<void> {
		const operation = this.operations.get(operationId);
		if (!operation || operation.status === 'sending') return;
		const key = operation.resourceKey;
		try {
			await this.store.deleteOperation(operationId);
			this.operations.delete(operationId);
			const remaining = this.operationsForResource(key);
			const resource = this.resources.get(key);
			if (resource) {
				if (remaining.length === 0 && resource.resourceId.startsWith('pending:')) {
					await this.store.deleteResource(key);
					this.resources.delete(key);
				} else {
					const updated: LocalResourceStateRow = {
						...resource,
						status:
							remaining.length > 0 ? 'local_pending' : resource.serverVersion ? 'saved' : 'clean',
						updatedAt: this.now().toISOString()
					};
					await this.store.putResource(updated);
					this.resources.set(key, updated);
				}
			}
			this.storageFailure = null;
		} catch {
			this.storageFailure =
				'The local draft could not be removed from this device. It may reappear after reload.';
		}
		if (this.operationsForResource(key).length === 0) {
			this.maxWaitStarted.delete(key);
			this.clearRetryTimer(key);
			const timer = this.debounceTimers.get(key);
			if (timer) {
				this.cancelFn(timer);
				this.debounceTimers.delete(key);
			}
		}
		this.emit();
	}

	async discardLocalDraft(key: string): Promise<void> {
		const operations = this.operationsForResource(key);
		if (operations.some((operation) => operation.status === 'sending')) {
			throw new Error('Wait for the current save to finish before discarding this draft.');
		}
		try {
			await this.store.replaceResourceState(key, null);
		} catch {
			this.storageFailure = 'The local draft could not be removed from this device.';
			this.emit();
			throw new SyncStorageError(this.storageFailure);
		}
		for (const operation of operations) this.operations.delete(operation.operationId);
		this.resources.delete(key);
		this.maxWaitStarted.delete(key);
		this.clearRetryTimer(key);
		const timer = this.debounceTimers.get(key);
		if (timer) {
			this.cancelFn(timer);
			this.debounceTimers.delete(key);
		}
		this.emit();
	}

	getDraftText(key: string, operationId?: string): string {
		const operations = this.operationsForResource(key);
		const operation = operationId ? this.operations.get(operationId) : operations[0];
		if (!operation) return '';
		const resource = this.resources.get(key);
		const adapter = this.adapters.get(operation.resourceType);
		let data: unknown;
		try {
			data = adapter?.serializeDraft
				? adapter.serializeDraft(operation, resource)
				: {
						worldId: operation.worldId,
						resourceType: operation.resourceType,
						resourceId: operation.resourceId,
						baseVersion: operation.baseVersion,
						payload: operation.payload,
						localPayload: resource?.localPayload
					};
		} catch {
			data = { payload: operation.payload };
		}
		return JSON.stringify(data, null, 2);
	}

	deriveResourceStatus(
		accountId: string,
		worldId: string,
		resourceType: string,
		resourceId: string
	): ResourceStatusSummary {
		const key = makeResourceKey(accountId, worldId, resourceType, resourceId);
		const resource = this.resources.get(key);
		const operations = this.operationsForResource(key);
		return this.summarize(key, resource, operations);
	}

	summarizeResourceKey(key: string): ResourceStatusSummary {
		return this.summarize(key, this.resources.get(key), this.operationsForResource(key));
	}

	private summarize(
		key: string,
		resource: LocalResourceStateRow | undefined,
		operations: PendingOperationRow[]
	): ResourceStatusSummary {
		const online = this.onlineFn();
		const conflictCount = operations.filter((operation) => operation.status === 'conflict').length;
		const blockedCount = operations.filter((operation) => operation.status === 'blocked').length;
		const syncingCount = operations.filter((operation) => operation.status === 'sending').length;
		let state: SyncState;
		if (operations.length === 0) {
			state = resource?.status === 'saved' ? 'saved' : 'clean';
		} else if (conflictCount > 0) {
			state = 'conflict';
		} else if (blockedCount > 0) {
			state = 'blocked';
		} else if (syncingCount > 0) {
			state = 'syncing';
		} else if (!online) {
			state = 'offline';
		} else if (operations.some((operation) => operation.lastErrorCode)) {
			state = 'error';
		} else {
			state = 'local_pending';
		}
		const oldest = operations[0];
		const lastErrorCode = (oldest?.lastErrorCode ?? null) as ResourceStatusSummary['lastErrorCode'];
		const message = syncStateMessage(state, oldest?.lastErrorMessage ?? null, operations.length);
		return {
			state,
			message,
			operationCount: operations.length,
			conflictCount,
			blockedCount,
			errorCount: operations.filter(
				(operation) =>
					operation.status === 'queued' &&
					Boolean(operation.lastErrorCode) &&
					operation.lastErrorCode !== 'rate_limited'
			).length,
			syncingCount,
			resourceKeys: [key],
			lastErrorCode,
			updatedAt: oldest?.createdAt ?? resource?.updatedAt ?? null
		};
	}

	getWorldStatus(worldId: string, accountId = this.accountId): ResourceStatusSummary {
		const operations = [...this.operations.values()].filter(
			(operation) =>
				operation.worldId === worldId &&
				(!accountId || operation.accountId === accountId) &&
				operation.status !== 'acknowledged'
		);
		const keys = [...new Set(operations.map((operation) => operation.resourceKey))];
		const resources = keys
			.map((key) => this.resources.get(key))
			.filter((resource): resource is LocalResourceStateRow => Boolean(resource));
		return this.summarizeWorld(worldId, operations, resources);
	}

	private summarizeWorld(
		worldId: string,
		operations: PendingOperationRow[],
		resources: LocalResourceStateRow[]
	): ResourceStatusSummary {
		void worldId;
		const online = this.onlineFn();
		const conflictCount = operations.filter((operation) => operation.status === 'conflict').length;
		const blockedCount = operations.filter((operation) => operation.status === 'blocked').length;
		const syncingCount = operations.filter((operation) => operation.status === 'sending').length;
		let state: SyncState;
		if (operations.length === 0) {
			state = resources.some((resource) => resource.status === 'saved') ? 'saved' : 'clean';
		} else if (conflictCount > 0) state = 'conflict';
		else if (blockedCount > 0) state = 'blocked';
		else if (syncingCount > 0) state = 'syncing';
		else if (!online) state = 'offline';
		else if (operations.some((operation) => operation.lastErrorCode)) state = 'error';
		else state = 'local_pending';
		return {
			state,
			message: syncStateMessage(state, null, operations.length),
			operationCount: operations.length,
			conflictCount,
			blockedCount,
			errorCount: operations.filter(
				(operation) =>
					operation.status === 'queued' &&
					Boolean(operation.lastErrorCode) &&
					operation.lastErrorCode !== 'rate_limited'
			).length,
			syncingCount,
			resourceKeys: [...new Set(operations.map((operation) => operation.resourceKey))],
			lastErrorCode: (operations[0]?.lastErrorCode ??
				null) as ResourceStatusSummary['lastErrorCode'],
			updatedAt: operations[0]?.createdAt ?? null
		};
	}
}

export function syncStateMessage(
	state: SyncState,
	errorMessage: string | null,
	operationCount: number
): string {
	switch (state) {
		case 'clean':
			return 'Saved';
		case 'saved':
			return 'Saved';
		case 'local_pending':
			return 'Saved on this device · Waiting to sync';
		case 'syncing':
			return 'Syncing…';
		case 'offline':
			return 'Offline · Changes saved on this device';
		case 'conflict':
			return 'Needs attention · Conflict with a newer server version';
		case 'blocked':
			return errorMessage
				? `Needs attention · ${errorMessage}`
				: 'Needs attention · Changes require action before syncing';
		case 'error':
			return errorMessage
				? `Sync error · ${errorMessage}`
				: `Sync error · ${operationCount} change${operationCount === 1 ? '' : 's'} waiting to retry`;
	}
}
