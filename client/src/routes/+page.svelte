<script lang="ts">
	import { resolve } from '$app/paths';
	import type { PageProps } from './$types';

	let { data }: PageProps = $props();
</script>

<svelte:head>
	<title>Workspace · Rossete</title>
</svelte:head>

<section class="rs-workspace">
	<div class="rs-workspace-heading">
		<p class="rs-eyebrow">Your creative space</p>
		<h1>Where to?</h1>
		<p>Pick up where you left off, or start building something new.</p>
	</div>

	<div class="rs-workspace-card rs-panel">
		<div class="rs-world-mark" aria-hidden="true">R</div>
		<div class="rs-workspace-card-copy">
			<p class="rs-workspace-card-label">Rossete workspace</p>
			<h2>{data.session.isPlatformAdmin ? 'Welcome back, administrator' : 'Welcome to Rossete'}</h2>
			<p>Build and manage Worlds, their documents, and the people who collaborate on them.</p>
		</div>
		<div class="rs-workspace-card-decoration" aria-hidden="true"></div>
	</div>

	<div class="rs-workspace-actions">
		<a href={resolve('/worlds')} class="rs-workspace-action">
			<svg viewBox="0 0 24 24" aria-hidden="true">
				<circle cx="12" cy="12" r="8.5" />
				<path
					d="M3.5 12h17M12 3.5c2.4 2.4 3.6 5.3 3.6 8.5S14.4 18.1 12 20.5M12 3.5C9.6 5.9 8.4 8.8 8.4 12s1.2 6.1 3.6 8.5"
				/>
			</svg>
			Browse Worlds
		</a>
		{#if data.session.isPlatformAdmin}
			<a href={resolve('/admin/accounts')} class="rs-workspace-action">
				<svg viewBox="0 0 24 24" aria-hidden="true">
					<circle cx="9" cy="8" r="3.5" />
					<path
						d="M2.8 20a6.2 6.2 0 0 1 12.4 0M16 5.2a3.5 3.5 0 0 1 0 6.7M17.2 14a5.8 5.8 0 0 1 4 5.5"
					/>
				</svg>
				Manage accounts
			</a>
		{/if}
	</div>
	{#if !data.session.isPlatformAdmin}
		<div class="rs-workspace-hint">
			<span class="rs-hint-icon" aria-hidden="true">i</span>
			<p>
				Create a World or open one you collaborate on. Ask a World owner if you need access to
				another World.
			</p>
		</div>
	{/if}
</section>

<style>
	.rs-workspace {
		display: flex;
		min-height: min(76vh, 58rem);
		flex-direction: column;
		align-items: center;
		justify-content: center;
		padding: 2rem 0 4rem;
	}

	.rs-workspace-heading {
		margin-bottom: 1.75rem;
		text-align: center;
	}

	.rs-workspace-heading h1 {
		margin: 0;
		color: #fff;
		font-size: clamp(1.75rem, 3vw, 2.25rem);
		font-weight: 600;
		letter-spacing: -0.035em;
	}

	.rs-workspace-heading > p:last-child {
		margin: 0.625rem 0 0;
		color: var(--rs-muted-foreground);
		font-size: 0.9rem;
	}

	.rs-eyebrow {
		margin: 0 0 0.55rem;
		color: rgb(199 216 229 / 60%);
		font-size: 0.7rem;
		font-weight: 600;
		letter-spacing: 0.18em;
		text-transform: uppercase;
	}

	.rs-workspace-card {
		position: relative;
		display: flex;
		width: min(100%, 34rem);
		min-height: 7rem;
		align-items: center;
		gap: 1rem;
		overflow: hidden;
		padding: 1.25rem 1.5rem;
	}

	.rs-world-mark {
		position: relative;
		z-index: 1;
		display: grid;
		height: 3rem;
		width: 3rem;
		flex: 0 0 auto;
		place-items: center;
		border: 1px solid rgb(255 255 255 / 17%);
		border-radius: 1rem;
		background: linear-gradient(145deg, rgb(170 198 217 / 25%), rgb(255 255 255 / 6%));
		color: #fff;
		font-weight: 600;
	}

	.rs-workspace-card-copy {
		position: relative;
		z-index: 1;
	}

	.rs-workspace-card-label {
		margin: 0 0 0.35rem;
		color: rgb(230 238 244 / 62%);
		font-size: 0.75rem;
	}

	.rs-workspace-card h2 {
		margin: 0;
		color: #fff;
		font-size: 1rem;
		font-weight: 600;
	}

	.rs-workspace-card-copy > p:last-child {
		margin: 0.35rem 0 0;
		color: var(--rs-muted-foreground);
		font-size: 0.8rem;
		line-height: 1.5;
	}

	.rs-workspace-card-decoration {
		position: absolute;
		inset: 0;
		background:
			radial-gradient(ellipse at 85% 20%, rgb(74 136 159 / 20%), transparent 36%),
			linear-gradient(115deg, transparent 45%, rgb(150 188 208 / 7%) 100%);
		pointer-events: none;
	}

	.rs-workspace-actions {
		display: flex;
		width: min(100%, 34rem);
		flex-wrap: wrap;
		justify-content: center;
		gap: 0.75rem;
		border-top: 1px solid rgb(206 220 232 / 13%);
		margin-top: 1.25rem;
		padding-top: 1.25rem;
	}

	.rs-workspace-action {
		display: inline-flex;
		min-height: 2.75rem;
		align-items: center;
		justify-content: center;
		gap: 0.625rem;
		border: 1px solid rgb(220 232 241 / 19%);
		border-radius: 0.85rem;
		background: rgb(255 255 255 / 6%);
		padding: 0.625rem 1rem;
		color: #f6f8fa;
		font-size: 0.875rem;
		font-weight: 500;
		transition:
			background-color 140ms ease,
			border-color 140ms ease,
			transform 140ms ease;
	}

	.rs-workspace-action:hover {
		transform: translateY(-1px);
		border-color: rgb(220 232 241 / 32%);
		background: rgb(255 255 255 / 11%);
	}

	.rs-workspace-action svg {
		height: 1rem;
		width: 1rem;
		fill: none;
		stroke: currentColor;
		stroke-linecap: round;
		stroke-linejoin: round;
		stroke-width: 1.6;
	}

	.rs-workspace-hint {
		display: flex;
		max-width: 26rem;
		align-items: flex-start;
		gap: 0.65rem;
		margin-top: 1rem;
		color: var(--rs-muted-foreground);
		font-size: 0.8rem;
		line-height: 1.55;
		text-align: left;
	}

	.rs-workspace-hint p {
		margin: 0;
	}

	.rs-hint-icon {
		display: grid;
		height: 1.25rem;
		width: 1.25rem;
		flex: 0 0 auto;
		place-items: center;
		border: 1px solid rgb(220 232 241 / 20%);
		border-radius: 999px;
		color: rgb(220 232 241 / 70%);
		font-size: 0.7rem;
	}

	@media (max-width: 480px) {
		.rs-workspace {
			min-height: 70vh;
			padding-top: 1rem;
		}

		.rs-workspace-card {
			padding: 1rem;
		}
	}
</style>
