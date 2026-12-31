import type { MediaAsset } from '#lib/api/media.ts';

/**
 * Public contract for the reusable MediaPicker component (ROS-025 / ROS-008).
 *
 * Usage:
 * ```svelte
 * <MediaPicker
 *   worldId={worldId}
 *   open={pickerOpen}
 *   selectedId={mediaId}
 *   onselect={(asset) => { mediaId = asset.id; pickerOpen = false; }}
 *   onclose={() => (pickerOpen = false)}
 * />
 * ```
 *
 * The picker is World-scoped and searches active media through the ROS-025
 * contract. It returns the selected MediaAsset to the caller; callers store and
 * submit the asset's stable `id`, never a URL or binary copy. Viewers can
 * browse and select assets, but the picker hides upload controls when the
 * server reports `X-Rossete-Can-Manage-Media: false`.
 */
export interface MediaPickerProps {
	worldId: string;
	open: boolean;
	onclose: () => void;
	onselect: (asset: MediaAsset) => void;
	selectedId?: string | null;
	title?: string;
	description?: string;
	idPrefix?: string;
	disabled?: boolean;
	autoSelectOnUpload?: boolean;
}
