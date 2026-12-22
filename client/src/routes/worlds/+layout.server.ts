import { redirect } from '@sveltejs/kit';
import type { LayoutServerLoad } from './$types';

// World routes require an authenticated session. The session comes from the
// backend on SSR; World authorization still happens on every World API call.
export const load: LayoutServerLoad = async ({ parent, url }) => {
	const { session } = await parent();
	if (!session.authenticated) {
		const target = `${url.pathname}${url.search}`;
		redirect(303, `/login?redirectTo=${encodeURIComponent(target)}`);
	}
	return {};
};
