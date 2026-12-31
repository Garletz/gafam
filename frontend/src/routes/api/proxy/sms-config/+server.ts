import { json } from '@sveltejs/kit';
import type { RequestHandler } from './$types';
import { vpcRequest } from '$lib/vpcProxy';

/** GET /api/proxy/sms-config?vpcUrl&token= → GET /api/web/sms/config?token= */
export const GET: RequestHandler = async ({ url }) => {
	const vpcUrl = url.searchParams.get('vpcUrl');
	const token = url.searchParams.get('token');
	if (!vpcUrl || !token) return json({ error: 'Missing params' }, { status: 400 });

	try {
		const qs = new URLSearchParams({ token });
		const result = await vpcRequest(vpcUrl, token, 'GET', `/api/web/sms/config?${qs}`, undefined, false);
		return json(result.data, { status: result.status });
	} catch (e: any) {
		return json({ error: 'SMS config proxy error: ' + (e?.message || 'unknown') }, { status: 502 });
	}
};
