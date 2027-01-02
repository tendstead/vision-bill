import type { ImageListFilters, ReceiptListFilters, User } from '#lib/types.ts';

export const queryKeys = {
	images: (filters: ImageListFilters = {}) => ['images', filters] as const,
	image: (id: string) => ['images', id] as const,
	imageSteps: (id: string) => ['images', id, 'steps'] as const,
	receipts: (filters: ReceiptListFilters = {}, user?: User | null) =>
		['receipts', filters, ...(user ? [user.id, user.can_see_all] : [])] as const,
	receipt: (id: string) => ['receipts', id] as const,
	search: (term: string) => ['search', term] as const,
	tags: () => ['tags'] as const,
	spendingCategories: () => ['tags', 'categories'] as const,
	collections: () => ['collections'] as const,
	collection: (id: string) => ['collections', id] as const,
	collectionsActive: () => ['collections', 'active'] as const,
	photoWorker: () => ['system', 'photo-worker'] as const,
	uiConfig: () => ['system', 'ui-config'] as const,
	readingQuality: () => ['system', 'reading-quality'] as const,
	modelContext: () => ['system', 'model-context'] as const,
	statistics: (weeks = 12, collectionId = '') => ['statistics', weeks, collectionId] as const,
	itemStatistics: (months = 12, collectionId = '') =>
		['statistics', 'items', months, collectionId] as const,
	settings: () => ['system', 'settings'] as const
};
