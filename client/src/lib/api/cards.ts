import { invalidateCardReads, markCardDeleted } from '#lib/cards/read-cache.ts';

export type CardStatus = 'active' | 'deleted';
export type CardTypeStatus = 'active' | 'archived';
export type CardSubtypeStatus = 'active' | 'archived';
export type PropertyKind = 'text' | 'number' | 'dateTime' | 'boolean' | 'option' | 'cardReference';

export interface FieldError {
	field: string;
	message: string;
}

export interface ApiErrorPayload {
	code?: string;
	message?: string;
	fieldErrors?: FieldError[];
	retryAfterSeconds?: number;
}

export interface CardPropertyDefinition {
	key: string;
	label: string;
	kind: PropertyKind;
	required: boolean;
	options?: string[];
}

export interface CardSubtype {
	id: string;
	name: string;
	status: CardSubtypeStatus;
}

export interface CardSubtypeInput {
	id?: string;
	name: string;
}

export interface CardType {
	id: string;
	worldId: string | null;
	scope: 'system' | 'world';
	systemKey: string | null;
	name: string;
	subtypes: CardSubtype[];
	propertyDefinitions: CardPropertyDefinition[];
	status: CardTypeStatus;
	version: number;
}

export interface CardTypeRequest {
	name?: string;
	subtypes?: CardSubtypeInput[];
	propertyDefinitions?: CardPropertyDefinition[];
}

export interface CardTypeUpdateRequest extends CardTypeRequest {
	status?: 'active';
}

export interface ListCardTypesParams {
	includeArchived?: boolean;
}

export type CardTemplateStatus = 'active' | 'archived';

export interface CardTemplate {
	id: string;
	worldId: string;
	sourceSystemTemplateId: string | null;
	sourceSystemTemplateVersion: number | null;
	name: string;
	typeId: string | null;
	subtypeId: string | null;
	propertyValues: Record<string, CardPropertyValue>;
	contentBlocks: ContentBlock[];
	status: CardTemplateStatus;
	createdAt: string;
	updatedAt: string;
	version: number;
}

export interface SystemCardTemplate {
	id: string;
	name: string;
	typeKey: string | null;
	subtypeKey: string | null;
	propertyValues: Record<string, CardPropertyValue>;
	contentBlocks: ContentBlock[];
	version: number;
}

export interface CreateCardTemplateRequest {
	name: string;
	typeId?: string | null;
	subtypeId?: string | null;
	sourceSystemTemplateId?: string;
	propertyValues?: Record<string, CardPropertyValue>;
	contentBlocks?: ContentBlock[];
}

export interface UpdateCardTemplateRequest {
	name?: string;
	status?: 'active';
	subtypeId?: string | null;
	propertyValues?: Record<string, CardPropertyValue>;
	contentBlocks?: ContentBlock[];
}

export interface ListCardTemplatesParams {
	typeId?: string;
	includeArchived?: boolean;
}

export interface ListSystemCardTemplatesParams {
	typeKey?: string;
}

export interface ApplySystemCardTemplateParams {
	worldId: string;
}

export interface SystemCardTemplateListResult {
	items: SystemCardTemplate[];
}

export interface CardTemplateResult {
	template: CardTemplate;
	etag: string | null;
	capabilities: CardCapabilities;
}

export interface CardTemplateListResult {
	items: CardTemplate[];
	capabilities: CardCapabilities;
}

export interface CardTemplateApplyResult {
	templateId: string;
	templateVersion: number;
	templateSource: 'system' | 'world';
	templateSourceSystemTemplateId: string | null;
	templateSourceSystemTemplateVersion: number | null;
	typeId: string | null;
	subtypeId: string | null;
	properties: Record<string, CardPropertyValue>;
	contentBlocks: ContentBlock[];
}

export interface CardTemplateApplyResponse {
	apply: CardTemplateApplyResult;
	etag: string | null;
	capabilities: CardCapabilities;
}

export interface SystemCardTemplateApplyResponse {
	apply: CardTemplateApplyResult;
	etag: string | null;
}

export interface CardReference {
	cardId: string;
}

export type CardPropertyValue = string | number | boolean | CardReference;

export interface CoverImageCrop {
	x: number;
	y: number;
	width: number;
	height: number;
}

export interface CoverImage {
	mediaId: string;
	crop?: CoverImageCrop;
	rotation?: 0 | 90 | 180 | 270;
}

export interface ContentBlock {
	/** Omitted only by legacy resources; treated as version 1. */
	schemaVersion?: number;
	id: string;
	type: string;
	data: Record<string, unknown>;
}

export interface Card {
	id: string;
	worldId: string;
	parentDocumentId?: string | null;
	name: string;
	aliases: string[];
	typeId: string | null;
	subtypeId?: string | null;
	coverImage?: CoverImage | null;
	properties: Record<string, CardPropertyValue>;
	contentBlocks: ContentBlock[];
	status: CardStatus;
	createdBy?: string;
	updatedBy?: string;
	createdAt: string;
	updatedAt: string;
	deletedAt?: string | null;
	version: number;
}

export interface CreateCardRequest {
	parentDocumentId?: string | null;
	name: string;
	aliases?: string[];
	typeId: string | null;
	subtypeId?: string | null;
	coverImage?: CoverImage | null;
	properties?: Record<string, CardPropertyValue>;
	contentBlocks?: ContentBlock[];
}

export interface UpdateCardRequest {
	parentDocumentId?: string | null;
	name?: string;
	aliases?: string[];
	typeId?: string | null;
	subtypeId?: string | null;
	coverImage?: CoverImage | null;
	properties?: Record<string, CardPropertyValue>;
}

export interface CardPage {
	items: Card[];
	nextCursor: string | null;
}

export interface ListCardsParams {
	query?: string;
	typeId?: string;
	parentDocumentId?: string;
	cursor?: string;
	limit?: number;
}

export interface CardCapabilities {
	canCreate: boolean | null;
	canUpdate: boolean | null;
	canDelete: boolean | null;
	canManageTypes: boolean | null;
}

export interface CardResult {
	card: Card;
	etag: string | null;
	capabilities: CardCapabilities;
}

export interface CardListResult {
	page: CardPage;
	capabilities: CardCapabilities;
}

export interface CardTypeResult {
	cardType: CardType;
	etag: string | null;
	capabilities: CardCapabilities;
}

export interface CardTypeListResult {
	items: CardType[];
	capabilities: CardCapabilities;
}

export const CARD_CAPABILITY_HEADERS = {
	create: 'x-rossete-can-create-cards',
	update: 'x-rossete-can-update-cards',
	delete: 'x-rossete-can-delete-cards',
	manageTypes: 'x-rossete-can-manage-card-types'
} as const;

export class CardApiError extends Error {
	status: number;
	code: string;
	fieldErrors: FieldError[];
	retryAfterSeconds: number | null;
	etag: string | null;

	constructor(
		status: number,
		code: string,
		message: string,
		fieldErrors: FieldError[] = [],
		retryAfterSeconds: number | null = null,
		etag: string | null = null
	) {
		super(message);
		this.name = 'CardApiError';
		this.status = status;
		this.code = code;
		this.fieldErrors = fieldErrors;
		this.retryAfterSeconds = retryAfterSeconds;
		this.etag = etag;
	}
}

const BASE_PATH = '/api/v1/worlds';

function readFieldErrors(value: unknown): FieldError[] {
	if (!Array.isArray(value)) return [];
	return value.map((entry: unknown) => {
		const item = entry && typeof entry === 'object' ? (entry as Partial<FieldError>) : {};
		return {
			field: typeof item.field === 'string' && item.field.trim() ? item.field : 'request',
			message:
				typeof item.message === 'string' && item.message.trim()
					? item.message
					: 'The service returned an incomplete validation error.'
		};
	});
}

function parseRetryAfter(headers: Headers): number | null {
	const raw = headers.get('retry-after');
	if (!raw) return null;
	const seconds = Number(raw);
	if (Number.isFinite(seconds) && seconds >= 0) return Math.ceil(seconds);
	const date = Date.parse(raw);
	if (Number.isFinite(date)) return Math.max(0, Math.ceil((date - Date.now()) / 1000));
	return null;
}

function statusMessage(status: number): string | null {
	switch (status) {
		case 400:
			return 'The Card request was invalid. Check the values and try again.';
		case 401:
			return 'Authentication required or your account is inactive.';
		case 403:
			return 'You do not have permission to perform this action in this World.';
		case 404:
			return 'The requested Card resource was not found or is not visible to you.';
		case 409:
			return 'The Card or Card type cannot complete this action in its current state. Reload and try again.';
		case 412:
			return 'This resource was changed by someone else. Reload the latest version and try again.';
		case 428:
			return 'A current resource version is required for this change. Reload and try again.';
		case 503:
			return 'Card service is temporarily unavailable. Try again shortly.';
		default:
			return null;
	}
}

interface RequestResult<T> {
	data: T;
	etag: string | null;
	headers: Headers;
}

function parseCapabilityHeader(headers: Headers, name: string): boolean | null {
	const value = headers.get(name);
	if (value === 'true') return true;
	if (value === 'false') return false;
	return null;
}

export function readCardCapabilities(headers: Headers): CardCapabilities {
	return {
		canCreate: parseCapabilityHeader(headers, CARD_CAPABILITY_HEADERS.create),
		canUpdate: parseCapabilityHeader(headers, CARD_CAPABILITY_HEADERS.update),
		canDelete: parseCapabilityHeader(headers, CARD_CAPABILITY_HEADERS.delete),
		canManageTypes: parseCapabilityHeader(headers, CARD_CAPABILITY_HEADERS.manageTypes)
	};
}

function emptyCapabilities(): CardCapabilities {
	return { canCreate: null, canUpdate: null, canDelete: null, canManageTypes: null };
}

async function request<T>(path: string, init: RequestInit = {}): Promise<RequestResult<T>> {
	const headers = new Headers(init.headers);
	headers.set('accept', 'application/json');
	if (init.body && !headers.has('content-type')) {
		headers.set('content-type', 'application/json');
	}

	let response: Response;
	try {
		response = await fetch(path, {
			credentials: 'same-origin',
			...init,
			headers
		});
	} catch {
		throw new CardApiError(
			0,
			'network_error',
			'Unable to reach the Card service. Check your connection and try again.'
		);
	}

	const worldId = path.match(/^\/api\/v1\/worlds\/([^/?]+)/)?.[1];
	if (
		worldId &&
		(response.status === 401 ||
			response.status === 403 ||
			(response.ok && init.method && init.method !== 'GET' && !path.endsWith('/apply')))
	) {
		invalidateCardReads(decodeURIComponent(worldId));
	}

	const etag = response.headers.get('etag');

	if (response.status === 204) {
		return { data: undefined as T, etag, headers: response.headers };
	}

	const text = await response.text();
	let payload: unknown = null;
	if (text) {
		try {
			payload = JSON.parse(text);
		} catch {
			payload = null;
		}
	}

	if (!response.ok) {
		const errorPayload = (payload ?? {}) as ApiErrorPayload;
		throw new CardApiError(
			response.status,
			errorPayload.code ?? 'request_failed',
			errorPayload.message ??
				statusMessage(response.status) ??
				'The Card request could not be completed.',
			readFieldErrors(errorPayload.fieldErrors),
			typeof errorPayload.retryAfterSeconds === 'number'
				? errorPayload.retryAfterSeconds
				: parseRetryAfter(response.headers),
			etag
		);
	}

	if (payload === null) {
		throw new CardApiError(
			response.status,
			'invalid_response',
			'The Card service returned an unexpected response.'
		);
	}

	return { data: payload as T, etag, headers: response.headers };
}

function cardsPath(worldId: string): string {
	return `${BASE_PATH}/${encodeURIComponent(worldId)}/cards`;
}

function cardTypesPath(worldId: string): string {
	return `${BASE_PATH}/${encodeURIComponent(worldId)}/card-types`;
}

function cardTemplatesPath(worldId: string): string {
	return `${BASE_PATH}/${encodeURIComponent(worldId)}/card-templates`;
}

function systemCardTemplatesPath(): string {
	return '/api/v1/system/card-templates';
}

export function etagForCard(card: Card, etag?: string | null): string {
	return etag || `"${card.version}"`;
}

export function etagForCardType(cardType: CardType, etag?: string | null): string {
	return etag || `"${cardType.version}"`;
}

export function etagForCardTemplate(template: CardTemplate, etag?: string | null): string {
	return etag || `"${template.version}"`;
}

export function generateUuid(): string {
	if (typeof crypto !== 'undefined' && typeof crypto.randomUUID === 'function') {
		return crypto.randomUUID();
	}
	const bytes = new Uint8Array(16);
	if (typeof crypto !== 'undefined' && typeof crypto.getRandomValues === 'function') {
		crypto.getRandomValues(bytes);
	} else {
		for (let index = 0; index < bytes.length; index += 1) {
			bytes[index] = Math.floor(Math.random() * 256);
		}
	}
	bytes[6] = (bytes[6] & 0x0f) | 0x40;
	bytes[8] = (bytes[8] & 0x3f) | 0x80;
	const hex = Array.from(bytes, (byte) => byte.toString(16).padStart(2, '0')).join('');
	return `${hex.slice(0, 8)}-${hex.slice(8, 12)}-${hex.slice(12, 16)}-${hex.slice(16, 20)}-${hex.slice(20)}`;
}

export async function listCards(
	worldId: string,
	params: ListCardsParams = {},
	signal?: AbortSignal
): Promise<CardListResult> {
	const search = new URLSearchParams();
	if (params.query?.trim()) search.set('query', params.query.trim());
	if (params.typeId) search.set('typeId', params.typeId);
	if (params.parentDocumentId?.trim()) {
		search.set('parentDocumentId', params.parentDocumentId.trim());
	}
	if (params.cursor) search.set('cursor', params.cursor);
	if (params.limit !== undefined) search.set('limit', String(params.limit));
	const suffix = search.toString() ? `?${search.toString()}` : '';
	const result = await request<CardPage>(`${cardsPath(worldId)}${suffix}`, { signal });
	return { page: result.data, capabilities: readCardCapabilities(result.headers) };
}

export async function getCard(
	worldId: string,
	cardId: string,
	signal?: AbortSignal
): Promise<CardResult> {
	const result = await request<Card>(`${cardsPath(worldId)}/${encodeURIComponent(cardId)}`, {
		signal
	});
	return {
		card: result.data,
		etag: result.etag,
		capabilities: readCardCapabilities(result.headers)
	};
}

export async function createCard(
	worldId: string,
	input: CreateCardRequest,
	idempotencyKey?: string,
	signal?: AbortSignal
): Promise<CardResult> {
	const headers: Record<string, string> = {};
	if (idempotencyKey) headers['idempotency-key'] = idempotencyKey;
	const result = await request<Card>(cardsPath(worldId), {
		method: 'POST',
		headers,
		body: JSON.stringify(input),
		signal
	});
	return {
		card: result.data,
		etag: result.etag,
		capabilities: readCardCapabilities(result.headers)
	};
}

export async function updateCard(
	worldId: string,
	cardId: string,
	input: UpdateCardRequest,
	etag: string
): Promise<CardResult> {
	const headers: Record<string, string> = {
		'content-type': 'application/merge-patch+json'
	};
	if (etag) headers['if-match'] = etag;
	const result = await request<Card>(`${cardsPath(worldId)}/${encodeURIComponent(cardId)}`, {
		method: 'PATCH',
		headers,
		body: JSON.stringify(input)
	});
	return {
		card: result.data,
		etag: result.etag,
		capabilities: readCardCapabilities(result.headers)
	};
}

export async function deleteCard(worldId: string, cardId: string, etag: string): Promise<void> {
	const headers: Record<string, string> = {};
	if (etag) headers['if-match'] = etag;
	await request<void>(`${cardsPath(worldId)}/${encodeURIComponent(cardId)}`, {
		method: 'DELETE',
		headers
	});
	markCardDeleted(worldId, cardId);
}

export async function listCardTypes(
	worldId: string,
	params: ListCardTypesParams = {},
	signal?: AbortSignal
): Promise<CardTypeListResult> {
	const search = new URLSearchParams();
	if (params.includeArchived) search.set('includeArchived', 'true');
	const suffix = search.toString() ? `?${search.toString()}` : '';
	const result = await request<{ items: CardType[] }>(`${cardTypesPath(worldId)}${suffix}`, {
		signal
	});
	return {
		items: Array.isArray(result.data.items) ? result.data.items : [],
		capabilities: readCardCapabilities(result.headers)
	};
}

export async function getCardType(
	worldId: string,
	typeId: string,
	signal?: AbortSignal
): Promise<CardTypeResult> {
	const result = await request<CardType>(
		`${cardTypesPath(worldId)}/${encodeURIComponent(typeId)}`,
		{ signal }
	);
	return {
		cardType: result.data,
		etag: result.etag,
		capabilities: readCardCapabilities(result.headers)
	};
}

export async function createCardType(
	worldId: string,
	input: CardTypeRequest
): Promise<CardTypeResult> {
	const result = await request<CardType>(cardTypesPath(worldId), {
		method: 'POST',
		body: JSON.stringify(input)
	});
	return {
		cardType: result.data,
		etag: result.etag,
		capabilities: readCardCapabilities(result.headers)
	};
}

export async function updateCardType(
	worldId: string,
	typeId: string,
	input: CardTypeUpdateRequest,
	etag: string
): Promise<CardTypeResult> {
	const headers: Record<string, string> = {
		'content-type': 'application/merge-patch+json'
	};
	if (etag) headers['if-match'] = etag;
	const result = await request<CardType>(
		`${cardTypesPath(worldId)}/${encodeURIComponent(typeId)}`,
		{
			method: 'PATCH',
			headers,
			body: JSON.stringify(input)
		}
	);
	return {
		cardType: result.data,
		etag: result.etag,
		capabilities: readCardCapabilities(result.headers)
	};
}

export async function archiveCardType(
	worldId: string,
	typeId: string,
	etag: string
): Promise<void> {
	const headers: Record<string, string> = {};
	if (etag) headers['if-match'] = etag;
	await request<void>(`${cardTypesPath(worldId)}/${encodeURIComponent(typeId)}`, {
		method: 'DELETE',
		headers
	});
}

export async function reactivateCardType(
	worldId: string,
	typeId: string,
	etag: string
): Promise<CardTypeResult> {
	const headers: Record<string, string> = {
		'content-type': 'application/merge-patch+json'
	};
	if (etag) headers['if-match'] = etag;
	const result = await request<CardType>(
		`${cardTypesPath(worldId)}/${encodeURIComponent(typeId)}`,
		{
			method: 'PATCH',
			headers,
			body: JSON.stringify({ status: 'active' })
		}
	);
	return {
		cardType: result.data,
		etag: result.etag,
		capabilities: readCardCapabilities(result.headers)
	};
}

export async function listCardTemplates(
	worldId: string,
	params: ListCardTemplatesParams = {},
	signal?: AbortSignal
): Promise<CardTemplateListResult> {
	const search = new URLSearchParams();
	if (params.typeId) search.set('typeId', params.typeId);
	if (params.includeArchived) search.set('includeArchived', 'true');
	const suffix = search.toString() ? `?${search.toString()}` : '';
	const result = await request<{ items: CardTemplate[] }>(
		`${cardTemplatesPath(worldId)}${suffix}`,
		{ signal }
	);
	return {
		items: Array.isArray(result.data.items) ? result.data.items : [],
		capabilities: readCardCapabilities(result.headers)
	};
}

export async function getCardTemplate(
	worldId: string,
	templateId: string,
	signal?: AbortSignal
): Promise<CardTemplateResult> {
	const result = await request<CardTemplate>(
		`${cardTemplatesPath(worldId)}/${encodeURIComponent(templateId)}`,
		{ signal }
	);
	return {
		template: result.data,
		etag: result.etag,
		capabilities: readCardCapabilities(result.headers)
	};
}

export async function createCardTemplate(
	worldId: string,
	input: CreateCardTemplateRequest
): Promise<CardTemplateResult> {
	const result = await request<CardTemplate>(cardTemplatesPath(worldId), {
		method: 'POST',
		body: JSON.stringify(input)
	});
	return {
		template: result.data,
		etag: result.etag,
		capabilities: readCardCapabilities(result.headers)
	};
}

export async function updateCardTemplate(
	worldId: string,
	templateId: string,
	input: UpdateCardTemplateRequest,
	etag: string
): Promise<CardTemplateResult> {
	const headers: Record<string, string> = {
		'content-type': 'application/merge-patch+json'
	};
	if (etag) headers['if-match'] = etag;
	const result = await request<CardTemplate>(
		`${cardTemplatesPath(worldId)}/${encodeURIComponent(templateId)}`,
		{
			method: 'PATCH',
			headers,
			body: JSON.stringify(input)
		}
	);
	return {
		template: result.data,
		etag: result.etag,
		capabilities: readCardCapabilities(result.headers)
	};
}

export async function archiveCardTemplate(
	worldId: string,
	templateId: string,
	etag: string
): Promise<void> {
	const headers: Record<string, string> = {};
	if (etag) headers['if-match'] = etag;
	await request<void>(`${cardTemplatesPath(worldId)}/${encodeURIComponent(templateId)}`, {
		method: 'DELETE',
		headers
	});
}

export async function reactivateCardTemplate(
	worldId: string,
	templateId: string,
	etag: string
): Promise<CardTemplateResult> {
	return updateCardTemplate(worldId, templateId, { status: 'active' }, etag);
}

export async function applyCardTemplate(
	worldId: string,
	templateId: string
): Promise<CardTemplateApplyResponse> {
	const result = await request<CardTemplateApplyResult>(
		`${cardTemplatesPath(worldId)}/${encodeURIComponent(templateId)}/apply`,
		{ method: 'POST' }
	);
	return {
		apply: result.data,
		etag: result.etag,
		capabilities: readCardCapabilities(result.headers)
	};
}

export async function listSystemCardTemplates(
	params: ListSystemCardTemplatesParams = {},
	signal?: AbortSignal
): Promise<SystemCardTemplateListResult> {
	const search = new URLSearchParams();
	if (params.typeKey?.trim()) search.set('typeKey', params.typeKey.trim());
	const suffix = search.toString() ? `?${search.toString()}` : '';
	const result = await request<{ items: SystemCardTemplate[] }>(
		`${systemCardTemplatesPath()}${suffix}`,
		{ signal }
	);
	return {
		items: Array.isArray(result.data.items) ? result.data.items : []
	};
}

export async function applySystemCardTemplate(
	templateId: string,
	params: ApplySystemCardTemplateParams
): Promise<SystemCardTemplateApplyResponse> {
	const search = new URLSearchParams();
	search.set('worldId', params.worldId);
	const result = await request<CardTemplateApplyResult>(
		`${systemCardTemplatesPath()}/${encodeURIComponent(templateId)}/apply?${search.toString()}`,
		{ method: 'POST' }
	);
	return {
		apply: result.data,
		etag: result.etag
	};
}

export { emptyCapabilities };
export { request as requestCardResource };

export type CardContentBlockInput = Pick<ContentBlock, 'type' | 'data'> & { schemaVersion: number };

export async function mutateCardContentBlock(
	worldId: string,
	cardId: string,
	operation: 'create' | 'update' | 'reorder',
	input: CardContentBlockInput | { blockIds: string[] },
	etag: string,
	blockId?: string
): Promise<CardResult> {
	const suffix =
		operation === 'reorder'
			? 'content-block-order'
			: `content-blocks${blockId ? `/${encodeURIComponent(blockId)}` : ''}`;
	const result = await request<Card>(
		`${cardsPath(worldId)}/${encodeURIComponent(cardId)}/${suffix}`,
		{
			method: operation === 'create' ? 'POST' : operation === 'update' ? 'PATCH' : 'PUT',
			headers: { 'if-match': etag },
			body: JSON.stringify(input)
		}
	);
	return {
		card: result.data,
		etag: result.etag,
		capabilities: readCardCapabilities(result.headers)
	};
}

export async function deleteCardContentBlock(
	worldId: string,
	cardId: string,
	blockId: string,
	etag: string
): Promise<string> {
	const result = await request<void>(
		`${cardsPath(worldId)}/${encodeURIComponent(cardId)}/content-blocks/${encodeURIComponent(blockId)}`,
		{
			method: 'DELETE',
			headers: { 'if-match': etag }
		}
	);
	if (!result.etag)
		throw new CardApiError(
			0,
			'invalid_response',
			'The service did not return the saved Card version. Reload before retrying.'
		);
	return result.etag;
}
