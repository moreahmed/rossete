import { createServer } from 'node:http';

// Isolated SSR session fixture. Content requests are mocked per browser test.
createServer((request, response) => {
	response.setHeader('content-type', 'application/json');
	if (request.url === '/healthz') {
		response.end('{}');
	} else if (
		request.url === '/api/v1/auth/me' &&
		request.headers.authorization === 'Bearer search-test-session'
	) {
		response.end(
			JSON.stringify({ id: 'search-test-account', status: 'active', platformRole: 'user' })
		);
	} else {
		response.statusCode = 404;
		response.end(JSON.stringify({ code: 'not_found', message: 'Fixture endpoint unavailable.' }));
	}
}).listen(8087, '127.0.0.1');
