import type { FieldResult } from './benchmark-scoring';

export type ExperimentSettings = {
	pipeline: 'upload' | 'direct_vision';
	temperature: number | undefined;
	thinking: 'default' | 'on' | 'off';
	includeClassification: boolean;
	numbersOnly: boolean;
};

export const defaultExperiment = (): ExperimentSettings => ({
	pipeline: 'upload',
	temperature: undefined,
	thinking: 'default',
	includeClassification: true,
	numbersOnly: false
});

export function experimentRequest(settings: ExperimentSettings) {
	return {
		pipeline: settings.pipeline,
		temperature: settings.temperature ?? null,
		think: settings.thinking === 'default' ? null : settings.thinking === 'on',
		include_classification: !settings.numbersOnly && settings.includeClassification,
		numbers_only: settings.numbersOnly
	};
}

export type IndividualResult = {
	model_id: string;
	receipt_id: string;
	success: boolean;
	error?: string;
	error_kind?: 'missing';
	scores?: Record<string, number | null>;
	rows?: { missing: number; extra: number; matched: number };
	differences?: { path: string; expected: unknown; actual: unknown; equivalent: boolean }[];
	fields?: FieldResult[];
	metadata?: Record<string, unknown>;
	expected?: unknown;
	actual?: unknown;
};
