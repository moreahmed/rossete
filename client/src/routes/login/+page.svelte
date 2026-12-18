<script lang="ts">
	import { enhance } from '$app/forms';
	import { resolve } from '$app/paths';
	import { page } from '$app/state';
	import type { PageProps } from './$types';

	interface LoginFormState {
		email?: string;
		errors?: {
			email?: string;
			password?: string;
		};
		message?: string;
		retryAfterSeconds?: number | null;
	}

	let { form }: PageProps = $props();

	let submitting = $state(false);

	let formState = $derived(form as LoginFormState | null | undefined);
	let errors = $derived(formState?.errors ?? {});
	let message = $derived(formState?.message ?? null);
	let logoutWarning = $derived(
		page.url.searchParams.get('logout') === 'partial'
			? 'You are signed out, but the server could not revoke the refresh session. It will expire automatically.'
			: null
	);
</script>

<svelte:head>
	<title>Sign in · Rossete</title>
</svelte:head>

<div class="rs-login">
	<a class="rs-login-brand" href={resolve('/')} aria-label="Rossete home">
		<span class="rs-login-brand-mark" aria-hidden="true">R</span>
	</a>

	<div class="rs-login-column">
		<main class="rs-login-main">
			<h1 class="rs-login-title">Step back into creation</h1>

			<form
				class="rs-login-form"
				method="POST"
				use:enhance={({ formElement }) => {
					submitting = true;
					return async ({ update }) => {
						const passwordInput =
							formElement.querySelector<HTMLInputElement>('input[name="password"]');
						if (passwordInput) passwordInput.value = '';
						try {
							await update({ reset: false });
						} finally {
							submitting = false;
						}
					};
				}}
			>
				{#if logoutWarning}
					<div class="rs-login-alert" role="alert">{logoutWarning}</div>
				{/if}
				{#if message}
					<div class="rs-login-alert" role="alert">{message}</div>
				{/if}

				<div class="rs-login-group">
					<div class="rs-login-field">
						<label class="sr-only" for="login-email">Email</label>
						<span class="rs-login-field-icon" aria-hidden="true">
							<svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor">
								<rect x="3" y="5" width="18" height="14" rx="2.5" stroke-width="1.6" />
								<path
									d="m4 7.5 7.05 5.29a1.6 1.6 0 0 0 1.9 0L20 7.5"
									stroke-width="1.6"
									stroke-linecap="round"
								/>
							</svg>
						</span>
						<input
							id="login-email"
							name="email"
							type="email"
							inputmode="email"
							autocomplete="email"
							placeholder="Email address"
							maxlength="320"
							required
							value={formState?.email ?? ''}
							aria-invalid={errors.email ? 'true' : undefined}
							aria-describedby={errors.email ? 'login-email-error' : undefined}
						/>
					</div>
					{#if errors.email}
						<p id="login-email-error" class="rs-login-field-error">{errors.email}</p>
					{/if}
				</div>

				<div class="rs-login-group">
					<div class="rs-login-field">
						<label class="sr-only" for="login-password">Password</label>
						<span class="rs-login-field-icon" aria-hidden="true">
							<svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor">
								<rect x="4.5" y="10.5" width="15" height="9.5" rx="2.5" stroke-width="1.6" />
								<path d="M8 10.5V8a4 4 0 0 1 8 0v2.5" stroke-width="1.6" stroke-linecap="round" />
							</svg>
						</span>
						<input
							id="login-password"
							name="password"
							type="password"
							autocomplete="current-password"
							placeholder="Password"
							maxlength="128"
							required
							aria-invalid={errors.password ? 'true' : undefined}
							aria-describedby={errors.password ? 'login-password-error' : undefined}
						/>
					</div>
					{#if errors.password}
						<p id="login-password-error" class="rs-login-field-error">{errors.password}</p>
					{/if}
				</div>

				<button type="submit" class="rs-login-submit" disabled={submitting}>
					{#if submitting}
						<span class="rs-login-spinner" aria-hidden="true"></span>
						<span>Signing in…</span>
					{:else}
						<svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor">
							<path
								d="M10 4h6.5A2.5 2.5 0 0 1 19 6.5v11a2.5 2.5 0 0 1-2.5 2.5H10"
								stroke-width="1.6"
								stroke-linecap="round"
							/>
							<path
								d="M4 12h10m0 0-3-3m3 3-3 3"
								stroke-width="1.6"
								stroke-linecap="round"
								stroke-linejoin="round"
							/>
						</svg>
						<span>Sign in</span>
					{/if}
				</button>
			</form>

			<p class="rs-login-note">
				Need an account? <span class="rs-login-note-emphasis">Ask an administrator</span>
			</p>
		</main>

		<footer class="rs-login-footer" aria-label="Footer">
			<span>Help</span>
			<span aria-hidden="true">|</span>
			<span>Terms</span>
			<span aria-hidden="true">|</span>
			<span>Privacy</span>
			<span aria-hidden="true">|</span>
			<span class="rs-login-language">
				EN
				<svg viewBox="0 0 24 24" width="11" height="11" fill="none" stroke="currentColor">
					<path
						d="m6 9 6 6 6-6"
						stroke-width="1.8"
						stroke-linecap="round"
						stroke-linejoin="round"
					/>
				</svg>
			</span>
		</footer>
	</div>
</div>

<style>
	.rs-login {
		--login-text: #f6f7f9;
		--login-muted: rgb(236 240 247 / 55%);
		--login-subtle: rgb(236 240 247 / 42%);
		--login-field: rgb(255 255 255 / 7%);
		--login-field-hover: rgb(255 255 255 / 10%);
		--login-primary: rgb(255 255 255 / 16%);
		--login-primary-hover: rgb(255 255 255 / 22%);
		--login-border: rgb(255 255 255 / 10%);
		--login-border-strong: rgb(255 255 255 / 22%);
		--login-focus: rgb(255 255 255 / 70%);
		position: relative;
		min-height: 100dvh;
		overflow-x: hidden;
		background: transparent;
		color: var(--login-text);
		font-family: var(--rs-font-ui, 'Inter', ui-sans-serif, system-ui, sans-serif);
	}

	.rs-login-brand {
		position: absolute;
		top: 1rem;
		left: 1rem;
		z-index: 1;
		display: inline-flex;
		border-radius: 999px;
	}

	.rs-login-brand-mark {
		display: flex;
		height: 1.5rem;
		width: 1.5rem;
		align-items: center;
		justify-content: center;
		border: 1px solid rgb(255 255 255 / 16%);
		border-radius: 999px;
		background: rgb(255 255 255 / 5%);
		color: #fff;
		font-size: 0.6875rem;
		font-weight: 600;
		letter-spacing: -0.02em;
		transition:
			background-color 140ms ease,
			border-color 140ms ease;
	}

	.rs-login-brand:hover .rs-login-brand-mark {
		border-color: rgb(255 255 255 / 28%);
		background: rgb(255 255 255 / 10%);
	}

	.rs-login-brand:focus-visible {
		outline: 2px solid var(--login-focus);
		outline-offset: 3px;
	}

	.rs-login-column {
		box-sizing: border-box;
		display: grid;
		width: min(25.25rem, calc(100vw - 3rem));
		min-height: 100dvh;
		margin-left: clamp(1.5rem, 7.8vw, 6.9rem);
		padding: 4.5rem 0 1rem;
		grid-template-rows: 1fr auto;
	}

	.rs-login-main {
		align-self: center;
		width: 100%;
		padding-bottom: 2rem;
	}

	.rs-login-title {
		margin: 0 0 1.75rem;
		color: #fff;
		font-size: clamp(1.875rem, 2.5vw, 2.125rem);
		font-weight: 600;
		letter-spacing: -0.025em;
		line-height: 1.1;
	}

	.rs-login-form {
		display: flex;
		flex-direction: column;
		gap: 0.625rem;
	}

	.rs-login-group {
		display: flex;
		flex-direction: column;
		gap: 0.3125rem;
	}

	.rs-login-field {
		position: relative;
	}

	.rs-login-field-icon {
		position: absolute;
		top: 50%;
		left: 1rem;
		display: flex;
		transform: translateY(-50%);
		color: rgb(255 255 255 / 62%);
		pointer-events: none;
	}

	.rs-login-field input {
		box-sizing: border-box;
		width: 100%;
		height: 3rem;
		border: 1px solid var(--login-border);
		border-radius: 0.875rem;
		outline: none;
		background: var(--login-field);
		padding: 0 1rem 0 2.875rem;
		color: var(--login-text);
		font-size: 0.9375rem;
		line-height: 1.4;
		transition:
			background-color 140ms ease,
			border-color 140ms ease,
			box-shadow 140ms ease;
	}

	.rs-login-field input::placeholder {
		color: rgb(236 240 247 / 46%);
	}

	.rs-login-field input:hover {
		background: var(--login-field-hover);
	}

	.rs-login-field input:focus {
		border-color: var(--login-border-strong);
		background: var(--login-field-hover);
		box-shadow: 0 0 0 3px rgb(255 255 255 / 8%);
	}

	.rs-login-field input:-webkit-autofill,
	.rs-login-field input:-webkit-autofill:hover,
	.rs-login-field input:-webkit-autofill:focus {
		-webkit-text-fill-color: var(--login-text);
		box-shadow: 0 0 0 1000px #141416 inset;
		transition: background-color 9999s ease-out;
	}

	.rs-login-submit {
		display: flex;
		width: 100%;
		height: 3rem;
		align-items: center;
		justify-content: center;
		gap: 0.5rem;
		margin-top: 0.125rem;
		border: 1px solid rgb(255 255 255 / 14%);
		border-radius: 0.875rem;
		background: var(--login-primary);
		color: #fff;
		font-size: 0.9375rem;
		font-weight: 500;
		cursor: pointer;
		transition:
			background-color 140ms ease,
			border-color 140ms ease,
			transform 100ms ease;
	}

	.rs-login-submit:hover:not(:disabled) {
		border-color: rgb(255 255 255 / 20%);
		background: var(--login-primary-hover);
	}

	.rs-login-submit:active:not(:disabled) {
		transform: scale(0.995);
	}

	.rs-login-submit:disabled {
		opacity: 0.65;
		cursor: default;
	}

	.rs-login-submit:focus-visible {
		outline: 2px solid var(--login-focus);
		outline-offset: 2px;
	}

	.rs-login-spinner {
		height: 1rem;
		width: 1rem;
		border: 2px solid rgb(255 255 255 / 25%);
		border-top-color: #fff;
		border-radius: 50%;
		animation: rs-login-spin 700ms linear infinite;
	}

	@keyframes rs-login-spin {
		to {
			transform: rotate(360deg);
		}
	}

	.rs-login-alert {
		border: 1px solid rgb(255 120 120 / 30%);
		border-radius: 0.75rem;
		background: rgb(255 90 90 / 10%);
		padding: 0.65rem 0.85rem;
		color: #ffb4b4;
		font-size: 0.8125rem;
		line-height: 1.45;
	}

	.rs-login-field-error {
		margin: 0;
		padding-left: 0.25rem;
		color: #ff9f9f;
		font-size: 0.75rem;
		line-height: 1.4;
	}

	.rs-login-note {
		margin: 1rem 0 0;
		color: var(--login-muted);
		font-size: 0.8125rem;
		line-height: 1.4;
		text-align: center;
	}

	.rs-login-note-emphasis {
		color: rgb(244 246 250 / 82%);
	}

	.rs-login-footer {
		display: flex;
		align-items: center;
		justify-self: center;
		gap: 0.55rem;
		color: var(--login-subtle);
		font-size: 0.75rem;
		line-height: 1.4;
		white-space: nowrap;
	}

	.rs-login-language {
		display: inline-flex;
		align-items: center;
		gap: 0.2rem;
	}

	@media (max-width: 480px) {
		.rs-login-column {
			width: auto;
			margin-inline: 1.5rem;
		}

		.rs-login-title {
			font-size: 1.875rem;
		}
	}
</style>
