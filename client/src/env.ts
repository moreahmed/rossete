import { defineEnvVars } from '@sveltejs/kit/env';

export const variables = defineEnvVars({
	ROSSETE_API_URL: {
		public: false,
		static: false,
		description: 'Base URL of the Rossete Go API server.',
		schema: (value) => value || 'http://127.0.0.1:8080'
	}
});
