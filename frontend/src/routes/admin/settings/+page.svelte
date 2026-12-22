<script lang="ts">
	import {
		Button,
		Card,
		Dialog,
		Divider,
		IconButton,
		LoadingIndicator,
		SegmentedButton,
		Select,
		Slider,
		Switch,
		TextField,
	} from 'noph-ui';
	import { Icon } from 'noph-ui/icons';
	import type { SelectOption } from 'noph-ui/types';
	import { onMount } from 'svelte';
	import { slide } from 'svelte/transition';
	import { ApiError } from '#lib/api/custom-fetch.ts';
	import {
		getAdminSettings,
		resetAdminImporterSettings,
		resetAdminTagIndexSettings,
		resetAdminTrashSettings,
		resetAdminUploadSettings,
		resetAdminValidationSettings,
		resetAdminVectorIndexSettings,
		updateAdminImporterSettings,
		updateAdminTaggerSettings,
		updateAdminTagIndexSettings,
		updateAdminTrashSettings,
		updateAdminUploadSettings,
		updateAdminValidationSettings,
		updateAdminVectorIndexSettings,
	} from '#lib/api/generated/endpoints.ts';
	import type {
		AdminSettingsResponse,
		AdminTaggerThresholdsDTO,
	} from '#lib/api/generated/model/index.ts';
	import { auth } from '#lib/auth/auth.svelte.ts';
	import { TAG_CATEGORY_META, TAG_CATEGORY_ORDER } from '#lib/tags/tag-meta.ts';
	import { toast } from '#lib/ui/toast.svelte.ts';
	import { goto } from '$app/navigation';

	type ThresholdKey = keyof AdminTaggerThresholdsDTO;
	type UploadPreset = '10' | '25' | '50' | '100' | 'custom';
	type VectorIntervalPreset = '60' | '360' | '720' | '1440' | 'custom';
	type TagIntervalPreset = '360' | '720' | '1440' | '4320' | '10080' | 'custom';

	const VECTOR_INTERVAL_PRESETS = [60, 360, 720, 1440] as const;
	const vectorIntervalPresetOptions = [
		{ value: '60', label: '1時間' },
		{ value: '360', label: '6時間' },
		{ value: '720', label: '12時間' },
		{ value: '1440', label: '1日' },
		{ value: 'custom', label: 'カスタム' },
	];

	const TAG_INTERVAL_PRESETS = [360, 720, 1440, 4320, 10080] as const;
	const tagIntervalPresetOptions = [
		{ value: '360', label: '6時間' },
		{ value: '720', label: '12時間' },
		{ value: '1440', label: '1日' },
		{ value: '4320', label: '3日' },
		{ value: '10080', label: '1週間' },
		{ value: 'custom', label: 'カスタム' },
	];

	function formatIntervalJa(minutes: number): string {
		if (minutes % 10080 === 0) return `${minutes / 10080}週間ごと`;
		if (minutes % 1440 === 0) return `${minutes / 1440}日ごと`;
		if (minutes % 60 === 0) return `${minutes / 60}時間ごと`;
		return `${minutes}分ごと`;
	}

	function detectVectorPreset(minutes: number): VectorIntervalPreset {
		for (const p of VECTOR_INTERVAL_PRESETS) {
			if (minutes === p) return String(p) as VectorIntervalPreset;
		}
		return 'custom';
	}

	function detectTagPreset(minutes: number): TagIntervalPreset {
		for (const p of TAG_INTERVAL_PRESETS) {
			if (minutes === p) return String(p) as TagIntervalPreset;
		}
		return 'custom';
	}

	const DEFAULT_MODEL_ID = 'yasamari/pixai-tagger-v1.0-onnx';
	const DEFAULT_MODEL_REVISION = 'main';
	const DEFAULT_MODEL_FILE = 'model.onnx';
	const DEFAULT_DISPLAY_THRESHOLD = 0.2;
	const UPLOAD_PRESET_MB = [10, 25, 50, 100] as const;
	const BYTES_PER_MB = 1024 * 1024;

	const thresholdCategories: { key: ThresholdKey; label: string }[] = [
		{ key: 'general', label: '一般' },
		{ key: 'character', label: 'キャラクター' },
		{ key: 'copyright', label: '作品' },
		{ key: 'style', label: 'スタイル' },
		{ key: 'meta', label: 'メタ' },
		{ key: 'rating', label: 'レーティング' },
	];

	const uploadPresetOptions = [
		{ value: '10', label: '10 MB' },
		{ value: '25', label: '25 MB' },
		{ value: '50', label: '50 MB' },
		{ value: '100', label: '100 MB' },
		{ value: 'custom', label: 'カスタム' },
	];

	let data = $state<AdminSettingsResponse | null>(null);
	let loading = $state(true);
	let loadError = $state('');

	const realClsVariantOptions = [
		{ value: 'mobilenetv3_v1.4_dist', label: '軽量 (MobileNetV3)' },
		{ value: 'caformer_s36_v1.4', label: '高精度 (CAFormer)' },
		{ value: 'custom', label: 'カスタム' },
	];

	const clsVariantOptions = [
		{ value: 'mobilenetv3_v1.5_dist', label: '軽量 (MobileNetV3)' },
		{ value: 'caformer_s36_v1.5_focal', label: '高精度 (CAFormer)' },
		{ value: 'custom', label: 'カスタム' },
	];

	const clsTagPrefixOptions = [
		{ value: 'cls:', label: 'cls:' },
		{ value: '', label: 'なし' },
		{ value: 'custom', label: 'カスタム' },
	];

	const tagCategoryOptions: SelectOption[] = TAG_CATEGORY_ORDER.map((cat) => ({
		value: cat,
		label: TAG_CATEGORY_META[cat].label,
	}));

	const MAX_ITEMS_PRESETS = [0, 50, 100, 500] as const;
	const maxItemsPresetOptions = [
		{ value: '0', label: '無制限' },
		{ value: '50', label: '50件' },
		{ value: '100', label: '100件' },
		{ value: '500', label: '500件' },
		{ value: 'custom', label: 'カスタム' },
	];

	const ABORT_SKIPS_PRESETS = [0, 3, 5, 10] as const;
	const abortSkipsPresetOptions = [
		{ value: '0', label: 'オフ' },
		{ value: '3', label: '3件' },
		{ value: '5', label: '5件' },
		{ value: '10', label: '10件' },
		{ value: 'custom', label: 'カスタム' },
	];

	const TIMEOUT_PRESETS = [0, 30, 120, 360] as const;
	const timeoutPresetOptions = [
		{ value: '0', label: '無制限' },
		{ value: '30', label: '30分' },
		{ value: '120', label: '2時間' },
		{ value: '360', label: '6時間' },
		{ value: 'custom', label: 'カスタム' },
	];

	const pacePresetOptions = [
		{ value: 'standard', label: '標準' },
		{ value: 'gentle', label: '慎重（大量取得向け）' },
		{ value: 'custom', label: 'カスタム' },
	];

	function detectPacePreset(
		sMin: number,
		sMax: number,
		rMin: number,
		rMax: number,
	): 'standard' | 'gentle' | 'custom' {
		if (sMin === 1 && sMax === 3 && rMin === 2 && rMax === 5) {
			return 'standard';
		}
		if (sMin === 2 && sMax === 5 && rMin === 4 && rMax === 8) {
			return 'gentle';
		}
		return 'custom';
	}

	const TRASH_RETENTION_PRESETS = [7, 14, 30, 90] as const;
	const trashRetentionPresetOptions = [
		{ value: '7', label: '7日' },
		{ value: '14', label: '14日' },
		{ value: '30', label: '30日' },
		{ value: '90', label: '90日' },
		{ value: 'custom', label: 'カスタム' },
	];

	const trashScopeOptions = [
		{ value: 'auto', label: '自動除外のみ' },
		{ value: 'all', label: 'ゴミ箱すべて' },
	];

	function detectNumericPreset(
		value: number,
		presets: readonly number[],
	): string {
		return presets.includes(value) ? String(value) : 'custom';
	}

	let modelOpen = $state(false);
	let thresholdsOpen = $state(false);
	let validationOpen = $state(false);
	let importerOpen = $state(false);
	let uploadOpen = $state(false);
	let vectorIndexOpen = $state(false);
	let tagIndexOpen = $state(false);
	let trashOpen = $state(false);

	let realClsEnabled = $state(true);
	let realClsModelId = $state('deepghs/anime_real_cls');
	let realClsRevision = $state('main');
	let realClsVariantPreset = $state('mobilenetv3_v1.4_dist');
	let realClsCustomVariant = $state('mobilenetv3_v1.4_dist');
	let realClsThreshold = $state(0.5);
	let realClsManualUpload = $state(true);

	let clsEnabled = $state(true);
	let clsModelId = $state('deepghs/anime_classification');
	let clsRevision = $state('main');
	let clsVariantPreset = $state('mobilenetv3_v1.5_dist');
	let clsCustomVariant = $state('mobilenetv3_v1.5_dist');
	let clsNotPaintingThreshold = $state(0.5);
	let clsTagCategory = $state('meta');
	let clsTagPrefixPreset = $state('cls:');
	let clsTagCustomPrefix = $state('cls:');

	let importerEnabled = $state(true);
	let importerPacePreset = $state<'standard' | 'gentle' | 'custom'>('standard');
	let importerAdvancedOpen = $state(false);
	let importerMaxItemsPreset = $state('0');
	let importerMaxItemsCustom = $state('0');
	let importerAbortSkipsPreset = $state('5');
	let importerAbortSkipsCustom = $state('5');
	let importerSleepMin = $state(1);
	let importerSleepMax = $state(3);
	let importerSleepReqMin = $state(2);
	let importerSleepReqMax = $state(5);
	let importerTimeoutPreset = $state('0');
	let importerTimeoutCustom = $state('0');

	const importerPaceBinding = {
		get value() {
			return importerPacePreset;
		},
		set value(v: 'standard' | 'gentle' | 'custom') {
			applyPacePreset(v);
		},
	};

	function applyPacePreset(preset: 'standard' | 'gentle' | 'custom') {
		importerPacePreset = preset;
		if (preset === 'standard') {
			importerSleepMin = 1;
			importerSleepMax = 3;
			importerSleepReqMin = 2;
			importerSleepReqMax = 5;
		} else if (preset === 'gentle') {
			importerSleepMin = 2;
			importerSleepMax = 5;
			importerSleepReqMin = 4;
			importerSleepReqMax = 8;
		} else {
			importerAdvancedOpen = true;
		}
	}

	let trashAutoPurgeEnabled = $state(true);
	let trashRetentionPreset = $state('30');
	let trashRetentionCustom = $state('30');
	let trashScope = $state<'auto' | 'all'>('auto');
	let savingTrash = $state(false);
	let resettingTrash = $state(false);
	let resetTrashDialogOpen = $state(false);
	let trashError = $state('');

	let savingValidation = $state(false);
	let resettingValidation = $state(false);
	let savingImporter = $state(false);
	let resettingImporter = $state(false);
	let resetValidationDialogOpen = $state(false);
	let resetImporterDialogOpen = $state(false);
	let validationError = $state('');
	let importerError = $state('');

	let modelId = $state('');
	let modelRevision = $state('');
	let modelFile = $state('');
	let thresholds = $state<AdminTaggerThresholdsDTO>({
		general: null,
		character: null,
		copyright: null,
		style: null,
		meta: null,
		rating: null,
	});

	let selectedUploadPreset = $state<UploadPreset>('50');
	let customUploadMB = $state('50');

	let vectorIndexEnabled = $state(true);
	let vectorIntervalPreset = $state<VectorIntervalPreset>('360');
	let customVectorHours = $state('6');

	let tagIndexEnabled = $state(true);
	let tagIntervalPreset = $state<TagIntervalPreset>('1440');
	let customTagHours = $state('24');
	let tagIndexBundleURL = $state('');
	let tagIndexJaSupplementURL = $state('');

	let savingModel = $state(false);
	let savingThresholds = $state(false);
	let savingUpload = $state(false);
	let resettingUpload = $state(false);
	let savingVectorIndex = $state(false);
	let resettingVectorIndex = $state(false);
	let savingTagIndex = $state(false);
	let resettingTagIndex = $state(false);

	let resetModelDialogOpen = $state(false);
	let resetThresholdsDialogOpen = $state(false);
	let resetUploadDialogOpen = $state(false);
	let resetVectorIndexDialogOpen = $state(false);
	let resetTagIndexDialogOpen = $state(false);

	let modelError = $state('');
	let thresholdsError = $state('');
	let uploadError = $state('');
	let vectorIndexError = $state('');
	let tagIndexError = $state('');

	let effectiveUploadBytes = $derived.by(() => {
		if (selectedUploadPreset === 'custom') {
			const mb = Number(customUploadMB.trim());
			if (!Number.isFinite(mb) || mb <= 0) return null;
			return Math.round(mb * BYTES_PER_MB);
		}
		return Number(selectedUploadPreset) * BYTES_PER_MB;
	});

	let modelIsCustom = $derived.by(() => {
		if (!data) return false;
		return (
			data.tagger.model_id !== DEFAULT_MODEL_ID ||
			data.tagger.model_revision !== DEFAULT_MODEL_REVISION ||
			data.tagger.model_file !== DEFAULT_MODEL_FILE
		);
	});

	let modelDirty = $derived.by(() => {
		if (!data) return false;
		return (
			modelId.trim() !== data.tagger.model_id ||
			(modelRevision.trim() || DEFAULT_MODEL_REVISION) !==
				data.tagger.model_revision ||
			(modelFile.trim() || DEFAULT_MODEL_FILE) !== data.tagger.model_file
		);
	});

	let customThresholdCount = $derived.by(() => {
		return thresholdCategories.filter((cat) => thresholds[cat.key] !== null)
			.length;
	});

	let savedCustomThresholdCount = $derived.by(() => {
		if (!data) return 0;
		return thresholdCategories.filter(
			(cat) => data!.tagger.thresholds[cat.key] !== null,
		).length;
	});

	let thresholdsDirty = $derived.by(() => {
		if (!data) return false;
		return thresholdCategories.some(
			(cat) => thresholds[cat.key] !== data!.tagger.thresholds[cat.key],
		);
	});

	let uploadDirty = $derived.by(() => {
		if (!data) return false;
		if (effectiveUploadBytes === null) return true;
		return effectiveUploadBytes !== data.upload.max_upload_bytes;
	});

	let modelSummary = $derived.by(() => {
		if (!data) return '';
		const shortName =
			data.tagger.model_id.split('/').pop() || data.tagger.model_id;
		return `${shortName} · ${data.tagger.model_revision}`;
	});

	let thresholdsSummary = $derived.by(() => {
		if (thresholdsOpen) {
			return '上げるほど確実なタグのみ付与されます';
		}
		if (savedCustomThresholdCount === 0) {
			return 'すべて既定値';
		}
		return `カスタム ${savedCustomThresholdCount} 件`;
	});

	let uploadSummary = $derived.by(() => {
		if (!data) return '';
		return `${formatMB(data.upload.max_upload_bytes)} MB`;
	});

	let effectiveVectorMinutes = $derived.by(() => {
		if (vectorIntervalPreset === 'custom') {
			const h = Number(customVectorHours.trim());
			if (!Number.isFinite(h) || h <= 0) return null;
			return Math.max(1, Math.round(h * 60));
		}
		return Number(vectorIntervalPreset);
	});

	let vectorIndexDirty = $derived.by(() => {
		if (!data) return false;
		return (
			vectorIndexEnabled !== data.vector_index.enabled ||
			effectiveVectorMinutes !== data.vector_index.maintenance_interval_minutes
		);
	});

	let vectorIndexSummary = $derived.by(() => {
		if (!data) return '';
		return data.vector_index.enabled
			? `有効 · ${formatIntervalJa(data.vector_index.maintenance_interval_minutes)}`
			: '無効';
	});

	let effectiveTagMinutes = $derived.by(() => {
		if (tagIntervalPreset === 'custom') {
			const h = Number(customTagHours.trim());
			if (!Number.isFinite(h) || h <= 0) return null;
			return Math.max(1, Math.round(h * 60));
		}
		return Number(tagIntervalPreset);
	});

	let tagIndexDirty = $derived.by(() => {
		if (!data) return false;
		return (
			tagIndexEnabled !== data.tag_index.enabled ||
			effectiveTagMinutes !== data.tag_index.sync_interval_minutes ||
			tagIndexBundleURL.trim() !== data.tag_index.bundle_url ||
			tagIndexJaSupplementURL.trim() !== data.tag_index.ja_supplement_url
		);
	});

	let tagIndexSummary = $derived.by(() => {
		if (!data) return '';
		return data.tag_index.enabled
			? `有効 · ${formatIntervalJa(data.tag_index.sync_interval_minutes)}`
			: '無効';
	});

	function formatMB(bytes: number): string {
		const mb = Math.round((bytes / BYTES_PER_MB) * 100) / 100;
		return String(mb);
	}

	function detectPreset(bytes: number): UploadPreset {
		for (const mb of UPLOAD_PRESET_MB) {
			if (bytes === mb * BYTES_PER_MB) {
				return String(mb) as UploadPreset;
			}
		}
		return 'custom';
	}

	let effectiveRealClsVariant = $derived(
		realClsVariantPreset === 'custom'
			? realClsCustomVariant.trim()
			: realClsVariantPreset,
	);
	let effectiveClsVariant = $derived(
		clsVariantPreset === 'custom' ? clsCustomVariant.trim() : clsVariantPreset,
	);
	let effectiveClsTagPrefix = $derived(
		clsTagPrefixPreset === 'custom'
			? clsTagCustomPrefix.trim()
			: clsTagPrefixPreset,
	);

	let effectiveImporterMaxItems = $derived.by(() => {
		if (importerMaxItemsPreset === 'custom') {
			const n = Number(importerMaxItemsCustom.trim());
			if (!Number.isFinite(n) || n < 0) return null;
			return Math.round(n);
		}
		return Number(importerMaxItemsPreset);
	});

	let effectiveImporterAbortSkips = $derived.by(() => {
		if (importerAbortSkipsPreset === 'custom') {
			const n = Number(importerAbortSkipsCustom.trim());
			if (!Number.isFinite(n) || n < 0) return null;
			return Math.round(n);
		}
		return Number(importerAbortSkipsPreset);
	});

	let effectiveImporterTimeoutMin = $derived.by(() => {
		if (importerTimeoutPreset === 'custom') {
			const n = Number(importerTimeoutCustom.trim());
			if (!Number.isFinite(n) || n < 0 || n > 1440) return null;
			return Math.round(n);
		}
		return Number(importerTimeoutPreset);
	});

	let sleepSliderMax = $derived(Math.max(15, Math.ceil(importerSleepMax)));
	let sleepReqSliderMax = $derived(
		Math.max(20, Math.ceil(importerSleepReqMax)),
	);

	let validationDirty = $derived.by(() => {
		if (!data) return false;
		const rc = data.validation.real_cls;
		const cl = data.validation.classification;
		return (
			realClsEnabled !== rc.enabled ||
			effectiveRealClsVariant !== rc.model_variant ||
			realClsThreshold !== rc.real_threshold ||
			realClsManualUpload !== rc.run_on_manual_upload ||
			clsEnabled !== cl.enabled ||
			effectiveClsVariant !== cl.model_variant ||
			clsNotPaintingThreshold !== cl.not_painting_threshold ||
			clsTagCategory !== cl.tag_category ||
			effectiveClsTagPrefix !== cl.tag_prefix
		);
	});

	let importerDirty = $derived.by(() => {
		if (!data) return false;
		const im = data.importer;
		const sMin = Math.min(importerSleepMin, importerSleepMax);
		const sMax = Math.max(importerSleepMin, importerSleepMax);
		const rMin = Math.min(importerSleepReqMin, importerSleepReqMax);
		const rMax = Math.max(importerSleepReqMin, importerSleepReqMax);
		return (
			importerEnabled !== im.enabled ||
			effectiveImporterMaxItems !== im.default_max_items_per_run ||
			effectiveImporterAbortSkips !== im.default_abort_after_skips ||
			sMin !== im.default_sleep_min_sec ||
			sMax !== im.default_sleep_max_sec ||
			rMin !== im.default_sleep_request_min_sec ||
			rMax !== im.default_sleep_request_max_sec ||
			effectiveImporterTimeoutMin !== im.run_timeout_minutes
		);
	});

	let effectiveTrashRetentionDays = $derived.by(() => {
		if (trashRetentionPreset === 'custom') {
			const n = Number(trashRetentionCustom.trim());
			if (!Number.isFinite(n) || n < 1 || n > 3650) return null;
			return Math.round(n);
		}
		return Number(trashRetentionPreset);
	});

	let trashDirty = $derived.by(() => {
		if (!data) return false;
		return (
			trashAutoPurgeEnabled !== data.trash.auto_purge_enabled ||
			effectiveTrashRetentionDays !== data.trash.retention_days ||
			trashScope !== data.trash.scope
		);
	});

	let trashSummary = $derived.by(() => {
		if (!data) return '';
		if (!data.trash.auto_purge_enabled) return '無効';
		const scopeLabel =
			data.trash.scope === 'all' ? 'ゴミ箱すべて' : '自動除外のみ';
		return `有効 · ${data.trash.retention_days}日経過で削除（${scopeLabel}）`;
	});

	let validationSummary = $derived.by(() => {
		if (!data) return '';
		const rc = data.validation.real_cls;
		const cl = data.validation.classification;
		const rcText = rc.enabled ? `${rc.model_variant} (≥${rc.real_threshold.toFixed(2)})` : '無効';
		const clText = cl.enabled ? `${cl.model_variant} (≥${cl.not_painting_threshold.toFixed(2)})` : '無効';
		return `実写: ${rcText} · 種別: ${clText}`;
	});

	let importerSummary = $derived.by(() => {
		if (!data) return '';
		const maxText =
			data.importer.default_max_items_per_run > 0
				? `上限 ${data.importer.default_max_items_per_run} 件`
				: '上限なし';
		const abortText =
			data.importer.default_abort_after_skips > 0
				? `重複 ${data.importer.default_abort_after_skips} 件で終了`
				: '重複終了オフ';
		return data.importer.enabled
			? `有効 · ${maxText} · ${abortText}`
			: '無効';
	});

	function applyResponse(resp: AdminSettingsResponse) {
		data = resp;
		modelId = resp.tagger.model_id;
		modelRevision = resp.tagger.model_revision;
		modelFile = resp.tagger.model_file;
		thresholds = {
			general: resp.tagger.thresholds.general,
			character: resp.tagger.thresholds.character,
			copyright: resp.tagger.thresholds.copyright,
			style: resp.tagger.thresholds.style,
			meta: resp.tagger.thresholds.meta,
			rating: resp.tagger.thresholds.rating,
		};
		selectedUploadPreset = detectPreset(resp.upload.max_upload_bytes);
		customUploadMB = formatMB(resp.upload.max_upload_bytes);
		vectorIndexEnabled = resp.vector_index.enabled;
		vectorIntervalPreset = detectVectorPreset(
			resp.vector_index.maintenance_interval_minutes,
		);
		customVectorHours = String(
			Math.round((resp.vector_index.maintenance_interval_minutes / 60) * 100) /
				100,
		);
		tagIndexEnabled = resp.tag_index.enabled;
		tagIntervalPreset = detectTagPreset(resp.tag_index.sync_interval_minutes);
		customTagHours = String(
			Math.round((resp.tag_index.sync_interval_minutes / 60) * 100) / 100,
		);
		tagIndexBundleURL = resp.tag_index.bundle_url;
		tagIndexJaSupplementURL = resp.tag_index.ja_supplement_url;

		realClsEnabled = resp.validation.real_cls.enabled;
		realClsModelId = resp.validation.real_cls.model_id;
		realClsRevision = resp.validation.real_cls.model_revision;
		realClsVariantPreset = realClsVariantOptions.some(
			(o) => o.value === resp.validation.real_cls.model_variant,
		)
			? resp.validation.real_cls.model_variant
			: 'custom';
		realClsCustomVariant = resp.validation.real_cls.model_variant;
		realClsThreshold = resp.validation.real_cls.real_threshold;
		realClsManualUpload = resp.validation.real_cls.run_on_manual_upload;

		clsEnabled = resp.validation.classification.enabled;
		clsModelId = resp.validation.classification.model_id;
		clsRevision = resp.validation.classification.model_revision;
		clsVariantPreset = clsVariantOptions.some(
			(o) => o.value === resp.validation.classification.model_variant,
		)
			? resp.validation.classification.model_variant
			: 'custom';
		clsCustomVariant = resp.validation.classification.model_variant;
		clsNotPaintingThreshold = resp.validation.classification.not_painting_threshold;
		clsTagCategory = resp.validation.classification.tag_category;
		clsTagPrefixPreset =
			resp.validation.classification.tag_prefix === 'cls:' ||
			resp.validation.classification.tag_prefix === ''
				? resp.validation.classification.tag_prefix
				: 'custom';
		clsTagCustomPrefix = resp.validation.classification.tag_prefix;

		importerEnabled = resp.importer.enabled;
		importerMaxItemsPreset = detectNumericPreset(
			resp.importer.default_max_items_per_run,
			MAX_ITEMS_PRESETS,
		);
		importerMaxItemsCustom = String(resp.importer.default_max_items_per_run);
		importerAbortSkipsPreset = detectNumericPreset(
			resp.importer.default_abort_after_skips,
			ABORT_SKIPS_PRESETS,
		);
		importerAbortSkipsCustom = String(resp.importer.default_abort_after_skips);
		importerSleepMin = resp.importer.default_sleep_min_sec;
		importerSleepMax = resp.importer.default_sleep_max_sec;
		importerSleepReqMin = resp.importer.default_sleep_request_min_sec;
		importerSleepReqMax = resp.importer.default_sleep_request_max_sec;
		importerPacePreset = detectPacePreset(
			resp.importer.default_sleep_min_sec,
			resp.importer.default_sleep_max_sec,
			resp.importer.default_sleep_request_min_sec,
			resp.importer.default_sleep_request_max_sec,
		);
		importerTimeoutPreset = detectNumericPreset(
			resp.importer.run_timeout_minutes,
			TIMEOUT_PRESETS,
		);
		importerTimeoutCustom = String(resp.importer.run_timeout_minutes);

		trashAutoPurgeEnabled = resp.trash.auto_purge_enabled;
		trashRetentionPreset = detectNumericPreset(
			resp.trash.retention_days,
			TRASH_RETENTION_PRESETS,
		);
		trashRetentionCustom = String(resp.trash.retention_days);
		trashScope = resp.trash.scope === 'all' ? 'all' : 'auto';
	}

	function handleApiError(err: unknown, fallback: string): string {
		if (err instanceof ApiError) {
			if (err.status === 401) {
				auth.clearSession();
				void goto('/login', { replaceState: true });
				return '';
			}
			return err.detail || fallback;
		}
		return fallback;
	}

	async function loadSettings() {
		loading = true;
		loadError = '';
		try {
			const resp = await getAdminSettings();
			applyResponse(resp);
		} catch (err: unknown) {
			loadError = handleApiError(err, '設定の読み込みに失敗しました');
		} finally {
			loading = false;
		}
	}

	onMount(() => {
		void loadSettings();
	});

	function setThreshold(key: ThresholdKey, value: number) {
		const rounded = Math.round(value * 100) / 100;
		thresholds = {
			...thresholds,
			[key]: rounded,
		};
	}

	function resetThresholdToDefault(key: ThresholdKey) {
		thresholds = {
			...thresholds,
			[key]: null,
		};
	}

	async function saveModel() {
		if (savingModel || !data) return;
		modelError = '';
		const trimmedModelId = modelId.trim();
		if (!trimmedModelId) {
			modelError = 'モデル ID は必須です';
			return;
		}

		savingModel = true;
		try {
			const resp = await updateAdminTaggerSettings({
				model_id: trimmedModelId,
				model_revision: modelRevision.trim(),
				model_file: modelFile.trim(),
				thresholds: data.tagger.thresholds,
			});
			applyResponse(resp);
			toast.show('AIモデル設定を保存しました');
		} catch (err: unknown) {
			modelError = handleApiError(err, 'AIモデル設定の保存に失敗しました');
		} finally {
			savingModel = false;
		}
	}

	async function confirmResetModel() {
		if (savingModel || !data) return;
		savingModel = true;
		modelError = '';
		try {
			const resp = await updateAdminTaggerSettings({
				model_id: DEFAULT_MODEL_ID,
				model_revision: DEFAULT_MODEL_REVISION,
				model_file: DEFAULT_MODEL_FILE,
				thresholds: data.tagger.thresholds,
			});
			applyResponse(resp);
			resetModelDialogOpen = false;
			toast.show('AIモデル設定をデフォルトに戻しました');
		} catch (err: unknown) {
			modelError = handleApiError(err, 'AIモデル設定のリセットに失敗しました');
		} finally {
			savingModel = false;
		}
	}

	async function saveThresholds() {
		if (savingThresholds || !data) return;
		thresholdsError = '';
		savingThresholds = true;
		try {
			const resp = await updateAdminTaggerSettings({
				model_id: data.tagger.model_id,
				model_revision: data.tagger.model_revision,
				model_file: data.tagger.model_file,
				thresholds,
			});
			applyResponse(resp);
			toast.show('検出のしきい値を保存しました');
		} catch (err: unknown) {
			thresholdsError = handleApiError(
				err,
				'検出のしきい値の保存に失敗しました',
			);
		} finally {
			savingThresholds = false;
		}
	}

	async function confirmResetThresholds() {
		if (savingThresholds || !data) return;
		savingThresholds = true;
		thresholdsError = '';
		try {
			const resp = await updateAdminTaggerSettings({
				model_id: data.tagger.model_id,
				model_revision: data.tagger.model_revision,
				model_file: data.tagger.model_file,
				thresholds: {
					general: null,
					character: null,
					copyright: null,
					style: null,
					meta: null,
					rating: null,
				},
			});
			applyResponse(resp);
			resetThresholdsDialogOpen = false;
			toast.show('検出のしきい値をすべて既定値に戻しました');
		} catch (err: unknown) {
			thresholdsError = handleApiError(
				err,
				'検出のしきい値のリセットに失敗しました',
			);
		} finally {
			savingThresholds = false;
		}
	}

	async function saveUpload() {
		if (savingUpload) return;
		uploadError = '';
		const bytes = effectiveUploadBytes;
		if (bytes === null || bytes <= 0) {
			uploadError = 'アップロード上限は 0 より大きい数値 (MB) で入力してください';
			return;
		}

		savingUpload = true;
		try {
			const resp = await updateAdminUploadSettings({
				max_upload_bytes: bytes,
			});
			applyResponse(resp);
			toast.show('アップロード上限を保存しました');
		} catch (err: unknown) {
			uploadError = handleApiError(err, 'アップロード上限の保存に失敗しました');
		} finally {
			savingUpload = false;
		}
	}

	async function confirmResetUpload() {
		if (resettingUpload) return;
		resettingUpload = true;
		uploadError = '';
		try {
			const resp = await resetAdminUploadSettings();
			applyResponse(resp);
			resetUploadDialogOpen = false;
			toast.show('アップロード上限をデフォルトに戻しました');
		} catch (err: unknown) {
			uploadError = handleApiError(
				err,
				'アップロード上限のリセットに失敗しました',
			);
		} finally {
			resettingUpload = false;
		}
	}

	async function saveVectorIndex() {
		if (savingVectorIndex) return;
		vectorIndexError = '';
		const minutes = effectiveVectorMinutes;
		if (minutes === null || minutes < 1) {
			vectorIndexError = '実行間隔は 0 より大きい数値（時間）で入力してください';
			return;
		}
		savingVectorIndex = true;
		try {
			const resp = await updateAdminVectorIndexSettings({
				enabled: vectorIndexEnabled,
				maintenance_interval_minutes: minutes,
			});
			applyResponse(resp);
			toast.show('類似検索インデックス設定を保存しました');
		} catch (err: unknown) {
			vectorIndexError = handleApiError(
				err,
				'類似検索インデックス設定の保存に失敗しました',
			);
		} finally {
			savingVectorIndex = false;
		}
	}

	async function confirmResetVectorIndex() {
		if (resettingVectorIndex) return;
		resettingVectorIndex = true;
		vectorIndexError = '';
		try {
			const resp = await resetAdminVectorIndexSettings();
			applyResponse(resp);
			resetVectorIndexDialogOpen = false;
			toast.show('類似検索インデックス設定をデフォルトに戻しました');
		} catch (err: unknown) {
			vectorIndexError = handleApiError(
				err,
				'類似検索インデックス設定のリセットに失敗しました',
			);
		} finally {
			resettingVectorIndex = false;
		}
	}

	async function saveTagIndex() {
		if (savingTagIndex) return;
		tagIndexError = '';
		const minutes = effectiveTagMinutes;
		if (minutes === null || minutes < 1) {
			tagIndexError = '同期間隔は 0 より大きい数値（時間）で入力してください';
			return;
		}
		savingTagIndex = true;
		try {
			const resp = await updateAdminTagIndexSettings({
				enabled: tagIndexEnabled,
				sync_interval_minutes: minutes,
				bundle_url: tagIndexBundleURL.trim(),
				ja_supplement_url: tagIndexJaSupplementURL.trim(),
			});
			applyResponse(resp);
			toast.show('タグ翻訳・エイリアス設定を保存しました');
		} catch (err: unknown) {
			tagIndexError = handleApiError(
				err,
				'タグ翻訳・エイリアス設定の保存に失敗しました',
			);
		} finally {
			savingTagIndex = false;
		}
	}

	async function confirmResetTagIndex() {
		if (resettingTagIndex) return;
		resettingTagIndex = true;
		tagIndexError = '';
		try {
			const resp = await resetAdminTagIndexSettings();
			applyResponse(resp);
			resetTagIndexDialogOpen = false;
			toast.show('タグ翻訳・エイリアス設定をデフォルトに戻しました');
		} catch (err: unknown) {
			tagIndexError = handleApiError(
				err,
				'タグ翻訳・エイリアス設定のリセットに失敗しました',
			);
		} finally {
			resettingTagIndex = false;
		}
	}

	async function saveValidation() {
		if (savingValidation || !data) return;
		validationError = '';
		if (!effectiveRealClsVariant || !effectiveClsVariant) {
			validationError = 'モデルバリアント名は必須です';
			return;
		}
		savingValidation = true;
		try {
			const resp = await updateAdminValidationSettings({
				real_cls: {
					enabled: realClsEnabled,
					model_id: realClsModelId.trim(),
					model_revision: realClsRevision.trim(),
					model_variant: effectiveRealClsVariant,
					real_threshold: realClsThreshold,
					run_on_manual_upload: realClsManualUpload,
				},
				classification: {
					enabled: clsEnabled,
					model_id: clsModelId.trim(),
					model_revision: clsRevision.trim(),
					model_variant: effectiveClsVariant,
					not_painting_threshold: clsNotPaintingThreshold,
					tag_category: clsTagCategory.trim() || 'meta',
					tag_prefix: effectiveClsTagPrefix,
				},
			});
			applyResponse(resp);
			toast.show('画像の自動仕分け・除外設定を保存しました');
		} catch (err: unknown) {
			validationError = handleApiError(err, '設定の保存に失敗しました');
		} finally {
			savingValidation = false;
		}
	}

	async function confirmResetValidation() {
		if (resettingValidation) return;
		resettingValidation = true;
		validationError = '';
		try {
			const resp = await resetAdminValidationSettings();
			applyResponse(resp);
			resetValidationDialogOpen = false;
			toast.show('画像の自動仕分け・除外設定を既定値に戻しました');
		} catch (err: unknown) {
			validationError = handleApiError(err, 'リセットに失敗しました');
		} finally {
			resettingValidation = false;
		}
	}

	async function saveImporter() {
		if (savingImporter || !data) return;
		importerError = '';
		const maxItems = effectiveImporterMaxItems;
		const abortSkips = effectiveImporterAbortSkips;
		const timeoutMin = effectiveImporterTimeoutMin;
		if (maxItems === null) {
			importerError = '1回の取得上限は 0 以上の数値で入力してください';
			return;
		}
		if (abortSkips === null) {
			importerError = '重複時の終了件数は 0 以上の数値で入力してください';
			return;
		}
		if (timeoutMin === null) {
			importerError = 'タイムアウトは 0（無制限）〜 1440 分の範囲で入力してください';
			return;
		}
		const sleepMin = Math.max(0, Math.min(importerSleepMin, importerSleepMax));
		const sleepMax = Math.max(sleepMin, importerSleepMax);
		const sleepReqMin = Math.max(
			0,
			Math.min(importerSleepReqMin, importerSleepReqMax),
		);
		const sleepReqMax = Math.max(sleepReqMin, importerSleepReqMax);

		savingImporter = true;
		try {
			const resp = await updateAdminImporterSettings({
				enabled: importerEnabled,
				default_max_items_per_run: maxItems,
				default_abort_after_skips: abortSkips,
				default_sleep_min_sec: sleepMin,
				default_sleep_max_sec: sleepMax,
				default_sleep_request_min_sec: sleepReqMin,
				default_sleep_request_max_sec: sleepReqMax,
				run_timeout_minutes: timeoutMin,
				site_configs: data.importer.site_configs,
			});
			applyResponse(resp);
			toast.show('URL 取り込み設定を保存しました');
		} catch (err: unknown) {
			importerError = handleApiError(err, 'URL 取り込み設定の保存に失敗しました');
		} finally {
			savingImporter = false;
		}
	}

	async function confirmResetImporter() {
		if (resettingImporter) return;
		resettingImporter = true;
		importerError = '';
		try {
			const resp = await resetAdminImporterSettings();
			applyResponse(resp);
			resetImporterDialogOpen = false;
			toast.show('URL 取り込み設定を既定値に戻しました');
		} catch (err: unknown) {
			importerError = handleApiError(err, 'リセットに失敗しました');
		} finally {
			resettingImporter = false;
		}
	}

	async function saveTrash() {
		if (savingTrash) return;
		trashError = '';
		const days = effectiveTrashRetentionDays;
		if (days === null) {
			trashError = '保持期間は 1〜3650 日の範囲で入力してください';
			return;
		}
		savingTrash = true;
		try {
			const resp = await updateAdminTrashSettings({
				auto_purge_enabled: trashAutoPurgeEnabled,
				retention_days: days,
				scope: trashScope,
			});
			applyResponse(resp);
			toast.show('ゴミ箱の自動削除設定を保存しました');
		} catch (err: unknown) {
			trashError = handleApiError(err, 'ゴミ箱の自動削除設定の保存に失敗しました');
		} finally {
			savingTrash = false;
		}
	}

	async function confirmResetTrash() {
		if (resettingTrash) return;
		resettingTrash = true;
		trashError = '';
		try {
			const resp = await resetAdminTrashSettings();
			applyResponse(resp);
			resetTrashDialogOpen = false;
			toast.show('ゴミ箱の自動削除設定を既定値に戻しました');
		} catch (err: unknown) {
			trashError = handleApiError(err, 'リセットに失敗しました');
		} finally {
			resettingTrash = false;
		}
	}
</script>

<div class="settings-page">
	{#if loading && !data}
		<div class="state-loading">
			<LoadingIndicator contained aria-label="システム設定を読み込み中" />
		</div>
	{:else if loadError && !data}
		<div class="state-error" role="alert">
			<p class="error-text">{loadError}</p>
			<Button variant="text" size="s" type="button" onclick={loadSettings}>
				再試行
			</Button>
		</div>
	{:else if data}
		{#if data.embedding_status.needs_retag}
			<Card variant="filled">
				<div class="warning-card" role="status">
					<Icon>warning</Icon>
					<div class="warning-body">
						<p class="warning-title">埋め込みモデルの不一致が検出されました</p>
						<p class="warning-desc">
							保存済みの埋め込み {data.embedding_status.total_count} 件のうち
							<strong>{data.embedding_status.mismatch_count} 件</strong>が現在のモデル（<code>{data.embedding_status.current_model_id}</code>）以外で生成されています。類似検索の精度を保つため、再タグ付けを実行してください。
						</p>
						<div class="warning-meta">
							既存モデル: {data.embedding_status.model_ids.join(', ')}
						</div>
						<div class="warning-actions">
							<Button variant="tonal" size="s" href="/admin/jobs">
								ジョブ管理で再タグ付け
							</Button>
						</div>
					</div>
				</div>
			</Card>
		{/if}

		<!-- AIモデル -->
		<section class="accordion-card" aria-labelledby="model-heading">
			<button
				type="button"
				class="accordion-trigger"
				aria-expanded={modelOpen}
				aria-controls="model-panel"
				onclick={() => {
					modelOpen = !modelOpen;
				}}
			>
				<span class="trigger-icon" aria-hidden="true">
					<Icon>memory</Icon>
				</span>
				<span class="trigger-text">
					<span id="model-heading" class="trigger-title">AIモデル</span>
					<span class="trigger-subtitle">{modelSummary}</span>
				</span>
				{#if modelIsCustom}
					<span class="source-badge is-custom">カスタム</span>
				{/if}
				<span class="trigger-chevron" class:is-open={modelOpen} aria-hidden="true">
					<Icon>expand_more</Icon>
				</span>
			</button>

			{#if modelOpen}
				<div
					id="model-panel"
					class="accordion-panel"
					transition:slide={{ duration: 220 }}
				>
					<div class="model-fields">
						<TextField
							label="モデル ID"
							variant="filled"
							bind:value={modelId}
						/>
						<div class="two-col">
							<TextField
								label="リビジョン"
								variant="filled"
								bind:value={modelRevision}
							/>
							<TextField
								label="モデルファイル"
								variant="filled"
								bind:value={modelFile}
							/>
						</div>
					</div>

					{#if modelError}
						<p class="error-text" role="alert">{modelError}</p>
					{/if}

					<div class="action-row">
						<Button
							variant="text"
							type="button"
							disabled={savingModel || !modelIsCustom}
							onclick={() => {
								resetModelDialogOpen = true;
							}}
						>
							デフォルトに戻す
						</Button>
						<Button
							variant="filled"
							type="button"
							loading={savingModel}
							disabled={!modelDirty}
							onclick={saveModel}
						>
							保存
						</Button>
					</div>
				</div>
			{/if}
		</section>

		<!-- 検出のしきい値 -->
		<section class="accordion-card" aria-labelledby="thresholds-heading">
			<button
				type="button"
				class="accordion-trigger"
				aria-expanded={thresholdsOpen}
				aria-controls="thresholds-panel"
				onclick={() => {
					thresholdsOpen = !thresholdsOpen;
				}}
			>
				<span class="trigger-icon" aria-hidden="true">
					<Icon>tune</Icon>
				</span>
				<span class="trigger-text">
					<span id="thresholds-heading" class="trigger-title">検出のしきい値</span>
					<span class="trigger-subtitle">{thresholdsSummary}</span>
				</span>
				{#if savedCustomThresholdCount > 0}
					<span class="source-badge is-custom">カスタム</span>
				{/if}
				<span class="trigger-chevron" class:is-open={thresholdsOpen} aria-hidden="true">
					<Icon>expand_more</Icon>
				</span>
			</button>

			{#if thresholdsOpen}
				<div
					id="thresholds-panel"
					class="accordion-panel"
					transition:slide={{ duration: 220 }}
				>
					<div class="threshold-list">
						{#each thresholdCategories as cat (cat.key)}
							{@const rawVal = thresholds[cat.key]}
							{@const isDefaultVal = rawVal === null || rawVal === undefined}
							<div class="threshold-row">
								<span class="threshold-label">{cat.label}</span>
								<div class="threshold-slider">
									<Slider
										size="s"
										min={0.05}
										max={0.95}
										step={0.01}
										value={isDefaultVal ? DEFAULT_DISPLAY_THRESHOLD : rawVal}
										aria-label={cat.label}
										format={(v) => v.toFixed(2)}
										oninput={(e) => {
											const next = Number(
												(e.currentTarget as HTMLInputElement).value,
											);
											if (Number.isFinite(next)) {
												setThreshold(cat.key, next);
											}
										}}
									/>
								</div>
								<div class="threshold-actions">
									{#if isDefaultVal}
										<span class="threshold-value is-default">
											既定 ({DEFAULT_DISPLAY_THRESHOLD.toFixed(2)})
										</span>
									{:else}
										<IconButton
											size="xs"
											variant="text"
											type="button"
											aria-label="{cat.label}のしきい値を既定値に戻す"
											title="既定値に戻す"
											onclick={() => resetThresholdToDefault(cat.key)}
										>
											<Icon>restart_alt</Icon>
										</IconButton>
										<span class="threshold-value is-custom">
											{rawVal.toFixed(2)}
										</span>
									{/if}
								</div>
							</div>
						{/each}
					</div>

					{#if thresholdsError}
						<p class="error-text" role="alert">{thresholdsError}</p>
					{/if}

					<div class="action-row">
						<Button
							variant="text"
							type="button"
							disabled={savingThresholds ||
								(savedCustomThresholdCount === 0 && customThresholdCount === 0)}
							onclick={() => {
								resetThresholdsDialogOpen = true;
							}}
						>
							デフォルトに戻す
						</Button>
						<Button
							variant="filled"
							type="button"
							loading={savingThresholds}
							disabled={!thresholdsDirty}
							onclick={saveThresholds}
						>
							保存
						</Button>
					</div>
				</div>
			{/if}
		</section>

		<!-- 画像の自動仕分け・除外 -->
		<section class="accordion-card" aria-labelledby="validation-heading">
			<button
				type="button"
				class="accordion-trigger"
				aria-expanded={validationOpen}
				aria-controls="validation-panel"
				onclick={() => {
					validationOpen = !validationOpen;
				}}
			>
				<span class="trigger-icon" aria-hidden="true">
					<Icon>filter_alt</Icon>
				</span>
				<span class="trigger-text">
					<span id="validation-heading" class="trigger-title">画像の自動仕分け・除外</span>
					<span class="trigger-subtitle">{validationSummary}</span>
				</span>
				{#if !data.validation.is_default}
					<span class="source-badge is-custom">カスタム</span>
				{/if}
				<span class="trigger-chevron" class:is-open={validationOpen} aria-hidden="true">
					<Icon>expand_more</Icon>
				</span>
			</button>

			{#if validationOpen}
				<div
					id="validation-panel"
					class="accordion-panel"
					transition:slide={{ duration: 220 }}
				>
					<div class="switch-row">
						<span class="switch-label">実写画像の自動除外</span>
						<Switch bind:selected={realClsEnabled} aria-label="実写画像の自動除外を有効化" />
					</div>

					<div class="field-group-label">実写判定モデル</div>
					<div class="upload-selector-desktop">
						<SegmentedButton
							name="real-cls-variant"
							options={realClsVariantOptions}
							bind:group={realClsVariantPreset}
						/>
					</div>
					<div
						class="upload-selector-mobile"
						role="radiogroup"
						aria-label="実写判定モデル"
					>
						{#each realClsVariantOptions as opt (opt.value)}
							{@const isSelected = realClsVariantPreset === opt.value}
							<Button
								size="s"
								shape="round"
								variant={isSelected ? 'tonal' : 'outlined'}
								role="radio"
								aria-checked={isSelected}
								type="button"
								onclick={() => {
									realClsVariantPreset = opt.value;
								}}
							>
								{opt.label}
							</Button>
						{/each}
					</div>
					{#if realClsVariantPreset === 'custom'}
						<div class="custom-upload-field">
							<TextField label="モデル名（カスタム）" variant="filled" bind:value={realClsCustomVariant} />
						</div>
					{/if}

					<div class="threshold-row">
						<span class="threshold-label">実写除外のしきい値</span>
						<div class="threshold-slider">
							<Slider
								size="s"
								min={0.1}
								max={0.95}
								step={0.01}
								value={realClsThreshold}
								aria-label="実写除外のしきい値"
								format={(v) => v.toFixed(2)}
								oninput={(e) => {
									const next = Number((e.currentTarget as HTMLInputElement).value);
									if (Number.isFinite(next)) realClsThreshold = Math.round(next * 100) / 100;
								}}
							/>
						</div>
						<div class="threshold-actions">
							<span class="threshold-value is-custom">{realClsThreshold.toFixed(2)}</span>
						</div>
					</div>

					<div class="switch-row">
						<span class="switch-label">手動アップロード時に判定</span>
						<Switch bind:selected={realClsManualUpload} aria-label="手動アップロード時に実写判定を行う" />
					</div>

					<Divider />

					<div class="switch-row">
						<span class="switch-label">イラスト種別の自動分類と対象外除外</span>
						<Switch bind:selected={clsEnabled} aria-label="イラスト種別の自動分類を有効化" />
					</div>

					<div class="field-group-label">種別分類モデル</div>
					<div class="upload-selector-desktop">
						<SegmentedButton
							name="cls-variant"
							options={clsVariantOptions}
							bind:group={clsVariantPreset}
						/>
					</div>
					<div
						class="upload-selector-mobile"
						role="radiogroup"
						aria-label="種別分類モデル"
					>
						{#each clsVariantOptions as opt (opt.value)}
							{@const isSelected = clsVariantPreset === opt.value}
							<Button
								size="s"
								shape="round"
								variant={isSelected ? 'tonal' : 'outlined'}
								role="radio"
								aria-checked={isSelected}
								type="button"
								onclick={() => {
									clsVariantPreset = opt.value;
								}}
							>
								{opt.label}
							</Button>
						{/each}
					</div>
					{#if clsVariantPreset === 'custom'}
						<div class="custom-upload-field">
							<TextField label="モデル名（カスタム）" variant="filled" bind:value={clsCustomVariant} />
						</div>
					{/if}

					<div class="threshold-row">
						<span class="threshold-label">対象外除外のしきい値</span>
						<div class="threshold-slider">
							<Slider
								size="s"
								min={0.1}
								max={0.95}
								step={0.01}
								value={clsNotPaintingThreshold}
								aria-label="対象外除外のしきい値"
								format={(v) => v.toFixed(2)}
								oninput={(e) => {
									const next = Number((e.currentTarget as HTMLInputElement).value);
									if (Number.isFinite(next)) clsNotPaintingThreshold = Math.round(next * 100) / 100;
								}}
							/>
						</div>
						<div class="threshold-actions">
							<span class="threshold-value is-custom">{clsNotPaintingThreshold.toFixed(2)}</span>
						</div>
					</div>

					<Select
						variant="filled"
						label="分類タグのカテゴリ"
						options={tagCategoryOptions}
						bind:value={clsTagCategory}
					/>

					<div class="field-group-label">分類タグの接頭辞</div>
					<div class="upload-selector-desktop">
						<SegmentedButton
							name="cls-tag-prefix"
							options={clsTagPrefixOptions}
							bind:group={clsTagPrefixPreset}
						/>
					</div>
					<div
						class="upload-selector-mobile"
						role="radiogroup"
						aria-label="分類タグの接頭辞"
					>
						{#each clsTagPrefixOptions as opt (opt.value)}
							{@const isSelected = clsTagPrefixPreset === opt.value}
							<Button
								size="s"
								shape="round"
								variant={isSelected ? 'tonal' : 'outlined'}
								role="radio"
								aria-checked={isSelected}
								type="button"
								onclick={() => {
									clsTagPrefixPreset = opt.value;
								}}
							>
								{opt.label}
							</Button>
						{/each}
					</div>
					{#if clsTagPrefixPreset === 'custom'}
						<div class="custom-upload-field">
							<TextField
								label="接頭辞（カスタム）"
								variant="filled"
								bind:value={clsTagCustomPrefix}
								supportingText="例: cls:"
							/>
						</div>
					{/if}

					{#if validationError}
						<p class="error-text" role="alert">{validationError}</p>
					{/if}

					<div class="action-row">
						<Button
							variant="text"
							type="button"
							disabled={savingValidation || resettingValidation || data.validation.is_default}
							onclick={() => { resetValidationDialogOpen = true; }}
						>
							デフォルトに戻す
						</Button>
						<Button
							variant="filled"
							type="button"
							loading={savingValidation}
							disabled={resettingValidation || !validationDirty}
							onclick={saveValidation}
						>
							保存
						</Button>
					</div>
				</div>
			{/if}
		</section>

		<!-- URL 取り込み -->
		<section class="accordion-card" aria-labelledby="importer-heading">
			<button
				type="button"
				class="accordion-trigger"
				aria-expanded={importerOpen}
				aria-controls="importer-panel"
				onclick={() => {
					importerOpen = !importerOpen;
				}}
			>
				<span class="trigger-icon" aria-hidden="true">
					<Icon>cloud_download</Icon>
				</span>
				<span class="trigger-text">
					<span id="importer-heading" class="trigger-title">URL 取り込み</span>
					<span class="trigger-subtitle">{importerSummary}</span>
				</span>
				{#if !data.importer.is_default}
					<span class="source-badge is-custom">カスタム</span>
				{/if}
				<span class="trigger-chevron" class:is-open={importerOpen} aria-hidden="true">
					<Icon>expand_more</Icon>
				</span>
			</button>

			{#if importerOpen}
				<div
					id="importer-panel"
					class="accordion-panel"
					transition:slide={{ duration: 220 }}
				>
					<div class="switch-row">
						<span class="switch-label">URL からの取り込みを有効化</span>
						<Switch bind:selected={importerEnabled} aria-label="URLからの取り込みを有効化" />
					</div>

					<div class="field-group-label">取り込みペース（レート制限対策）</div>
					<div class="upload-selector-desktop">
						<SegmentedButton
							name="importer-pace"
							options={pacePresetOptions}
							bind:group={importerPaceBinding.value}
						/>
					</div>
					<div
						class="upload-selector-mobile"
						role="radiogroup"
						aria-label="取り込みペース"
					>
						{#each pacePresetOptions as opt (opt.value)}
							{@const isSelected = importerPacePreset === opt.value}
							<Button
								size="s"
								shape="round"
								variant={isSelected ? 'tonal' : 'outlined'}
								role="radio"
								aria-checked={isSelected}
								type="button"
								onclick={() => applyPacePreset(opt.value as 'standard' | 'gentle' | 'custom')}
							>
								{opt.label}
							</Button>
						{/each}
					</div>
					<p class="field-hint">
						画像ごと {Math.min(importerSleepMin, importerSleepMax).toFixed(1)}〜{Math.max(importerSleepMin, importerSleepMax).toFixed(1)}秒 ・ ページごと {Math.min(importerSleepReqMin, importerSleepReqMax).toFixed(1)}〜{Math.max(importerSleepReqMin, importerSleepReqMax).toFixed(1)}秒待機（無通信30分で自動中断）
					</p>

					<div class="advanced-card">
						<button
							type="button"
							class="advanced-toggle"
							aria-expanded={importerAdvancedOpen}
							onclick={() => { importerAdvancedOpen = !importerAdvancedOpen; }}
						>
							<span>詳細設定（取得上限・重複終了・タイムアウト・待機秒数）</span>
							<span class="trigger-chevron" class:is-open={importerAdvancedOpen} aria-hidden="true">
								<Icon>expand_more</Icon>
							</span>
						</button>

						{#if importerAdvancedOpen}
							<div class="advanced-section" transition:slide={{ duration: 180 }}>
							<div class="field-group-label">1回の既定取得上限</div>
							<div class="upload-selector-desktop">
								<SegmentedButton
									name="importer-max-items"
									options={maxItemsPresetOptions}
									bind:group={importerMaxItemsPreset}
								/>
							</div>
							<div
								class="upload-selector-mobile"
								role="radiogroup"
								aria-label="1回の既定取得上限"
							>
								{#each maxItemsPresetOptions as opt (opt.value)}
									{@const isSelected = importerMaxItemsPreset === opt.value}
									<Button
										size="s"
										shape="round"
										variant={isSelected ? 'tonal' : 'outlined'}
										role="radio"
										aria-checked={isSelected}
										type="button"
										onclick={() => {
											importerMaxItemsPreset = opt.value;
										}}
									>
										{opt.label}
									</Button>
								{/each}
							</div>
							{#if importerMaxItemsPreset === 'custom'}
								<div class="custom-upload-field">
									<TextField
										label="最大件数（0 で無制限）"
										variant="filled"
										type="number"
										min="0"
										bind:value={importerMaxItemsCustom}
									/>
								</div>
							{/if}

							<div class="field-group-label">重複時の既定終了件数</div>
							<div class="upload-selector-desktop">
								<SegmentedButton
									name="importer-abort-skips"
									options={abortSkipsPresetOptions}
									bind:group={importerAbortSkipsPreset}
								/>
							</div>
							<div
								class="upload-selector-mobile"
								role="radiogroup"
								aria-label="重複時の既定終了件数"
							>
								{#each abortSkipsPresetOptions as opt (opt.value)}
									{@const isSelected = importerAbortSkipsPreset === opt.value}
									<Button
										size="s"
										shape="round"
										variant={isSelected ? 'tonal' : 'outlined'}
										role="radio"
										aria-checked={isSelected}
										type="button"
										onclick={() => {
											importerAbortSkipsPreset = opt.value;
										}}
									>
										{opt.label}
									</Button>
								{/each}
							</div>
							{#if importerAbortSkipsPreset === 'custom'}
								<div class="custom-upload-field">
									<TextField
										label="連続重複件数（0 でオフ）"
										variant="filled"
										type="number"
										min="0"
										bind:value={importerAbortSkipsCustom}
									/>
								</div>
							{/if}

							<div class="field-group-label">1回あたりの合計タイムアウト</div>
							<div class="upload-selector-desktop">
								<SegmentedButton
									name="importer-timeout"
									options={timeoutPresetOptions}
									bind:group={importerTimeoutPreset}
								/>
							</div>
							<div
								class="upload-selector-mobile"
								role="radiogroup"
								aria-label="1回あたりの合計タイムアウト"
							>
								{#each timeoutPresetOptions as opt (opt.value)}
									{@const isSelected = importerTimeoutPreset === opt.value}
									<Button
										size="s"
										shape="round"
										variant={isSelected ? 'tonal' : 'outlined'}
										role="radio"
										aria-checked={isSelected}
										type="button"
										onclick={() => {
											importerTimeoutPreset = opt.value;
										}}
									>
										{opt.label}
									</Button>
								{/each}
							</div>
							{#if importerTimeoutPreset === 'custom'}
								<div class="custom-upload-field">
									<TextField
										label="タイムアウト（分・0 で無制限）"
										variant="filled"
										type="number"
										min="0"
										max="1440"
										bind:value={importerTimeoutCustom}
									/>
								</div>
							{/if}

							<div class="range-slider-block">
								<div class="range-slider-header">
									<span class="field-group-label">画像ごとの待機時間</span>
									<span class="range-slider-value">
										{Math.min(importerSleepMin, importerSleepMax).toFixed(1)} 〜 {Math.max(importerSleepMin, importerSleepMax).toFixed(1)} 秒
									</span>
								</div>
								<Slider
									size="s"
									range
									labeled
									min={0}
									max={sleepSliderMax}
									step={0.5}
									bind:value={
										() => importerSleepMin,
										(v) => {
											importerSleepMin = v;
											importerPacePreset = detectPacePreset(importerSleepMin, importerSleepMax, importerSleepReqMin, importerSleepReqMax);
										}
									}
									bind:endValue={
										() => importerSleepMax,
										(v) => {
											importerSleepMax = v;
											importerPacePreset = detectPacePreset(importerSleepMin, importerSleepMax, importerSleepReqMin, importerSleepReqMax);
										}
									}
									aria-label="画像ごとの待機時間（最小）"
									endInputAttributes={{ 'aria-label': '画像ごとの待機時間（最大）' }}
									format={(v) => `${v}秒`}
								/>
							</div>

							<div class="range-slider-block">
								<div class="range-slider-header">
									<span class="field-group-label">ページ取得ごとの待機時間</span>
									<span class="range-slider-value">
										{Math.min(importerSleepReqMin, importerSleepReqMax).toFixed(1)} 〜 {Math.max(importerSleepReqMin, importerSleepReqMax).toFixed(1)} 秒
									</span>
								</div>
								<Slider
									size="s"
									range
									labeled
									min={0}
									max={sleepReqSliderMax}
									step={0.5}
									bind:value={
										() => importerSleepReqMin,
										(v) => {
											importerSleepReqMin = v;
											importerPacePreset = detectPacePreset(importerSleepMin, importerSleepMax, importerSleepReqMin, importerSleepReqMax);
										}
									}
									bind:endValue={
										() => importerSleepReqMax,
										(v) => {
											importerSleepReqMax = v;
											importerPacePreset = detectPacePreset(importerSleepMin, importerSleepMax, importerSleepReqMin, importerSleepReqMax);
										}
									}
									aria-label="ページ取得ごとの待機時間（最小）"
									endInputAttributes={{ 'aria-label': 'ページ取得ごとの待機時間（最大）' }}
									format={(v) => `${v}秒`}
								/>
							</div>
							</div>
						{/if}
					</div>

					<div class="importer-env-note">
						サイトごとの Cookie やトークンは <a href="/admin/imports">自動取り込み</a> ページの「サイト認証」から設定できます。
					</div>

					{#if importerError}
						<p class="error-text" role="alert">{importerError}</p>
					{/if}

					<div class="action-row">
						<Button
							variant="text"
							type="button"
							disabled={savingImporter || resettingImporter || data.importer.is_default}
							onclick={() => { resetImporterDialogOpen = true; }}
						>
							デフォルトに戻す
						</Button>
						<Button
							variant="filled"
							type="button"
							loading={savingImporter}
							disabled={resettingImporter || !importerDirty}
							onclick={saveImporter}
						>
							保存
						</Button>
					</div>
				</div>
			{/if}
		</section>

		<!-- アップロード上限 -->
		<section class="accordion-card" aria-labelledby="upload-heading">
			<button
				type="button"
				class="accordion-trigger"
				aria-expanded={uploadOpen}
				aria-controls="upload-panel"
				onclick={() => {
					uploadOpen = !uploadOpen;
				}}
			>
				<span class="trigger-icon" aria-hidden="true">
					<Icon>upload</Icon>
				</span>
				<span class="trigger-text">
					<span id="upload-heading" class="trigger-title">アップロード上限</span>
					<span class="trigger-subtitle">{uploadSummary}</span>
				</span>
				{#if !data.upload.is_default}
					<span class="source-badge is-custom">カスタム</span>
				{/if}
				<span class="trigger-chevron" class:is-open={uploadOpen} aria-hidden="true">
					<Icon>expand_more</Icon>
				</span>
			</button>

			{#if uploadOpen}
				<div
					id="upload-panel"
					class="accordion-panel"
					transition:slide={{ duration: 220 }}
				>
					<div class="upload-selector-desktop">
						<SegmentedButton
							name="max-upload-preset"
							options={uploadPresetOptions}
							bind:group={selectedUploadPreset}
						/>
					</div>

					<div
						class="upload-selector-mobile"
						role="radiogroup"
						aria-label="アップロード上限"
					>
						{#each uploadPresetOptions as opt (opt.value)}
							{@const isSelected = selectedUploadPreset === opt.value}
							<Button
								size="s"
								shape="round"
								variant={isSelected ? 'tonal' : 'outlined'}
								role="radio"
								aria-checked={isSelected}
								type="button"
								onclick={() => {
									selectedUploadPreset = opt.value as UploadPreset;
								}}
							>
								{opt.label}
							</Button>
						{/each}
					</div>

					{#if selectedUploadPreset === 'custom'}
						<div class="custom-upload-field">
							<TextField
								label="最大サイズ (MB)"
								variant="filled"
								type="number"
								step="1"
								min="1"
								bind:value={customUploadMB}
								supportingText={effectiveUploadBytes
									? `${effectiveUploadBytes.toLocaleString()} bytes`
									: '1 以上の数値を入力してください'}
							/>
						</div>
					{/if}

					{#if uploadError}
						<p class="error-text" role="alert">{uploadError}</p>
					{/if}

					<div class="action-row">
						<Button
							variant="text"
							type="button"
							disabled={savingUpload || resettingUpload || data.upload.is_default}
							onclick={() => {
								resetUploadDialogOpen = true;
							}}
						>
							デフォルトに戻す
						</Button>
						<Button
							variant="filled"
							type="button"
							loading={savingUpload}
							disabled={resettingUpload || !uploadDirty}
							onclick={saveUpload}
						>
							保存
						</Button>
					</div>
				</div>
			{/if}
		</section>

		<!-- 類似検索インデックス -->
		<section class="accordion-card" aria-labelledby="vector-index-heading">
			<button
				type="button"
				class="accordion-trigger"
				aria-expanded={vectorIndexOpen}
				aria-controls="vector-index-panel"
				onclick={() => {
					vectorIndexOpen = !vectorIndexOpen;
				}}
			>
				<span class="trigger-icon" aria-hidden="true">
					<Icon>hub</Icon>
				</span>
				<span class="trigger-text">
					<span id="vector-index-heading" class="trigger-title">類似検索インデックス</span>
					<span class="trigger-subtitle">{vectorIndexSummary}</span>
				</span>
				{#if !data.vector_index.is_default}
					<span class="source-badge is-custom">カスタム</span>
				{/if}
				<span
					class="trigger-chevron"
					class:is-open={vectorIndexOpen}
					aria-hidden="true"
				>
					<Icon>expand_more</Icon>
				</span>
			</button>

			{#if vectorIndexOpen}
				<div
					id="vector-index-panel"
					class="accordion-panel"
					transition:slide={{ duration: 220 }}
				>
					<div class="switch-row">
						<span class="switch-label">自動最適化</span>
						<Switch
							bind:selected={vectorIndexEnabled}
							aria-label="類似検索インデックスの自動最適化を有効化"
						/>
					</div>

					<div class="field-group-label">実行間隔</div>
					<div class="upload-selector-desktop">
						<SegmentedButton
							name="vector-interval-preset"
							options={vectorIntervalPresetOptions}
							bind:group={vectorIntervalPreset}
						/>
					</div>
					<div
						class="upload-selector-mobile"
						role="radiogroup"
						aria-label="実行間隔"
					>
						{#each vectorIntervalPresetOptions as opt (opt.value)}
							{@const isSelected = vectorIntervalPreset === opt.value}
							<Button
								size="s"
								shape="round"
								variant={isSelected ? 'tonal' : 'outlined'}
								role="radio"
								aria-checked={isSelected}
								type="button"
								onclick={() => {
									vectorIntervalPreset = opt.value as VectorIntervalPreset;
								}}
							>
								{opt.label}
							</Button>
						{/each}
					</div>
					{#if vectorIntervalPreset === 'custom'}
						<div class="custom-upload-field">
							<TextField
								label="実行間隔（時間）"
								variant="filled"
								type="number"
								step="0.5"
								min="0.5"
								bind:value={customVectorHours}
								supportingText={effectiveVectorMinutes
									? formatIntervalJa(effectiveVectorMinutes)
									: '0 より大きい数値を入力してください'}
							/>
						</div>
					{/if}

					{#if vectorIndexError}
						<p class="error-text" role="alert">{vectorIndexError}</p>
					{/if}

					<div class="action-row">
						<Button
							variant="text"
							type="button"
							disabled={savingVectorIndex ||
								resettingVectorIndex ||
								data.vector_index.is_default}
							onclick={() => {
								resetVectorIndexDialogOpen = true;
							}}
						>
							デフォルトに戻す
						</Button>
						<Button
							variant="filled"
							type="button"
							loading={savingVectorIndex}
							disabled={resettingVectorIndex || !vectorIndexDirty}
							onclick={saveVectorIndex}
						>
							保存
						</Button>
					</div>
				</div>
			{/if}
		</section>

		<!-- タグ翻訳・エイリアス -->
		<section class="accordion-card" aria-labelledby="tag-index-heading">
			<button
				type="button"
				class="accordion-trigger"
				aria-expanded={tagIndexOpen}
				aria-controls="tag-index-panel"
				onclick={() => {
					tagIndexOpen = !tagIndexOpen;
				}}
			>
				<span class="trigger-icon" aria-hidden="true">
					<Icon>translate</Icon>
				</span>
				<span class="trigger-text">
					<span id="tag-index-heading" class="trigger-title">タグ翻訳・エイリアス</span>
					<span class="trigger-subtitle">{tagIndexSummary}</span>
				</span>
				{#if !data.tag_index.is_default}
					<span class="source-badge is-custom">カスタム</span>
				{/if}
				<span
					class="trigger-chevron"
					class:is-open={tagIndexOpen}
					aria-hidden="true"
				>
					<Icon>expand_more</Icon>
				</span>
			</button>

			{#if tagIndexOpen}
				<div
					id="tag-index-panel"
					class="accordion-panel"
					transition:slide={{ duration: 220 }}
				>
					<div class="switch-row">
						<span class="switch-label">自動同期</span>
						<Switch
							bind:selected={tagIndexEnabled}
							aria-label="タグ翻訳・エイリアスの自動同期を有効化"
						/>
					</div>

					<div class="field-group-label">同期間隔</div>
					<div class="upload-selector-desktop">
						<SegmentedButton
							name="tag-interval-preset"
							options={tagIntervalPresetOptions}
							bind:group={tagIntervalPreset}
						/>
					</div>
					<div
						class="upload-selector-mobile"
						role="radiogroup"
						aria-label="同期間隔"
					>
						{#each tagIntervalPresetOptions as opt (opt.value)}
							{@const isSelected = tagIntervalPreset === opt.value}
							<Button
								size="s"
								shape="round"
								variant={isSelected ? 'tonal' : 'outlined'}
								role="radio"
								aria-checked={isSelected}
								type="button"
								onclick={() => {
									tagIntervalPreset = opt.value as TagIntervalPreset;
								}}
							>
								{opt.label}
							</Button>
						{/each}
					</div>
					{#if tagIntervalPreset === 'custom'}
						<div class="custom-upload-field">
							<TextField
								label="同期間隔（時間）"
								variant="filled"
								type="number"
								step="1"
								min="1"
								bind:value={customTagHours}
								supportingText={effectiveTagMinutes
									? formatIntervalJa(effectiveTagMinutes)
									: '0 より大きい数値を入力してください'}
							/>
						</div>
					{/if}

					<TextField
						label="index_bundle.bin URL"
						variant="filled"
						bind:value={tagIndexBundleURL}
					/>

					<TextField
						label="日本語補完 JSON URL（任意）"
						variant="filled"
						bind:value={tagIndexJaSupplementURL}
						supportingText="空にすると補完を無効化します"
					/>

					{#if tagIndexError}
						<p class="error-text" role="alert">{tagIndexError}</p>
					{/if}

					<div class="action-row">
						<Button
							variant="text"
							type="button"
							disabled={savingTagIndex ||
								resettingTagIndex ||
								data.tag_index.is_default}
							onclick={() => {
								resetTagIndexDialogOpen = true;
							}}
						>
							デフォルトに戻す
						</Button>
						<Button
							variant="filled"
							type="button"
							loading={savingTagIndex}
							disabled={resettingTagIndex || !tagIndexDirty}
							onclick={saveTagIndex}
						>
							保存
						</Button>
					</div>
				</div>
			{/if}
		</section>

		<!-- ゴミ箱の自動削除 -->
		<section class="accordion-card" aria-labelledby="trash-heading">
			<button
				type="button"
				class="accordion-trigger"
				aria-expanded={trashOpen}
				aria-controls="trash-panel"
				onclick={() => {
					trashOpen = !trashOpen;
				}}
			>
				<span class="trigger-icon" aria-hidden="true">
					<Icon>auto_delete</Icon>
				</span>
				<span class="trigger-text">
					<span id="trash-heading" class="trigger-title">ゴミ箱の自動削除</span>
					<span class="trigger-subtitle">{trashSummary}</span>
				</span>
				{#if !data.trash.is_default}
					<span class="source-badge is-custom">カスタム</span>
				{/if}
				<span class="trigger-chevron" class:is-open={trashOpen} aria-hidden="true">
					<Icon>expand_more</Icon>
				</span>
			</button>

			{#if trashOpen}
				<div
					id="trash-panel"
					class="accordion-panel"
					transition:slide={{ duration: 220 }}
				>
					<div class="switch-row">
						<span class="switch-label">期限切れの画像を自動で完全削除</span>
						<Switch
							bind:selected={trashAutoPurgeEnabled}
							aria-label="ゴミ箱の自動完全削除を有効化"
						/>
					</div>

					<div class="field-group-label">自動削除の対象</div>
					<div class="upload-selector-desktop">
						<SegmentedButton
							name="trash-purge-scope"
							options={trashScopeOptions}
							bind:group={trashScope}
						/>
					</div>
					<div
						class="upload-selector-mobile"
						role="radiogroup"
						aria-label="自動削除の対象"
					>
						{#each trashScopeOptions as opt (opt.value)}
							{@const isSelected = trashScope === opt.value}
							<Button
								size="s"
								shape="round"
								variant={isSelected ? 'tonal' : 'outlined'}
								role="radio"
								aria-checked={isSelected}
								type="button"
								onclick={() => {
									trashScope = opt.value as 'auto' | 'all';
								}}
							>
								{opt.label}
							</Button>
						{/each}
					</div>

					<div class="field-group-label">保持期間</div>
					<div class="upload-selector-desktop">
						<SegmentedButton
							name="trash-retention-preset"
							options={trashRetentionPresetOptions}
							bind:group={trashRetentionPreset}
						/>
					</div>
					<div
						class="upload-selector-mobile"
						role="radiogroup"
						aria-label="保持期間"
					>
						{#each trashRetentionPresetOptions as opt (opt.value)}
							{@const isSelected = trashRetentionPreset === opt.value}
							<Button
								size="s"
								shape="round"
								variant={isSelected ? 'tonal' : 'outlined'}
								role="radio"
								aria-checked={isSelected}
								type="button"
								onclick={() => {
									trashRetentionPreset = opt.value;
								}}
							>
								{opt.label}
							</Button>
						{/each}
					</div>
					{#if trashRetentionPreset === 'custom'}
						<div class="custom-upload-field">
							<TextField
								label="保持日数（1〜3650日）"
								variant="filled"
								type="number"
								min="1"
								max="3650"
								bind:value={trashRetentionCustom}
							/>
						</div>
					{/if}

					{#if trashError}
						<p class="error-text" role="alert">{trashError}</p>
					{/if}

					<div class="action-row">
						<Button
							variant="text"
							type="button"
							disabled={savingTrash || resettingTrash || data.trash.is_default}
							onclick={() => {
								resetTrashDialogOpen = true;
							}}
						>
							デフォルトに戻す
						</Button>
						<Button
							variant="filled"
							type="button"
							loading={savingTrash}
							disabled={resettingTrash || !trashDirty}
							onclick={saveTrash}
						>
							保存
						</Button>
					</div>
				</div>
			{/if}
		</section>
	{/if}
</div>

<Dialog
	bind:open={resetTrashDialogOpen}
	headline="ゴミ箱の自動削除設定をリセットしますか？"
	supportingText="既定値（有効 / 30日経過で自動除外のみ削除）に戻します。"
>
	{#snippet actions()}
		<Button
			variant="text"
			type="button"
			disabled={resettingTrash}
			onclick={() => {
				resetTrashDialogOpen = false;
			}}
		>
			キャンセル
		</Button>
		<Button
			variant="filled"
			type="button"
			loading={resettingTrash}
			onclick={confirmResetTrash}
		>
			リセット
		</Button>
	{/snippet}
</Dialog>

<Dialog
	bind:open={resetModelDialogOpen}
	headline="AIモデル設定をリセットしますか？"
	supportingText="モデル ID・リビジョン・モデルファイルをデフォルト値に戻します（しきい値は維持されます）。"
>
	{#snippet actions()}
		<Button
			variant="text"
			type="button"
			disabled={savingModel}
			onclick={() => {
				resetModelDialogOpen = false;
			}}
		>
			キャンセル
		</Button>
		<Button
			variant="filled"
			type="button"
			loading={savingModel}
			onclick={confirmResetModel}
		>
			リセット
		</Button>
	{/snippet}
</Dialog>

<Dialog
	bind:open={resetThresholdsDialogOpen}
	headline="検出のしきい値をリセットしますか？"
	supportingText="全カテゴリのしきい値をモデル既定値に戻します（AIモデル設定は維持されます）。"
>
	{#snippet actions()}
		<Button
			variant="text"
			type="button"
			disabled={savingThresholds}
			onclick={() => {
				resetThresholdsDialogOpen = false;
			}}
		>
			キャンセル
		</Button>
		<Button
			variant="filled"
			type="button"
			loading={savingThresholds}
			onclick={confirmResetThresholds}
		>
			リセット
		</Button>
	{/snippet}
</Dialog>

<Dialog
	bind:open={resetUploadDialogOpen}
	headline="アップロード上限をリセットしますか？"
	supportingText="最大アップロードサイズのオーバーライドを削除し、デフォルト値 (50 MB) に戻します。"
>
	{#snippet actions()}
		<Button
			variant="text"
			type="button"
			disabled={resettingUpload}
			onclick={() => {
				resetUploadDialogOpen = false;
			}}
		>
			キャンセル
		</Button>
		<Button
			variant="filled"
			type="button"
			loading={resettingUpload}
			onclick={confirmResetUpload}
		>
			リセット
		</Button>
	{/snippet}
</Dialog>

<Dialog
	bind:open={resetVectorIndexDialogOpen}
	headline="類似検索インデックス設定をリセットしますか？"
	supportingText="デフォルト値（有効 / 6時間ごと）に戻します。"
>
	{#snippet actions()}
		<Button
			variant="text"
			type="button"
			disabled={resettingVectorIndex}
			onclick={() => {
				resetVectorIndexDialogOpen = false;
			}}
		>
			キャンセル
		</Button>
		<Button
			variant="filled"
			type="button"
			loading={resettingVectorIndex}
			onclick={confirmResetVectorIndex}
		>
			リセット
		</Button>
	{/snippet}
</Dialog>

<Dialog
	bind:open={resetValidationDialogOpen}
	headline="画像の自動仕分け・除外設定をリセットしますか？"
	supportingText="実写判定・種別分類のモデル、しきい値、手動アップロード設定を既定値に戻します。"
>
	{#snippet actions()}
		<Button variant="text" type="button" disabled={resettingValidation} onclick={() => { resetValidationDialogOpen = false; }}>
			キャンセル
		</Button>
		<Button variant="filled" type="button" loading={resettingValidation} onclick={confirmResetValidation}>
			リセット
		</Button>
	{/snippet}
</Dialog>

<Dialog
	bind:open={resetImporterDialogOpen}
	headline="URL 取り込み設定をリセットしますか？"
	supportingText="待機時間・取得上限・重複時の終了件数を既定値に戻します。"
>
	{#snippet actions()}
		<Button variant="text" type="button" disabled={resettingImporter} onclick={() => { resetImporterDialogOpen = false; }}>
			キャンセル
		</Button>
		<Button variant="filled" type="button" loading={resettingImporter} onclick={confirmResetImporter}>
			リセット
		</Button>
	{/snippet}
</Dialog>

<Dialog
	bind:open={resetTagIndexDialogOpen}
	headline="タグ翻訳・エイリアス設定をリセットしますか？"
	supportingText="スケジュールと URL をデフォルト値（有効 / 1日ごと）に戻します。"
>
	{#snippet actions()}
		<Button
			variant="text"
			type="button"
			disabled={resettingTagIndex}
			onclick={() => {
				resetTagIndexDialogOpen = false;
			}}
		>
			キャンセル
		</Button>
		<Button
			variant="filled"
			type="button"
			loading={resettingTagIndex}
			onclick={confirmResetTagIndex}
		>
			リセット
		</Button>
	{/snippet}
</Dialog>

<style>
	.settings-page {
		max-width: 820px;
		display: flex;
		flex-direction: column;
		gap: 0.875rem;
		padding: 0.5rem 0 2.5rem;
	}

	.state-loading {
		display: flex;
		justify-content: center;
		padding: 2.5rem;
	}

	.state-error {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: 1rem;
		padding: 1rem;
	}

	.error-text {
		margin: 0;
		color: var(--np-color-error);
		font-size: 0.875rem;
	}

	.warning-card {
		display: flex;
		gap: 0.75rem;
		padding: 1rem 1.25rem;
		color: var(--np-color-on-surface);
	}

	.warning-body {
		display: flex;
		flex-direction: column;
		gap: 0.375rem;
	}

	.warning-title {
		margin: 0;
		font-weight: 600;
		font-size: 0.9375rem;
	}

	.warning-desc {
		margin: 0;
		font-size: 0.875rem;
		line-height: 1.45;
		color: var(--np-color-on-surface-variant);
	}

	.warning-meta {
		font-size: 0.75rem;
		color: var(--np-color-on-surface-variant);
	}

	.warning-actions {
		margin-top: 0.25rem;
	}

	.accordion-card {
		border-radius: 1.25rem;
		background: var(--np-color-surface-container-low);
		overflow: hidden;
	}

	.accordion-trigger {
		width: 100%;
		display: flex;
		align-items: center;
		gap: 1rem;
		padding: 1.125rem 1.25rem;
		border: 0;
		background: transparent;
		color: inherit;
		text-align: left;
		cursor: pointer;
	}

	.accordion-trigger:hover {
		background: color-mix(in srgb, var(--np-color-on-surface) 4%, transparent);
	}

	.trigger-icon {
		flex-shrink: 0;
		width: 2.5rem;
		height: 2.5rem;
		border-radius: 9999px;
		display: inline-flex;
		align-items: center;
		justify-content: center;
		background: var(--np-color-surface-container-highest);
		color: var(--np-color-on-surface-variant);
	}

	.trigger-text {
		flex: 1;
		min-width: 0;
		display: flex;
		flex-direction: column;
		gap: 0.125rem;
	}

	.trigger-title {
		font-size: 1.0625rem;
		font-weight: 600;
		line-height: 1.35;
		color: var(--np-color-on-surface);
	}

	.trigger-subtitle {
		font-size: 0.8125rem;
		color: var(--np-color-on-surface-variant);
		overflow: hidden;
		text-overflow: ellipsis;
		white-space: nowrap;
	}

	.trigger-chevron {
		flex-shrink: 0;
		display: inline-flex;
		align-items: center;
		justify-content: center;
		color: var(--np-color-on-surface-variant);
		transition: transform 0.2s ease;
	}

	.trigger-chevron.is-open {
		transform: rotate(180deg);
	}

	.accordion-panel {
		display: flex;
		flex-direction: column;
		gap: 1.125rem;
		padding: 0.25rem 1.25rem 1.25rem;
	}

	.source-badge {
		flex-shrink: 0;
		padding: 0.2rem 0.65rem;
		border-radius: 9999px;
		font-size: 0.75rem;
		font-weight: 500;
		background: var(--np-color-surface-container-highest);
		color: var(--np-color-on-surface-variant);
	}

	.source-badge.is-custom {
		background: var(--np-color-secondary-container);
		color: var(--np-color-on-secondary-container);
	}

	.model-fields {
		display: flex;
		flex-direction: column;
		gap: 0.875rem;
	}

	.two-col {
		display: grid;
		grid-template-columns: repeat(auto-fit, minmax(220px, 1fr));
		gap: 0.875rem;
	}

	.threshold-list {
		display: flex;
		flex-direction: column;
		border-top: 1px solid var(--np-color-outline-variant);
		border-bottom: 1px solid var(--np-color-outline-variant);
	}

	.threshold-row {
		display: grid;
		grid-template-columns: 7.5rem minmax(0, 1fr) 6.5rem;
		align-items: center;
		gap: 0.75rem;
		padding: 0.4rem 0;
	}

	.threshold-row + .threshold-row {
		border-top: 1px solid color-mix(in srgb, var(--np-color-outline-variant) 55%, transparent);
	}

	.threshold-label {
		font-size: 0.875rem;
		color: var(--np-color-on-surface);
		white-space: nowrap;
	}

	.threshold-slider {
		min-width: 0;
	}

	.threshold-actions {
		display: flex;
		align-items: center;
		justify-content: flex-end;
		gap: 0.25rem;
	}

	.threshold-value {
		font-size: 0.8125rem;
		font-variant-numeric: tabular-nums;
		white-space: nowrap;
	}

	.threshold-value.is-default {
		color: var(--np-color-on-surface-variant);
	}

	.threshold-value.is-custom {
		color: var(--np-color-on-surface);
	}

	.upload-selector-desktop {
		display: flex;
		width: 100%;
	}

	.upload-selector-desktop :global(> *) {
		width: 100%;
	}

	.upload-selector-mobile {
		display: none;
		flex-wrap: wrap;
		gap: 0.5rem;
	}

	.custom-upload-field {
		max-width: 260px;
	}

	.action-row {
		display: flex;
		justify-content: flex-end;
		align-items: center;
		gap: 0.75rem;
	}

	.range-slider-block {
		display: flex;
		flex-direction: column;
		gap: 0.375rem;
	}

	.range-slider-header {
		display: flex;
		align-items: baseline;
		justify-content: space-between;
		gap: 0.75rem;
	}

	.range-slider-header .field-group-label {
		margin-bottom: 0;
	}

	.range-slider-value {
		font-size: 0.8125rem;
		font-variant-numeric: tabular-nums;
		color: var(--np-color-on-surface);
		white-space: nowrap;
	}

	.importer-env-note {
		font-size: 0.8125rem;
		color: var(--np-color-on-surface-variant);
	}

	.importer-env-note a {
		color: var(--np-color-primary);
		text-decoration: underline;
	}

	.field-hint {
		margin: -0.25rem 0 0;
		font-size: 0.75rem;
		color: var(--np-color-on-surface-variant);
	}

	.advanced-card {
		border-radius: var(--np-shape-corner-medium);
		background: var(--np-color-surface-container);
		overflow: hidden;
	}

	.advanced-toggle {
		width: 100%;
		appearance: none;
		border: 0;
		background: transparent;
		color: var(--np-color-on-surface-variant);
		font: inherit;
		font-size: 0.8125rem;
		font-weight: 500;
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: 0.5rem;
		padding: 0.75rem 1rem;
		cursor: pointer;
	}

	.advanced-toggle:hover {
		background: color-mix(in srgb, var(--np-color-on-surface) 4%, transparent);
	}

	.advanced-section {
		display: flex;
		flex-direction: column;
		gap: 1rem;
		padding: 0.25rem 1rem 1rem;
	}

	@media (max-width: 599px) {
		.accordion-trigger {
			padding: 1rem;
			gap: 0.75rem;
		}

		.accordion-panel {
			padding: 0.25rem 1rem 1rem;
		}

		.threshold-row {
			grid-template-columns: 1fr auto;
			gap: 0.25rem 0.75rem;
			padding: 0.625rem 0;
		}

		.threshold-slider {
			grid-column: 1 / -1;
			order: 3;
		}

		.upload-selector-desktop {
			display: none;
		}

		.upload-selector-mobile {
			display: flex;
		}
	}

	.switch-row {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: 1rem;
	}

	.switch-label {
		font-size: 0.9375rem;
		font-weight: 500;
		color: var(--np-color-on-surface);
	}

	.field-group-label {
		font-size: 0.875rem;
		font-weight: 500;
		color: var(--np-color-on-surface-variant);
		margin-bottom: -0.25rem;
	}
</style>
