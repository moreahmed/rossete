import { createServer } from 'node:http';

const account = {
	id: '99999999-9999-4999-8999-999999999999',
	email: 'sync@example.test',
	displayName: 'Sync test account',
	status: 'active',
	platformRole: 'super_admin'
};

// Only authentication is served here. Browser tests mock domain requests themselves.
createServer((request, response) => {
	response.setHeader('content-type', 'application/json');
	if (request.url === '/healthz') return response.end('{}');
	if (request.url === '/api/v1/auth/login' && request.method === 'POST') {
		return response.end(JSON.stringify({ accessToken: 'sync-test-session', account }));
	}
	if (
		request.url === '/api/v1/auth/me' &&
		request.headers.authorization === 'Bearer sync-test-session'
	) {
		return response.end(JSON.stringify(account));
	}
	response.statusCode = 404;
	response.end(JSON.stringify({ code: 'not_found', message: 'Fixture endpoint unavailable.' }));
}).listen(8088, '127.0.0.1');
