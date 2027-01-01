import {
	deleteWorld,
	etagForPreferences,
	etagForWorld,
	getWorld,
	getWorldPreferences,
	resetWorldPreferences,
	restoreWorld,
	updateWorld,
	updateWorldPreferences,
	type UpdateWorldInput,
	type UpdateWorldPreferencesInput,
	type World,
	type WorldPreferences
} from '#lib/api/worlds.ts';
import type { SyncAdapter } from '../types.ts';

export const WORLD_RESOURCE_TYPE = 'world';
export const WORLD_PREFERENCES_RESOURCE_TYPE = 'world-preferences';

function worldVersion(world: World, etag?: string | null): string {
	return etagForWorld(world, etag);
}

function preferencesVersion(preferences: WorldPreferences, etag?: string | null): string {
	return etagForPreferences(preferences, etag);
}

function requireBaseVersion(baseVersion: string | null): string {
	if (!baseVersion) throw new Error('A base version is required for this World operation.');
	return baseVersion;
}

export function createWorldSyncAdapter(): SyncAdapter {
	return {
		resourceType: WORLD_RESOURCE_TYPE,
		chainLocalVersions: true,
		debounceMs: 700,
		maxWaitMs: 5000,
		canCoalesce(previous, next) {
			return (
				(previous.operationType === 'update' || previous.operationType === 'preferences-update') &&
				previous.operationType === next.operationType &&
				previous.baseVersion === next.baseVersion
			);
		},
		async submit(operation) {
			if (operation.operationType === 'preferences-update') {
				const result = await updateWorldPreferences(
					operation.resourceId,
					operation.payload as UpdateWorldPreferencesInput,
					requireBaseVersion(operation.baseVersion)
				);
				return {
					resourceId: operation.resourceId,
					serverVersion: preferencesVersion(result.preferences, result.etag),
					canonicalPayload: result.preferences
				};
			}
			if (operation.operationType === 'update') {
				const result = await updateWorld(
					operation.resourceId,
					operation.payload as UpdateWorldInput,
					requireBaseVersion(operation.baseVersion)
				);
				return {
					resourceId: result.world.id,
					serverVersion: worldVersion(result.world, result.etag),
					canonicalPayload: result.world
				};
			}
			if (operation.operationType === 'delete') {
				await deleteWorld(operation.resourceId, requireBaseVersion(operation.baseVersion));
				return { resourceId: operation.resourceId, serverVersion: null };
			}
			if (operation.operationType === 'restore') {
				const result = await restoreWorld(
					operation.resourceId,
					requireBaseVersion(operation.baseVersion)
				);
				return {
					resourceId: result.world.id,
					serverVersion: worldVersion(result.world, result.etag),
					canonicalPayload: result.world
				};
			}
			throw new Error(`Unsupported World sync operation: ${operation.operationType}`);
		},
		async fetchLatest(operation, signal) {
			if (operation.operationType === 'preferences-update') {
				const result = await getWorldPreferences(operation.resourceId, signal);
				return {
					baseVersion: preferencesVersion(result.preferences, result.etag),
					canonicalPayload: result.preferences
				};
			}
			const result = await getWorld(operation.resourceId, signal);
			return {
				baseVersion: worldVersion(result.world, result.etag),
				canonicalPayload: result.world
			};
		},
		prepareApplyToLatest(operation, latest) {
			if (!latest.baseVersion) throw new Error('The latest World version could not be determined.');
			return { baseVersion: latest.baseVersion, payload: operation.payload };
		}
	};
}

export function createWorldPreferencesSyncAdapter(): SyncAdapter {
	return {
		resourceType: WORLD_PREFERENCES_RESOURCE_TYPE,
		chainLocalVersions: true,
		debounceMs: 700,
		maxWaitMs: 5000,
		canCoalesce(previous, next) {
			return (
				previous.operationType === 'update' &&
				next.operationType === 'update' &&
				previous.baseVersion === next.baseVersion
			);
		},
		async submit(operation) {
			if (operation.operationType === 'update') {
				const result = await updateWorldPreferences(
					operation.resourceId,
					operation.payload as UpdateWorldPreferencesInput,
					requireBaseVersion(operation.baseVersion)
				);
				return {
					resourceId: operation.resourceId,
					serverVersion: preferencesVersion(result.preferences, result.etag),
					canonicalPayload: result.preferences
				};
			}
			if (operation.operationType === 'reset') {
				const result = await resetWorldPreferences(
					operation.resourceId,
					requireBaseVersion(operation.baseVersion)
				);
				return {
					resourceId: operation.resourceId,
					serverVersion: preferencesVersion(result.preferences, result.etag),
					canonicalPayload: result.preferences
				};
			}
			throw new Error(`Unsupported World preference sync operation: ${operation.operationType}`);
		},
		async fetchLatest(operation, signal) {
			const result = await getWorldPreferences(operation.resourceId, signal);
			return {
				baseVersion: preferencesVersion(result.preferences, result.etag),
				canonicalPayload: result.preferences
			};
		},
		prepareApplyToLatest(operation, latest) {
			if (!latest.baseVersion) {
				throw new Error('The latest World preference version could not be determined.');
			}
			return { baseVersion: latest.baseVersion, payload: operation.payload };
		}
	};
}
