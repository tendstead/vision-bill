<script lang="ts">
	import { vatLabel } from './vat';
	import type { Snippet } from 'svelte';
	import { SvelteSet } from 'svelte/reactivity';
	import { createQuery } from '@tanstack/svelte-query';
	import { locale, t, translate } from '#lib/i18n/index.ts';
	import { reviewReceiptAmounts } from '#lib/receipt-financial-review.ts';
	import { combineLines, identicalLines, sum } from '#lib/combine-lines.ts';
	import { lineTotal, depositPerUnit, stepQuantity } from '#lib/line-amounts.ts';
	import { getPreference } from '#lib/preferences.ts';
	import { api } from '#lib/api/client.ts';
	import { queryClient } from '#lib/query/client.ts';
	import { queryKeys } from '#lib/query/keys.ts';
	import { formatMoney, isPlainDecimal, isSignedDecimal } from '#lib/ui/money.ts';
	import { snackbar } from '#lib/ui/snackbar.svelte.ts';
	import Icon from '#lib/ui/Icon.svelte';
	import TagEditor from '#lib/ui/TagEditor.svelte';
	import CollectionPicker from '#lib/ui/CollectionPicker.svelte';
	import type {
		Category,
		LineItemRow,
		PaymentMethod,
		ReceiptRow,
		ReceiptWrite,
		TaxLineRow
	} from '#lib/types.ts';

	const CATEGORIES: Category[] = [
		'grocery',
		'electronics',
		'clothing',
		'restaurant',
		'fuel',
		'pharmacy',
		'entertainment',
		'other'
	];

	const PAYMENT_METHODS: PaymentMethod[] = [
		'cash',
		'credit_card',
		'debit_card',
		'mobile_payment',
		'check',
		'other',
		'unknown'
	];

	const DATE_RE = /^\d{4}-\d{2}-\d{2}$/;

	/** All form values are strings (amounts travel as decimal strings). */
	interface EditorLine {
		id?: string;
		description: string;
		original_description: string;
		quantity: string;
		unit_price: string;
		/** Includes the deposit, unlike the stored field of the same name. */
		total_price: string;
		/** The deposit of the whole row, derived from `deposit_unit` after an edit. */
		deposit: string;
		deposit_unit: string;
		spending_category: string;
		category_source: LineItemRow['category_source'];
		manualChoice: boolean;
		remember_category: boolean;
		suggestion: string | null;
		lookupVersion: number;
		tags: string[];
	}

	interface EditorTax {
		kind: NonNullable<TaxLineRow['tax_kind']>;
		id?: string;
		originalName?: string;
		pendingVAT?: boolean;
		name: string;
		rate: string;
		amount: string;
	}

	interface EditorForm {
		confidence: string;
		merchant_name: string;
		merchant_address: string;
		receipt_number: string;
		date: string;
		time: string;
		currency: string;
		category: string;
		payment_method: string;
		subtotal: string;
		discount_total: string;
		tax_total: string;
		tip: string;
		total: string;
		lines: EditorLine[];
		taxLines: EditorTax[];
		collection_ids: string[];
	}

	/** The amount fields of a row that cost `price` plus `deposit`. */
	function withDeposit(price: string, deposit: string, quantity: string) {
		if (!Number(deposit)) return { total_price: price, deposit: '0', deposit_unit: '' };
		return {
			total_price: sum([price, deposit]),
			deposit,
			deposit_unit: depositPerUnit(deposit, quantity) ?? ''
		};
	}

	function buildForm(
		receipt: ReceiptRow,
		lineItems: LineItemRow[],
		taxes: TaxLineRow[],
		collectionIds: string[]
	): EditorForm {
		return {
			confidence: String(receipt.confidence),
			merchant_name: receipt.merchant_name,
			merchant_address: receipt.merchant_address ?? '',
			receipt_number: receipt.receipt_number ?? '',
			date: receipt.date,
			time: receipt.time ?? '',
			currency: receipt.currency || 'USD',
			category: receipt.category,
			payment_method: receipt.payment_method,
			subtotal: String(receipt.subtotal),
			discount_total: String(receipt.discount_total),
			tax_total: String(receipt.tax_total),
			tip: receipt.tip === null ? '' : String(receipt.tip),
			total: String(receipt.total),
			lines: lineItems.map((line) => ({
				id: line.id,
				description: line.description,
				original_description: line.original_description ?? line.description,
				quantity: String(line.quantity),
				unit_price: String(line.unit_price),
				...withDeposit(
					String(line.total_price),
					String(line.deposit ?? '0'),
					String(line.quantity)
				),
				spending_category: line.spending_category ?? 'unknown',
				category_source: line.category_source ?? 'unknown',
				manualChoice: line.category_source === 'user',
				remember_category: false,
				suggestion: null,
				lookupVersion: 0,
				tags: [...(line.tags ?? [])]
			})),
			taxLines: taxes.map((tax) => ({
				id: tax.id,
				kind: tax.tax_kind ?? (tax.vat_review ? 'pending' : 'other'),
				originalName: tax.original_name,
				pendingVAT: Boolean(tax.vat_review),
				name: tax.name,
				rate: tax.rate === null ? '' : String(tax.rate),
				amount: String(tax.amount)
			})),
			collection_ids: [...collectionIds]
		};
	}

	let {
		receipt,
		lineItems,
		taxes,
		knownRates = [],
		revision = 0,
		savedRevision = 0,
		collectionIds = [],
		busy = false,
		taxReview,
		taxRateManager,
		onSave,
		onSaveAndVerify,
		onDirtyChange
	}: {
		receipt: ReceiptRow;
		lineItems: LineItemRow[];
		taxes: TaxLineRow[];
		knownRates?: { rate: string; label: string }[];
		/** Bumped after a successful detail refetch to clear pending memory choices. */
		revision?: number;
		/** Bumped once PUT succeeds, even if a later refetch fails. */
		savedRevision?: number;
		/** Collections the receipt currently belongs to (detail view). */
		collectionIds?: string[];
		/** Disable the action buttons while a request is in flight. */
		busy?: boolean;
		taxReview?: Snippet<[taxId: string]>;
		taxRateManager?: Snippet;
		/** Offered when the page wants a plain save (no verify). */
		onSave?: (write: ReceiptWrite) => void;
		/** Offered when the receipt can still be verified. */
		onSaveAndVerify?: (write: ReceiptWrite) => void;
		/** Notified with the current dirty state after (re)initialisation. */
		onDirtyChange?: (dirty: boolean) => void;
	} = $props();

	function initialForm(): EditorForm {
		return buildForm(receipt, lineItems, taxes, collectionIds);
	}

	let form = $state<EditorForm>(initialForm());
	let snapshot = $state<EditorForm>(initialForm());
	let initializedReceiptId: string | undefined;
	let initializedRevision = -1;
	let initializedSavedRevision = 0;
	let merchantVersion = 0;
	let beforeCombining = $state.raw<{ lines: EditorLine[]; combined: string }>();

	function dirtyForm(value: EditorForm): string {
		return JSON.stringify(value, (key, item: unknown) =>
			['manualChoice', 'deposit', 'suggestion', 'lookupVersion', 'category_source'].includes(key)
				? undefined
				: item
		);
	}

	// Tag vocabulary (the <select> source), fetched once per editor mount.
	const tagList = createQuery(
		() => ({ queryKey: queryKeys.tags(), queryFn: () => api.listTags() }),
		() => queryClient
	);
	let tagOptions = $derived<string[]>(tagList.data ?? []);
	const categoryList = createQuery(
		() => ({
			queryKey: queryKeys.spendingCategories(),
			queryFn: () => api.listSpendingCategories()
		}),
		() => queryClient
	);
	let spendingCategories = $derived(categoryList.data ?? []);

	// Collection vocabulary for the multi-select, fetched once per editor mount.
	const collections = createQuery(
		() => ({ queryKey: queryKeys.collections(), queryFn: () => api.listCollections() }),
		() => queryClient
	);

	$effect(() => {
		if (receipt.id !== initializedReceiptId || revision !== initializedRevision) {
			merchantVersion++;
			initializedReceiptId = receipt.id;
			initializedRevision = revision;
			const fresh = initialForm();
			form = fresh;
			snapshot = fresh;
			beforeCombining = undefined;
		}
	});
	$effect(() => {
		if (savedRevision !== initializedSavedRevision) {
			initializedSavedRevision = savedRevision;
			for (const line of form.lines) line.remember_category = false;
			beforeCombining = undefined;
		}
	});

	let dirty = $derived(dirtyForm(form) !== dirtyForm(snapshot));
	$effect(() => {
		onDirtyChange?.(dirty);
	});

	const REQUIRED_AMOUNTS = ['subtotal', 'total'] as const;
	const OPTIONAL_AMOUNTS = ['discount_total', 'tax_total', 'tip'] as const;

	let errors = $derived.by(() => {
		const set = new SvelteSet<string>();
		if (!form.merchant_name.trim()) {
			set.add('editor.merchantRequired');
		}
		if (!DATE_RE.test(form.date)) {
			set.add('editor.dateRequired');
		}
		for (const key of REQUIRED_AMOUNTS) {
			if (!isSignedDecimal(form[key])) {
				set.add('editor.invalidNumber');
			}
		}
		for (const key of OPTIONAL_AMOUNTS) {
			if (form[key].trim() !== '' && !isPlainDecimal(form[key])) {
				set.add('editor.invalidAmount');
			}
		}
		const confidence = Number(form.confidence);
		if (
			form.confidence.trim() === '' ||
			!Number.isInteger(confidence) ||
			confidence < 0 ||
			confidence > 100
		) {
			set.add('editor.invalidConfidence');
		}
		for (const line of form.lines) {
			const quantity = Number(line.quantity);
			if (line.quantity.trim() === '' || !Number.isFinite(quantity) || quantity <= 0) {
				set.add('editor.invalidQuantity');
			}
			if (/\.\d{5,}$/.test(line.unit_price.trim())) {
				set.add('editor.invalidUnitPricePrecision');
			}
			if (line.deposit_unit.trim() !== '' && !isPlainDecimal(line.deposit_unit)) {
				set.add('editor.invalidAmount');
			}
			if (!isSignedDecimal(line.unit_price) || !isSignedDecimal(line.total_price)) {
				set.add('editor.invalidNumber');
			}
		}
		for (const tax of form.taxLines) {
			if (tax.kind === 'registered' && !tax.rate) set.add('vat.select');
			if (!isPlainDecimal(tax.amount)) {
				set.add('editor.invalidAmount');
			}
			if (
				tax.rate.trim() !== '' &&
				!snapshot.taxLines.some((old) => old.id === tax.id && tax.id && old.rate === tax.rate)
			) {
				const rate = Number(tax.rate);
				if (!Number.isFinite(rate) || rate < 0 || rate > 1) {
					set.add('editor.invalidRate');
				}
			}
		}
		return [...set];
	});
	let valid = $derived(errors.length === 0);

	function money(amount: string) {
		return formatMoney(amount, form.currency, $locale ?? undefined);
	}

	let financialReview = $derived(reviewReceiptAmounts(form));
	let totalReview = $derived(financialReview.total);
	let identical = $derived(identicalLines(form.lines));
	// Undo is offered only until the combined rows are edited.
	let canUndoCombining = $derived(
		beforeCombining !== undefined && beforeCombining.combined === JSON.stringify(form.lines)
	);

	let hasActions = $derived(Boolean(onSave) || Boolean(onSaveAndVerify));

	function buildWrite(): ReceiptWrite {
		return {
			confidence: Number(form.confidence),
			merchant_name: form.merchant_name.trim(),
			merchant_address: form.merchant_address.trim() || null,
			receipt_number: form.receipt_number.trim() || null,
			date: form.date,
			time: form.time.trim() || null,
			currency: form.currency.trim().toUpperCase() || 'USD',
			category: form.category as Category,
			line_items: form.lines.map((line) => ({
				...(line.id ? { id: line.id } : {}),
				description: line.description.trim(),
				quantity: Number(line.quantity),
				unit_price: line.unit_price.trim(),
				total_price: sum([line.total_price, `-${line.deposit}`]),
				deposit: line.deposit,
				spending_category: line.spending_category,
				...(line.remember_category ? { remember_category: true } : {}),
				tags: line.tags.map((tag) => tag.trim()).filter((tag) => tag.length > 0)
			})),
			taxes: form.taxLines.map((tax) => ({
				...(tax.id ? { id: tax.id } : {}),
				tax_kind: tax.kind,
				name: tax.kind === 'other' ? tax.name.trim() : tax.name,
				rate: tax.rate.trim() === '' ? null : Number(tax.rate),
				amount: tax.amount.trim()
			})),
			subtotal: form.subtotal.trim(),
			discount_total: form.discount_total.trim() || '0',
			tax_total: form.tax_total.trim() || '0',
			tip: form.tip.trim() === '' ? null : form.tip.trim(),
			total: form.total.trim(),
			payment_method: form.payment_method as PaymentMethod,
			collection_ids: [...form.collection_ids]
		};
	}

	function addLine() {
		form.lines.push({
			description: '',
			original_description: '',
			quantity: '1',
			unit_price: '',
			total_price: '',
			deposit: '0',
			deposit_unit: '',
			spending_category: 'unknown',
			category_source: 'unknown',
			manualChoice: false,
			remember_category: false,
			suggestion: null,
			lookupVersion: 0,
			tags: []
		});
	}

	function clearHistoryCategory(line: EditorLine) {
		if (!line.manualChoice && line.category_source === 'history') {
			line.spending_category = 'unknown';
			line.category_source = 'unknown';
		}
		line.suggestion = null;
		line.lookupVersion++;
	}

	function changeDescription(line: EditorLine, description: string) {
		clearHistoryCategory(line);
		line.remember_category = false;
		line.description = description;
	}

	function changeMerchant(merchant: string) {
		merchantVersion++;
		form.merchant_name = merchant;
		for (const line of form.lines) {
			clearHistoryCategory(line);
			line.remember_category = false;
		}
	}

	async function lookupCategory(line: EditorLine) {
		const description = line.description.trim();
		const merchant = form.merchant_name.trim();
		if (!description || !merchant) return;
		const version = ++line.lookupVersion;
		const currentMerchantVersion = merchantVersion;
		const currentReceiptId = receipt.id;
		try {
			const result = await api.getCategorySuggestion(merchant, description);
			if (
				line.lookupVersion !== version ||
				merchantVersion !== currentMerchantVersion ||
				receipt.id !== currentReceiptId ||
				!form.lines.includes(line) ||
				line.description.trim() !== description ||
				form.merchant_name.trim() !== merchant
			)
				return;
			if (result.source !== 'history' || !result.category) return;
			if (line.manualChoice) {
				line.suggestion = result.category === line.spending_category ? null : result.category;
			} else {
				line.spending_category = result.category;
				line.category_source = 'history';
				line.suggestion = null;
			}
		} catch {
			// History is optional; an unavailable lookup must not block receipt review.
		}
	}

	function selectCategory(line: EditorLine, category: string) {
		line.spending_category = category;
		line.category_source = 'user';
		line.manualChoice = true;
		line.remember_category = true;
		line.suggestion = null;
	}

	function combine(groups: number[][]) {
		const lines = $state.snapshot(form.lines) as EditorLine[];
		form.lines = combineLines(form.lines, groups).map((line) => ({
			...line,
			deposit_unit: Number(line.deposit) ? (depositPerUnit(line.deposit, line.quantity) ?? '') : ''
		}));
		beforeCombining = { lines, combined: JSON.stringify(form.lines) };
	}

	function undoCombining() {
		if (!beforeCombining) return;
		form.lines = beforeCombining.lines;
		beforeCombining = undefined;
	}

	const autoLineTotals = getPreference('autoLineTotals');

	function updateTotal(line: EditorLine) {
		if (!autoLineTotals) return;
		const price = lineTotal(line.quantity, line.unit_price);
		if (price !== null) line.total_price = sum([price, line.deposit]);
	}

	function updateDeposit(line: EditorLine) {
		line.deposit = lineTotal(line.quantity, line.deposit_unit.trim() || '0') ?? line.deposit;
		updateTotal(line);
	}

	function changeQuantity(line: EditorLine, quantity: string) {
		line.quantity = quantity;
		updateDeposit(line);
	}

	/** A charged deposit in its own row, directly below the item it can belong to. */
	function canAttachDeposit(index: number): boolean {
		const line = form.lines[index];
		const above = form.lines[index - 1];
		return (
			index > 0 &&
			line.spending_category === 'deposit' &&
			isPlainDecimal(line.total_price) &&
			above.spending_category !== 'deposit' &&
			isSignedDecimal(above.total_price) &&
			isPlainDecimal(above.quantity) &&
			Number(above.quantity) > 0
		);
	}

	function attachDeposit(index: number) {
		const above = form.lines[index - 1];
		const added = form.lines[index].total_price;
		above.deposit = sum([above.deposit, added]);
		above.deposit_unit = depositPerUnit(above.deposit, above.quantity) ?? '';
		above.total_price = sum([above.total_price, added]);
		removeLine(index);
	}

	function removeLine(index: number) {
		form.lines.splice(index, 1);
	}

	function addTax() {
		form.taxLines.push({ kind: 'other', name: '', rate: '', amount: '' });
	}

	function removeTax(index: number) {
		form.taxLines.splice(index, 1);
	}

	const labelClass = 'mb-1 block text-xs font-medium text-on-surface-variant';
	const stepClass =
		'size-10 shrink-0 rounded-lg text-lg text-primary hover:bg-surface-container-high disabled:opacity-30';
	const inputClass =
		'w-full rounded-lg border border-outline-variant bg-surface-container-lowest px-3 py-2.5 text-sm';
</script>

<section class="space-y-6">
	<!-- Details -->
	<div class="rounded-xl border border-outline-variant bg-surface-container-low p-4">
		<h2 class="mb-3 text-sm font-semibold uppercase tracking-wide text-on-surface-variant">
			{$t('editor.details')} -
			<label class={labelClass} for="re-confidence">
				{$t('editor.confidence')}: {form.confidence}
			</label>
		</h2>
		<div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
			<div class="sm:col-span-2">
				<label class={labelClass} for="re-merchant">{$t('editor.merchant')}</label>
				<input
					id="re-merchant"
					class={inputClass}
					value={form.merchant_name}
					oninput={(e) => changeMerchant((e.currentTarget as HTMLInputElement).value)}
					onblur={() => form.lines.forEach((line) => void lookupCategory(line))}
				/>
			</div>
			<div class="sm:col-span-2">
				<label class={labelClass} for="re-address">{$t('editor.address')}</label>
				<input
					id="re-address"
					class={inputClass}
					value={form.merchant_address}
					oninput={(e) => (form.merchant_address = (e.currentTarget as HTMLInputElement).value)}
				/>
			</div>
			<div>
				<label class={labelClass} for="re-number">{$t('editor.number')}</label>
				<input
					id="re-number"
					class={inputClass}
					value={form.receipt_number}
					oninput={(e) => (form.receipt_number = (e.currentTarget as HTMLInputElement).value)}
				/>
			</div>
			<div>
				<label class={labelClass} for="re-date">{$t('editor.date')}</label>
				<input
					id="re-date"
					type="date"
					class={inputClass}
					value={form.date}
					oninput={(e) => (form.date = (e.currentTarget as HTMLInputElement).value)}
				/>
			</div>
			<div>
				<label class={labelClass} for="re-time">{$t('editor.time')}</label>
				<input
					id="re-time"
					type="time"
					class={inputClass}
					value={form.time}
					oninput={(e) => (form.time = (e.currentTarget as HTMLInputElement).value)}
				/>
			</div>
			<div>
				<label class={labelClass} for="re-currency">{$t('editor.currency')}</label>
				<input
					id="re-currency"
					class={inputClass}
					placeholder="EUR"
					value={form.currency}
					oninput={(e) => (form.currency = (e.currentTarget as HTMLInputElement).value)}
				/>
			</div>
			<div>
				<label class={labelClass} for="re-category">{$t('editor.category')}</label>
				<select
					id="re-category"
					class={inputClass}
					value={form.category}
					onchange={(e) => (form.category = (e.currentTarget as HTMLSelectElement).value)}
				>
					{#each CATEGORIES as category (category)}
						<option value={category}>{$t(`categories.${category}`)}</option>
					{/each}
				</select>
			</div>
			<div>
				<label class={labelClass} for="re-payment">{$t('editor.paymentMethod')}</label>
				<select
					id="re-payment"
					class={inputClass}
					value={form.payment_method}
					onchange={(e) => (form.payment_method = (e.currentTarget as HTMLSelectElement).value)}
				>
					{#each PAYMENT_METHODS as method (method)}
						<option value={method}>{$t(`payment.${method}`)}</option>
					{/each}
				</select>
			</div>
			<div class="sm:col-span-2">
				<span class={labelClass}>{$t('editor.collections')}</span>
				<CollectionPicker
					options={collections.data ?? []}
					mode="multi"
					value={form.collection_ids}
					allowCreate
					placeholder={$t('collections.searchPlaceholder')}
					onchange={(v) => (form.collection_ids = v as string[])}
					oncreate={async (name) => {
						try {
							const created = await api.createCollection({ name });
							form.collection_ids = [...form.collection_ids, created.id];
							await queryClient.invalidateQueries({ queryKey: queryKeys.collections() });
						} catch {
							snackbar.notify('error', translate('collections.createFailed'));
						}
					}}
				/>
			</div>
		</div>
	</div>

	<!-- Amounts -->
	<div class="rounded-xl border border-outline-variant bg-surface-container-low p-4">
		<h2 class="mb-3 text-sm font-semibold uppercase tracking-wide text-on-surface-variant">
			{$t('editor.amounts')}
		</h2>
		<div class="grid grid-cols-2 gap-3 sm:grid-cols-3">
			{#each [['subtotal', 'editor.subtotal'], ['discount_total', 'editor.discount'], ['tax_total', 'editor.taxTotal'], ['tip', 'editor.tip'], ['total', 'editor.total']] as [field, labelKey] (field)}
				<div class={field === 'total' ? 'col-span-2 sm:col-span-3' : ''}>
					<label class={labelClass} for="re-{field}">{$t(labelKey)}</label>
					<input
						id="re-{field}"
						inputmode="decimal"
						class="{inputClass} {field === 'total' ? 'font-semibold' : ''}"
						value={form[field as 'subtotal' | 'discount_total' | 'tax_total' | 'tip' | 'total']}
						oninput={(e) => {
							const target = e.currentTarget as HTMLInputElement;
							form[field as 'subtotal' | 'discount_total' | 'tax_total' | 'tip' | 'total'] =
								target.value;
						}}
					/>
				</div>
			{/each}
		</div>
		<div aria-live="polite">
			{#if financialReview.summary.kind === 'mismatch'}
				{const summary = $derived(financialReview.summary)}
				<p
					class="mt-3 rounded-lg border border-error bg-error-container p-3 text-sm font-semibold text-on-error-container"
				>
					{$t('editor.financial.summaryMismatch', {
						values: {
							subtotal: money(summary.subtotal),
							tax: money(summary.tax),
							expected: money(summary.expected),
							gross: money(summary.gross),
							difference: money(summary.difference)
						}
					})}
					{#each summary.alternatives as alternative, index (index)}
						<span class="block">
							{$t('editor.financial.adjustmentBasis', {
								values: {
									offset: money(alternative.offset),
									expected: money(alternative.expected),
									difference: money(alternative.difference)
								}
							})}
						</span>
					{/each}
				</p>
			{:else if financialReview.summary.kind !== 'matches'}
				<p class="mt-3 text-sm text-on-surface-variant">
					{$t(
						financialReview.summary.kind === 'missing'
							? 'editor.financial.summaryMissing'
							: 'editor.financial.summaryAmbiguous'
					)}
				</p>
			{/if}
			{#if financialReview.taxes.kind === 'mismatch'}
				{const taxes = $derived(financialReview.taxes)}
				<p
					class="mt-3 rounded-lg border border-error bg-error-container p-3 text-sm font-semibold text-on-error-container"
				>
					{$t('editor.financial.taxMismatch', {
						values: {
							expected: money(taxes.expected),
							declared: money(taxes.declared),
							difference: money(taxes.difference)
						}
					})}
				</p>
			{:else if financialReview.taxes.kind === 'missing'}
				<p class="mt-3 text-sm text-on-surface-variant">{$t('editor.financial.taxMissing')}</p>
			{/if}
			{#if 'items' in totalReview && totalReview.kind !== 'matches'}
				<div
					class="mt-3 rounded-lg border p-3 text-sm {totalReview.kind === 'reconciled'
						? 'border-outline-variant bg-surface-container'
						: 'border-error bg-error-container text-on-error-container'}"
				>
					<p class="font-semibold">
						{$t(
							totalReview.kind === 'reconciled'
								? 'editor.financial.reconciled'
								: 'editor.financial.warning'
						)}
					</p>
					<p class="mt-1">
						{$t('editor.financial.items', {
							values: {
								amount: formatMoney(totalReview.items, form.currency, $locale ?? undefined)
							}
						})}
						{#each totalReview.adjustments as adjustment (adjustment.kind)}
							· {$t(`editor.financial.${adjustment.kind}`, {
								values: {
									amount: formatMoney(adjustment.amount, form.currency, $locale ?? undefined)
								}
							})}
						{/each}
						· {$t('editor.financial.printed', {
							values: {
								amount: formatMoney(totalReview.printed, form.currency, $locale ?? undefined)
							}
						})}
						· {$t('editor.financial.difference', {
							values: {
								amount: formatMoney(totalReview.difference, form.currency, $locale ?? undefined)
							}
						})}
					</p>
					{#if totalReview.kind === 'taxBasis' || totalReview.kind === 'ambiguous'}
						<p class="mt-1">{$t(`editor.financial.${totalReview.kind}`)}</p>
					{/if}
				</div>
			{:else if totalReview.kind === 'missingItems' || totalReview.kind === 'missingTotal'}
				<p class="mt-3 text-sm text-on-surface-variant">
					{$t(`editor.financial.${totalReview.kind}`)}
				</p>
			{/if}
		</div>
	</div>

	<!-- Line items -->
	<div class="rounded-xl border border-outline-variant bg-surface-container-low p-4">
		<div class="mb-3 flex items-center justify-between">
			<h2 class="text-sm font-semibold uppercase tracking-wide text-on-surface-variant">
				{$t('editor.lineItems')}
			</h2>
			<button
				type="button"
				class="flex items-center gap-1.5 rounded-lg bg-secondary-container px-3 py-2 text-sm font-medium text-on-secondary-container hover:opacity-90"
				onclick={addLine}
			>
				<Icon icon="plus" />
				{$t('editor.addItem')}
			</button>
		</div>
		{#if form.lines.length === 0}
			<p class="text-sm text-on-surface-variant">{$t('editor.noLineItems')}</p>
		{:else}
			{#if identical.length > 0 || canUndoCombining}
				<div class="mb-3 rounded-lg bg-surface-container p-3 text-sm">
					{#if identical.length > 0}
						<p class="text-on-surface-variant">{$t('editor.combine.hint')}</p>
						<ul class="mt-2 space-y-1">
							{#each identical as group (group[0])}
								{const first = $derived(form.lines[group[0]])}
								<li class="flex items-center justify-between gap-2">
									<span class="min-w-0 break-words">
										{group.length} × {first.description} · {money(first.unit_price)}
									</span>
									<button
										type="button"
										class="shrink-0 rounded-lg border border-outline-variant px-3 py-2 text-xs hover:bg-surface-container-high"
										aria-label={$t('editor.combine.one', {
											values: { name: first.description }
										})}
										onclick={() => combine([group])}
									>
										{$t('editor.combine.action')}
									</button>
								</li>
							{/each}
						</ul>
					{/if}
					<div class="mt-2 flex flex-wrap justify-end gap-2 empty:hidden">
						{#if canUndoCombining}
							<button type="button" class="px-3 py-2 text-primary" onclick={undoCombining}>
								{$t('editor.combine.undo')}
							</button>
						{/if}
						{#if identical.length > 1}
							<button
								type="button"
								class="rounded-lg bg-secondary-container px-3 py-2 font-medium text-on-secondary-container hover:opacity-90"
								onclick={() => combine(identical)}
							>
								{$t('editor.combine.all')}
							</button>
						{/if}
					</div>
				</div>
			{/if}
			<div class="space-y-3">
				{#each form.lines as line, index (line)}
					{const finding = $derived(financialReview.lines[index])}
					<div
						class="rounded-lg border bg-surface-container-lowest p-3 {finding.kind === 'mismatch'
							? 'border-error'
							: 'border-outline-variant'}"
					>
						<div class="flex items-start gap-2">
							<input
								class="{inputClass} flex-1"
								aria-label={$t('editor.description')}
								placeholder={$t('editor.description')}
								value={line.description}
								oninput={(e) =>
									changeDescription(line, (e.currentTarget as HTMLInputElement).value)}
								onblur={() => void lookupCategory(line)}
							/>
							<button
								type="button"
								class="rounded-lg p-2 text-on-surface-variant hover:bg-error-container hover:text-on-error-container"
								aria-label={$t('common.remove')}
								onclick={() => removeLine(index)}
							>
								<Icon icon="trash" />
							</button>
						</div>
						{#if line.original_description && line.original_description !== line.description}
							<p class="mt-1 text-xs text-on-surface-variant">
								{$t('editor.originalDescription')}: {line.original_description}
							</p>
						{/if}
						<div class="mt-2 grid grid-cols-2 gap-2 sm:grid-cols-4">
							<div>
								<label class={labelClass} for="li-{index}-qty">{$t('editor.quantity')}</label>
								<div class="flex w-fit items-center">
									<button
										type="button"
										class={stepClass}
										aria-label={$t('editor.quantityDown')}
										disabled={!(Number(line.quantity) > 1)}
										onclick={() => changeQuantity(line, stepQuantity(line.quantity, -1))}
									>
										−
									</button>
									<input
										id="li-{index}-qty"
										inputmode="decimal"
										class="w-14 rounded-lg border border-outline-variant bg-surface-container-lowest px-1 py-2.5 text-center text-sm"
										value={line.quantity}
										oninput={(e) =>
											changeQuantity(line, (e.currentTarget as HTMLInputElement).value)}
									/>
									<button
										type="button"
										class={stepClass}
										aria-label={$t('editor.quantityUp')}
										onclick={() => changeQuantity(line, stepQuantity(line.quantity, 1))}
									>
										+
									</button>
								</div>
							</div>
							<div>
								<label class={labelClass} for="li-{index}-unit">{$t('editor.unitPrice')}</label>
								<input
									id="li-{index}-unit"
									inputmode="decimal"
									class={inputClass}
									value={line.unit_price}
									oninput={(e) => {
										line.unit_price = (e.currentTarget as HTMLInputElement).value;
										updateTotal(line);
									}}
								/>
							</div>
							<div>
								<label class={labelClass} for="li-{index}-deposit">
									{$t('editor.depositUnit')}
								</label>
								<input
									id="li-{index}-deposit"
									inputmode="decimal"
									class={inputClass}
									value={line.deposit_unit}
									oninput={(e) => {
										line.deposit_unit = (e.currentTarget as HTMLInputElement).value;
										updateDeposit(line);
									}}
								/>
							</div>
							<div>
								<label class={labelClass} for="li-{index}-total">
									{$t(Number(line.deposit) ? 'editor.totalWithDeposit' : 'editor.totalPrice')}
								</label>
								<input
									id="li-{index}-total"
									aria-describedby={finding.kind === 'matches'
										? undefined
										: `li-${index}-financial`}
									inputmode="decimal"
									class={inputClass}
									value={line.total_price}
									oninput={(e) => (line.total_price = (e.currentTarget as HTMLInputElement).value)}
								/>
							</div>
							{#if canAttachDeposit(index)}
								<button
									type="button"
									class="col-span-2 rounded-lg border border-outline-variant px-3 py-2 text-xs hover:bg-surface-container-high sm:col-span-4"
									onclick={() => attachDeposit(index)}
								>
									{$t('editor.attachDeposit', {
										values: { name: form.lines[index - 1].description }
									})}
								</button>
							{/if}
							<div class="col-span-2 sm:col-span-4 empty:hidden" aria-live="polite">
								{#if finding.kind === 'mismatch'}
									<p
										id="li-{index}-financial"
										class="rounded bg-error-container p-2 text-sm text-on-error-container"
									>
										{$t(
											Number(line.deposit)
												? 'editor.financial.lineWithDeposit'
												: 'editor.financial.line',
											{
												values: {
													expected: formatMoney(
														finding.expected,
														form.currency,
														$locale ?? undefined
													),
													extracted: formatMoney(
														finding.extracted,
														form.currency,
														$locale ?? undefined
													),
													difference: formatMoney(
														finding.difference,
														form.currency,
														$locale ?? undefined
													)
												}
											}
										)}
									</p>
								{:else if finding.kind === 'missing'}
									<p id="li-{index}-financial" class="text-sm text-on-surface-variant">
										{$t('editor.financial.missingLine')}
									</p>
								{/if}
							</div>
							<div class="col-span-2 sm:col-span-4">
								<label class={labelClass} for="li-{index}-category">
									{$t('editor.spendingCategory')}
								</label>
								<div class="flex flex-wrap items-center gap-2">
									<select
										id="li-{index}-category"
										class="{inputClass} flex-1"
										value={line.spending_category}
										onchange={(e) =>
											selectCategory(line, (e.currentTarget as HTMLSelectElement).value)}
									>
										{#if !spendingCategories.some((option) => option.code === line.spending_category)}
											<option value={line.spending_category}>
												{$t(`spendingCategories.${line.spending_category}`)}
											</option>
										{/if}
										{#each spendingCategories as option (option.code)}
											<option value={option.code}>{$t(`spendingCategories.${option.code}`)}</option>
										{/each}
									</select>
									<button
										type="button"
										class="rounded-lg border border-outline-variant px-3 py-2 text-xs hover:bg-surface-container-high"
										disabled={line.spending_category === 'unknown' || line.remember_category}
										onclick={() => selectCategory(line, line.spending_category)}
									>
										{$t('editor.rememberCategory')}
									</button>
								</div>
								<p class="mt-1 text-xs text-on-surface-variant">
									{$t(`editor.categorySource.${line.category_source}`)}
								</p>
								{#if line.suggestion}
									<button
										type="button"
										class="mt-1 text-xs text-primary underline"
										onclick={() => selectCategory(line, line.suggestion ?? 'unknown')}
									>
										{$t('editor.historySuggestion', {
											values: { category: $t(`spendingCategories.${line.suggestion}`) }
										})}
									</button>
								{/if}
							</div>
							<div class="col-span-2 sm:col-span-4">
								<details>
									<summary class="cursor-pointer text-xs text-on-surface-variant">
										{$t('editor.optionalTags')}
									</summary>
									<div class="mt-2">
										<TagEditor value={line.tags} {tagOptions} id={`li-${index}`} />
									</div>
								</details>
							</div>
						</div>
					</div>
				{/each}
			</div>
		{/if}
	</div>

	<!-- Taxes -->
	<div class="rounded-xl border border-outline-variant bg-surface-container-low p-4">
		<div class="mb-3 flex items-center justify-between">
			<h2 class="text-sm font-semibold uppercase tracking-wide text-on-surface-variant">
				{$t('editor.taxes')}
			</h2>
			<button
				type="button"
				class="flex items-center gap-1.5 rounded-lg bg-secondary-container px-3 py-2 text-sm font-medium text-on-secondary-container hover:opacity-90"
				onclick={addTax}
			>
				<Icon icon="plus" />
				{$t('editor.addTax')}
			</button>
		</div>
		{#if form.taxLines.length === 0}
			<p class="text-sm text-on-surface-variant">{$t('editor.noTaxes')}</p>
		{:else}
			<div class="space-y-2">
				{#each form.taxLines as tax, index (index)}
					<div class="grid grid-cols-2 items-end gap-2 sm:grid-cols-[1fr_8rem_10rem_2.5rem]">
						<div class="col-span-full">
							{#if !tax.pendingVAT}
								<select
									aria-label={$t('vat.kind')}
									class={inputClass}
									value={tax.kind}
									onchange={(e) => {
										tax.kind = e.currentTarget.value as EditorTax['kind'];
										tax.rate = '';
										tax.name = '';
									}}
								>
									<option value="registered">{$t('vat.prefix')}</option>
									<option value="other">{$t('vat.other')}</option>
									{#if tax.kind === 'exception'}<option value="exception">
											{$t('vat.exception')}
										</option>{/if}
								</select>
							{/if}
						</div>
						{#if tax.kind === 'registered' || tax.kind === 'exception'}
							<div>
								<label class={labelClass} for="tax-{index}-name">{$t('editor.taxName')}</label>
								<input
									id="tax-{index}-name"
									class={inputClass}
									readonly
									value={tax.rate
										? vatLabel(tax.rate, $locale, $t('vat.prefix'))
										: $t('vat.prefix')}
								/>
							</div>
							<div>
								<label class={labelClass} for="tax-{index}-rate">{$t('vat.rate')}</label>
								<select
									id="tax-{index}-rate"
									class={inputClass}
									value={tax.kind === 'exception' ? 'exception' : tax.rate}
									onchange={(e) => {
										tax.kind = 'registered';
										tax.rate = e.currentTarget.value;
										tax.name = knownRates.find((o) => o.rate === tax.rate)?.label ?? '';
									}}
								>
									<option disabled value="">{$t('vat.select')}</option>
									{#if tax.kind === 'exception'}
										<option disabled value="exception">{$t('vat.exception')}</option>
									{:else if tax.rate && !knownRates.some((o) => o.rate === tax.rate)}
										<option disabled value={tax.rate}>
											{vatLabel(tax.rate, $locale, $t('vat.prefix'))} ({$t('vat.archivedRates')})
										</option>
									{/if}
									{#each knownRates as option (option.rate)}
										<option value={option.rate}>
											{vatLabel(option.rate, $locale, $t('vat.prefix'))}
										</option>
									{/each}
								</select>
							</div>
						{:else if tax.pendingVAT}
							<div class="col-span-2">{$t('vat.rate')}</div>
						{:else}
							<div>
								<label class={labelClass} for="tax-{index}-name">{$t('editor.taxName')}</label>
								<input
									id="tax-{index}-name"
									class={inputClass}
									value={tax.name}
									disabled={tax.pendingVAT}
									oninput={(e) => (tax.name = (e.currentTarget as HTMLInputElement).value)}
								/>
							</div>
							<div>
								<label class={labelClass} for="tax-{index}-rate">{$t('editor.taxRate')}</label>
								<input
									id="tax-{index}-rate"
									inputmode="decimal"
									class={inputClass}
									value={tax.rate}
									disabled={tax.pendingVAT}
									oninput={(e) => (tax.rate = (e.currentTarget as HTMLInputElement).value)}
								/>
							</div>
						{/if}
						<div>
							<label class={labelClass} for="tax-{index}-amount">{$t('editor.amount')}</label>
							<input
								id="tax-{index}-amount"
								inputmode="decimal"
								class={inputClass}
								disabled={tax.pendingVAT}
								value={tax.amount}
								oninput={(e) => (tax.amount = (e.currentTarget as HTMLInputElement).value)}
							/>
						</div>
						<button
							type="button"
							class="rounded-lg p-2.5 text-on-surface-variant hover:bg-error-container hover:text-on-error-container"
							aria-label={$t('common.remove')}
							disabled={tax.pendingVAT}
							onclick={() => removeTax(index)}
						>
							<Icon icon="trash" />
						</button>
						{#if tax.pendingVAT && tax.id && taxReview}
							<div class="col-span-full">
								{@render taxReview(tax.id)}
							</div>
						{:else if tax.originalName && tax.originalName !== tax.name}
							<p class="col-span-full text-xs text-on-surface-variant">
								{$t('vat.sourceLabel', { values: { label: tax.originalName } })}
							</p>
						{/if}
					</div>
				{/each}
			</div>
		{/if}
		{@render taxRateManager?.()}
	</div>

	<!-- Action bar -->
	{#if hasActions && dirty}
		<div
			class="sticky bottom-20 md:bottom-0 space-y-3 rounded-xl border border-outline-variant bg-surface-container p-4 shadow-elevation-2"
		>
			{#if errors.length > 0}
				<ul class="space-y-1" role="alert">
					{#each errors as error (error)}
						<li class="flex items-center gap-2 text-sm text-error">
							<Icon icon="alert" />
							{$t(error)}
						</li>
					{/each}
				</ul>
			{/if}
			<div class="flex flex-col-reverse gap-2 sm:flex-row sm:justify-end">
				{#if dirty && onSave}
					<button
						type="button"
						class="rounded-lg border border-outline-variant px-4 py-2.5 text-sm font-medium text-on-surface hover:bg-surface-container-high disabled:opacity-50"
						disabled={busy || !valid}
						onclick={() => onSave(buildWrite())}
					>
						{$t('common.save')}
					</button>
				{/if}
				{#if onSaveAndVerify !== undefined}
					<button
						type="button"
						class="flex items-center justify-center gap-2 rounded-lg bg-primary px-4 py-2.5 text-sm font-medium text-on-primary hover:opacity-90 disabled:opacity-50"
						disabled={busy || !valid}
						onclick={() => onSaveAndVerify(buildWrite())}
					>
						<Icon icon="check" />
						{$t('editor.saveAndVerify')}
					</button>
				{/if}
			</div>
		</div>
	{/if}
</section>
