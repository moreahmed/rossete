const DB_NAME = 'rossete-cards';
const STORE_NAME = 'drafts';
const DB_VERSION = 1;
const LOCAL_PREFIX = 'rossete:card-draft:';

export interface CardDraftRecord<T> {
	key: string;
	updatedAt: string;
	data: T;
	pending?: boolean;
	idempotencyKey?: string;
	baseEtag?: string | null;
	templateId?: string | null;
}

let dbPromise: Promise<IDBDatabase | null> | null = null;

function openDatabase(): Promise<IDBDatabase | null> {
	if (typeof indexedDB === 'undefined') return Promise.resolve(null);
	if (dbPromise) return dbPromise;
	dbPromise = new Promise((resolve) => {
		try {
			const request = indexedDB.open(DB_NAME, DB_VERSION);
			request.onupgradeneeded = () => {
				const db = request.result;
				if (!db.objectStoreNames.contains(STORE_NAME)) {
					db.createObjectStore(STORE_NAME, { keyPath: 'key' });
				}
			};
			request.onsuccess = () => resolve(request.result);
			request.onerror = () => resolve(null);
			request.onblocked = () => resolve(null);
		} catch {
			resolve(null);
		}
	});
	return dbPromise;
}

function readLocal<T>(key: string): CardDraftRecord<T> | null {
	try {
		const raw = localStorage.getItem(`${LOCAL_PREFIX}${key}`);
		if (!raw) return null;
		return JSON.parse(raw) as CardDraftRecord<T>;
	} catch {
		return null;
	}
}

function writeLocal<T>(record: CardDraftRecord<T>): boolean {
	try {
		localStorage.setItem(`${LOCAL_PREFIX}${record.key}`, JSON.stringify(record));
		return true;
	} catch {
		return false;
	}
}

function removeLocal(key: string): void {
	try {
		localStorage.removeItem(`${LOCAL_PREFIX}${key}`);
	} catch {
		// Ignore storage cleanup failures.
	}
}

export async function readCardDraft<T>(key: string): Promise<CardDraftRecord<T> | null> {
	const db = await openDatabase();
	if (!db) return readLocal<T>(key);
	try {
		const record = await new Promise<CardDraftRecord<T> | null>((resolve, reject) => {
			const transaction = db.transaction(STORE_NAME, 'readonly');
			const request = transaction.objectStore(STORE_NAME).get(key);
			request.onsuccess = () => {
				resolve((request.result as CardDraftRecord<T> | undefined) ?? null);
			};
			request.onerror = () => reject(request.error ?? new Error('Draft read failed'));
		});
		if (record) return record;
		return readLocal<T>(key);
	} catch {
		return readLocal<T>(key);
	}
}

export async function writeCardDraft<T>(
	record: CardDraftRecord<T>,
	requireDurability = false
): Promise<void> {
	const normalized: CardDraftRecord<T> = {
		...record,
		updatedAt: record.updatedAt || new Date().toISOString()
	};
	const db = await openDatabase();
	if (!db) {
		if (!writeLocal(normalized) && requireDurability) {
			throw new Error(
				'Changes could not be saved on this device. Copy your draft before closing this page.'
			);
		}
		return;
	}
	try {
		await new Promise<void>((resolve, reject) => {
			const transaction = db.transaction(STORE_NAME, 'readwrite');
			transaction.objectStore(STORE_NAME).put(normalized);
			transaction.oncomplete = () => resolve();
			transaction.onerror = () => reject(transaction.error ?? new Error('Draft write failed'));
			transaction.onabort = () => reject(transaction.error ?? new Error('Draft write aborted'));
		});
	} catch {
		if (!writeLocal(normalized) && requireDurability) {
			throw new Error(
				'Changes could not be saved on this device. Copy your draft before closing this page.'
			);
		}
	}
}

export async function removeCardDraft(key: string): Promise<void> {
	removeLocal(key);
	const db = await openDatabase();
	if (!db) return;
	try {
		await new Promise<void>((resolve, reject) => {
			const transaction = db.transaction(STORE_NAME, 'readwrite');
			transaction.objectStore(STORE_NAME).delete(key);
			transaction.oncomplete = () => resolve();
			transaction.onerror = () => reject(transaction.error ?? new Error('Draft removal failed'));
			transaction.onabort = () => reject(transaction.error ?? new Error('Draft removal aborted'));
		});
	} catch {
		// Local fallback is already removed.
	}
}

export function cardCreateDraftKey(worldId: string, accountId?: string): string {
	return `${accountId ? `account:${accountId}:` : ''}cards:${worldId}:create`;
}

export function cardEditDraftKey(worldId: string, cardId: string, accountId?: string): string {
	return `${accountId ? `account:${accountId}:` : ''}cards:${worldId}:card:${cardId}`;
}

export function cardTypeCreateDraftKey(worldId: string): string {
	return `card-types:${worldId}:create`;
}

export function cardTypeEditDraftKey(worldId: string, typeId: string): string {
	return `card-types:${worldId}:type:${typeId}`;
}

export function cardTemplateCreateDraftKey(worldId: string, typeId: string | null = null): string {
	const scope = typeId?.trim() || 'untyped';
	return `card-templates:${worldId}:create:${scope}`;
}

export function cardTemplateSystemDuplicateDraftKey(
	worldId: string,
	systemTemplateId: string
): string {
	return `card-templates:${worldId}:system-duplicate:${systemTemplateId}`;
}

export function cardTemplateEditDraftKey(worldId: string, templateId: string): string {
	return `card-templates:${worldId}:template:${templateId}`;
}
