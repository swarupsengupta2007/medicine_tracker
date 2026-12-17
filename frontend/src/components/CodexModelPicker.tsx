import { useEffect, useMemo, useRef, useState } from 'react';
import {
  AlertTriangle,
  Check,
  ChevronsUpDown,
  Eye,
  Gauge,
  RefreshCw,
  Search,
  Sparkles,
  UserCheck,
  X,
} from 'lucide-react';
import type { ProbedModel, ProbedModelCatalog } from '../types/api';

export const CODEX_EFFORT_LABELS: Record<string, string> = {
  none: 'None (maps to low)',
  minimal: 'Minimal',
  low: 'Low',
  medium: 'Medium',
  high: 'High',
  xhigh: 'Extra High',
  max: 'Max',
  ultra: 'Ultra',
  persistent: 'Persistent',
};

const DEFAULT_CODEX_EFFORTS = ['low', 'medium', 'high', 'xhigh'];

interface CodexModelPickerProps {
  value: string;
  onChange: (modelId: string) => void;
  reasoningEffort: string;
  onEffortChange: (effort: string) => void;
  catalog?: ProbedModelCatalog;
  probing: boolean;
  probeError?: string;
  cliInstalled?: boolean;
  isExpanded: boolean;
  onProbeModels: () => void | Promise<void>;
}

export function CodexModelPicker({
  value,
  onChange,
  reasoningEffort,
  onEffortChange,
  catalog,
  probing,
  probeError,
  cliInstalled,
  isExpanded,
  onProbeModels,
}: CodexModelPickerProps) {
  const [open, setOpen] = useState(false);
  const [query, setQuery] = useState('');
  const [showHidden, setShowHidden] = useState(false);
  const [customDraft, setCustomDraft] = useState(value);
  const autoProbedRef = useRef(false);
  const pickerRef = useRef<HTMLDivElement>(null);

  const models = catalog?.models ?? [];

  useEffect(() => {
    setCustomDraft(value);
  }, [value]);

  // Auto-probe Codex models once when expanded for the first time without a cached catalog.
  useEffect(() => {
    if (!isExpanded || autoProbedRef.current || models.length > 0 || probing) {
      return;
    }
    if (cliInstalled === false) {
      return;
    }
    autoProbedRef.current = true;
    void onProbeModels();
  }, [isExpanded, models.length, probing, cliInstalled, onProbeModels]);

  // Close the picker whenever the user clicks/taps outside or presses Escape.
  useEffect(() => {
    if (!open) return;

    function handlePointerDown(event: PointerEvent) {
      if (pickerRef.current && !pickerRef.current.contains(event.target as Node)) {
        setOpen(false);
      }
    }
    function handleKeyDown(event: KeyboardEvent) {
      if (event.key === 'Escape') {
        setOpen(false);
      }
    }

    document.addEventListener('pointerdown', handlePointerDown);
    document.addEventListener('keydown', handleKeyDown);
    return () => {
      document.removeEventListener('pointerdown', handlePointerDown);
      document.removeEventListener('keydown', handleKeyDown);
    };
  }, [open]);

  const selectedMeta = useMemo(
    () => models.find((m) => m.id === value) ?? null,
    [models, value],
  );
  const defaultMeta = useMemo(
    () => models.find((m) => m.is_default) ?? models[0] ?? null,
    [models],
  );
  const activeEffortModel = selectedMeta ?? defaultMeta;
  const hiddenCount = useMemo(() => models.filter((m) => m.hidden).length, [models]);

  const supportedEfforts = useMemo(() => {
    const raw =
      activeEffortModel?.supported_efforts && activeEffortModel.supported_efforts.length > 0
        ? activeEffortModel.supported_efforts
        : DEFAULT_CODEX_EFFORTS;
    return raw;
  }, [activeEffortModel]);

  const defaultEffort = activeEffortModel?.default_reasoning_effort || 'low';

  const selectEffortOptions = useMemo(() => {
    if (reasoningEffort && !supportedEfforts.includes(reasoningEffort)) {
      return [reasoningEffort, ...supportedEfforts];
    }
    return supportedEfforts;
  }, [supportedEfforts, reasoningEffort]);

  const filteredModels = useMemo(() => {
    const q = query.trim().toLowerCase();
    return models.filter((m) => {
      // Keep the currently chosen model visible even if it belongs to the hidden/legacy set.
      if (m.hidden && !showHidden && m.id !== value) {
        return false;
      }
      if (!q) return true;
      return (
        m.id.toLowerCase().includes(q) ||
        m.display_name.toLowerCase().includes(q) ||
        (m.description ?? '').toLowerCase().includes(q)
      );
    });
  }, [models, query, showHidden, value]);

  function selectModel(nextId: string) {
    onChange(nextId);
    setCustomDraft(nextId);
    const chosen = models.find((m) => m.id === nextId) ?? (nextId === '' ? defaultMeta : null);
    if (chosen?.supported_efforts && chosen.supported_efforts.length > 0) {
      if (!reasoningEffort || !chosen.supported_efforts.includes(reasoningEffort)) {
        onEffortChange(chosen.default_reasoning_effort || chosen.supported_efforts[0]);
      }
    }
    setOpen(false);
  }

  return (
    <div className="sm:col-span-2 space-y-2">
      <div className="flex items-center justify-between gap-2 flex-wrap">
        <label className="block text-[11px] font-medium text-slate-600">
          Codex Model &amp; Reasoning Effort (probed via <code className="text-[10px]">app-server model/list</code>)
        </label>
        {catalog?.account_info && (
          <span className="inline-flex items-center gap-1 text-[11px] px-2 py-0.5 rounded-full bg-teal-50 text-teal-700 font-medium">
            <UserCheck className="h-3 w-3" />
            {catalog.account_info}
          </span>
        )}
      </div>

      {/* Picker controls + outside-click container */}
      <div ref={pickerRef} className="space-y-2">
        <div className="grid gap-2 sm:grid-cols-[1fr_185px_auto]">
          <button
            type="button"
            aria-expanded={open}
            aria-haspopup="listbox"
            onClick={() => setOpen((prev) => !prev)}
            className="min-w-0 flex items-center justify-between gap-2 rounded-lg border border-slate-300 bg-white px-2.5 py-1.5 text-left text-xs hover:border-slate-400 focus:outline-none focus:ring-2 focus:ring-teal-500/30"
          >
            <div className="flex items-center gap-1.5 min-w-0 flex-wrap">
              {value ? (
                <>
                  <span className="font-medium text-slate-900 truncate">
                    {selectedMeta?.display_name ?? value}
                  </span>
                  {selectedMeta && selectedMeta.display_name !== selectedMeta.id && (
                    <code className="text-[10px] text-slate-500 bg-slate-100 px-1 rounded">
                      {selectedMeta.id}
                    </code>
                  )}
                  {selectedMeta?.is_default && (
                    <span className="text-[10px] px-1.5 py-0.5 rounded bg-teal-50 text-teal-700 font-medium">
                      Default
                    </span>
                  )}
                  {selectedMeta?.supports_image && (
                    <span className="inline-flex items-center gap-0.5 text-[10px] px-1.5 py-0.5 rounded bg-indigo-50 text-indigo-700 font-medium">
                      <Eye className="h-2.5 w-2.5" /> Vision
                    </span>
                  )}
                  {selectedMeta && !selectedMeta.supports_image && (
                    <span className="text-[10px] px-1.5 py-0.5 rounded bg-amber-50 text-amber-800 font-medium">
                      No image modality
                    </span>
                  )}
                </>
              ) : (
                <span className="text-slate-600 truncate">
                  Auto (Codex CLI default{defaultMeta ? `: ${defaultMeta.display_name}` : ''})
                </span>
              )}
            </div>
            <ChevronsUpDown className="h-3.5 w-3.5 shrink-0 text-slate-400" />
          </button>

          {/* Standalone Effort Level Picker */}
          <div
            onPointerDown={() => setOpen(false)}
            className="flex items-center rounded-lg border border-slate-300 bg-white px-2 focus-within:ring-2 focus-within:ring-teal-500/30"
          >
            <Gauge className="h-3.5 w-3.5 text-slate-400 shrink-0 mr-1.5" />
            <select
              aria-label="Codex reasoning effort"
              value={reasoningEffort}
              onChange={(e) => onEffortChange(e.target.value)}
              className="w-full bg-transparent py-1.5 text-xs text-slate-800 focus:outline-none"
            >
              {selectEffortOptions.map((eff) => (
                <option key={eff} value={eff}>
                  {CODEX_EFFORT_LABELS[eff] ?? eff}
                  {eff === defaultEffort ? ' (default)' : ''}
                </option>
              ))}
            </select>
          </div>

          <button
            type="button"
            disabled={probing}
            onClick={() => void onProbeModels()}
            className="inline-flex items-center justify-center gap-1.5 rounded-lg border border-slate-300 bg-white px-2.5 py-1.5 text-xs font-medium text-slate-700 hover:bg-slate-50 disabled:opacity-60"
            title="Probe live models & account status from codex app-server"
          >
            <RefreshCw className={`h-3.5 w-3.5 ${probing ? 'animate-spin text-teal-600' : ''}`} />
            <span>{probing ? 'Probing...' : models.length > 0 ? 'Refresh Models' : 'Probe Models'}</span>
          </button>
        </div>

        {open && (
          <div
            role="listbox"
            aria-label="Codex models and effort picker"
            className="rounded-xl border border-slate-200 bg-white shadow-md overflow-hidden"
          >
            <div className="p-2 border-b border-slate-100 bg-slate-50/70 flex items-center justify-between gap-2 flex-wrap">
              <div className="relative flex-1 min-w-[180px]">
                <Search className="h-3.5 w-3.5 text-slate-400 absolute left-2.5 top-1/2 -translate-y-1/2 pointer-events-none" />
                <input
                  type="text"
                  value={query}
                  onChange={(e) => setQuery(e.target.value)}
                  placeholder="Search models (name, slug, capabilities)..."
                  className="w-full rounded-lg border border-slate-200 bg-white pl-8 pr-2.5 py-1 text-xs focus:outline-none focus:ring-2 focus:ring-teal-500/30"
                />
              </div>

              <div className="flex items-center gap-2">
                {hiddenCount > 0 && (
                  <label className="flex items-center gap-1.5 text-[11px] text-slate-600 select-none cursor-pointer">
                    <input
                      type="checkbox"
                      checked={showHidden}
                      onChange={(e) => setShowHidden(e.target.checked)}
                    />
                    Hidden ({hiddenCount})
                  </label>
                )}
                <button
                  type="button"
                  onClick={() => setOpen(false)}
                  className="p-1 rounded-md text-slate-400 hover:text-slate-700 hover:bg-slate-200/60"
                  title="Close picker (Esc)"
                  aria-label="Close model picker"
                >
                  <X className="h-3.5 w-3.5" />
                </button>
              </div>
            </div>

            <div className="grid md:grid-cols-[1fr_190px] divide-y md:divide-y-0 md:divide-x divide-slate-100">
              {/* Left Pane: Model List */}
              <div className="max-h-72 overflow-y-auto divide-y divide-slate-100">
                <button
                  type="button"
                  role="option"
                  aria-selected={value === ''}
                  onClick={() => selectModel('')}
                  className={`w-full px-3 py-2 text-left flex items-center justify-between gap-2 hover:bg-slate-50 transition-colors ${
                    value === '' ? 'bg-teal-50/50' : ''
                  }`}
                >
                  <div className="min-w-0">
                    <div className="flex items-center gap-1.5 flex-wrap">
                      <Sparkles className="h-3.5 w-3.5 text-teal-600 shrink-0" />
                      <span className="text-xs font-medium text-slate-900">
                        Codex CLI Default (Auto)
                      </span>
                      {defaultMeta && (
                        <span className="text-[11px] text-slate-500">
                          currently <code>{defaultMeta.id}</code>
                        </span>
                      )}
                    </div>
                    <p className="text-[11px] text-slate-500 mt-0.5">
                      Tracks your Codex CLI account&apos;s server-side default model without overriding.
                    </p>
                  </div>
                  {value === '' && <Check className="h-4 w-4 text-teal-600 shrink-0" />}
                </button>

                {filteredModels.length === 0 ? (
                  <div className="px-3 py-4 text-center text-xs text-slate-500">
                    {models.length === 0
                      ? 'No probed Codex models cached yet. Click "Probe Models" to query codex app-server.'
                      : 'No models match your search filter.'}
                  </div>
                ) : (
                  filteredModels.map((m: ProbedModel) => {
                    const isSelected = value === m.id;
                    return (
                      <button
                        key={m.id}
                        type="button"
                        role="option"
                        aria-selected={isSelected}
                        onClick={() => selectModel(m.id)}
                        className={`w-full px-3 py-2 text-left flex items-start justify-between gap-2 hover:bg-slate-50 transition-colors ${
                          isSelected ? 'bg-indigo-50/50' : ''
                        }`}
                      >
                        <div className="min-w-0 space-y-0.5">
                          <div className="flex items-center gap-1.5 flex-wrap">
                            <span className="text-xs font-semibold text-slate-900">
                              {m.display_name}
                            </span>
                            <code className="text-[10px] text-slate-500 bg-slate-100 px-1.5 py-0.5 rounded">
                              {m.id}
                            </code>
                            {m.is_default && (
                              <span className="text-[10px] px-1.5 py-0.5 rounded bg-teal-50 text-teal-700 font-medium">
                                Default
                              </span>
                            )}
                            {m.supports_image ? (
                              <span className="inline-flex items-center gap-0.5 text-[10px] px-1.5 py-0.5 rounded bg-indigo-50 text-indigo-700 font-medium">
                                <Eye className="h-2.5 w-2.5" /> Vision
                              </span>
                            ) : (
                              <span className="text-[10px] px-1.5 py-0.5 rounded bg-amber-50 text-amber-800 font-medium">
                                Text only
                              </span>
                            )}
                            {m.hidden && (
                              <span className="text-[10px] px-1.5 py-0.5 rounded bg-slate-100 text-slate-600 font-medium">
                                Hidden
                              </span>
                            )}
                            {m.upgrade_model && (
                              <span className="text-[10px] px-1.5 py-0.5 rounded bg-amber-50 text-amber-700">
                                Upgrade: {m.upgrade_model}
                              </span>
                            )}
                          </div>
                          {m.description && (
                            <p className="text-[11px] text-slate-500">{m.description}</p>
                          )}
                        </div>
                        {isSelected && <Check className="h-4 w-4 text-indigo-600 shrink-0 mt-0.5" />}
                      </button>
                    );
                  })
                )}
              </div>

              {/* Right Docked Pane: t3-code style Reasoning Effort column */}
              <div className="bg-slate-50/50 p-2 flex flex-col justify-between gap-2">
                <div className="space-y-1">
                  <div className="px-1.5 py-1 flex items-center justify-between text-[11px] font-semibold text-slate-600">
                    <span>Reasoning Effort</span>
                  </div>
                  <div className="flex flex-row flex-wrap md:flex-col gap-1">
                    {supportedEfforts.map((eff) => {
                      const active = reasoningEffort === eff;
                      return (
                        <button
                          key={eff}
                          type="button"
                          onClick={() => onEffortChange(eff)}
                          className={`px-2 py-1.5 rounded-lg text-left text-xs flex items-center justify-between gap-1.5 transition-colors ${
                            active
                              ? 'bg-teal-600 text-white font-medium'
                              : 'bg-white md:bg-transparent text-slate-700 hover:bg-slate-100 border border-slate-200 md:border-transparent'
                          }`}
                        >
                          <span className="truncate">{CODEX_EFFORT_LABELS[eff] ?? eff}</span>
                          <span className="flex items-center gap-1 shrink-0">
                            {eff === defaultEffort && (
                              <span
                                className={`text-[10px] px-1 rounded ${
                                  active ? 'bg-teal-500/50 text-white' : 'bg-slate-100 text-slate-500'
                                }`}
                              >
                                Default
                              </span>
                            )}
                            {active && <Check className="h-3.5 w-3.5" />}
                          </span>
                        </button>
                      );
                    })}
                  </div>
                </div>
                <p className="text-[10px] text-slate-400 px-1.5 hidden md:block">
                  {activeEffortModel
                    ? `Supported by ${activeEffortModel.display_name}`
                    : 'Default Codex efforts'}
                </p>
              </div>
            </div>

            <div className="p-2 border-t border-slate-100 bg-slate-50/70 flex items-center gap-2">
              <input
                type="text"
                value={customDraft}
                onChange={(e) => setCustomDraft(e.target.value)}
                onKeyDown={(e) => {
                  if (e.key === 'Enter') {
                    e.preventDefault();
                    selectModel(customDraft.trim());
                  }
                }}
                placeholder="Or type custom Codex model slug..."
                className="flex-1 rounded-lg border border-slate-200 bg-white px-2.5 py-1 text-xs font-mono"
              />
              <button
                type="button"
                onClick={() => selectModel(customDraft.trim())}
                className="rounded-lg border border-slate-300 bg-white px-2.5 py-1 text-xs font-medium text-slate-700 hover:bg-slate-100"
              >
                Use Slug
              </button>
            </div>
          </div>
        )}
      </div>

      {probeError && (
        <div className="rounded-lg border border-red-200 bg-red-50 px-2.5 py-1.5 text-[11px] text-red-700 flex items-start gap-1.5">
          <AlertTriangle className="h-3.5 w-3.5 shrink-0 mt-0.5" />
          <span>{probeError}</span>
        </div>
      )}

      {!probeError && models.length > 0 && (
        <div className="flex items-center justify-between flex-wrap gap-2 text-[11px] text-slate-500">
          <span>
            {models.filter((m) => !m.hidden).length} active Codex models discovered
            {catalog?.probed_at ? ` · probed ${new Date(catalog.probed_at).toLocaleTimeString()}` : ''}
          </span>
          {reasoningEffort === 'none' && (
            <span className="text-amber-700">
              OCR effort &quot;none&quot; falls back to &quot;low&quot; on Codex turns.
            </span>
          )}
        </div>
      )}
    </div>
  );
}
