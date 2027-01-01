import Dexie, { type Table } from 'dexie';
import type { LocalResourceStateRow, PendingOperationRow } from './types.ts';

export interface SyncStore {
	getResource(key: string): Promise<LocalResourceStateRow | undefined>;
	getOperation(operationId: string): Promise<PendingOperationRow | undefined>;
	listResources(accountId: string): Promise<LocalResourceStateRow[]>;
	listOperations(accountId: string): Promise<PendingOperationRow[]>;
	/** Atomically persists the local draft and the queued operation. */
	commitLocalChange(
		resource: LocalResourceStateRow,
		operation: PendingOperationRow,
		replacedOperationIds?: string | string[]
	): Promise<void>;
	putOperation(operation: PendingOperationRow): Promise<void>;
	putResource(resource: LocalResourceStateRow): Promise<void>;
	deleteOperation(operationId: string): Promise<void>;
	deleteOperationsForResource(resourceKey: string): Promise<void>;
	updateOperationsResource(
		oldResourceKey: string,
		oldResourceId: string,
		newResourceId: string,
		newResourceKey: string,
		baseVersion: string | null
	): Promise<void>;
	deleteResource(key: string): Promise<void>;
	/** Commit the acknowledgement, canonical identity and dependent versions together. */
	commitAcknowledgement(
		operationId: string,
		oldKey: string,
		resource: LocalResourceStateRow,
		remaining: PendingOperationRow[]
	): Promise<void>;
	replaceResourceState(key: string, resource: LocalResourceStateRow | null): Promise<void>;
}

class SyncDexieDatabase extends Dexie {
	resources!: Table<LocalResourceStateRow, string>;
	operations!: Table<PendingOperationRow, string>;

	constructor() {
		super('rossete-sync');
		this.version(1).stores({
			resources:
				'key, accountId, worldId, [accountId+worldId], resourceType, resourceId, status, updatedAt',
			operations:
				'operationId, accountId, worldId, resourceKey, [accountId+worldId], [resourceKey+sequence], status, createdAt, nextAttemptAt'
		});
	}
}

export class DexieSyncStore implements SyncStore {
	private db: SyncDexieDatabase;

	constructor(db?: SyncDexieDatabase) {
		this.db = db ?? new SyncDexieDatabase();
	}

	async getResource(key: string) {
		return this.db.resources.get(key);
	}

	async replaceResourceState(key: string, resource: LocalResourceStateRow | null) {
		await this.db.transaction('rw', [this.db.resources, this.db.operations], async () => {
			await this.db.operations.where('resourceKey').equals(key).delete();
			if (resource) await this.db.resources.put(resource);
			else await this.db.resources.delete(key);
		});
	}

	async getOperation(operationId: string) {
		return this.db.operations.get(operationId);
	}

	async listResources(accountId: string) {
		return this.db.resources.where('accountId').equals(accountId).toArray();
	}

	async listOperations(accountId: string) {
		return this.db.operations.where('accountId').equals(accountId).toArray();
	}

	async commitLocalChange(
		resource: LocalResourceStateRow,
		operation: PendingOperationRow,
		replacedOperationIds?: string | string[]
	) {
		const replaced = Array.isArray(replacedOperationIds)
			? replacedOperationIds
			: replacedOperationIds
				? [replacedOperationIds]
				: [];
		await this.db.transaction('rw', [this.db.resources, this.db.operations], async () => {
			for (const operationId of replaced) await this.db.operations.delete(operationId);
			await this.db.resources.put(resource);
			await this.db.operations.put(operation);
		});
	}

	async putOperation(operation: PendingOperationRow) {
		await this.db.operations.put(operation);
	}

	async putResource(resource: LocalResourceStateRow) {
		await this.db.resources.put(resource);
	}

	async deleteOperation(operationId: string) {
		await this.db.operations.delete(operationId);
	}

	async deleteOperationsForResource(resourceKey: string) {
		await this.db.operations.where('resourceKey').equals(resourceKey).delete();
	}

	async updateOperationsResource(
		oldResourceKey: string,
		oldResourceId: string,
		newResourceId: string,
		newResourceKey: string,
		baseVersion: string | null
	) {
		await this.db.transaction('rw', [this.db.resources, this.db.operations], async () => {
			const operations = await this.db.operations
				.where('resourceKey')
				.equals(oldResourceKey)
				.toArray();
			for (const operation of operations) {
				await this.db.operations.put({
					...operation,
					resourceId: newResourceId,
					resourceKey: newResourceKey,
					baseVersion: operation.baseVersion ?? baseVersion
				});
			}
			const resource = await this.db.resources.get(oldResourceKey);
			if (resource) {
				await this.db.resources.delete(oldResourceKey);
				await this.db.resources.put({
					...resource,
					key: newResourceKey,
					resourceId: newResourceId,
					baseVersion: resource.baseVersion ?? baseVersion
				});
			}
			void oldResourceId;
		});
	}

	async deleteResource(key: string) {
		await this.db.resources.delete(key);
	}

	async commitAcknowledgement(
		operationId: string,
		oldKey: string,
		resource: LocalResourceStateRow,
		remaining: PendingOperationRow[]
	) {
		await this.db.transaction('rw', [this.db.resources, this.db.operations], async () => {
			await this.db.operations.delete(operationId);
			if (resource.key !== oldKey) await this.db.resources.delete(oldKey);
			await this.db.resources.put(resource);
			await this.db.operations.bulkPut(remaining);
		});
	}

	async clearAccount(accountId: string) {
		await this.db.transaction('rw', [this.db.resources, this.db.operations], async () => {
			await this.db.resources.where('accountId').equals(accountId).delete();
			await this.db.operations.where('accountId').equals(accountId).delete();
		});
	}
}

// The memory test double preserves the asynchronous rejection contract of IndexedDB.
/* eslint-disable @typescript-eslint/require-await */
export class MemorySyncStore implements SyncStore {
	resources = new Map<string, LocalResourceStateRow>();
	operations = new Map<string, PendingOperationRow>();
	failWrites = false;

	private assertWritable() {
		if (this.failWrites) throw new Error('Simulated local storage failure');
	}

	async replaceResourceState(key: string, resource: LocalResourceStateRow | null) {
		this.assertWritable();
		for (const [id, operation] of this.operations) {
			if (operation.resourceKey === key) this.operations.delete(id);
		}
		if (resource) this.resources.set(key, structuredClone(resource));
		else this.resources.delete(key);
	}

	async getResource(key: string) {
		return this.resources.get(key);
	}

	async getOperation(operationId: string) {
		return this.operations.get(operationId);
	}

	async listResources(accountId: string) {
		return [...this.resources.values()].filter((row) => row.accountId === accountId);
	}

	async listOperations(accountId: string) {
		return [...this.operations.values()].filter((row) => row.accountId === accountId);
	}

	async commitLocalChange(
		resource: LocalResourceStateRow,
		operation: PendingOperationRow,
		replacedOperationIds?: string | string[]
	) {
		this.assertWritable();
		const replaced = Array.isArray(replacedOperationIds)
			? replacedOperationIds
			: replacedOperationIds
				? [replacedOperationIds]
				: [];
		for (const operationId of replaced) this.operations.delete(operationId);
		this.resources.set(resource.key, { ...resource });
		this.operations.set(operation.operationId, { ...operation });
	}

	async putOperation(operation: PendingOperationRow) {
		this.assertWritable();
		this.operations.set(operation.operationId, { ...operation });
	}

	async putResource(resource: LocalResourceStateRow) {
		this.assertWritable();
		this.resources.set(resource.key, { ...resource });
	}

	async deleteOperation(operationId: string) {
		this.assertWritable();
		this.operations.delete(operationId);
	}

	async deleteOperationsForResource(resourceKey: string) {
		this.assertWritable();
		for (const [id, operation] of this.operations) {
			if (operation.resourceKey === resourceKey) this.operations.delete(id);
		}
	}

	async updateOperationsResource(
		oldResourceKey: string,
		oldResourceId: string,
		newResourceId: string,
		newResourceKey: string,
		baseVersion: string | null
	) {
		this.assertWritable();
		for (const [id, operation] of this.operations) {
			if (operation.resourceKey === oldResourceKey) {
				this.operations.set(id, {
					...operation,
					resourceId: newResourceId,
					resourceKey: newResourceKey,
					baseVersion: operation.baseVersion ?? baseVersion
				});
			}
		}
		const resource = this.resources.get(oldResourceKey);
		if (resource) {
			this.resources.delete(oldResourceKey);
			this.resources.set(newResourceKey, {
				...resource,
				key: newResourceKey,
				resourceId: newResourceId,
				baseVersion: resource.baseVersion ?? baseVersion
			});
		}
	}

	async deleteResource(key: string) {
		this.assertWritable();
		this.resources.delete(key);
	}

	async commitAcknowledgement(
		operationId: string,
		oldKey: string,
		resource: LocalResourceStateRow,
		remaining: PendingOperationRow[]
	) {
		this.assertWritable();
		this.operations.delete(operationId);
		if (resource.key !== oldKey) this.resources.delete(oldKey);
		this.resources.set(resource.key, structuredClone(resource));
		for (const operation of remaining)
			this.operations.set(operation.operationId, structuredClone(operation));
	}
}
