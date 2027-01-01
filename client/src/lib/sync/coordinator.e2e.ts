import { expect, test } from '@playwright/test';
import { createDocumentBlocksSyncAdapter } from './adapters/document-blocks.ts';
import { SyncCoordinator, type AckEvent } from './coordinator.ts';
import { MemorySyncStore } from './db.ts';
import { SyncStorageError, operationToDocumentApiError } from './errors.ts';
import {
	resourceKey,
	type PendingOperationRow,
	type SyncAck,
	type SyncAdapter,
	type SyncLatestResource
} from './types.ts';

const ACCOUNT = 'account-1';
const WORLD_A = 'world-a';
const WORLD_B = 'world-b';

class SyncRequestError extends Error {
	status: number;
	code: string;
	retryAfterSeconds?: number;

	constructor(status: number, code: string, message: string, retryAfterSeconds?: number) {
		super(message);
		this.name = 'SyncRequestError';
		this.status = status;
		this.code = code;
		this.retryAfterSeconds = retryAfterSeconds;
	}
}

class FakeClock {
	nowMs = Date.parse('2026-01-01T00:00:00.000Z');
	private nextId = 1;
	private timers = new Map<number, { callback: () => void; at: number }>();

	now = () => new Date(this.nowMs);

	schedule = (callback: () => void, delayMs: number) => {
		const id = this.nextId++;
		this.timers.set(id, { callback, at: this.nowMs + Math.max(0, delayMs) });
		return id as unknown as ReturnType<typeof setTimeout>;
	};

	cancelSchedule = (handle: ReturnType<typeof setTimeout>) => {
		this.timers.delete(handle as unknown as number);
	};

	get pendingDelays(): number[] {
		return [...this.timers.values()].map((timer) => timer.at - this.nowMs);
	}

	async advance(ms: number): Promise<void> {
		const target = this.nowMs + ms;
		for (let guard = 0; guard < 100; guard += 1) {
			const due = [...this.timers.entries()]
				.filter(([, timer]) => timer.at <= target)
				.sort((a, b) => a[1].at - b[1].at)[0];
			if (!due) break;
			this.timers.delete(due[0]);
			this.nowMs = Math.max(this.nowMs, due[1].at);
			due[1].callback();
			await settle();
		}
		this.nowMs = target;
	}
}

async function settle(): Promise<void> {
	await new Promise((resolve) => setTimeout(resolve, 0));
	await new Promise((resolve) => setTimeout(resolve, 0));
}

function deferred<T>() {
	let resolve!: (value: T) => void;
	let reject!: (reason?: unknown) => void;
	const promise = new Promise<T>((res, rej) => {
		resolve = res;
		reject = rej;
	});
	return { promise, resolve, reject };
}

interface MockAdapterOptions {
	canCoalesce?: SyncAdapter['canCoalesce'];
	submit?: (operation: PendingOperationRow, signal: AbortSignal) => Promise<SyncAck>;
	fetchLatest?: (
		operation: PendingOperationRow,
		signal: AbortSignal
	) => Promise<SyncLatestResource>;
	prepareApplyToLatest?: SyncAdapter['prepareApplyToLatest'];
	resourceType?: string;
}

function mockAdapter(options: MockAdapterOptions = {}) {
	const resourceType = options.resourceType ?? 'card';
	const submissions: PendingOperationRow[] = [];
	const latestFetches: PendingOperationRow[] = [];
	const signals: AbortSignal[] = [];
	const adapter: SyncAdapter = {
		resourceType,
		debounceMs: 10,
		maxWaitMs: 50,
		canCoalesce: options.canCoalesce ?? (() => false),
		async submit(operation, signal) {
			submissions.push(operation);
			signals.push(signal);
			return options.submit
				? options.submit(operation, signal)
				: { resourceId: operation.resourceId, serverVersion: '"2"' };
		},
		async fetchLatest(operation, signal) {
			latestFetches.push(operation);
			return options.fetchLatest ? options.fetchLatest(operation, signal) : { baseVersion: '"2"' };
		},
		prepareApplyToLatest: options.prepareApplyToLatest
	};
	return { adapter, submissions, latestFetches, signals };
}

function coordinatorFor(
	store: MemorySyncStore,
	adapter: SyncAdapter,
	clock: FakeClock,
	online: () => boolean
) {
	return new SyncCoordinator({
		store,
		adapters: [adapter],
		now: clock.now,
		random: () => 0,
		schedule: clock.schedule,
		cancelSchedule: clock.cancelSchedule,
		online
	});
}

test('keeps offline changes durable and replays them after a tab reload', async () => {
	const store = new MemorySyncStore();
	const clock = new FakeClock();
	let online = false;
	const firstAdapter = mockAdapter({
		submit: (operation) =>
			Promise.resolve({ resourceId: operation.resourceId, serverVersion: '"2"' })
	});
	const first = coordinatorFor(store, firstAdapter.adapter, clock, () => online);
	await first.start(ACCOUNT, WORLD_A);

	const { operation, resource } = await first.queueLocalChange({
		accountId: ACCOUNT,
		worldId: WORLD_A,
		resourceType: 'card',
		resourceId: 'card-1',
		operationType: 'update',
		payload: { name: 'Offline edit' },
		localPayload: { form: { name: 'Offline edit' } },
		baseVersion: '"1"'
	});
	const key = resource.key;
	await first.flushResource(key);
	expect(firstAdapter.submissions).toHaveLength(0);
	expect(first.getResourceState(key)?.status).toBe('offline');
	expect(first.getWorldStatus(WORLD_A).state).toBe('offline');
	expect(await store.getOperation(operation.operationId)).toMatchObject({
		status: 'queued',
		payload: { name: 'Offline edit' }
	});
	expect(store.resources.get(key)?.localPayload).toEqual({ form: { name: 'Offline edit' } });

	// Explicit-submit operations stay queued after reload until the user retries or connectivity returns.
	await first.queueLocalChange({
		accountId: ACCOUNT,
		worldId: WORLD_A,
		resourceType: 'card',
		resourceId: 'card-2',
		operationType: 'update',
		payload: { name: 'Explicit edit' },
		baseVersion: '"1"',
		autoFlush: false
	});
	first.stop();

	const reloadAdapter = mockAdapter({
		submit: (operation) =>
			Promise.resolve({
				resourceId: operation.resourceId,
				serverVersion: operation.resourceId === 'card-2' ? '"3"' : '"2"'
			})
	});
	const reloadClock = new FakeClock();
	online = true;
	const reloaded = coordinatorFor(store, reloadAdapter.adapter, reloadClock, () => online);
	await reloaded.start(ACCOUNT, WORLD_A);
	await settle();
	expect(reloadAdapter.submissions.map((entry) => entry.resourceId)).toEqual(['card-1']);
	expect(reloaded.deriveResourceStatus(ACCOUNT, WORLD_A, 'card', 'card-1').state).toBe('saved');
	expect(reloaded.deriveResourceStatus(ACCOUNT, WORLD_A, 'card', 'card-2').state).toBe(
		'local_pending'
	);
	expect(store.operations.size).toBe(1);

	// A reconnect/online replay explicitly flushes the preserved explicit-submit operation too.
	await reloaded.flushWorld(WORLD_A, { force: true });
	expect(reloadAdapter.submissions.map((entry) => entry.resourceId)).toEqual(['card-1', 'card-2']);
	expect(store.operations.size).toBe(0);
	expect(store.resources.get(key)?.status).toBe('saved');
});

test('isolates queued changes by account and World and never replays another World', async () => {
	const store = new MemorySyncStore();
	const clock = new FakeClock();
	const mock = mockAdapter();
	const coordinator = coordinatorFor(store, mock.adapter, clock, () => true);
	await coordinator.start(ACCOUNT, WORLD_A);

	const operationA = await coordinator.queueLocalChange({
		accountId: ACCOUNT,
		worldId: WORLD_A,
		resourceType: 'card',
		resourceId: 'shared-id',
		operationType: 'update',
		payload: { name: 'World A' },
		baseVersion: '"1"',
		autoFlush: false
	});
	const operationB = await coordinator.queueLocalChange({
		accountId: ACCOUNT,
		worldId: WORLD_B,
		resourceType: 'card',
		resourceId: 'shared-id',
		operationType: 'update',
		payload: { name: 'World B' },
		baseVersion: '"1"',
		autoFlush: false
	});
	const otherMock = mockAdapter();
	const otherAccount = coordinatorFor(store, otherMock.adapter, clock, () => true);
	await otherAccount.start('account-2', WORLD_A);
	const operationOtherAccount = await otherAccount.queueLocalChange({
		accountId: 'account-2',
		worldId: WORLD_A,
		resourceType: 'card',
		resourceId: 'shared-id',
		operationType: 'update',
		payload: { name: 'Other account' },
		baseVersion: '"1"',
		autoFlush: false
	});
	await expect(
		coordinator.queueLocalChange({
			accountId: 'account-2',
			worldId: WORLD_A,
			resourceType: 'card',
			resourceId: 'cross-account',
			operationType: 'update',
			payload: {},
			baseVersion: '"1"',
			autoFlush: false
		})
	).rejects.toThrow('different authenticated account');
	expect(operationA.resource.key).not.toBe(operationB.resource.key);
	expect(operationA.resource.key).toContain(ACCOUNT);
	expect(operationOtherAccount.resource.key).toContain('account-2');
	expect(coordinator.getWorldStatus(WORLD_A).operationCount).toBe(1);
	expect(coordinator.getWorldStatus(WORLD_B).operationCount).toBe(1);
	expect(otherAccount.getSnapshot().operations.map((entry) => entry.accountId)).toEqual([
		'account-2'
	]);

	await coordinator.flushWorld(WORLD_A);
	expect(mock.submissions).toHaveLength(1);
	expect(mock.submissions[0].worldId).toBe(WORLD_A);
	expect(mock.submissions[0].payload).toEqual({ name: 'World A' });
	expect(otherMock.submissions).toHaveLength(0);
	expect(store.operations.has(operationB.operation.operationId)).toBe(true);
	expect(store.operations.has(operationOtherAccount.operation.operationId)).toBe(true);

	await coordinator.setActiveWorld(WORLD_B);
	expect(coordinator.getWorldStatus(WORLD_A).state).toBe('clean');
	expect(coordinator.getWorldStatus(WORLD_B).state).toBe('local_pending');
	expect(mock.submissions).toHaveLength(1);

	// Reloading while scoped to World A never replays World B or another account's queue.
	const secondMock = mockAdapter();
	const second = coordinatorFor(store, secondMock.adapter, clock, () => true);
	await second.start(ACCOUNT, WORLD_A);
	expect(secondMock.submissions).toHaveLength(0);
	expect(second.getSnapshot().operations.map((entry) => entry.worldId)).toEqual([WORLD_B]);
	expect(secondMock.submissions.some((entry) => entry.worldId !== WORLD_A)).toBe(false);
	expect(store.operations.size).toBe(2);
});

test('retries transient failures with the same operation and idempotency key', async () => {
	const store = new MemorySyncStore();
	const clock = new FakeClock();
	let attempts = 0;
	const mock = mockAdapter({
		submit: () => {
			attempts += 1;
			if (attempts === 1) {
				return Promise.reject(
					new SyncRequestError(503, 'service_unavailable', 'Temporarily unavailable.')
				);
			}
			return Promise.resolve({
				resourceId: 'server-card-1',
				serverVersion: '"2"',
				canonicalPayload: { id: 'server-card-1' }
			});
		}
	});
	const coordinator = coordinatorFor(store, mock.adapter, clock, () => true);
	const acks: AckEvent[] = [];
	coordinator.onAcknowledged((event) => acks.push(event));
	const { operation, resource } = await coordinator.queueLocalChange({
		accountId: ACCOUNT,
		worldId: WORLD_A,
		resourceType: 'card',
		resourceId: 'pending:create-1',
		operationType: 'create',
		payload: { input: { name: 'Retry me' } },
		baseVersion: '"1"',
		idempotencyKey: 'stable-key-1',
		autoFlush: false
	});
	await coordinator.flushResource(resource.key, { force: true });
	expect(attempts).toBe(1);
	const failed = coordinator.getOperation(operation.operationId);
	expect(failed).toMatchObject({
		status: 'queued',
		lastErrorCode: 'dependency_unavailable',
		lastErrorStatus: 503,
		nextAttemptAt: new Date(clock.nowMs + 2000).toISOString()
	});
	expect(coordinator.deriveResourceStatus(ACCOUNT, WORLD_A, 'card', 'pending:create-1').state).toBe(
		'error'
	);

	clock.nowMs += 2000;
	await coordinator.flushResource(resource.key, { force: true });
	expect(attempts).toBe(2);
	expect(mock.submissions.map((entry) => entry.idempotencyKey)).toEqual([
		'stable-key-1',
		'stable-key-1'
	]);
	expect(mock.submissions.map((entry) => entry.operationId)).toEqual([
		operation.operationId,
		operation.operationId
	]);
	expect(mock.submissions[0].payload).toEqual(mock.submissions[1].payload);
	expect(acks).toHaveLength(1);
	expect(acks[0]).toMatchObject({
		operationId: operation.operationId,
		previousResourceId: 'pending:create-1',
		resourceId: 'server-card-1',
		resourceKey: resourceKey(ACCOUNT, WORLD_A, 'card', 'server-card-1')
	});
	expect(store.operations.size).toBe(0);
	const canonicalKey = resourceKey(ACCOUNT, WORLD_A, 'card', 'server-card-1');
	expect(store.resources.has(resourceKey(ACCOUNT, WORLD_A, 'card', 'pending:create-1'))).toBe(
		false
	);
	expect(store.resources.get(canonicalKey)).toMatchObject({
		resourceId: 'server-card-1',
		serverVersion: '"2"',
		status: 'saved'
	});
	expect(coordinator.getLastAck(canonicalKey)?.operationId).toBe(operation.operationId);
});

test('submits operations for one resource strictly in sequence and one at a time', async () => {
	const store = new MemorySyncStore();
	const clock = new FakeClock();
	const pending: ReturnType<typeof deferred<SyncAck>>[] = [];
	let inFlight = 0;
	let maxInFlight = 0;
	const mock = mockAdapter({
		submit: async () => {
			inFlight += 1;
			maxInFlight = Math.max(maxInFlight, inFlight);
			const next = deferred<SyncAck>();
			pending.push(next);
			try {
				return await next.promise;
			} finally {
				inFlight -= 1;
			}
		}
	});
	const coordinator = coordinatorFor(store, mock.adapter, clock, () => true);
	const base = {
		accountId: ACCOUNT,
		worldId: WORLD_A,
		resourceType: 'card',
		resourceId: 'ordered-card',
		autoFlush: false
	};
	await coordinator.queueLocalChange({
		...base,
		operationType: 'update',
		payload: { name: 'First' },
		baseVersion: '"1"'
	});
	await coordinator.queueLocalChange({
		...base,
		operationType: 'move',
		payload: { position: 1 },
		baseVersion: '"1"'
	});
	const remove = await coordinator.queueLocalChange({
		...base,
		operationType: 'delete',
		payload: {},
		baseVersion: '"1"'
	});

	const flush = coordinator.flushResource(remove.resource.key, { force: true });
	await settle();
	expect(mock.submissions.map((entry) => entry.operationType)).toEqual(['update']);
	expect(maxInFlight).toBe(1);

	pending[0].resolve({ serverVersion: '"2"' });
	await settle();
	expect(mock.submissions.map((entry) => entry.operationType)).toEqual(['update', 'move']);
	expect(maxInFlight).toBe(1);

	pending[1].resolve({ serverVersion: '"3"' });
	await settle();
	expect(mock.submissions.map((entry) => entry.operationType)).toEqual([
		'update',
		'move',
		'delete'
	]);
	expect(maxInFlight).toBe(1);

	pending[2].resolve({ serverVersion: '"4"' });
	await flush;
	expect(store.operations.size).toBe(0);
	expect(coordinator.getResourceState(remove.resource.key)).toMatchObject({
		status: 'saved',
		serverVersion: '"4"'
	});
});

test('preserves conflicted drafts and only overwrites after an explicit server-version or rebase action', async () => {
	const store = new MemorySyncStore();
	const clock = new FakeClock();
	let fail = true;
	const mock = mockAdapter({
		submit: () => {
			if (fail) {
				return Promise.reject(new SyncRequestError(412, 'precondition_failed', 'Stale version.'));
			}
			return Promise.resolve({
				serverVersion: '"6"',
				canonicalPayload: { name: 'Local edit' }
			});
		},
		fetchLatest: () =>
			Promise.resolve({
				baseVersion: '"5"',
				canonicalPayload: { name: 'Remote edit' }
			}),
		prepareApplyToLatest: (operation, latest) =>
			Promise.resolve({
				baseVersion: latest.baseVersion,
				payload: operation.payload
			})
	});
	const coordinator = coordinatorFor(store, mock.adapter, clock, () => true);
	const queued = await coordinator.queueLocalChange({
		accountId: ACCOUNT,
		worldId: WORLD_A,
		resourceType: 'card',
		resourceId: 'conflict-card',
		operationType: 'update',
		payload: { name: 'Local edit' },
		localPayload: { form: { name: 'Local edit', notes: 'Keep me' } },
		baseVersion: '"1"',
		autoFlush: false
	});
	await coordinator.flushResource(queued.resource.key, { force: true });
	expect(coordinator.deriveResourceStatus(ACCOUNT, WORLD_A, 'card', 'conflict-card')).toMatchObject(
		{
			state: 'conflict',
			conflictCount: 1,
			lastErrorCode: 'stale_version'
		}
	);
	expect(store.resources.get(queued.resource.key)?.localPayload).toEqual({
		form: { name: 'Local edit', notes: 'Keep me' }
	});
	expect(coordinator.getDraftText(queued.resource.key)).toContain('Local edit');
	expect(coordinator.getDraftText(queued.resource.key)).toContain('Keep me');
	expect(constructedDocumentError(coordinator, queued.operation.operationId)?.status).toBe(412);
	// Conflict resolution never auto-submits merely because time passes.
	await clock.advance(10_000);
	expect(mock.submissions).toHaveLength(1);

	fail = false;
	await coordinator.applyLatestToOperation(queued.resource.key);
	expect(mock.latestFetches).toHaveLength(1);
	expect(mock.submissions).toHaveLength(2);
	expect(mock.submissions[1]).toMatchObject({
		baseVersion: '"5"',
		payload: { name: 'Local edit' },
		operationType: 'update'
	});
	expect(store.operations.size).toBe(0);
	expect(coordinator.getResourceState(queued.resource.key)?.status).toBe('saved');

	// A second draft uses the explicit "use server version" action, which discards only that draft.
	const second = await coordinator.queueLocalChange({
		accountId: ACCOUNT,
		worldId: WORLD_A,
		resourceType: 'card',
		resourceId: 'conflict-card',
		operationType: 'update',
		payload: { name: 'Second local edit' },
		localPayload: { form: { name: 'Second local edit' } },
		baseVersion: '"6"',
		autoFlush: false
	});
	fail = true;
	await coordinator.flushResource(second.resource.key, { force: true });
	expect(coordinator.getOperation(second.operation.operationId)?.status).toBe('conflict');
	const latest = await coordinator.resolveUseServerVersion(second.resource.key);
	expect(latest.baseVersion).toBe('"5"');
	expect(coordinator.getOperation(second.operation.operationId)).toBeUndefined();
	expect(store.operations.size).toBe(0);
	expect(store.resources.get(second.resource.key)).toMatchObject({
		baseVersion: '"5"',
		serverVersion: '"5"',
		localPayload: { name: 'Remote edit' },
		status: 'clean'
	});
});

function constructedDocumentError(coordinator: SyncCoordinator, operationId: string) {
	const operation = coordinator.getOperation(operationId);
	return operation ? operationToDocumentApiError(operation) : undefined;
}

test('blocks revoked permissions without auto-retrying and keeps the local draft for recovery', async () => {
	const store = new MemorySyncStore();
	const clock = new FakeClock();
	let attempts = 0;
	const mock = mockAdapter({
		submit: () => {
			attempts += 1;
			return Promise.reject(
				new SyncRequestError(403, 'forbidden', 'You no longer have access to this Card.')
			);
		}
	});
	const coordinator = coordinatorFor(store, mock.adapter, clock, () => true);
	const queued = await coordinator.queueLocalChange({
		accountId: ACCOUNT,
		worldId: WORLD_A,
		resourceType: 'card',
		resourceId: 'revoked-card',
		operationType: 'update',
		payload: { name: 'Preserved' },
		localPayload: { form: { name: 'Preserved' } },
		baseVersion: '"1"',
		autoFlush: false
	});
	await coordinator.flushResource(queued.resource.key, { force: true });
	expect(attempts).toBe(1);
	expect(coordinator.deriveResourceStatus(ACCOUNT, WORLD_A, 'card', 'revoked-card')).toMatchObject({
		state: 'blocked',
		blockedCount: 1,
		lastErrorCode: 'resource_access_denied'
	});
	// No background retry is scheduled for blocked operations.
	expect(clock.pendingDelays).toHaveLength(0);
	await clock.advance(60_000);
	expect(attempts).toBe(1);
	expect(store.operations.get(queued.operation.operationId)).toMatchObject({
		status: 'blocked',
		lastErrorStatus: 403
	});
	expect(store.resources.get(queued.resource.key)?.localPayload).toEqual({
		form: { name: 'Preserved' }
	});
	const failure = operationToDocumentApiError(store.operations.get(queued.operation.operationId)!);
	expect(failure.status).toBe(403);
	expect(failure.message).toContain('no longer have access');
});

test('rejects local persistence failures publicly instead of losing the draft silently', async () => {
	const store = new MemorySyncStore();
	const clock = new FakeClock();
	const mock = mockAdapter();
	const coordinator = coordinatorFor(store, mock.adapter, clock, () => true);
	store.failWrites = true;
	await expect(
		coordinator.queueLocalChange({
			accountId: ACCOUNT,
			worldId: WORLD_A,
			resourceType: 'card',
			resourceId: 'unsaved-card',
			operationType: 'update',
			payload: { name: 'Full disk' },
			baseVersion: '"1"'
		})
	).rejects.toBeInstanceOf(SyncStorageError);
	expect(coordinator.getSnapshot().storageFailure).toContain('could not be saved on this device');
	expect(store.operations.size).toBe(0);
	expect(store.resources.size).toBe(0);

	// A later successful write clears the storage warning.
	store.failWrites = false;
	const queued = await coordinator.queueLocalChange({
		accountId: ACCOUNT,
		worldId: WORLD_A,
		resourceType: 'card',
		resourceId: 'saved-card',
		operationType: 'update',
		payload: { name: 'Retry storage' },
		baseVersion: '"1"',
		autoFlush: false
	});
	expect(coordinator.getSnapshot().storageFailure).toBeNull();
	expect(store.operations.has(queued.operation.operationId)).toBe(true);
});

test('honors Retry-After for rate limits and backs off retryable service errors', async () => {
	const store = new MemorySyncStore();
	const clock = new FakeClock();
	let attempts = 0;
	const mock = mockAdapter({
		submit: () => {
			attempts += 1;
			if (attempts === 1) {
				return Promise.reject(new SyncRequestError(429, 'rate_limited', 'Too many requests.', 7));
			}
			return Promise.resolve({ serverVersion: '"2"' });
		}
	});
	const coordinator = coordinatorFor(store, mock.adapter, clock, () => true);
	const queued = await coordinator.queueLocalChange({
		accountId: ACCOUNT,
		worldId: WORLD_A,
		resourceType: 'card',
		resourceId: 'rate-card',
		operationType: 'update',
		payload: { name: 'Later' },
		baseVersion: '"1"'
	});
	// Let the debounce timer fire and submit.
	await clock.advance(10);
	await settle();
	expect(attempts).toBe(1);
	expect(coordinator.getOperation(queued.operation.operationId)).toMatchObject({
		status: 'queued',
		lastErrorCode: 'rate_limited',
		lastRetryAfterSeconds: 7
	});
	expect(clock.pendingDelays).toEqual([7000]);
	// Blur/navigation flushes preserve Retry-After instead of acting as explicit retry.
	await coordinator.flushWorld(WORLD_A, { force: false });
	expect(attempts).toBe(1);
	await clock.advance(6999);
	expect(attempts).toBe(1);
	await clock.advance(1);
	await settle();
	expect(attempts).toBe(2);
	expect(store.operations.size).toBe(0);
});

test('content block rebase preserves unknown blocks and fetches a fresh collection ETag', async () => {
	const store = new MemorySyncStore();
	const clock = new FakeClock();
	const originalFetch = globalThis.fetch;
	const requests: { url: string; method: string; headers: Headers; body: unknown }[] = [];
	let submitCount = 0;
	const opaque = {
		id: 'opaque-block',
		documentId: 'doc-1',
		type: 'tool.future-widget',
		schemaVersion: 9,
		position: 0,
		data: { widget: { nested: [1, 2, 3] } }
	};
	globalThis.fetch = (input: RequestInfo | URL, init?: RequestInit) => {
		const url =
			typeof input === 'string' ? input : input instanceof URL ? input.toString() : input.url;
		const method = init?.method ?? 'GET';
		const headers = new Headers(init?.headers);
		let body: unknown;
		if (typeof init?.body === 'string') body = JSON.parse(init.body);
		requests.push({ url, method, headers, body });
		if (method === 'GET') {
			return Promise.resolve(
				new Response(
					JSON.stringify({
						documentId: 'doc-1',
						version: 5,
						items: [opaque]
					}),
					{
						status: 200,
						headers: { 'content-type': 'application/json', etag: '"blocks-5"' }
					}
				)
			);
		}
		submitCount += 1;
		if (submitCount === 1) {
			return Promise.resolve(
				new Response(JSON.stringify({ code: 'precondition_failed', message: 'Stale version.' }), {
					status: 412,
					headers: { 'content-type': 'application/json' }
				})
			);
		}
		return Promise.resolve(
			new Response(
				JSON.stringify({
					...opaque,
					id: 'block-2',
					type: 'text',
					data: { content: 'Local edit' }
				}),
				{
					status: 200,
					headers: { 'content-type': 'application/json', etag: '"blocks-6"' }
				}
			)
		);
	};
	try {
		const blocksAdapter = createDocumentBlocksSyncAdapter();
		const coordinator = new SyncCoordinator({
			store,
			adapters: [blocksAdapter],
			now: clock.now,
			schedule: clock.schedule,
			cancelSchedule: clock.cancelSchedule,
			online: () => true
		});
		const queued = await coordinator.queueLocalChange({
			accountId: ACCOUNT,
			worldId: WORLD_A,
			resourceType: 'document-block-collection',
			resourceId: 'doc-1',
			operationType: 'update',
			payload: { blockId: 'block-2', data: { content: 'Local edit' } },
			localPayload: { draft: { blockId: 'block-2', data: { content: 'Local edit' } } },
			baseVersion: '"blocks-4"',
			autoFlush: false
		});
		await coordinator.flushResource(queued.resource.key, { force: true });
		expect(submitCount).toBe(1);
		expect(coordinator.getOperation(queued.operation.operationId)?.status).toBe('conflict');
		expect(requests[0].headers.get('if-match')).toBe('"blocks-4"');

		await coordinator.applyLatestToOperation(queued.resource.key);
		expect(requests.map((entry) => entry.method)).toEqual(['PATCH', 'GET', 'PATCH']);
		const rebased = requests[2];
		expect(rebased.headers.get('if-match')).toBe('"blocks-5"');
		expect(rebased.body).toEqual({ data: { content: 'Local edit' } });
		const getRequest = requests[1];
		const latest = await blocksAdapter.fetchLatest(queued.operation, new AbortController().signal);
		expect(latest.canonicalPayload).toMatchObject({
			etag: '"blocks-5"',
			items: [expect.objectContaining({ id: 'opaque-block', data: opaque.data })]
		});
		expect(getRequest.url).toContain('/content-blocks');
		expect(store.operations.size).toBe(0);
	} finally {
		globalThis.fetch = originalFetch;
	}
});

test('chains edits made during an in-flight autosave without replacing the submitted draft', async () => {
	const store = new MemorySyncStore();
	const clock = new FakeClock();
	const firstAck = deferred<SyncAck>();
	const mock = mockAdapter({
		submit: async (operation) =>
			mock.submissions.length === 1
				? firstAck.promise
				: { serverVersion: '"3"', resourceId: operation.resourceId }
	});
	mock.adapter.chainLocalVersions = true;
	const coordinator = coordinatorFor(store, mock.adapter, clock, () => true);
	await coordinator.start(ACCOUNT, WORLD_A);
	const acks: AckEvent[] = [];
	coordinator.onAcknowledged((ack) => acks.push(ack));
	const input = {
		accountId: ACCOUNT,
		worldId: WORLD_A,
		resourceType: 'card',
		resourceId: 'typing',
		operationType: 'update',
		baseVersion: '"1"',
		autoFlush: false
	};
	const first = await coordinator.queueLocalChange({
		...input,
		payload: { name: 'First' },
		localPayload: { name: 'First' }
	});
	const flush = coordinator.flushResource(first.resource.key);
	await settle();
	await coordinator.queueLocalChange({
		...input,
		payload: { name: 'Second' },
		localPayload: { name: 'Second' }
	});
	firstAck.resolve({ serverVersion: '"2"' });
	await flush;
	expect(mock.submissions.map((op) => op.baseVersion)).toEqual(['"1"', '"2"']);
	expect(acks.map((ack) => ack.localPayload)).toEqual([{ name: 'First' }, { name: 'Second' }]);
	expect(store.operations.size).toBe(0);
	expect(store.resources.get(first.resource.key)?.localPayload).toEqual({ name: 'Second' });
});

test('serializes simultaneous durable edits without dropping independent operations', async () => {
	const store = new MemorySyncStore();
	const clock = new FakeClock();
	const mock = mockAdapter();
	const coordinator = coordinatorFor(store, mock.adapter, clock, () => false);
	await coordinator.start(ACCOUNT, WORLD_A);
	const input = {
		accountId: ACCOUNT,
		worldId: WORLD_A,
		resourceType: 'card',
		resourceId: 'rapid-edits',
		operationType: 'move',
		baseVersion: '"1"',
		autoFlush: false
	};
	await Promise.all(
		[1, 2, 3].map((position) => coordinator.queueLocalChange({ ...input, payload: { position } }))
	);
	expect(coordinator.getSnapshot().operations.map((op) => op.sequence)).toEqual([1, 2, 3]);
	expect(store.operations.size).toBe(3);
});

test('stops old World debounce timers from submitting after a World switch or logout', async () => {
	const store = new MemorySyncStore();
	const clock = new FakeClock();
	const mock = mockAdapter();
	const coordinator = coordinatorFor(store, mock.adapter, clock, () => true);
	await coordinator.start(ACCOUNT, WORLD_A);
	await coordinator.queueLocalChange({
		accountId: ACCOUNT,
		worldId: WORLD_A,
		resourceType: 'card',
		resourceId: 'old-world',
		operationType: 'update',
		payload: { name: 'Old World' },
		baseVersion: '"1"'
	});
	await coordinator.setActiveWorld(WORLD_B);
	await clock.advance(100);
	expect(mock.submissions).toHaveLength(0);
	coordinator.stop();
	await coordinator.flushWorld(WORLD_A);
	expect(mock.submissions).toHaveLength(0);
	expect(store.operations.size).toBe(1);
});

test('retains the recovery operation when an acknowledged save cannot commit locally', async () => {
	const store = new MemorySyncStore();
	const clock = new FakeClock();
	const mock = mockAdapter({
		submit: () => {
			store.failWrites = true;
			return Promise.resolve({ serverVersion: '"2"' });
		}
	});
	const coordinator = coordinatorFor(store, mock.adapter, clock, () => true);
	await coordinator.start(ACCOUNT, WORLD_A);
	const queued = await coordinator.queueLocalChange({
		accountId: ACCOUNT,
		worldId: WORLD_A,
		resourceType: 'card',
		resourceId: 'storage-ack',
		operationType: 'update',
		payload: { name: 'Keep me' },
		baseVersion: '"1"',
		autoFlush: false
	});
	await coordinator.flushResource(queued.resource.key);
	expect(coordinator.getOperation(queued.operation.operationId)?.status).toBe('blocked');
	expect(store.operations.has(queued.operation.operationId)).toBe(true);
	expect(coordinator.getLastAck(queued.resource.key)).toBeUndefined();
	expect(coordinator.getSnapshot().storageFailure).toContain('could not be saved');
	expect(clock.pendingDelays).toHaveLength(0);
});

test('does not coalesce changed create payloads after a request may have reached the server', async () => {
	const store = new MemorySyncStore();
	const clock = new FakeClock();
	const mock = mockAdapter({
		canCoalesce: () => true,
		submit: () => Promise.reject(new SyncRequestError(503, 'unavailable', 'Try again'))
	});
	const coordinator = coordinatorFor(store, mock.adapter, clock, () => true);
	await coordinator.start(ACCOUNT, WORLD_A);
	const input = {
		accountId: ACCOUNT,
		worldId: WORLD_A,
		resourceType: 'card',
		resourceId: 'pending:immutable-create',
		operationType: 'create',
		autoFlush: false
	};
	const first = await coordinator.queueLocalChange({ ...input, payload: { name: 'Original' } });
	await coordinator.flushResource(first.resource.key);
	await expect(
		coordinator.queueLocalChange({ ...input, payload: { name: 'Changed' } })
	).rejects.toThrow('Retry the original creation');
	const operations = coordinator.getOperationsForResource(first.resource.key);
	expect(operations).toHaveLength(1);
	expect(operations[0].payload).toEqual({ name: 'Original' });
	expect(operations[0].idempotencyKey).toBe(first.operation.idempotencyKey);
});

test('failed conflict recovery keeps the local draft and unresolved operation visible', async () => {
	const store = new MemorySyncStore();
	const clock = new FakeClock();
	const mock = mockAdapter({
		submit: () => Promise.reject(new SyncRequestError(412, 'stale_version', 'Conflict'))
	});
	const coordinator = coordinatorFor(store, mock.adapter, clock, () => true);
	await coordinator.start(ACCOUNT, WORLD_A);
	const queued = await coordinator.queueLocalChange({
		accountId: ACCOUNT,
		worldId: WORLD_A,
		resourceType: 'card',
		resourceId: 'conflict-recovery',
		operationType: 'update',
		payload: { name: 'Local recovery' },
		baseVersion: '"1"',
		autoFlush: false
	});
	await coordinator.flushResource(queued.resource.key);
	store.failWrites = true;
	await expect(coordinator.resolveUseServerVersion(queued.resource.key)).rejects.toBeInstanceOf(
		SyncStorageError
	);
	expect(coordinator.getOperation(queued.operation.operationId)?.status).toBe('conflict');
	expect(coordinator.getResourceState(queued.resource.key)?.localPayload).toEqual({
		name: 'Local recovery'
	});
	await expect(coordinator.discardLocalDraft(queued.resource.key)).rejects.toBeInstanceOf(
		SyncStorageError
	);
	expect(coordinator.getOperation(queued.operation.operationId)).toBeDefined();
	expect(store.operations.size).toBe(1);
});

test('hands off own acknowledged versions when local persistence delays enqueue, preserving unrelated stale bases', async () => {
	const store = new MemorySyncStore();
	const clock = new FakeClock();
	const mock = mockAdapter();
	mock.adapter.chainLocalVersions = true;
	const coordinator = coordinatorFor(store, mock.adapter, clock, () => true);
	await coordinator.start(ACCOUNT, WORLD_A);
	const input = {
		accountId: ACCOUNT,
		worldId: WORLD_A,
		resourceType: 'card',
		resourceId: 'delayed-input',
		operationType: 'update',
		autoFlush: false
	};
	const first = await coordinator.queueLocalChange({
		...input,
		baseVersion: '"1"',
		payload: { name: 'First' }
	});
	await coordinator.flushResource(first.resource.key);
	const delayed = await coordinator.queueLocalChange({
		...input,
		baseVersion: '"1"',
		payload: { name: 'Delayed' }
	});
	expect(delayed.operation.baseVersion).toBe('"2"');
	const independent = await coordinator.queueLocalChange({
		...input,
		baseVersion: '"unrelated-stale"',
		payload: { name: 'Stale' }
	});
	expect(independent.operation.baseVersion).toBe('"unrelated-stale"');
});

test('recovers an explicitly submitted creation after reload without requiring a new online event', async () => {
	const store = new MemorySyncStore();
	const clock = new FakeClock();
	const firstMock = mockAdapter({
		submit: () => Promise.reject(new SyncRequestError(503, 'unavailable', 'Try again', 3))
	});
	const first = coordinatorFor(store, firstMock.adapter, clock, () => true);
	await first.start(ACCOUNT, WORLD_A);
	const queued = await first.queueLocalChange({
		accountId: ACCOUNT,
		worldId: WORLD_A,
		resourceType: 'card',
		resourceId: 'pending:submitted',
		operationType: 'create',
		payload: { name: 'Create once' },
		autoFlush: false
	});
	await first.flushResource(queued.resource.key, { force: true });
	first.stop();
	const recoveredMock = mockAdapter();
	const recovered = coordinatorFor(store, recoveredMock.adapter, clock, () => true);
	await recovered.start(ACCOUNT, WORLD_A);
	expect(recoveredMock.submissions).toHaveLength(0);
	await clock.advance(2999);
	expect(recoveredMock.submissions).toHaveLength(0);
	await clock.advance(1);
	await settle();
	expect(recoveredMock.submissions).toHaveLength(1);
	expect(recoveredMock.submissions[0].idempotencyKey).toBe(queued.operation.idempotencyKey);
	expect(store.operations.size).toBe(0);
});
