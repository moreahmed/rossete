import type { RequestHandler } from './$types';
import { backendBaseUrl } from '#lib/server/backend.ts';

const forwardedRequestHeaders = [
	'accept',
	'content-type',
	'idempotency-key',
	'if-match',
	'if-none-match',
	'x-world-id',
	'x-request-id'
];
const forwardedResponseHeaders = [
	'cache-control',
	'content-type',
	'etag',
	'location',
	'retry-after',
	'x-request-id',
	'x-rossete-can-create-cards',
	'x-rossete-can-delete-cards',
	'x-rossete-can-manage-card-types',
	'x-rossete-can-update-cards',
	'x-rossete-can-create-documents',
	'x-rossete-can-view-archived-documents',
	'x-rossete-can-create-document-children',
	'x-rossete-can-update-document',
	'x-rossete-can-archive-document',
	'x-rossete-can-restore-document',
	'x-rossete-can-manage-media',
	'x-rossete-can-write-timelines',
	'x-rossete-can-update-preferences',
	'www-authenticate'
];

export const GET: RequestHandler = async (event) => forward(event);
export const POST: RequestHandler = async (event) => forward(event);
export const PATCH: RequestHandler = async (event) => forward(event);
export const DELETE: RequestHandler = async (event) => forward(event);
export const PUT: RequestHandler = async (event) => forward(event);
export const OPTIONS: RequestHandler = async (event) => forward(event);

async function forward({ request, cookies, params, url }: Parameters<RequestHandler>[0]) {
	const headers = new Headers();
	for (const name of forwardedRequestHeaders) {
		const value = request.headers.get(name);
		if (value) headers.set(name, value);
	}

	const sessionToken = cookies.get('rossete_token');
	const authorization = request.headers.get('authorization');
	if (sessionToken) {
		headers.set('authorization', `Bearer ${sessionToken}`);
	} else if (authorization) {
		headers.set('authorization', authorization);
	}

	let body: ArrayBuffer | undefined;
	if (request.method !== 'GET' && request.method !== 'HEAD') {
		body = await request.arrayBuffer();
	}

	try {
		const upstream = await fetch(`${backendBaseUrl()}/api/${params.path}${url.search}`, {
			method: request.method,
			headers,
			body
		});
		const responseHeaders = new Headers();
		for (const name of forwardedResponseHeaders) {
			const value = upstream.headers.get(name);
			if (value) responseHeaders.set(name, value);
		}
		return new Response(upstream.body, {
			status: upstream.status,
			headers: responseHeaders
		});
	} catch {
		return new Response(
			JSON.stringify({
				code: 'service_unavailable',
				message: 'Account service is temporarily unavailable. Try again shortly.',
				retryAfterSeconds: 5
			}),
			{
				status: 503,
				headers: { 'content-type': 'application/json', 'retry-after': '5' }
			}
		);
	}
}
