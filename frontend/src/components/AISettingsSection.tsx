import { useEffect, useState, type FormEvent, type ReactNode } from 'react';
import {
  CheckCircle2,
  ChevronDown,
  Cpu,
  KeyRound,
  Loader2,
  PlugZap,
  ServerCog,
  Terminal,
  Trash2,
  XCircle,
} from 'lucide-react';
import { api } from '../api/client';
import { CodexModelPicker } from './CodexModelPicker';
import type {
  ACPProviderConfig,
  ACPProviderID,
  AISection,
  AISettingsPayload,
  AITestOutcome,
  APIProviderConfig,
  APIProviderID,
  APIProviderUpdate,
  BindingMode,
  ProbedModelCatalog,
} from '../types/api';

interface AISettingsSectionProps {
  onStatus: (msg: string) => void;
  onError: (msg: string) => void;
}

function SmoothCollapse({
  open,
  slideDirection = 'up',
  children,
}: {
  open: boolean;
  slideDirection?: 'up' | 'down';
  children: ReactNode;
}) {
  const closedTransform = slideDirection === 'up' ? '-translate-y-1.5' : 'translate-y-1.5';
  return (
    <div
      aria-hidden={!open}
      className={`grid transition-[grid-template-rows,opacity,transform,visibility] duration-300 ease-out motion-reduce:transition-none ${
        open
          ? 'grid-rows-[1fr] opacity-100 translate-y-0 visible'
          : `grid-rows-[0fr] opacity-0 ${closedTransform} invisible pointer-events-none select-none`
      }`}
    >
      <div className="overflow-hidden min-h-0">{children}</div>
    </div>
  );
}

export function AISettingsSection({ onStatus, onError }: AISettingsSectionProps) {
  const [payload, setPayload] = useState<AISettingsPayload | null>(null);
  const [activeSection, setActiveSection] = useState<AISection>('api');
  const [activeApi, setActiveApi] = useState<APIProviderID>('openrouter');
  const [activeAcp, setActiveAcp] = useState<ACPProviderID>('codex');
  const [reasoningEffort, setReasoningEffort] = useState('low');
  const [timeoutSeconds, setTimeoutSeconds] = useState(90);

  const [apiDrafts, setApiDrafts] = useState<Partial<Record<APIProviderID, APIProviderConfig>>>({});
  const [apiKeyInputs, setApiKeyInputs] = useState<Partial<Record<APIProviderID, string>>>({});
  const [clearKeys, setClearKeys] = useState<Partial<Record<APIProviderID, boolean>>>({});
  const [acpDrafts, setAcpDrafts] = useState<Partial<Record<ACPProviderID, ACPProviderConfig>>>({});
  const [argsStrings, setArgsStrings] = useState<Partial<Record<ACPProviderID, string>>>({});

  const [expandedApi, setExpandedApi] = useState<APIProviderID | null>('openrouter');
  const [expandedAcp, setExpandedAcp] = useState<ACPProviderID | null>('codex');
  const [saving, setSaving] = useState(false);
  const [testingKey, setTestingKey] = useState<string | null>(null);
  const [probingModelsKey, setProbingModelsKey] = useState<string | null>(null);
  const [testResults, setTestResults] = useState<Record<string, AITestOutcome>>({});
  const [probedCatalogs, setProbedCatalogs] = useState<Partial<Record<ACPProviderID, ProbedModelCatalog>>>({});
  const [modelProbeErrors, setModelProbeErrors] = useState<Partial<Record<ACPProviderID, string>>>({});

  function hydrate(data: AISettingsPayload) {
    setPayload(data);
    setActiveSection(data.active_section);
    setActiveApi(data.active_api_provider);
    setActiveAcp(data.active_acp_provider);
    setReasoningEffort(data.reasoning_effort || 'low');
    setTimeoutSeconds(data.timeout_seconds || 90);
    setApiDrafts({ ...data.api_providers });
    setAcpDrafts({ ...data.acp_providers });
    setProbedCatalogs(data.probed_catalogs ?? {});

    const nextArgs: Partial<Record<ACPProviderID, string>> = {};
    for (const meta of data.acp_catalog) {
      const cfg = data.acp_providers[meta.id];
      nextArgs[meta.id] = (cfg?.args ?? []).join(' ');
    }
    setArgsStrings(nextArgs);
    setApiKeyInputs({});
    setClearKeys({});
    setExpandedApi(data.active_api_provider);
    setExpandedAcp(data.active_acp_provider);
  }

  async function loadAI() {
    try {
      const data = await api.aiSettings();
      hydrate(data);
    } catch (err) {
      onError(err instanceof Error ? err.message : 'Failed to load AI backend settings');
    }
  }

  useEffect(() => {
    void loadAI();
  }, []);

  async function saveAll(e?: FormEvent) {
    e?.preventDefault();
    if (!payload) return;
    setSaving(true);
    onError('');
    onStatus('');
    try {
      const apiUpdates: Partial<Record<APIProviderID, APIProviderUpdate>> = {};
      for (const meta of payload.api_catalog) {
        const draft = apiDrafts[meta.id];
        if (!draft) continue;
        const patch: APIProviderUpdate = {
          enabled: draft.enabled,
          base_url: draft.base_url,
          model: draft.model,
        };
        if (clearKeys[meta.id]) {
          patch.clear_api_key = true;
        } else if (apiKeyInputs[meta.id]?.trim()) {
          patch.api_key = apiKeyInputs[meta.id]?.trim();
        }
        apiUpdates[meta.id] = patch;
      }

      const acpUpdates: Partial<Record<ACPProviderID, ACPProviderConfig>> = {};
      for (const meta of payload.acp_catalog) {
        const draft = acpDrafts[meta.id];
        if (!draft) continue;
        const rawArgs = (argsStrings[meta.id] ?? '').trim();
        acpUpdates[meta.id] = {
          ...draft,
          args: rawArgs ? rawArgs.split(/\s+/) : [],
        };
      }

      const updated = await api.updateAISettings({
        active_section: activeSection,
        active_api_provider: activeApi,
        active_acp_provider: activeAcp,
        reasoning_effort: reasoningEffort,
        timeout_seconds: timeoutSeconds,
        api_providers: apiUpdates,
        acp_providers: acpUpdates,
      });
      hydrate(updated);
      onStatus('AI & Vision extraction settings saved.');
    } catch (err) {
      onError(err instanceof Error ? err.message : 'Failed to save AI settings');
    } finally {
      setSaving(false);
    }
  }

  async function runTest(section: AISection, providerId: string) {
    const key = `${section}:${providerId}`;
    setTestingKey(key);
    onError('');
    try {
      // Persist pending edits from both sections first so tests always exercise latest config.
      await saveAll();
      const outcome = await api.testAIProvider(section, providerId);
      setTestResults((prev) => ({ ...prev, [key]: outcome }));
      if (section === 'acp') {
        const acpId = providerId as ACPProviderID;
        if (outcome.ok && outcome.models && outcome.models.length > 0) {
          setProbedCatalogs((prev) => ({
            ...prev,
            [acpId]: {
              provider: acpId,
              probed_at: outcome.probed_at,
              account_info: outcome.account_info,
              user_agent: outcome.user_agent,
              models: outcome.models ?? [],
            },
          }));
          setModelProbeErrors((prev) => ({ ...prev, [acpId]: '' }));
        } else if (!outcome.ok && acpId === 'codex') {
          setModelProbeErrors((prev) => ({ ...prev, [acpId]: outcome.detail }));
        }
      }
    } catch (err) {
      setTestResults((prev) => ({
        ...prev,
        [key]: {
          ok: false,
          section,
          provider: providerId,
          detail: err instanceof Error ? err.message : 'Test failed',
          latency_ms: 0,
        },
      }));
    } finally {
      setTestingKey(null);
    }
  }

  async function probeAcpModels(providerId: ACPProviderID) {
    const key = `acp:${providerId}`;
    setProbingModelsKey(key);
    setModelProbeErrors((prev) => ({ ...prev, [providerId]: '' }));
    try {
      const draft = acpDrafts[providerId];
      const rawArgs = (argsStrings[providerId] ?? '').trim();
      const outcome = await api.probeAIModels({
        section: 'acp',
        provider: providerId,
        binding_mode: draft?.binding_mode,
        command: draft?.command,
        args: rawArgs ? rawArgs.split(/\s+/) : [],
        env_home: draft?.env_home ?? '',
      });
      if (!outcome.ok) {
        setModelProbeErrors((prev) => ({ ...prev, [providerId]: outcome.detail }));
      } else {
        setProbedCatalogs((prev) => ({
          ...prev,
          [providerId]: {
            provider: providerId,
            probed_at: outcome.probed_at,
            account_info: outcome.account_info,
            user_agent: outcome.user_agent,
            models: outcome.models ?? [],
          },
        }));
      }
    } catch (err) {
      setModelProbeErrors((prev) => ({
        ...prev,
        [providerId]: err instanceof Error ? err.message : 'Model probe failed',
      }));
    } finally {
      setProbingModelsKey(null);
    }
  }

  if (!payload) {
    return (
      <section className="bg-white rounded-2xl border border-slate-200 p-5 text-sm text-slate-500 flex items-center gap-2">
        <Loader2 className="h-4 w-4 animate-spin" /> Loading AI &amp; Vision backends...
      </section>
    );
  }

  const probeById = Object.fromEntries(payload.cli_probes.map((p) => [p.id, p]));
  const enabledApiCount = payload.api_catalog.filter((m) => apiDrafts[m.id]?.enabled).length;
  const enabledAcpCount = payload.acp_catalog.filter((m) => acpDrafts[m.id]?.enabled).length;
  const installedAcpCount = payload.cli_probes.filter((p) => p.installed).length;

  return (
    <form noValidate onSubmit={(e) => void saveAll(e)} className="space-y-4">
      {/* Unified Vision Backend Router & Active Panel */}
      <section className="bg-white rounded-2xl border border-slate-200 p-5 space-y-4">
        <div className="flex items-center justify-between flex-wrap gap-3">
          <div>
            <div className="flex items-center gap-2 font-semibold text-slate-900">
              <ServerCog className="h-4 w-4 text-indigo-600" />
              Vision &amp; Medicine Extraction Backends (Admin)
            </div>
            <p className="text-xs text-slate-500 mt-0.5">
              Switch between <strong>Cloud API Keys</strong> and local <strong>ACP / CLI Bindings</strong>. Unsaved edits in both tabs are preserved when switching and saved together.
            </p>
          </div>
          <span
            className={`px-2.5 py-1 rounded-full text-xs font-medium transition-colors duration-200 ${
              payload.ready ? 'bg-teal-100 text-teal-800' : 'bg-amber-100 text-amber-800'
            }`}
          >
            {payload.ready ? 'Active Backend Ready' : 'Not Configured'}
          </span>
        </div>

        <div className="grid gap-3 sm:grid-cols-3">
          <div>
            <label className="block text-xs font-medium text-slate-600 mb-1">Reasoning Effort (OCR)</label>
            <select
              value={reasoningEffort}
              onChange={(e) => setReasoningEffort(e.target.value)}
              className="w-full rounded-xl border border-slate-300 px-3 py-1.5 text-xs bg-white"
            >
              <option value="low">low (recommended for cheap OCR)</option>
              <option value="none">none (fastest, zero thinking tokens)</option>
              <option value="minimal">minimal</option>
              <option value="medium">medium (handwritten/blurry strips)</option>
              <option value="high">high</option>
              <option value="xhigh">xhigh (Codex extra high)</option>
              <option value="max">max (Codex maximum)</option>
              <option value="ultra">ultra (Codex ultra)</option>
              <option value="persistent">persistent (Codex persistent)</option>
            </select>
          </div>
          <div>
            <label className="block text-xs font-medium text-slate-600 mb-1">Request Timeout (seconds)</label>
            <input
              type="number"
              min={10}
              max={600}
              value={timeoutSeconds}
              onChange={(e) => setTimeoutSeconds(Math.max(10, Math.min(600, Number(e.target.value) || 90)))}
              className="w-full rounded-xl border border-slate-300 px-3 py-1.5 text-xs"
            />
          </div>
          <div className="flex items-end gap-2">
            <button
              type="button"
              disabled={testingKey !== null}
              onClick={() =>
                void runTest(
                  activeSection,
                  activeSection === 'api' ? activeApi : activeAcp,
                )
              }
              className="flex-1 rounded-xl border border-slate-300 px-3 py-1.5 text-xs font-medium hover:bg-slate-50 flex items-center justify-center gap-1.5"
            >
              <PlugZap className="h-3.5 w-3.5" /> Test Active
            </button>
            <button
              type="submit"
              disabled={saving}
              className="flex-1 rounded-xl bg-indigo-600 text-white px-3 py-1.5 text-xs font-semibold hover:bg-indigo-700 disabled:opacity-60"
            >
              {saving ? 'Saving...' : 'Save Settings'}
            </button>
          </div>
        </div>

        {/* Smooth Sliding Segmented Section Selector */}
        <div
          role="tablist"
          aria-label="Vision backend section"
          className="relative grid sm:grid-cols-2 gap-2 rounded-2xl bg-slate-100/80 p-2 border border-slate-200/80"
        >
          {/* Desktop sliding pill backdrop */}
          <div
            aria-hidden="true"
            className={`hidden sm:block absolute top-2 bottom-2 left-2 w-[calc(50%-0.75rem)] rounded-xl bg-white shadow-sm border transition-[transform,border-color] duration-300 ease-out motion-reduce:transition-none ${
              activeSection === 'acp'
                ? 'translate-x-[calc(100%+0.5rem)] border-teal-500/70 ring-1 ring-teal-500/30'
                : 'translate-x-0 border-indigo-500/70 ring-1 ring-indigo-500/30'
            }`}
          />

          <button
            type="button"
            role="tab"
            id="tab-vision-api"
            aria-selected={activeSection === 'api'}
            aria-controls="panel-vision-api"
            onClick={() => setActiveSection('api')}
            className={`relative z-10 text-left rounded-xl p-3 transition-colors duration-200 sm:bg-transparent sm:border-transparent sm:shadow-none ${
              activeSection === 'api'
                ? 'bg-white border border-indigo-600 shadow-sm sm:text-slate-900'
                : 'border border-transparent hover:bg-white/60 sm:hover:bg-transparent text-slate-600'
            }`}
          >
            <div className="flex items-center justify-between gap-2">
              <span className="text-sm font-semibold text-slate-900 flex items-center gap-1.5">
                <KeyRound
                  className={`h-4 w-4 transition-colors duration-200 ${
                    activeSection === 'api' ? 'text-indigo-600' : 'text-slate-400'
                  }`}
                />
                Section 1: Cloud API Keys
              </span>
              <span
                className={`text-[11px] font-semibold px-2 py-0.5 rounded-full transition-colors duration-200 ${
                  activeSection === 'api'
                    ? 'bg-indigo-100 text-indigo-700'
                    : 'bg-slate-200/80 text-slate-600'
                }`}
              >
                {activeSection === 'api' ? 'ACTIVE' : `${enabledApiCount}/7 enabled`}
              </span>
            </div>
            <p className="text-xs text-slate-600 mt-1">
              OpenAI, Anthropic, Gemini, xAI, Meta AI Muse, OpenRouter, or custom endpoint. Selected:{' '}
              <strong>
                {payload.api_catalog.find((c) => c.id === activeApi)?.label ?? activeApi}
              </strong>
            </p>
          </button>

          <button
            type="button"
            role="tab"
            id="tab-vision-acp"
            aria-selected={activeSection === 'acp'}
            aria-controls="panel-vision-acp"
            onClick={() => setActiveSection('acp')}
            className={`relative z-10 text-left rounded-xl p-3 transition-colors duration-200 sm:bg-transparent sm:border-transparent sm:shadow-none ${
              activeSection === 'acp'
                ? 'bg-white border border-teal-600 shadow-sm sm:text-slate-900'
                : 'border border-transparent hover:bg-white/60 sm:hover:bg-transparent text-slate-600'
            }`}
          >
            <div className="flex items-center justify-between gap-2">
              <span className="text-sm font-semibold text-slate-900 flex items-center gap-1.5">
                <Terminal
                  className={`h-4 w-4 transition-colors duration-200 ${
                    activeSection === 'acp' ? 'text-teal-600' : 'text-slate-400'
                  }`}
                />
                Section 2: ACP / CLI Bindings
              </span>
              <span
                className={`text-[11px] font-semibold px-2 py-0.5 rounded-full transition-colors duration-200 ${
                  activeSection === 'acp'
                    ? 'bg-teal-100 text-teal-700'
                    : 'bg-slate-200/80 text-slate-600'
                }`}
              >
                {activeSection === 'acp'
                  ? 'ACTIVE'
                  : `${enabledAcpCount}/5 on · ${installedAcpCount} CLI`}
              </span>
            </div>
            <p className="text-xs text-slate-600 mt-1">
              Local stdio bindings inspired by t3-code: Codex, Claude Code, Grok Build, Antigravity, OpenCode. Selected:{' '}
              <strong>
                {payload.acp_catalog.find((c) => c.id === activeAcp)?.label ?? activeAcp}
                {acpDrafts[activeAcp]?.model ? ` (${acpDrafts[activeAcp]?.model})` : ''}
              </strong>
            </p>
          </button>
        </div>

        {/* Single Visible Tab Panel Container with Smooth Transitions & Preserved State */}
        <div className="pt-1">
          {/* SECTION 1: Cloud API Key Providers (7 Providers) */}
          <div role="tabpanel" id="panel-vision-api" aria-labelledby="tab-vision-api">
            <SmoothCollapse open={activeSection === 'api'} slideDirection="up">
              <div className="space-y-3">
                <div className="flex items-center justify-between flex-wrap gap-2">
                  <div className="flex items-center gap-2 font-semibold text-slate-900">
                    <KeyRound className="h-4 w-4 text-indigo-600" />
                    Section 1: API Key Providers (1 – 7)
                  </div>
                  <span className="text-xs text-slate-500">
                    Secrets are stored write-only in SQLite and never sent back in plaintext.
                  </span>
                </div>

                <div className="divide-y divide-slate-100 border border-slate-200 rounded-xl overflow-hidden">
                  {payload.api_catalog.map((meta, idx) => {
                    const draft = apiDrafts[meta.id] ?? {
                      id: meta.id,
                      enabled: false,
                      base_url: meta.default_base_url,
                      model: meta.default_model,
                      has_api_key: false,
                    };
                    const isOpen = expandedApi === meta.id;
                    const isSelected = activeApi === meta.id;
                    const testOutcome = testResults[`api:${meta.id}`];

                    return (
                      <div key={meta.id} className="bg-white">
                        <div className="px-3.5 py-2.5 flex items-center justify-between gap-2 flex-wrap hover:bg-slate-50/70 transition-colors">
                          <div className="flex items-center gap-2.5 min-w-0">
                            <input
                              type="radio"
                              name="active_api_provider"
                              checked={isSelected}
                              onChange={() => {
                                setActiveApi(meta.id);
                                setActiveSection('api');
                                setApiDrafts((prev) => ({
                                  ...prev,
                                  [meta.id]: { ...draft, enabled: true },
                                }));
                                setExpandedApi(meta.id);
                              }}
                              title="Use this API provider"
                            />
                            <button
                              type="button"
                              onClick={() => setExpandedApi(isOpen ? null : meta.id)}
                              className="flex items-center gap-1.5 text-left"
                            >
                              <ChevronDown
                                className={`h-4 w-4 text-slate-400 transition-transform duration-200 ${
                                  isOpen ? 'rotate-0' : '-rotate-90'
                                }`}
                              />
                              <span className="text-sm font-medium text-slate-900">
                                {idx + 1}. {meta.label}
                              </span>
                            </button>
                            {meta.supports_pdf && (
                              <span className="text-[10px] px-1.5 py-0.5 rounded bg-slate-100 text-slate-600 font-medium">
                                Native PDF
                              </span>
                            )}
                            {draft.has_api_key && !clearKeys[meta.id] && (
                              <span className="text-[11px] px-2 py-0.5 rounded-full bg-teal-50 text-teal-700 font-medium">
                                Key saved ({draft.api_key_hint})
                              </span>
                            )}
                            {apiKeyInputs[meta.id]?.trim() && (
                              <span className="text-[11px] px-2 py-0.5 rounded-full bg-indigo-50 text-indigo-700 font-medium">
                                Unsaved key
                              </span>
                            )}
                          </div>

                          <div className="flex items-center gap-2">
                            <span className="text-xs text-slate-500 hidden sm:inline truncate max-w-[180px]">
                              {draft.model || 'No model set'}
                            </span>
                            <label className="flex items-center gap-1 text-xs text-slate-600">
                              <input
                                type="checkbox"
                                checked={draft.enabled}
                                onChange={(e) =>
                                  setApiDrafts((prev) => ({
                                    ...prev,
                                    [meta.id]: { ...draft, enabled: e.target.checked },
                                  }))
                                }
                              />
                              Enabled
                            </label>
                            <button
                              type="button"
                              disabled={testingKey !== null}
                              onClick={() => void runTest('api', meta.id)}
                              className="px-2.5 py-1 rounded-lg border border-slate-200 text-xs font-medium hover:bg-slate-50"
                            >
                              {testingKey === `api:${meta.id}` ? 'Testing...' : 'Test'}
                            </button>
                          </div>
                        </div>

                        <SmoothCollapse open={isOpen} slideDirection="up">
                          <div className="px-4 pb-4 pt-2 bg-slate-50/60 border-t border-slate-100 space-y-3">
                            <p className="text-xs text-slate-500">{meta.description}</p>
                            <div className="grid gap-2.5 sm:grid-cols-3">
                              <div>
                                <label className="block text-[11px] font-medium text-slate-600 mb-1">
                                  {meta.key_optional ? 'API Key (optional)' : 'API Key'}
                                </label>
                                <div className="flex gap-1.5">
                                  <input
                                    type="password"
                                    value={apiKeyInputs[meta.id] ?? ''}
                                    onChange={(e) => {
                                      setApiKeyInputs((prev) => ({ ...prev, [meta.id]: e.target.value }));
                                      setClearKeys((prev) => ({ ...prev, [meta.id]: false }));
                                      if (e.target.value.trim() && !draft.enabled) {
                                        setApiDrafts((prev) => ({
                                          ...prev,
                                          [meta.id]: { ...draft, enabled: true },
                                        }));
                                      }
                                    }}
                                    placeholder={
                                      draft.has_api_key && !clearKeys[meta.id]
                                        ? `Saved (${draft.api_key_hint}) — blank keeps key`
                                        : 'Paste API key'
                                    }
                                    className="w-full rounded-lg border border-slate-300 bg-white px-2.5 py-1.5 text-xs"
                                  />
                                  {draft.has_api_key && (
                                    <button
                                      type="button"
                                      onClick={() => {
                                        setClearKeys((prev) => ({ ...prev, [meta.id]: !prev[meta.id] }));
                                        setApiKeyInputs((prev) => ({ ...prev, [meta.id]: '' }));
                                      }}
                                      title="Clear saved API key"
                                      className={`px-2 rounded-lg border text-xs ${
                                        clearKeys[meta.id]
                                          ? 'border-red-300 bg-red-50 text-red-700'
                                          : 'border-slate-200 bg-white text-slate-500 hover:text-red-600'
                                      }`}
                                    >
                                      <Trash2 className="h-3.5 w-3.5" />
                                    </button>
                                  )}
                                </div>
                              </div>

                              <div>
                                <label className="block text-[11px] font-medium text-slate-600 mb-1">Model ID</label>
                                <input
                                  type="text"
                                  value={draft.model}
                                  onChange={(e) =>
                                    setApiDrafts((prev) => ({
                                      ...prev,
                                      [meta.id]: { ...draft, model: e.target.value },
                                    }))
                                  }
                                  placeholder={meta.default_model || 'e.g. qwen2.5vl:7b'}
                                  className="w-full rounded-lg border border-slate-300 bg-white px-2.5 py-1.5 text-xs"
                                />
                              </div>

                              <div>
                                <label className="block text-[11px] font-medium text-slate-600 mb-1">Base URL</label>
                                <input
                                  type="url"
                                  value={draft.base_url}
                                  onChange={(e) =>
                                    setApiDrafts((prev) => ({
                                      ...prev,
                                      [meta.id]: { ...draft, base_url: e.target.value },
                                    }))
                                  }
                                  placeholder={meta.default_base_url || 'http://ollama:11434/v1'}
                                  className="w-full rounded-lg border border-slate-300 bg-white px-2.5 py-1.5 text-xs"
                                />
                              </div>
                            </div>

                            {meta.suggested_models.length > 0 && (
                              <div className="flex flex-wrap items-center gap-1.5">
                                <span className="text-[11px] text-slate-500">Suggested:</span>
                                {meta.suggested_models.map((m) => (
                                  <button
                                    key={m}
                                    type="button"
                                    onClick={() =>
                                      setApiDrafts((prev) => ({
                                        ...prev,
                                        [meta.id]: { ...draft, model: m },
                                      }))
                                    }
                                    className={`text-[11px] px-2 py-0.5 rounded-full border transition-colors ${
                                      draft.model === m
                                        ? 'border-indigo-500 bg-indigo-50 text-indigo-700 font-medium'
                                        : 'border-slate-200 bg-white text-slate-600 hover:bg-slate-100'
                                    }`}
                                  >
                                    {m}
                                  </button>
                                ))}
                              </div>
                            )}

                            {testOutcome && <TestOutcomeBanner outcome={testOutcome} />}
                          </div>
                        </SmoothCollapse>
                      </div>
                    );
                  })}
                </div>
              </div>
            </SmoothCollapse>
          </div>

          {/* SECTION 2: ACP & Codex CLI Bindings (5 CLIs inspired by t3-code) */}
          <div role="tabpanel" id="panel-vision-acp" aria-labelledby="tab-vision-acp">
            <SmoothCollapse open={activeSection === 'acp'} slideDirection="down">
              <div className="space-y-3">
                <div className="flex items-center justify-between flex-wrap gap-2">
                  <div className="flex items-center gap-2 font-semibold text-slate-900">
                    <Cpu className="h-4 w-4 text-teal-600" />
                    Section 2: ACP / CLI Bindings (t3-code style)
                  </div>
                  <span className="text-xs text-slate-500">
                    Spawns authenticated local agent CLIs over stdio JSON-RPC in isolated read-only mode.
                  </span>
                </div>

                <div className="divide-y divide-slate-100 border border-slate-200 rounded-xl overflow-hidden">
                  {payload.acp_catalog.map((meta, idx) => {
                    const draft = acpDrafts[meta.id] ?? {
                      id: meta.id,
                      enabled: false,
                      binding_mode: meta.default_mode,
                      command: meta.modes[0]?.default_command ?? '',
                      args: meta.modes[0]?.default_args ?? [],
                      model: '',
                      env_home: '',
                      force_image_blocks: meta.default_force_image,
                    };
                    const probe = probeById[meta.id];
                    const isOpen = expandedAcp === meta.id;
                    const isSelected = activeAcp === meta.id;
                    const testOutcome = testResults[`acp:${meta.id}`];

                    return (
                      <div key={meta.id} className="bg-white">
                        <div className="px-3.5 py-2.5 flex items-center justify-between gap-2 flex-wrap hover:bg-slate-50/70 transition-colors">
                          <div className="flex items-center gap-2.5 min-w-0">
                            <input
                              type="radio"
                              name="active_acp_provider"
                              checked={isSelected}
                              onChange={() => {
                                setActiveAcp(meta.id);
                                setActiveSection('acp');
                                setAcpDrafts((prev) => ({
                                  ...prev,
                                  [meta.id]: { ...draft, enabled: true },
                                }));
                                setExpandedAcp(meta.id);
                              }}
                              title="Use this CLI/ACP binding"
                            />
                            <button
                              type="button"
                              onClick={() => setExpandedAcp(isOpen ? null : meta.id)}
                              className="flex items-center gap-1.5 text-left"
                            >
                              <ChevronDown
                                className={`h-4 w-4 text-slate-400 transition-transform duration-200 ${
                                  isOpen ? 'rotate-0' : '-rotate-90'
                                }`}
                              />
                              <span className="text-sm font-medium text-slate-900">
                                {idx + 1}. {meta.label}
                              </span>
                            </button>
                            {probe && (
                              <span
                                title={probe.resolved_path || probe.command}
                                className={`text-[11px] px-2 py-0.5 rounded-full font-medium ${
                                  probe.installed
                                    ? 'bg-emerald-50 text-emerald-700'
                                    : 'bg-slate-100 text-slate-500'
                                }`}
                              >
                                {probe.installed
                                  ? `Detected${probe.version ? `: ${probe.version}` : ''}`
                                  : 'Not on PATH'}
                              </span>
                            )}
                          </div>

                          <div className="flex items-center gap-2">
                            {draft.model && (
                              <span className="text-[11px] text-slate-600 hidden md:inline truncate max-w-[160px] bg-slate-100 px-1.5 py-0.5 rounded">
                                {draft.model}
                              </span>
                            )}
                            <code className="text-[11px] text-slate-500 hidden sm:inline bg-slate-100 px-1.5 py-0.5 rounded">
                              {draft.binding_mode}
                            </code>
                            <label className="flex items-center gap-1 text-xs text-slate-600">
                              <input
                                type="checkbox"
                                checked={draft.enabled}
                                onChange={(e) =>
                                  setAcpDrafts((prev) => ({
                                    ...prev,
                                    [meta.id]: { ...draft, enabled: e.target.checked },
                                  }))
                                }
                              />
                              Enabled
                            </label>
                            <button
                              type="button"
                              disabled={testingKey !== null}
                              onClick={() => void runTest('acp', meta.id)}
                              className="px-2.5 py-1 rounded-lg border border-slate-200 text-xs font-medium hover:bg-slate-50"
                            >
                              {testingKey === `acp:${meta.id}` ? 'Probing...' : 'Probe'}
                            </button>
                          </div>
                        </div>

                        <SmoothCollapse open={isOpen} slideDirection="up">
                          <div className="px-4 pb-4 pt-2 bg-slate-50/60 border-t border-slate-100 space-y-3">
                            <p className="text-xs text-slate-500">{meta.description}</p>
                            <div className="grid gap-2.5 sm:grid-cols-2">
                              <div>
                                <label className="block text-[11px] font-medium text-slate-600 mb-1">
                                  Protocol / Binding Mode
                                </label>
                                <select
                                  value={draft.binding_mode}
                                  onChange={(e) => {
                                    const nextMode = e.target.value as BindingMode;
                                    const opt = meta.modes.find((m) => m.id === nextMode);
                                    setAcpDrafts((prev) => ({
                                      ...prev,
                                      [meta.id]: {
                                        ...draft,
                                        binding_mode: nextMode,
                                        command: opt?.default_command ?? draft.command,
                                        args: opt?.default_args ?? draft.args,
                                      },
                                    }));
                                    if (opt) {
                                      setArgsStrings((prev) => ({
                                        ...prev,
                                        [meta.id]: opt.default_args.join(' '),
                                      }));
                                    }
                                  }}
                                  className="w-full rounded-lg border border-slate-300 bg-white px-2.5 py-1.5 text-xs"
                                >
                                  {meta.modes.map((m) => (
                                    <option key={m.id} value={m.id}>
                                      {m.label}
                                    </option>
                                  ))}
                                </select>
                              </div>

                              {meta.id === 'codex' ? (
                                <>
                                  <div>
                                    <label className="block text-[11px] font-medium text-slate-600 mb-1">
                                      Executable Command / Path
                                    </label>
                                    <input
                                      type="text"
                                      value={draft.command}
                                      onChange={(e) =>
                                        setAcpDrafts((prev) => ({
                                          ...prev,
                                          [meta.id]: { ...draft, command: e.target.value },
                                        }))
                                      }
                                      className="w-full rounded-lg border border-slate-300 bg-white px-2.5 py-1.5 text-xs font-mono"
                                    />
                                  </div>

                                  <CodexModelPicker
                                    value={draft.model}
                                    onChange={(modelId) =>
                                      setAcpDrafts((prev) => ({
                                        ...prev,
                                        [meta.id]: { ...draft, model: modelId },
                                      }))
                                    }
                                    reasoningEffort={reasoningEffort}
                                    onEffortChange={setReasoningEffort}
                                    catalog={probedCatalogs.codex}
                                    probing={probingModelsKey === `acp:${meta.id}`}
                                    probeError={modelProbeErrors.codex}
                                    cliInstalled={probe?.installed}
                                    isExpanded={isOpen}
                                    onProbeModels={() => probeAcpModels('codex')}
                                  />

                                  <div>
                                    <label className="block text-[11px] font-medium text-slate-600 mb-1">
                                      CLI Arguments (space-separated)
                                    </label>
                                    <input
                                      type="text"
                                      value={argsStrings[meta.id] ?? ''}
                                      onChange={(e) =>
                                        setArgsStrings((prev) => ({ ...prev, [meta.id]: e.target.value }))
                                      }
                                      placeholder="e.g. app-server -c thread_unload_delay_secs=0"
                                      className="w-full rounded-lg border border-slate-300 bg-white px-2.5 py-1.5 text-xs font-mono"
                                    />
                                  </div>

                                  <div>
                                    <label className="block text-[11px] font-medium text-slate-600 mb-1">
                                      CODEX_HOME (service uses env if blank)
                                    </label>
                                    <input
                                      type="text"
                                      value={draft.env_home ?? ''}
                                      onChange={(e) =>
                                        setAcpDrafts((prev) => ({
                                          ...prev,
                                          [meta.id]: { ...draft, env_home: e.target.value },
                                        }))
                                      }
                                      placeholder="default /var/lib/medtracker/.codex or ~/.codex"
                                      className="w-full rounded-lg border border-slate-300 bg-white px-2.5 py-1.5 text-xs font-mono"
                                    />
                                  </div>
                                </>
                              ) : (
                                <>
                                  <div>
                                    <label className="block text-[11px] font-medium text-slate-600 mb-1">
                                      Model Override (optional)
                                    </label>
                                    <input
                                      type="text"
                                      value={draft.model}
                                      onChange={(e) =>
                                        setAcpDrafts((prev) => ({
                                          ...prev,
                                          [meta.id]: { ...draft, model: e.target.value },
                                        }))
                                      }
                                      placeholder="Leave blank for CLI default model"
                                      className="w-full rounded-lg border border-slate-300 bg-white px-2.5 py-1.5 text-xs"
                                    />
                                  </div>

                                  <div>
                                    <label className="block text-[11px] font-medium text-slate-600 mb-1">
                                      Executable Command / Path
                                    </label>
                                    <input
                                      type="text"
                                      value={draft.command}
                                      onChange={(e) =>
                                        setAcpDrafts((prev) => ({
                                          ...prev,
                                          [meta.id]: { ...draft, command: e.target.value },
                                        }))
                                      }
                                      className="w-full rounded-lg border border-slate-300 bg-white px-2.5 py-1.5 text-xs font-mono"
                                    />
                                  </div>

                                  <div>
                                    <label className="block text-[11px] font-medium text-slate-600 mb-1">
                                      CLI Arguments (space-separated)
                                    </label>
                                    <input
                                      type="text"
                                      value={argsStrings[meta.id] ?? ''}
                                      onChange={(e) =>
                                        setArgsStrings((prev) => ({ ...prev, [meta.id]: e.target.value }))
                                      }
                                      placeholder="e.g. acp or agent stdio"
                                      className="w-full rounded-lg border border-slate-300 bg-white px-2.5 py-1.5 text-xs font-mono"
                                    />
                                  </div>
                                </>
                              )}
                            </div>

                            <div className="flex flex-wrap items-center justify-between gap-3">
                              <label className="flex items-center gap-2 text-xs text-slate-600">
                                <input
                                  type="checkbox"
                                  checked={draft.force_image_blocks}
                                  onChange={(e) =>
                                    setAcpDrafts((prev) => ({
                                      ...prev,
                                      [meta.id]: { ...draft, force_image_blocks: e.target.checked },
                                    }))
                                  }
                                />
                                Force ACP image blocks even if agent reports promptCapabilities.image=false (required for Grok CLI)
                              </label>
                            </div>

                            {testOutcome && <TestOutcomeBanner outcome={testOutcome} />}
                          </div>
                        </SmoothCollapse>
                      </div>
                    );
                  })}
                </div>
              </div>
            </SmoothCollapse>
          </div>

          <div className="flex justify-end pt-3">
            <button
              type="submit"
              disabled={saving}
              className="rounded-xl bg-indigo-600 text-white text-xs font-semibold px-4 py-2 hover:bg-indigo-700 disabled:opacity-60"
            >
              {saving ? 'Saving All Settings...' : 'Save All AI & ACP Settings'}
            </button>
          </div>
        </div>
      </section>
    </form>
  );
}

function TestOutcomeBanner({ outcome }: { outcome: AITestOutcome }) {
  return (
    <div
      className={`rounded-lg border px-3 py-2 text-xs flex items-start gap-2 ${
        outcome.ok
          ? 'bg-emerald-50 border-emerald-200 text-emerald-900'
          : 'bg-red-50 border-red-200 text-red-900'
      }`}
    >
      {outcome.ok ? (
        <CheckCircle2 className="h-4 w-4 text-emerald-600 shrink-0 mt-0.5" />
      ) : (
        <XCircle className="h-4 w-4 text-red-600 shrink-0 mt-0.5" />
      )}
      <div className="min-w-0 flex-1 break-words">
        <span className="font-semibold">
          {outcome.ok ? 'Passed' : 'Failed'} ({outcome.latency_ms}ms):
        </span>{' '}
        {outcome.detail}
      </div>
    </div>
  );
}
