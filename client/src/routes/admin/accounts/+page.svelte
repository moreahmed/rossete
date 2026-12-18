<script lang="ts">
	import { untrack } from 'svelte';
	import { SvelteURLSearchParams } from 'svelte/reactivity';
	import type { PageProps } from './$types';
	import Modal from '#lib/components/Modal.svelte';
	import {
		ApiError,
		activateAccount,
		createAccount,
		deactivateAccount,
		getAccount,
		listAccounts,
		reactivateAccount,
		updateAccount,
		type Account,
		type AccountStatus,
		type FieldError,
		type PlatformRole,
		type UpdateAccountInput
	} from '#lib/api/accounts.ts';

	let { data }: PageProps = $props();

	interface PageErrorState {
		title: string;
		message: string;
		retryAfterSeconds: number | null;
	}

	let accounts = $state<Account[]>(untrack(() => data.initialPage.items));
	let nextCursor = $state<string | null>(untrack(() => data.initialPage.nextCursor));
	let currentCursor = $state<string | null>(untrack(() => data.initialCursor));
	let cursorStack = $state<string[]>([]);
	let loading = $state(false);
	let pageError = $state<PageErrorState | null>(
		untrack(() =>
			data.initialError
				? {
						title: 'Unable to load accounts',
						message: data.initialError.message,
						retryAfterSeconds: null
					}
				: null
		)
	);

	let query = $state(untrack(() => data.initialFilters.query));
	let statusFilter = $state<AccountStatus | ''>(
		untrack(() => data.initialFilters.status as AccountStatus | '')
	);
	let roleFilter = $state<PlatformRole | ''>(
		untrack(() => data.initialFilters.platformRole as PlatformRole | '')
	);

	let actionMessage = $state<string | null>(null);
	let actionError = $state<string | null>(null);
	let busyId = $state<string | null>(null);

	let filtersActive = $derived(query.trim() !== '' || statusFilter !== '' || roleFilter !== '');

	// Create dialog state.
	let createOpen = $state(false);
	let createForm = $state<{
		email: string;
		displayName: string;
		initialPassword: string;
		avatarUrl: string;
		platformRole: PlatformRole;
		status: AccountStatus;
	}>({
		email: '',
		displayName: '',
		initialPassword: '',
		avatarUrl: '',
		platformRole: 'user',
		status: 'pending'
	});
	let createErrors = $state<Record<string, string>>({});
	let createGeneralError = $state<string | null>(null);
	let createSubmitting = $state(false);

	// Detail/edit panel state.
	let selectedAccount = $state<Account | null>(null);
	let selectedEtag = $state<string | null>(null);
	let editForm = $state<{
		displayName: string;
		avatarUrl: string;
		platformRole: PlatformRole;
	}>({
		displayName: '',
		avatarUrl: '',
		platformRole: 'user'
	});
	let editErrors = $state<Record<string, string>>({});
	let editGeneralError = $state<string | null>(null);
	let editConflict = $state(false);
	let editSuccess = $state<string | null>(null);
	let editSubmitting = $state(false);
	let detailLoading = $state(false);

	// Deactivation confirmation dialog state.
	let deactivateTarget = $state<Account | null>(null);
	let deactivateReason = $state('');
	let deactivateError = $state<string | null>(null);
	let deactivateSubmitting = $state(false);

	function fieldErrorsToMap(fieldErrors: FieldError[]): Record<string, string> {
		const mapped: Record<string, string> = {};
		for (const item of fieldErrors) {
			if (!mapped[item.field]) mapped[item.field] = item.message;
		}
		return mapped;
	}

	function unrenderedFieldErrors(fieldErrors: FieldError[], renderedFields: string[]): string[] {
		return fieldErrors
			.filter((item) => !renderedFields.includes(item.field))
			.map((item) => `${item.field}: ${item.message}`);
	}

	function errorText(error: unknown): string {
		if (error instanceof ApiError) {
			if (error.status === 0) {
				return error.message;
			}
			if (error.retryAfterSeconds !== null) {
				return `${error.message} Try again in ${error.retryAfterSeconds} seconds.`;
			}
			return error.message;
		}
		return 'An unexpected error occurred. Try again.';
	}

	function toPageError(error: unknown, fallbackTitle: string): PageErrorState {
		if (error instanceof ApiError) {
			let title = fallbackTitle;
			if (error.status === 0) title = 'Connection problem';
			else if (error.status === 401) title = 'Authentication required';
			else if (error.status === 403) title = 'Permission denied';
			else if (error.status === 503 || error.code === 'service_unavailable') {
				title = 'Account service temporarily unavailable';
			}
			return {
				title,
				message: errorText(error),
				retryAfterSeconds: error.retryAfterSeconds
			};
		}
		return {
			title: fallbackTitle,
			message: 'An unexpected error occurred. Try again.',
			retryAfterSeconds: null
		};
	}

	function syncUrl() {
		if (typeof window === 'undefined') return;
		const params = new SvelteURLSearchParams();
		if (query.trim()) params.set('query', query.trim());
		if (statusFilter) params.set('status', statusFilter);
		if (roleFilter) params.set('platformRole', roleFilter);
		if (currentCursor) params.set('cursor', currentCursor);
		const search = params.toString();
		window.history.replaceState({}, '', search ? `/admin/accounts?${search}` : '/admin/accounts');
	}

	async function fetchPage(cursor: string | null): Promise<boolean> {
		loading = true;
		pageError = null;
		actionError = null;
		try {
			const page = await listAccounts({
				query: query.trim() || undefined,
				status: statusFilter || undefined,
				platformRole: roleFilter || undefined,
				cursor: cursor ?? undefined,
				limit: 25
			});
			accounts = page.items;
			nextCursor = page.nextCursor;
			currentCursor = cursor;
			syncUrl();
			return true;
		} catch (error) {
			pageError = toPageError(error, 'Unable to load accounts');
			return false;
		} finally {
			loading = false;
		}
	}

	async function applyFilters() {
		cursorStack = [];
		await fetchPage(null);
	}

	async function clearFilters() {
		query = '';
		statusFilter = '';
		roleFilter = '';
		cursorStack = [];
		await fetchPage(null);
	}

	async function nextPage() {
		if (!nextCursor || loading) return;
		const previous = currentCursor;
		const target = nextCursor;
		const ok = await fetchPage(target);
		if (ok) cursorStack = [...cursorStack, previous ?? ''];
	}

	async function previousPage() {
		if (!cursorStack.length || loading) return;
		const target = cursorStack[cursorStack.length - 1];
		const ok = await fetchPage(target === '' ? null : target);
		if (ok) cursorStack = cursorStack.slice(0, -1);
	}

	function updateAccountInList(updated: Account) {
		const exists = accounts.some((item) => item.id === updated.id);
		accounts = exists
			? accounts.map((item) => (item.id === updated.id ? updated : item))
			: [updated, ...accounts];
	}

	function populateEditForm(account: Account) {
		editForm = {
			displayName: account.displayName,
			avatarUrl: account.avatarUrl ?? '',
			platformRole: account.platformRole
		};
	}

	function selectAccount(account: Account) {
		selectedAccount = account;
		selectedEtag = `"${account.version}"`;
		populateEditForm(account);
		editErrors = {};
		editGeneralError = null;
		editConflict = false;
		editSuccess = null;
	}

	function clearSelection() {
		selectedAccount = null;
		selectedEtag = null;
		editErrors = {};
		editGeneralError = null;
		editConflict = false;
		editSuccess = null;
	}

	function applyFreshAccount(fresh: Account) {
		updateAccountInList(fresh);
		if (selectedAccount?.id === fresh.id) {
			selectedAccount = fresh;
			selectedEtag = `"${fresh.version}"`;
			populateEditForm(fresh);
			editErrors = {};
			editGeneralError = null;
			editConflict = false;
			editSuccess = null;
		}
	}

	// Create flow.
	function openCreate() {
		createForm = {
			email: '',
			displayName: '',
			initialPassword: '',
			avatarUrl: '',
			platformRole: 'user',
			status: 'pending'
		};
		createErrors = {};
		createGeneralError = null;
		createOpen = true;
	}

	function closeCreate() {
		if (createSubmitting) return;
		createOpen = false;
	}

	async function submitCreate(event: SubmitEvent) {
		event.preventDefault();
		if (createSubmitting) return;

		const clientErrors: Record<string, string> = {};
		if (!createForm.email.trim()) clientErrors.email = 'Email is required.';
		if (!createForm.displayName.trim()) clientErrors.displayName = 'Display name is required.';
		const passwordLength = [...createForm.initialPassword].length;
		if (passwordLength < 12) {
			clientErrors.initialPassword = 'Initial password must be at least 12 characters.';
		} else if (passwordLength > 128) {
			clientErrors.initialPassword = 'Initial password must be at most 128 characters.';
		}
		createErrors = clientErrors;
		createGeneralError = null;
		if (Object.keys(clientErrors).length > 0) return;

		createSubmitting = true;
		try {
			const created = await createAccount({
				email: createForm.email,
				displayName: createForm.displayName,
				initialPassword: createForm.initialPassword,
				avatarUrl: createForm.avatarUrl.trim() || undefined,
				platformRole: createForm.platformRole,
				status: createForm.status
			});
			createOpen = false;
			createForm.initialPassword = '';
			createErrors = {};
			createGeneralError = null;
			actionMessage = `Account ${created.email} created.`;
			actionError = null;
			query = '';
			statusFilter = '';
			roleFilter = '';
			cursorStack = [];
			await fetchPage(null);
			selectAccount(created);
		} catch (error) {
			if (error instanceof ApiError) {
				const mapped = fieldErrorsToMap(error.fieldErrors);
				const unrendered = unrenderedFieldErrors(error.fieldErrors, [
					'email',
					'displayName',
					'initialPassword',
					'avatarUrl',
					'platformRole',
					'status'
				]);
				if (error.code === 'duplicate_email' && !mapped.email) {
					mapped.email = error.message;
				}
				createErrors = mapped;
				if (
					Object.keys(mapped).length === 0 ||
					unrendered.length > 0 ||
					error.status === 0 ||
					error.status === 401 ||
					error.status === 403 ||
					error.status === 503
				) {
					createGeneralError = [errorText(error), ...unrendered].join(' ');
				}
			} else {
				createGeneralError = 'An unexpected error occurred. Try again.';
			}
		} finally {
			createSubmitting = false;
		}
	}

	// Edit flow.
	async function reloadSelected() {
		if (!selectedAccount || detailLoading) return;
		const id = selectedAccount.id;
		detailLoading = true;
		editGeneralError = null;
		editConflict = false;
		try {
			const fresh = await getAccount(id);
			applyFreshAccount(fresh);
		} catch (error) {
			editGeneralError = errorText(error);
		} finally {
			detailLoading = false;
		}
	}

	async function saveEdit(event: SubmitEvent) {
		event.preventDefault();
		if (!selectedAccount || editSubmitting) return;

		const patch: UpdateAccountInput = {};
		const trimmedName = editForm.displayName.trim();
		if (trimmedName !== selectedAccount.displayName) {
			patch.displayName = trimmedName;
		}
		const trimmedAvatar = editForm.avatarUrl.trim();
		const currentAvatar = selectedAccount.avatarUrl ?? '';
		if (trimmedAvatar !== currentAvatar) {
			patch.avatarUrl = trimmedAvatar === '' ? null : trimmedAvatar;
		}
		if (editForm.platformRole !== selectedAccount.platformRole) {
			patch.platformRole = editForm.platformRole;
		}

		editErrors = {};
		editGeneralError = null;
		editConflict = false;
		editSuccess = null;

		if (Object.keys(patch).length === 0) {
			editGeneralError = 'Change at least one field before saving.';
			return;
		}

		editSubmitting = true;
		try {
			const updated = await updateAccount(selectedAccount.id, patch, selectedEtag);
			updateAccountInList(updated);
			selectedAccount = updated;
			selectedEtag = `"${updated.version}"`;
			populateEditForm(updated);
			editSuccess = 'Account updated.';
		} catch (error) {
			if (error instanceof ApiError) {
				const mapped = fieldErrorsToMap(error.fieldErrors);
				const unrendered = unrenderedFieldErrors(error.fieldErrors, [
					'displayName',
					'avatarUrl',
					'platformRole'
				]);
				editErrors = mapped;
				if (error.code === 'stale_version' || error.status === 409) {
					editConflict = true;
				}
				if (
					Object.keys(mapped).length === 0 ||
					unrendered.length > 0 ||
					error.status >= 500 ||
					error.status === 0 ||
					error.status === 401 ||
					error.status === 403 ||
					editConflict
				) {
					editGeneralError = [errorText(error), ...unrendered].join(' ');
				}
			} else {
				editGeneralError = 'An unexpected error occurred. Try again.';
			}
		} finally {
			editSubmitting = false;
		}
	}

	// Deactivation flow.
	function openDeactivate(account: Account) {
		deactivateTarget = account;
		deactivateReason = '';
		deactivateError = null;
	}

	function closeDeactivate() {
		if (deactivateSubmitting) return;
		deactivateTarget = null;
		deactivateError = null;
	}

	async function confirmDeactivate(event: SubmitEvent) {
		event.preventDefault();
		const target = deactivateTarget;
		if (!target || deactivateSubmitting) return;

		deactivateSubmitting = true;
		deactivateError = null;
		try {
			await deactivateAccount(target.id, deactivateReason);
			deactivateTarget = null;
			actionMessage = `Account ${target.email} deactivated.`;
			actionError = null;
			try {
				const fresh = await getAccount(target.id);
				applyFreshAccount(fresh);
			} catch (refreshError) {
				if (refreshError instanceof ApiError && refreshError.status === 404) {
					await fetchPage(currentCursor);
				} else {
					pageError = toPageError(refreshError, 'Unable to refresh account details');
				}
			}
		} catch (error) {
			if (error instanceof ApiError) {
				deactivateError = errorText(error);
				if (error.status === 404) {
					deactivateTarget = null;
					actionError = 'The account no longer exists. The list has been refreshed.';
					await fetchPage(currentCursor);
				}
			} else {
				deactivateError = 'An unexpected error occurred. Try again.';
			}
		} finally {
			deactivateSubmitting = false;
		}
	}

	async function reactivate(account: Account) {
		if (busyId) return;
		busyId = account.id;
		actionError = null;
		actionMessage = null;
		try {
			const updated = await reactivateAccount(account.id);
			applyFreshAccount(updated);
			actionMessage = `Account ${updated.email} reactivated.`;
		} catch (error) {
			actionError = errorText(error);
		} finally {
			busyId = null;
		}
	}

	async function activate(account: Account) {
		if (busyId) return;
		busyId = account.id;
		actionError = null;
		actionMessage = null;
		try {
			const updated = await activateAccount(account.id);
			applyFreshAccount(updated);
			actionMessage = `Account ${updated.email} activated.`;
		} catch (error) {
			actionError = errorText(error);
		} finally {
			busyId = null;
		}
	}

	function statusLabel(status: AccountStatus): string {
		if (status === 'active') return 'Active';
		if (status === 'pending') return 'Pending';
		return 'Deactivated';
	}

	function statusClasses(status: AccountStatus): string {
		if (status === 'active') return 'border-success/40 bg-success/15 text-success';
		if (status === 'pending') return 'border-warning/40 bg-warning/15 text-warning';
		return 'border-danger/40 bg-danger/15 text-danger';
	}

	function roleLabel(role: PlatformRole): string {
		return role === 'platform_admin' ? 'Platform admin' : 'User';
	}

	function formatTimestamp(value: string | null): string {
		if (!value) return '—';
		const parsed = new Date(value);
		if (Number.isNaN(parsed.getTime())) return value;
		return `${parsed.toISOString().replace('T', ' ').slice(0, 19)} UTC`;
	}
</script>

<svelte:head>
	<title>User accounts · Rossete</title>
</svelte:head>

<div class="space-y-6">
	<header class="flex flex-wrap items-start justify-between gap-4">
		<div class="max-w-2xl">
			<p class="text-xs font-semibold tracking-[0.18em] text-primary uppercase">Administration</p>
			<h1 class="mt-2 text-3xl font-semibold tracking-tight text-foreground">User accounts</h1>
			<p class="mt-2 text-sm leading-6 text-muted-foreground">
				Create, review, update, deactivate, and reactivate user accounts. Deactivation is a soft
				removal; authorship and World membership history are preserved.
			</p>
		</div>
		<div class="flex flex-wrap items-center gap-2">
			<button
				type="button"
				class="inline-flex min-h-9 items-center justify-center rounded-md border border-border bg-surface-2 px-3.5 py-2 text-sm font-medium text-foreground hover:bg-surface-hover disabled:cursor-not-allowed disabled:opacity-60"
				disabled={loading}
				onclick={() => void fetchPage(currentCursor)}
			>
				Refresh
			</button>
			<button
				type="button"
				class="inline-flex min-h-9 items-center justify-center rounded-md bg-primary px-3.5 py-2 text-sm font-medium text-primary-foreground hover:bg-primary-hover"
				onclick={openCreate}
			>
				Create account
			</button>
		</div>
	</header>

	{#if actionMessage}
		<div
			role="status"
			class="rounded-lg border border-success/40 bg-success/10 px-4 py-3 text-sm text-success"
		>
			{actionMessage}
		</div>
	{/if}
	{#if actionError}
		<div
			role="alert"
			class="flex flex-wrap items-center justify-between gap-3 rounded-lg border border-danger/50 bg-danger/10 px-4 py-3 text-sm text-danger"
		>
			<span>{actionError}</span>
			<button
				type="button"
				class="rounded-md border border-danger/50 px-2.5 py-1 text-xs font-medium hover:bg-danger/10"
				onclick={() => {
					actionError = null;
				}}
			>
				Dismiss
			</button>
		</div>
	{/if}

	<form
		class="rs-panel flex flex-wrap items-end gap-3 p-4"
		aria-label="Account filters"
		onsubmit={async (event) => {
			event.preventDefault();
			await applyFilters();
		}}
	>
		<div class="min-w-[14rem] flex-1">
			<label for="account-search" class="block text-xs font-medium text-muted-foreground">
				Search accounts
			</label>
			<input
				id="account-search"
				type="search"
				class="rs-control mt-1 w-full px-3 py-2 text-sm"
				placeholder="Search by name or email"
				maxlength="200"
				bind:value={query}
			/>
		</div>
		<div>
			<label for="status-filter" class="block text-xs font-medium text-muted-foreground">
				Status
			</label>
			<select
				id="status-filter"
				class="rs-control mt-1 px-3 py-2 text-sm"
				bind:value={statusFilter}
				onchange={() => void applyFilters()}
			>
				<option value="">All statuses</option>
				<option value="pending">Pending</option>
				<option value="active">Active</option>
				<option value="deactivated">Deactivated</option>
			</select>
		</div>
		<div>
			<label for="role-filter" class="block text-xs font-medium text-muted-foreground">
				Platform role
			</label>
			<select
				id="role-filter"
				class="rs-control mt-1 px-3 py-2 text-sm"
				bind:value={roleFilter}
				onchange={() => void applyFilters()}
			>
				<option value="">All roles</option>
				<option value="platform_admin">Platform admin</option>
				<option value="user">User</option>
			</select>
		</div>
		<div class="flex items-center gap-2">
			<button
				type="submit"
				class="inline-flex min-h-9 items-center justify-center rounded-md bg-secondary px-3.5 py-2 text-sm font-medium text-secondary-foreground hover:bg-surface-hover disabled:opacity-60"
				disabled={loading}
			>
				Search
			</button>
			{#if filtersActive}
				<button
					type="button"
					class="inline-flex min-h-9 items-center justify-center rounded-md px-3 py-2 text-sm font-medium text-muted-foreground hover:text-foreground"
					disabled={loading}
					onclick={() => void clearFilters()}
				>
					Clear
				</button>
			{/if}
		</div>
	</form>

	{#if pageError}
		<div
			role="alert"
			class="rs-panel flex flex-wrap items-center justify-between gap-4 border-danger/50 p-4"
		>
			<div>
				<h2 class="text-sm font-semibold text-danger">{pageError.title}</h2>
				<p class="mt-1 text-sm text-muted-foreground">{pageError.message}</p>
			</div>
			<button
				type="button"
				class="inline-flex min-h-9 items-center justify-center rounded-md border border-border bg-surface-2 px-3.5 py-2 text-sm font-medium text-foreground hover:bg-surface-hover disabled:opacity-60"
				disabled={loading}
				onclick={() => void fetchPage(currentCursor)}
			>
				Retry
			</button>
		</div>
	{/if}

	<div class="grid gap-6 xl:grid-cols-[minmax(0,1fr)_24rem]">
		<section class="rs-panel min-w-0 overflow-hidden" aria-label="Account list">
			<div
				class="flex flex-wrap items-center justify-between gap-3 border-b border-border px-4 py-3"
			>
				<p class="text-sm text-muted-foreground">
					{#if loading}
						Loading accounts…
					{:else}
						{accounts.length}
						{accounts.length === 1 ? 'account' : 'accounts'} on this page
					{/if}
				</p>
				<div class="flex items-center gap-2 text-sm">
					<span class="text-xs text-muted-foreground">Page {cursorStack.length + 1}</span>
					<button
						type="button"
						class="rs-control px-3 py-1.5 text-sm hover:bg-surface-hover disabled:cursor-not-allowed disabled:opacity-50"
						disabled={cursorStack.length === 0 || loading}
						onclick={() => void previousPage()}
					>
						Previous
					</button>
					<button
						type="button"
						class="rs-control px-3 py-1.5 text-sm hover:bg-surface-hover disabled:cursor-not-allowed disabled:opacity-50"
						disabled={!nextCursor || loading}
						onclick={() => void nextPage()}
					>
						Next
					</button>
				</div>
			</div>

			{#if loading && accounts.length === 0}
				<div class="space-y-3 p-6" aria-busy="true" aria-live="polite">
					<div class="h-4 w-1/3 animate-pulse rounded bg-surface-3"></div>
					<div class="h-10 w-full animate-pulse rounded bg-surface-2"></div>
					<div class="h-10 w-full animate-pulse rounded bg-surface-2"></div>
					<div class="h-10 w-full animate-pulse rounded bg-surface-2"></div>
					<span class="sr-only">Loading accounts…</span>
				</div>
			{:else if !loading && !pageError && accounts.length === 0}
				<div class="flex flex-col items-start gap-3 p-8">
					<h2 class="text-base font-semibold text-foreground">No user accounts found</h2>
					<p class="max-w-md text-sm text-muted-foreground">
						{#if filtersActive}
							No accounts match the current search and filters. Adjust them or clear the filters.
						{:else}
							Create the first user account to get started.
						{/if}
					</p>
					<div class="flex flex-wrap gap-2">
						{#if filtersActive}
							<button
								type="button"
								class="inline-flex min-h-9 items-center rounded-md border border-border bg-surface-2 px-3.5 py-2 text-sm font-medium text-foreground hover:bg-surface-hover"
								onclick={() => void clearFilters()}
							>
								Clear filters
							</button>
						{/if}
						<button
							type="button"
							class="inline-flex min-h-9 items-center rounded-md bg-primary px-3.5 py-2 text-sm font-medium text-primary-foreground hover:bg-primary-hover"
							onclick={openCreate}
						>
							Create account
						</button>
					</div>
				</div>
			{:else if accounts.length > 0}
				<div class="overflow-x-auto" aria-busy={loading}>
					<table class="w-full min-w-[40rem] text-left text-sm">
						<thead
							class="border-b border-border text-xs tracking-wide text-muted-foreground uppercase"
						>
							<tr>
								<th scope="col" class="px-4 py-3 font-medium">Account</th>
								<th scope="col" class="px-4 py-3 font-medium">Status</th>
								<th scope="col" class="px-4 py-3 font-medium">Platform role</th>
								<th scope="col" class="px-4 py-3 font-medium">Updated</th>
								<th scope="col" class="px-4 py-3 text-right font-medium">Actions</th>
							</tr>
						</thead>
						<tbody>
							{#each accounts as account (account.id)}
								<tr
									class={[
										'border-b border-border/70 last:border-b-0 hover:bg-surface-hover/50',
										{ 'bg-surface-hover': selectedAccount?.id === account.id }
									]}
								>
									<td class="px-4 py-3">
										<p class="font-medium text-foreground">{account.displayName}</p>
										<p class="text-xs text-muted-foreground">{account.email}</p>
									</td>
									<td class="px-4 py-3">
										<span
											class="inline-flex rounded-full border px-2.5 py-0.5 text-xs font-medium {statusClasses(
												account.status
											)}"
										>
											{statusLabel(account.status)}
										</span>
									</td>
									<td class="px-4 py-3 text-muted-foreground">{roleLabel(account.platformRole)}</td>
									<td class="px-4 py-3 text-xs text-muted-foreground">
										{formatTimestamp(account.updatedAt)}
									</td>
									<td class="px-4 py-3">
										<div class="flex flex-wrap justify-end gap-2">
											<button
												type="button"
												class="rounded-md border border-border px-2.5 py-1 text-xs font-medium text-foreground hover:bg-surface-hover"
												aria-label={`View account ${account.displayName}`}
												onclick={() => selectAccount(account)}
											>
												View
											</button>
											{#if account.status === 'pending'}
												<button
													type="button"
													class="rounded-md border border-success/40 px-2.5 py-1 text-xs font-medium text-success hover:bg-success/10 disabled:opacity-60"
													aria-label={`Activate account ${account.displayName}`}
													disabled={busyId === account.id}
													onclick={() => void activate(account)}
												>
													{busyId === account.id ? 'Activating…' : 'Activate'}
												</button>
											{:else if account.status === 'deactivated'}
												<button
													type="button"
													class="rounded-md border border-success/40 px-2.5 py-1 text-xs font-medium text-success hover:bg-success/10 disabled:opacity-60"
													aria-label={`Reactivate account ${account.displayName}`}
													disabled={busyId === account.id}
													onclick={() => void reactivate(account)}
												>
													{busyId === account.id ? 'Reactivating…' : 'Reactivate'}
												</button>
											{:else}
												<button
													type="button"
													class="rounded-md border border-danger/50 px-2.5 py-1 text-xs font-medium text-danger hover:bg-danger/10"
													aria-label={`Deactivate account ${account.displayName}`}
													onclick={() => openDeactivate(account)}
												>
													Deactivate
												</button>
											{/if}
										</div>
									</td>
								</tr>
							{/each}
						</tbody>
					</table>
				</div>
			{/if}
		</section>

		<aside
			class="rs-panel h-fit p-5 xl:sticky xl:top-[calc(var(--rs-topbar-height)+1.5rem)]"
			aria-label="Account details"
		>
			{#if !selectedAccount}
				<div class="py-8 text-center">
					<h2 class="text-base font-semibold text-foreground">Account details</h2>
					<p class="mt-2 text-sm leading-6 text-muted-foreground">
						Select an account to inspect its profile, status, and platform role.
					</p>
				</div>
			{:else}
				<div class="flex items-start justify-between gap-3">
					<div class="min-w-0">
						<h2 class="truncate text-lg font-semibold text-foreground">
							{selectedAccount.displayName}
						</h2>
						<p class="truncate text-xs text-muted-foreground">{selectedAccount.email}</p>
					</div>
					<button
						type="button"
						class="rs-control px-2.5 py-1 text-xs text-muted-foreground hover:text-foreground"
						aria-label="Close account details"
						onclick={clearSelection}
					>
						Close
					</button>
				</div>

				<div class="mt-4 flex flex-wrap items-center gap-2">
					<span
						class="inline-flex rounded-full border px-2.5 py-0.5 text-xs font-medium {statusClasses(
							selectedAccount.status
						)}"
					>
						{statusLabel(selectedAccount.status)}
					</span>
					<span class="text-xs text-muted-foreground">Version {selectedAccount.version}</span>
				</div>

				<dl class="mt-4 grid grid-cols-2 gap-x-4 gap-y-3 text-xs">
					<div class="col-span-2">
						<dt class="text-muted-foreground">Account ID</dt>
						<dd class="mt-0.5 font-mono break-all text-foreground">{selectedAccount.id}</dd>
					</div>
					<div>
						<dt class="text-muted-foreground">Created</dt>
						<dd class="mt-0.5 text-foreground">{formatTimestamp(selectedAccount.createdAt)}</dd>
					</div>
					<div>
						<dt class="text-muted-foreground">Updated</dt>
						<dd class="mt-0.5 text-foreground">{formatTimestamp(selectedAccount.updatedAt)}</dd>
					</div>
					{#if selectedAccount.deactivatedAt}
						<div class="col-span-2">
							<dt class="text-muted-foreground">Deactivated</dt>
							<dd class="mt-0.5 text-foreground">
								{formatTimestamp(selectedAccount.deactivatedAt)}
							</dd>
						</div>
					{/if}
				</dl>

				<form class="mt-5 space-y-4 border-t border-border pt-5" novalidate onsubmit={saveEdit}>
					<h3 class="text-sm font-semibold text-foreground">Edit account</h3>

					{#if editSuccess}
						<div
							role="status"
							class="rounded-md border border-success/40 bg-success/10 px-3 py-2 text-xs text-success"
						>
							{editSuccess}
						</div>
					{/if}
					{#if editGeneralError}
						<div
							role="alert"
							class="rounded-md border border-danger/50 bg-danger/10 px-3 py-2 text-xs text-danger"
						>
							<p>{editGeneralError}</p>
							{#if editConflict}
								<button
									type="button"
									class="mt-2 rounded-md border border-danger/50 px-2.5 py-1 font-medium hover:bg-danger/10 disabled:opacity-60"
									disabled={detailLoading}
									onclick={() => void reloadSelected()}
								>
									{detailLoading ? 'Reloading…' : 'Reload latest account'}
								</button>
							{/if}
						</div>
					{/if}

					<div>
						<label for="edit-display-name" class="block text-xs font-medium text-muted-foreground">
							Display name
						</label>
						<input
							id="edit-display-name"
							type="text"
							class="rs-control mt-1 w-full px-3 py-2 text-sm"
							maxlength="100"
							autocomplete="off"
							disabled={editSubmitting}
							bind:value={editForm.displayName}
							aria-invalid={Boolean(editErrors.displayName)}
							aria-describedby={editErrors.displayName ? 'edit-display-name-error' : undefined}
						/>
						{#if editErrors.displayName}
							<p id="edit-display-name-error" class="mt-1 text-xs text-danger">
								{editErrors.displayName}
							</p>
						{/if}
					</div>

					<div>
						<label for="edit-avatar-url" class="block text-xs font-medium text-muted-foreground">
							Avatar URL <span class="font-normal">(optional)</span>
						</label>
						<input
							id="edit-avatar-url"
							type="url"
							class="rs-control mt-1 w-full px-3 py-2 text-sm"
							placeholder="https://…"
							autocomplete="off"
							disabled={editSubmitting}
							bind:value={editForm.avatarUrl}
							aria-invalid={Boolean(editErrors.avatarUrl)}
							aria-describedby={editErrors.avatarUrl ? 'edit-avatar-url-error' : undefined}
						/>
						{#if editErrors.avatarUrl}
							<p id="edit-avatar-url-error" class="mt-1 text-xs text-danger">
								{editErrors.avatarUrl}
							</p>
						{/if}
					</div>

					<div>
						<label for="edit-platform-role" class="block text-xs font-medium text-muted-foreground">
							Platform role
						</label>
						<select
							id="edit-platform-role"
							class="rs-control mt-1 w-full px-3 py-2 text-sm"
							disabled={editSubmitting}
							bind:value={editForm.platformRole}
							aria-invalid={Boolean(editErrors.platformRole)}
						>
							<option value="user">User</option>
							<option value="platform_admin">Platform admin</option>
						</select>
						{#if editErrors.platformRole}
							<p class="mt-1 text-xs text-danger">{editErrors.platformRole}</p>
						{/if}
					</div>

					<div class="flex flex-wrap items-center gap-2 pt-1">
						<button
							type="submit"
							class="inline-flex min-h-9 items-center justify-center rounded-md bg-primary px-3.5 py-2 text-sm font-medium text-primary-foreground hover:bg-primary-hover disabled:cursor-not-allowed disabled:opacity-60"
							disabled={editSubmitting}
						>
							{editSubmitting ? 'Saving…' : 'Save changes'}
						</button>
						{#if selectedAccount.status === 'pending'}
							<button
								type="button"
								class="inline-flex min-h-9 items-center justify-center rounded-md border border-success/40 px-3.5 py-2 text-sm font-medium text-success hover:bg-success/10 disabled:opacity-60"
								disabled={busyId === selectedAccount.id}
								onclick={() => selectedAccount && void activate(selectedAccount)}
							>
								{busyId === selectedAccount.id ? 'Activating…' : 'Activate'}
							</button>
						{:else if selectedAccount.status === 'deactivated'}
							<button
								type="button"
								class="inline-flex min-h-9 items-center justify-center rounded-md border border-success/40 px-3.5 py-2 text-sm font-medium text-success hover:bg-success/10 disabled:opacity-60"
								disabled={busyId === selectedAccount.id}
								onclick={() => selectedAccount && void reactivate(selectedAccount)}
							>
								{busyId === selectedAccount.id ? 'Reactivating…' : 'Reactivate'}
							</button>
						{:else}
							<button
								type="button"
								class="inline-flex min-h-9 items-center justify-center rounded-md border border-danger/50 px-3.5 py-2 text-sm font-medium text-danger hover:bg-danger/10"
								onclick={() => selectedAccount && openDeactivate(selectedAccount)}
							>
								Deactivate
							</button>
						{/if}
					</div>

					{#if selectedAccount.status === 'deactivated'}
						<p class="text-xs leading-5 text-muted-foreground">
							Reactivation restores active status only. World memberships and roles are not silently
							restored.
						</p>
					{/if}
				</form>
			{/if}
		</aside>
	</div>
</div>

<Modal
	id="create-account-dialog"
	open={createOpen}
	title="Create user account"
	description="New accounts default to pending unless you explicitly activate them."
	onclose={closeCreate}
>
	<form class="space-y-4" novalidate onsubmit={submitCreate}>
		{#if createGeneralError}
			<div
				role="alert"
				class="rounded-md border border-danger/50 bg-danger/10 px-3 py-2 text-sm text-danger"
			>
				{createGeneralError}
			</div>
		{/if}

		<div>
			<label for="create-email" class="block text-xs font-medium text-muted-foreground">
				Email
			</label>
			<input
				id="create-email"
				type="email"
				class="rs-control mt-1 w-full px-3 py-2 text-sm"
				autocomplete="off"
				maxlength="320"
				required
				disabled={createSubmitting}
				bind:value={createForm.email}
				aria-invalid={Boolean(createErrors.email)}
				aria-describedby={createErrors.email ? 'create-email-error' : undefined}
			/>
			{#if createErrors.email}
				<p id="create-email-error" class="mt-1 text-xs text-danger">{createErrors.email}</p>
			{/if}
		</div>

		<div>
			<label for="create-display-name" class="block text-xs font-medium text-muted-foreground">
				Display name
			</label>
			<input
				id="create-display-name"
				type="text"
				class="rs-control mt-1 w-full px-3 py-2 text-sm"
				autocomplete="off"
				maxlength="100"
				required
				disabled={createSubmitting}
				bind:value={createForm.displayName}
				aria-invalid={Boolean(createErrors.displayName)}
				aria-describedby={createErrors.displayName ? 'create-display-name-error' : undefined}
			/>
			{#if createErrors.displayName}
				<p id="create-display-name-error" class="mt-1 text-xs text-danger">
					{createErrors.displayName}
				</p>
			{/if}
		</div>

		<div>
			<label for="create-initial-password" class="block text-xs font-medium text-muted-foreground">
				Initial password
			</label>
			<input
				id="create-initial-password"
				type="password"
				class="rs-control mt-1 w-full px-3 py-2 text-sm"
				autocomplete="new-password"
				minlength="12"
				maxlength="128"
				required
				disabled={createSubmitting}
				bind:value={createForm.initialPassword}
				aria-invalid={Boolean(createErrors.initialPassword)}
				aria-describedby={createErrors.initialPassword
					? 'create-initial-password-error'
					: 'create-initial-password-hint'}
			/>
			{#if createErrors.initialPassword}
				<p id="create-initial-password-error" class="mt-1 text-xs text-danger">
					{createErrors.initialPassword}
				</p>
			{:else}
				<p id="create-initial-password-hint" class="mt-1 text-xs text-muted-foreground">
					Use 12–128 characters.
				</p>
			{/if}
		</div>

		<div>
			<label for="create-avatar-url" class="block text-xs font-medium text-muted-foreground">
				Avatar URL <span class="font-normal">(optional)</span>
			</label>
			<input
				id="create-avatar-url"
				type="url"
				class="rs-control mt-1 w-full px-3 py-2 text-sm"
				placeholder="https://…"
				autocomplete="off"
				disabled={createSubmitting}
				bind:value={createForm.avatarUrl}
				aria-invalid={Boolean(createErrors.avatarUrl)}
				aria-describedby={createErrors.avatarUrl ? 'create-avatar-url-error' : undefined}
			/>
			{#if createErrors.avatarUrl}
				<p id="create-avatar-url-error" class="mt-1 text-xs text-danger">
					{createErrors.avatarUrl}
				</p>
			{/if}
		</div>

		<div class="grid gap-4 sm:grid-cols-2">
			<div>
				<label for="create-platform-role" class="block text-xs font-medium text-muted-foreground">
					Platform role
				</label>
				<select
					id="create-platform-role"
					class="rs-control mt-1 w-full px-3 py-2 text-sm"
					disabled={createSubmitting}
					bind:value={createForm.platformRole}
				>
					<option value="user">User</option>
					<option value="platform_admin">Platform admin</option>
				</select>
				{#if createErrors.platformRole}
					<p class="mt-1 text-xs text-danger">{createErrors.platformRole}</p>
				{/if}
			</div>
			<div>
				<label for="create-status" class="block text-xs font-medium text-muted-foreground">
					Initial status
				</label>
				<select
					id="create-status"
					class="rs-control mt-1 w-full px-3 py-2 text-sm"
					disabled={createSubmitting}
					bind:value={createForm.status}
				>
					<option value="pending">Pending</option>
					<option value="active">Active</option>
				</select>
				{#if createErrors.status}
					<p class="mt-1 text-xs text-danger">{createErrors.status}</p>
				{/if}
			</div>
		</div>

		<div class="flex flex-wrap justify-end gap-2 pt-2">
			<button
				type="button"
				class="inline-flex min-h-9 items-center justify-center rounded-md border border-border bg-surface-2 px-3.5 py-2 text-sm font-medium text-foreground hover:bg-surface-hover disabled:opacity-60"
				disabled={createSubmitting}
				onclick={closeCreate}
			>
				Cancel
			</button>
			<button
				type="submit"
				class="inline-flex min-h-9 items-center justify-center rounded-md bg-primary px-3.5 py-2 text-sm font-medium text-primary-foreground hover:bg-primary-hover disabled:cursor-not-allowed disabled:opacity-60"
				disabled={createSubmitting}
			>
				{createSubmitting ? 'Creating…' : 'Create account'}
			</button>
		</div>
	</form>
</Modal>

<Modal
	id="deactivate-account-dialog"
	open={deactivateTarget !== null}
	title="Deactivate account"
	description="Deactivation is a soft removal. The account can no longer sign in or mutate World content. Historical authorship and World membership records are preserved."
	onclose={closeDeactivate}
>
	{#if deactivateTarget}
		<form class="space-y-4" novalidate onsubmit={confirmDeactivate}>
			<div class="rounded-md border border-border bg-surface-2 px-3 py-2 text-sm">
				<p class="font-medium text-foreground">{deactivateTarget.displayName}</p>
				<p class="text-xs text-muted-foreground">{deactivateTarget.email}</p>
			</div>

			{#if deactivateError}
				<div
					role="alert"
					class="rounded-md border border-danger/50 bg-danger/10 px-3 py-2 text-sm text-danger"
				>
					{deactivateError}
				</div>
			{/if}

			<div>
				<label for="deactivate-reason" class="block text-xs font-medium text-muted-foreground">
					Reason <span class="font-normal">(optional)</span>
				</label>
				<textarea
					id="deactivate-reason"
					class="rs-control mt-1 min-h-20 w-full px-3 py-2 text-sm"
					maxlength="500"
					disabled={deactivateSubmitting}
					bind:value={deactivateReason}></textarea>
			</div>

			<div class="flex flex-wrap justify-end gap-2 pt-2">
				<button
					type="button"
					class="inline-flex min-h-9 items-center justify-center rounded-md border border-border bg-surface-2 px-3.5 py-2 text-sm font-medium text-foreground hover:bg-surface-hover disabled:opacity-60"
					disabled={deactivateSubmitting}
					onclick={closeDeactivate}
				>
					Cancel
				</button>
				<button
					type="submit"
					class="inline-flex min-h-9 items-center justify-center rounded-md border border-danger/60 bg-danger/15 px-3.5 py-2 text-sm font-medium text-danger hover:bg-danger/25 disabled:cursor-not-allowed disabled:opacity-60"
					disabled={deactivateSubmitting}
				>
					{deactivateSubmitting ? 'Deactivating…' : 'Deactivate account'}
				</button>
			</div>
		</form>
	{/if}
</Modal>
