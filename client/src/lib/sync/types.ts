export type SyncState =
	'clean' | 'local_pending' | 'syncing' | 'saved' | 'offline' | 'conflict' | 'blocked' | 'error';

export type SyncErrorCode =
	| 'unauthenticated'
	| 'world_access_denied'
	| 'resource_access_denied'
	| 'resource_not_found'
	| 'validation_failed'
	| 'stale_version'
	| 'idempotency_conflict'
	| 'dependency_unavailable'
	| 'rate_limited';

export type SyncOperationStatus = 'queued' | 'sending' | 'conflict' | 'blocked' | 'acknowledged';

export interface SyncFailure {
	code: SyncErrorCode;
	message: string;
	fieldErrors?: Record<string, string[]>;
	retryAfterSeconds?: number | null;
}

export interface LocalResourceStateRow {
	key: string;
	accountId: string;
	worldId: string;
	resourceType: string;
	resourceId: string;
	localPayload: unknown;
	baseVersion: string | null;
	localVersion: number;
	serverVersion: string | null;
	updatedAt: string;
	status: SyncState;
}

export interface PendingOperationRow {
	operationId: string;
	accountId: string;
	worldId: string;
	resourceKey: string;
	resourceType: string;
	resourceId: string;
	sequence: number;
	operationType: string;
	payload: unknown;
	baseVersion: string | null;
	idempotencyKey: string | null;
	createdAt: string;
	attemptCount: number;
	nextAttemptAt: string | null;
	status: SyncOperationStatus;
	lastErrorCode: string | null;
	lastErrorMessage: string | null;
	lastErrorStatus?: number | null;
	lastFieldErrors?: Record<string, string[]>;
	lastRetryAfterSeconds?: number | null;
	autoFlush?: boolean;
	tempResourceId?: string;
	/** Draft captured for this operation, distinct from later edits to the resource. */
	localPayload?: unknown;
}

export interface SyncAck {
	resourceId?: string;
	serverVersion: string | null;
	canonicalPayload?: unknown;
}

export interface SyncLatestResource {
	baseVersion: string | null;
	canonicalPayload?: unknown;
	serverPayload?: unknown;
}

export interface RebaseResult {
	baseVersion: string | null;
	payload?: unknown;
	operationType?: string;
	resourceId?: string;
}

export interface SyncAdapter {
	resourceType: string;
	/** Unsent local successors may use the version produced by their own predecessor. */
	chainLocalVersions?: boolean;
	debounceMs?: number;
	maxWaitMs?: number;
	/** Whether an existing unsent operation may be coalesced into the incoming one. */
	canCoalesce?: (previous: PendingOperationRow, next: PendingOperationRow) => boolean;
	/** Submit one durable operation through the owning domain API. */
	submit(operation: PendingOperationRow, signal: AbortSignal): Promise<SyncAck>;
	/** Authorized fetch used for conflict comparison and explicit "use server version". */
	fetchLatest(operation: PendingOperationRow, signal: AbortSignal): Promise<SyncLatestResource>;
	/** Explicit user action to reapply the preserved draft against the latest server version. */
	prepareApplyToLatest?: (
		operation: PendingOperationRow,
		latest: SyncLatestResource
	) => Promise<RebaseResult> | RebaseResult;
	/** Safe copy/export representation for local draft recovery. */
	serializeDraft?: (operation: PendingOperationRow, resource?: LocalResourceStateRow) => unknown;
}

export interface QueueLocalChangeInput {
	accountId: string;
	worldId: string;
	resourceType: string;
	resourceId: string;
	operationType: string;
	payload: unknown;
	localPayload?: unknown;
	baseVersion?: string | null;
	idempotencyKey?: string | null;
	autoFlush?: boolean;
	debounceMs?: number;
	/** An explicit user submit may retry the preserved conflict at the same captured base version. */
	retryConflict?: boolean;
	/** An explicit rebase replaces earlier queued/conflicted operations for this resource. */
	replaceExisting?: boolean;
}

export interface ResourceStatusSummary {
	state: SyncState;
	message: string;
	operationCount: number;
	conflictCount: number;
	blockedCount: number;
	errorCount: number;
	syncingCount: number;
	resourceKeys: string[];
	lastErrorCode?: SyncErrorCode | null;
	updatedAt?: string | null;
}

export interface SyncCoordinatorSnapshot {
	accountId: string | null;
	worldId: string | null;
	operations: PendingOperationRow[];
	resources: LocalResourceStateRow[];
	online: boolean;
	storageFailure: string | null;
	activeCount: number;
}

export function resourceKey(
	accountId: string,
	worldId: string,
	resourceType: string,
	resourceId: string
): string {
	return `${accountId}|${worldId}|${resourceType}|${resourceId}`;
}
