<script lang="ts">
	import { page } from '$app/state';
	import { resolve } from '$app/paths';

	let status = $derived(page.status);
	let title = $derived(
		status === 401
			? 'Authentication required'
			: status === 403
				? 'Permission denied'
				: status === 404
					? 'Not found'
					: status === 503
						? 'Service temporarily unavailable'
						: 'Something went wrong'
	);
	let detail = $derived(
		page.error?.message ??
			(status === 403
				? 'Platform administrator access is required to view this page.'
				: 'The request could not be completed.')
	);
</script>

<svelte:head>
	<title>{status} {title} · Rossete</title>
</svelte:head>

<section class="rs-error-wrap">
	<div class="rs-error-card rs-panel">
		<p class="rs-error-code">ERROR {status}</p>
		<h1>{title}</h1>
		<p class="rs-error-detail">{detail}</p>
		{#if status === 403}
			<p class="rs-error-detail rs-error-extra">
				Only platform administrators may administer user accounts.
			</p>
		{/if}
		{#if status === 503}
			<p class="rs-error-detail rs-error-extra">
				Retry in a few seconds. No account data was changed.
			</p>
		{/if}
		<a href={resolve('/')} class="rs-error-link">Back to workspace</a>
	</div>
</section>

<style>
	.rs-error-wrap {
		display: grid;
		min-height: 70vh;
		place-items: center;
		padding: 2rem 1rem;
	}

	.rs-error-card {
		width: min(100%, 32rem);
		padding: clamp(1.5rem, 5vw, 2.75rem);
		text-align: center;
	}

	.rs-error-code {
		margin: 0;
		color: rgb(199 216 229 / 68%);
		font-size: 0.7rem;
		font-weight: 600;
		letter-spacing: 0.18em;
	}

	.rs-error-card h1 {
		margin: 0.75rem 0 0;
		color: #fff;
		font-size: clamp(1.6rem, 4vw, 2rem);
		font-weight: 600;
		letter-spacing: -0.03em;
	}

	.rs-error-detail {
		margin: 0.75rem 0 0;
		color: var(--rs-muted-foreground);
		font-size: 0.9rem;
		line-height: 1.6;
	}

	.rs-error-extra {
		margin-top: 0.4rem;
		font-size: 0.82rem;
	}

	.rs-error-link {
		display: inline-flex;
		min-height: 2.75rem;
		align-items: center;
		justify-content: center;
		margin-top: 1.5rem;
		border: 1px solid rgb(220 232 241 / 19%);
		border-radius: 0.85rem;
		background: rgb(255 255 255 / 6%);
		padding: 0.625rem 1rem;
		color: #f6f8fa;
		font-size: 0.875rem;
		font-weight: 500;
		transition: background-color 140ms ease;
	}

	.rs-error-link:hover {
		background: rgb(255 255 255 / 11%);
	}
</style>
