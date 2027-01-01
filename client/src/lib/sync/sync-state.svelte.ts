import { syncCoordinator } from './index.ts';
import type { ResourceStatusSummary, SyncCoordinatorSnapshot, SyncState } from './types.ts';

const initialSnapshot: SyncCoordinatorSnapshot = {
	accountId: null,
	worldId: null,
	operations: [],
	resources: [],
	online: true,
	storageFailure: null,
	activeCount: 0
};

class SyncUiState {
	snapshot = $state<SyncCoordinatorSnapshot>(initialSnapshot);
	private unsubscribe: (() => void) | null = null;

	bind(): () => void {
		const coordinator = syncCoordinator();
		if (!this.unsubscribe) {
			this.snapshot = coordinator.getSnapshot();
			this.unsubscribe = coordinator.subscribe((next) => {
				this.snapshot = next;
			});
		}
		return () => {
			// Keep the singleton subscription for the lifetime of the tab so recovery status
			// remains available across route mounts. Explicit unbind is only for teardown.
			if (this.unsubscribe) {
				this.unsubscribe();
				this.unsubscribe = null;
			}
		};
	}

	refresh(): void {
		this.snapshot = syncCoordinator().getSnapshot();
	}

	resourceStatus(
		accountId: string | undefined,
		worldId: string | undefined,
		resourceType: string,
		resourceId: string | undefined
	): ResourceStatusSummary {
		// Reading the snapshot registers the reactive dependency.
		void this.snapshot.operations;
		void this.snapshot.resources;
		void this.snapshot.online;
		if (!accountId || !worldId || !resourceId) {
			return emptyStatus();
		}
		return syncCoordinator().deriveResourceStatus(accountId, worldId, resourceType, resourceId);
	}

	worldStatus(worldId: string | undefined, accountId?: string): ResourceStatusSummary {
		void this.snapshot.operations;
		void this.snapshot.resources;
		void this.snapshot.online;
		if (!worldId) return emptyStatus();
		return syncCoordinator().getWorldStatus(
			worldId,
			accountId ?? this.snapshot.accountId ?? undefined
		);
	}

	get storageFailure(): string | null {
		return this.snapshot.storageFailure;
	}

	get online(): boolean {
		return this.snapshot.online;
	}
}

function emptyStatus(): ResourceStatusSummary {
	return {
		state: 'clean',
		message: 'Saved',
		operationCount: 0,
		conflictCount: 0,
		blockedCount: 0,
		errorCount: 0,
		syncingCount: 0,
		resourceKeys: [],
		lastErrorCode: null,
		updatedAt: null
	};
}

export const syncUi = new SyncUiState();

export function stateTone(state: SyncState): string {
	switch (state) {
		case 'saved':
		case 'clean':
			return 'text-muted-foreground';
		case 'local_pending':
		case 'syncing':
			return 'text-muted-foreground';
		case 'offline':
			return 'text-warning';
		case 'conflict':
		case 'blocked':
		case 'error':
			return 'text-danger';
	}
}
