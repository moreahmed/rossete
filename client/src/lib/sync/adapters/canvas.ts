import {
	CanvasApiError,
	getCanvasScene,
	replaceCanvasScene,
	type CanvasScene
} from '#lib/api/canvases.ts';
import type { SyncAdapter } from '../types.ts';

export const CANVAS_SCENE_RESOURCE_TYPE = 'canvas-scene';

function requireBaseVersion(version: string | null): string {
	if (!version) throw new Error('A current Canvas scene ETag is required before saving.');
	return version;
}

export function createCanvasSceneSyncAdapter(): SyncAdapter {
	return {
		resourceType: CANVAS_SCENE_RESOURCE_TYPE,
		chainLocalVersions: true,
		debounceMs: 900,
		maxWaitMs: 5000,
		canCoalesce(previous, next) {
			return (
				previous.operationType === 'replace-scene' &&
				next.operationType === 'replace-scene' &&
				previous.baseVersion === next.baseVersion
			);
		},
		async submit(operation, signal) {
			const baseVersion = requireBaseVersion(operation.baseVersion);
			const latest = await getCanvasScene(operation.worldId, operation.resourceId, signal);
			if (latest.etag !== baseVersion) {
				throw new CanvasApiError(
					412,
					'stale_version',
					'A newer Canvas scene exists. Your local draft is preserved for recovery.',
					{},
					null,
					latest.etag
				);
			}
			const scene = operation.payload as CanvasScene;
			const result = await replaceCanvasScene(
				operation.worldId,
				operation.resourceId,
				{ ...scene, sceneVersion: latest.data.sceneVersion },
				baseVersion
			);
			if (!result.etag) {
				throw new CanvasApiError(
					502,
					'missing_etag',
					'The saved Canvas scene did not include its required ETag. Your local draft is retained.'
				);
			}
			return {
				resourceId: operation.resourceId,
				serverVersion: result.etag,
				canonicalPayload: result.data
			};
		},
		async fetchLatest(operation, signal) {
			const result = await getCanvasScene(operation.worldId, operation.resourceId, signal);
			return {
				baseVersion: result.etag,
				canonicalPayload: result.data,
				serverPayload: result.data
			};
		},
		prepareApplyToLatest(operation, latest) {
			if (!latest.baseVersion) {
				throw new Error('The latest Canvas scene version could not be determined.');
			}
			return { baseVersion: latest.baseVersion, payload: operation.payload };
		},
		serializeDraft(operation, resource) {
			return {
				worldId: operation.worldId,
				canvasId: operation.resourceId,
				resourceType: operation.resourceType,
				baseVersion: operation.baseVersion,
				scene: resource?.localPayload ?? operation.payload
			};
		}
	};
}
