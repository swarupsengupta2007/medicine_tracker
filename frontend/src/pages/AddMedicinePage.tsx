import { Suspense, lazy, useEffect, useState, type DragEvent, type FormEvent } from 'react';
import { Link, useNavigate } from 'react-router-dom';
import { Camera, FileText, Loader2, Plus, QrCode, Sparkles, Trash2, Upload, X } from 'lucide-react';
import { api } from '../api/client';
import { prepareMediaUpload } from '../lib/mediaPreprocess';
import type { Category, ImageExtractionResult, IngredientInput, Location, LookupSuggestion } from '../types/api';

const ScannerModal = lazy(() =>
  import('../components/ScannerModal').then((m) => ({ default: m.ScannerModal })),
);

export function AddMedicinePage() {
  const navigate = useNavigate();
  const [categories, setCategories] = useState<Category[]>([]);
  const [locations, setLocations] = useState<Location[]>([]);

  const [brandName, setBrandName] = useState('');
  const [barcode, setBarcode] = useState('');
  const [expiry, setExpiry] = useState('');
  const [batchNumber, setBatchNumber] = useState('');
  const [dosageForm, setDosageForm] = useState('Tablet');
  const [categoryId, setCategoryId] = useState<number>(1);
  const [locationId, setLocationId] = useState<number>(1);
  const [subNote, setSubNote] = useState('');

  const [packs, setPacks] = useState<number>(1);
  const [packSize, setPackSize] = useState<number>(10);
  const [unit, setUnit] = useState('tablets');
  const [ingredients, setIngredients] = useState<IngredientInput[]>([{ name: '', strength: '' }]);
  const [source, setSource] = useState('manual');

  const [suggestions, setSuggestions] = useState<LookupSuggestion[]>([]);
  const [llmReady, setLlmReady] = useState(false);
  const [llmLoading, setLlmLoading] = useState(false);
  const [scannerOpen, setScannerOpen] = useState(false);
  const [scannerMode, setScannerMode] = useState<'barcode' | 'photo'>('barcode');

  const [queuedFiles, setQueuedFiles] = useState<File[]>([]);
  const [extracting, setExtracting] = useState(false);
  const [extractionInfo, setExtractionInfo] = useState<ImageExtractionResult | null>(null);
  const [dragActive, setDragActive] = useState(false);

  const [error, setError] = useState('');
  const [saving, setSaving] = useState(false);

  useEffect(() => {
    void Promise.all([api.categories(), api.locations(), api.lookup('', '')]).then(([c, l, lk]) => {
      setCategories(c.categories);
      setLocations(l.locations);
      setLlmReady(lk.llm_ready);
      if (c.categories.length > 0) setCategoryId(c.categories[0].id);
      if (l.locations.length > 0) setLocationId(l.locations[0].id);
    });
  }, []);

  async function runLookup(q: string, bc = '') {
    if (!q.trim() && !bc.trim()) {
      setSuggestions([]);
      return;
    }
    const res = await api.lookup(q, bc);
    setSuggestions(res.suggestions);
    setLlmReady(res.llm_ready);
    if (res.gs1.barcode) setBarcode(res.gs1.barcode);
    if (res.gs1.expiry_ym) {
      const [yyyy, mm] = res.gs1.expiry_ym.split('-');
      if (yyyy && mm) setExpiry(`${mm}/${yyyy}`);
    }
    if (res.gs1.batch_number) setBatchNumber(res.gs1.batch_number);
  }

  function applySuggestion(s: LookupSuggestion) {
    setBrandName(s.brand_name);
    if (s.dosage_form) setDosageForm(s.dosage_form);
    if (s.default_unit) setUnit(s.default_unit);
    if (s.barcode) setBarcode(s.barcode);
    if (s.ingredients.length > 0) setIngredients(s.ingredients);
    if (s.suggested_category) {
      const match = categories.find(
        (c) => c.name.toLowerCase() === s.suggested_category?.toLowerCase(),
      );
      if (match) setCategoryId(match.id);
    }
    setSource(s.source);
    setSuggestions([]);
  }

  async function askLLM() {
    if (!brandName.trim()) return;
    setError('');
    setLlmLoading(true);
    try {
      const suggestion = await api.lookupLLM(brandName);
      applySuggestion(suggestion);
    } catch (err) {
      setError(err instanceof Error ? err.message : 'LLM lookup failed');
    } finally {
      setLlmLoading(false);
    }
  }

  function applyExtraction(res: ImageExtractionResult) {
    setExtractionInfo(res);
    if (res.brand_name) setBrandName(res.brand_name);
    if (res.dosage_form) setDosageForm(res.dosage_form);
    if (res.default_unit) setUnit(res.default_unit);
    const hasRemaining =
      typeof res.remaining_quantity === 'number' &&
      Number.isFinite(res.remaining_quantity) &&
      res.remaining_quantity > 0;
    if (hasRemaining) {
      setPacks(1);
      setPackSize(res.remaining_quantity!);
    } else if (res.pack_size && res.pack_size > 0) {
      setPackSize(res.pack_size);
      setPacks(1);
    }
    if (res.expiry) setExpiry(res.expiry);
    if (res.batch_number) setBatchNumber(res.batch_number);
    if (res.barcode) setBarcode(res.barcode);
    if (res.ingredients && res.ingredients.length > 0) {
      setIngredients(res.ingredients);
    }
    if (res.suggested_category) {
      const match = categories.find(
        (c) => c.name.toLowerCase() === res.suggested_category?.toLowerCase(),
      );
      if (match) setCategoryId(match.id);
    }
    setSource(res.section === 'acp' ? 'acp' : 'llm');
    setSuggestions([]);
  }

  async function extractFromFiles(filesToRun: File[]) {
    if (filesToRun.length === 0) return;
    setError('');
    setExtracting(true);
    try {
      const formData = await prepareMediaUpload(filesToRun);
      const res = await api.lookupImage(formData);
      applyExtraction(res);
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Photo/PDF extraction failed');
    } finally {
      setExtracting(false);
    }
  }

  function handleSelectedFiles(incoming: File[], autoRun = false) {
    if (incoming.length === 0) return;
    const next = [...queuedFiles, ...incoming].slice(0, 6);
    setQueuedFiles(next);
    if (autoRun) {
      void extractFromFiles(incoming);
    }
  }

  function handleDrop(e: DragEvent<HTMLDivElement>) {
    e.preventDefault();
    setDragActive(false);
    const files = Array.from(e.dataTransfer.files ?? []);
    if (files.length > 0) {
      handleSelectedFiles(files, true);
    }
  }

  async function handleSubmit(e: FormEvent) {
    e.preventDefault();
    setError('');
    setSaving(true);
    try {
      await api.createBatch({
        brand_name: brandName,
        ingredients,
        category_id: categoryId,
        dosage_form: dosageForm,
        barcode,
        location_id: locationId,
        sub_note: subNote,
        batch_number: batchNumber,
        expiry,
        quantity: packs * packSize,
        unit,
        source,
      });
      navigate('/inventory');
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to save medicine batch');
    } finally {
      setSaving(false);
    }
  }

  return (
    <div className="max-w-2xl space-y-6">
      <div className="flex items-center justify-between flex-wrap gap-2">
        <div>
          <h2 className="text-2xl font-bold text-slate-900">Add Medicine Batch</h2>
          <p className="text-sm text-slate-500">
            Snap a pack photo, upload PNG/JPG/HEIF/TIFF/PDF, scan a barcode, or enter brand manually.
          </p>
        </div>
        <div className="flex items-center gap-2">
          <button
            type="button"
            onClick={() => {
              setScannerMode('photo');
              setScannerOpen(true);
            }}
            className="px-3.5 py-2 rounded-xl bg-indigo-600 text-white text-sm font-medium flex items-center gap-2 hover:bg-indigo-700"
          >
            <Camera className="h-4 w-4" />
            Snap Photo
          </button>
          <button
            type="button"
            onClick={() => {
              setScannerMode('barcode');
              setScannerOpen(true);
            }}
            className="px-3.5 py-2 rounded-xl border border-slate-300 bg-white text-sm font-medium flex items-center gap-2 hover:bg-slate-50"
          >
            <QrCode className="h-4 w-4 text-teal-600" />
            Scan Barcode
          </button>
        </div>
      </div>

      {/* Snap / Photo / TIFF / HEIF / PDF Dropzone */}
      <div
        onDragOver={(e) => {
          e.preventDefault();
          setDragActive(true);
        }}
        onDragLeave={() => setDragActive(false)}
        onDrop={handleDrop}
        className={`rounded-2xl border-2 border-dashed p-4 transition ${
          dragActive
            ? 'border-indigo-500 bg-indigo-50/70'
            : 'border-slate-300 bg-white'
        }`}
      >
        <div className="flex items-center justify-between flex-wrap gap-3">
          <div className="flex items-center gap-3">
            <div className="h-10 w-10 rounded-xl bg-indigo-50 text-indigo-600 flex items-center justify-center shrink-0">
              {extracting ? <Loader2 className="h-5 w-5 animate-spin" /> : <Upload className="h-5 w-5" />}
            </div>
            <div>
              <div className="text-sm font-semibold text-slate-900">
                {extracting
                  ? 'Reading pack label / PDF...'
                  : 'Extract Medicine Data from Image or PDF'}
              </div>
              <p className="text-xs text-slate-500">
                Drop or upload PNG, JPG, HEIC/HEIF, TIFF, or PDF (front &amp; back photos supported).
              </p>
            </div>
          </div>

          <div className="flex items-center gap-2 flex-wrap">
            <label className="px-3 py-1.5 rounded-xl border border-slate-300 bg-slate-50 text-xs font-medium text-slate-700 hover:bg-slate-100 cursor-pointer flex items-center gap-1.5">
              <FileText className="h-3.5 w-3.5" />
              Choose File(s)
              <input
                type="file"
                multiple
                accept=".png,.jpg,.jpeg,.webp,.heic,.heif,.tif,.tiff,.pdf,image/png,image/jpeg,image/webp,image/heic,image/heif,image/tiff,application/pdf"
                className="hidden"
                onChange={(e) => {
                  const files = Array.from(e.target.files ?? []);
                  e.target.value = '';
                  if (files.length > 0) handleSelectedFiles(files, true);
                }}
              />
            </label>
            {queuedFiles.length > 0 && (
              <button
                type="button"
                disabled={extracting}
                onClick={() => void extractFromFiles(queuedFiles)}
                className="px-3.5 py-1.5 rounded-xl bg-indigo-600 text-white text-xs font-semibold hover:bg-indigo-700 disabled:opacity-50 flex items-center gap-1.5"
              >
                <Sparkles className="h-3.5 w-3.5" />
                {extracting ? 'Extracting...' : `Re-Extract (${queuedFiles.length})`}
              </button>
            )}
          </div>
        </div>

        {queuedFiles.length > 0 && (
          <div className="mt-3 flex flex-wrap gap-2">
            {queuedFiles.map((f, idx) => (
              <span
                key={`${f.name}-${idx}`}
                className="inline-flex items-center gap-1.5 px-2.5 py-1 rounded-full bg-slate-100 text-slate-700 text-xs"
              >
                <span className="truncate max-w-[180px]">{f.name}</span>
                <button
                  type="button"
                  onClick={() => setQueuedFiles((prev) => prev.filter((_, i) => i !== idx))}
                  className="text-slate-400 hover:text-red-600"
                >
                  <X className="h-3 w-3" />
                </button>
              </span>
            ))}
          </div>
        )}

        {!llmReady && (
          <p className="mt-2.5 text-xs text-amber-700 bg-amber-50 border border-amber-200 rounded-lg px-2.5 py-1.5">
            No AI / ACP backend enabled yet. Configure a Cloud API Key or local ACP CLI in{' '}
            <Link to="/settings" className="underline font-semibold">
              Admin Settings
            </Link>
            .
          </p>
        )}
      </div>

      {extractionInfo && (
        <div className="text-xs text-teal-900 bg-teal-50 border border-teal-200 rounded-xl p-3 flex items-center justify-between flex-wrap gap-2">
          <div>
            Extracted via <strong>{extractionInfo.provider}</strong>
            {extractionInfo.model ? ` (${extractionInfo.model})` : ''}{' '}
            {extractionInfo.confidence ? `• confidence: ${extractionInfo.confidence}` : ''}
            {typeof extractionInfo.remaining_quantity === 'number'
              ? ` • strip count: ${extractionInfo.remaining_quantity}${
                  extractionInfo.pack_size ? ` / ${extractionInfo.pack_size}` : ''
                } ${extractionInfo.default_unit || unit} left`
              : ''}
            {extractionInfo.catalog_matched ? ' • enriched from local medicine catalog' : ''}
            {extractionInfo.manufacturer ? ` • Mfg: ${extractionInfo.manufacturer}` : ''}
            {extractionInfo.notes ? ` • ${extractionInfo.notes}` : ''}
          </div>
          <span className="font-medium text-teal-700">Verify fields below before saving</span>
        </div>
      )}

      {error && (
        <div className="text-sm text-red-700 bg-red-50 border border-red-200 rounded-xl p-3">
          {error}
        </div>
      )}

      <form onSubmit={handleSubmit} className="bg-white rounded-2xl border border-slate-200 p-5 space-y-5">
        <div className="space-y-2">
          <label className="block text-sm font-medium text-slate-700">Medicine Name</label>
          <div className="flex gap-2">
            <input
              type="text"
              required
              value={brandName}
              onChange={(e) => {
                setBrandName(e.target.value);
                void runLookup(e.target.value);
              }}
              placeholder="e.g. Dolo 650, Pan-D, Augmentin 625"
              className="flex-1 rounded-xl border border-slate-300 px-3.5 py-2 text-sm"
            />
            {llmReady && (
              <button
                type="button"
                onClick={askLLM}
                disabled={llmLoading}
                className="px-3 py-2 rounded-xl bg-indigo-50 text-indigo-700 border border-indigo-200 text-xs font-medium flex items-center gap-1.5 hover:bg-indigo-100"
              >
                <Sparkles className="h-3.5 w-3.5" />
                {llmLoading ? 'Resolving...' : 'AI Lookup'}
              </button>
            )}
          </div>

          {suggestions.length > 0 && (
            <div className="border border-slate-200 rounded-xl divide-y divide-slate-100 bg-slate-50">
              {suggestions.map((s, idx) => (
                <button
                  key={`${s.brand_name}-${idx}`}
                  type="button"
                  onClick={() => applySuggestion(s)}
                  className="w-full text-left px-3 py-2 hover:bg-teal-50 flex items-center justify-between text-xs"
                >
                  <div>
                    <span className="font-semibold text-slate-900">{s.brand_name}</span>
                    <span className="text-slate-600 ml-2">{s.display_name || s.composition_raw}</span>
                  </div>
                  <span className="uppercase text-[10px] font-semibold text-teal-700">{s.source}</span>
                </button>
              ))}
            </div>
          )}
        </div>

        <div className="space-y-2">
          <div className="flex items-center justify-between">
            <label className="block text-sm font-medium text-slate-700">Active Composition (Exact Strength)</label>
            <button
              type="button"
              onClick={() => setIngredients((prev) => [...prev, { name: '', strength: '' }])}
              className="text-xs text-teal-700 font-medium flex items-center gap-1"
            >
              <Plus className="h-3.5 w-3.5" /> Add ingredient
            </button>
          </div>
          {ingredients.map((ing, idx) => (
            <div key={idx} className="flex gap-2">
              <input
                type="text"
                required
                value={ing.name}
                onChange={(e) =>
                  setIngredients((prev) =>
                    prev.map((item, i) => (i === idx ? { ...item, name: e.target.value } : item)),
                  )
                }
                placeholder="Ingredient e.g. Paracetamol"
                className="flex-1 rounded-xl border border-slate-300 px-3 py-2 text-sm"
              />
              <input
                type="text"
                value={ing.strength}
                onChange={(e) =>
                  setIngredients((prev) =>
                    prev.map((item, i) => (i === idx ? { ...item, strength: e.target.value } : item)),
                  )
                }
                placeholder="Strength e.g. 650mg"
                className="w-32 rounded-xl border border-slate-300 px-3 py-2 text-sm"
              />
              {ingredients.length > 1 && (
                <button
                  type="button"
                  onClick={() => setIngredients((prev) => prev.filter((_, i) => i !== idx))}
                  className="p-2 text-slate-400 hover:text-red-600"
                >
                  <Trash2 className="h-4 w-4" />
                </button>
              )}
            </div>
          ))}
        </div>

        <div className="grid grid-cols-1 sm:grid-cols-2 gap-4">
          <div>
            <label className="block text-sm font-medium text-slate-700 mb-1">Therapeutic Category</label>
            <select
              value={categoryId}
              onChange={(e) => setCategoryId(Number(e.target.value))}
              className="w-full rounded-xl border border-slate-300 px-3 py-2 text-sm bg-white"
            >
              {categories.map((c) => (
                <option key={c.id} value={c.id}>
                  {c.name}
                </option>
              ))}
            </select>
          </div>

          <div>
            <label className="block text-sm font-medium text-slate-700 mb-1">Expiry (MM/YYYY)</label>
            <input
              type="text"
              required
              value={expiry}
              onChange={(e) => setExpiry(e.target.value)}
              placeholder="08/2027"
              className="w-full rounded-xl border border-slate-300 px-3 py-2 text-sm"
            />
          </div>
        </div>

        <div className="grid grid-cols-3 gap-3">
          <div>
            <label className="block text-xs font-medium text-slate-600 mb-1">Packs / Strips</label>
            <input
              type="number"
              min={0.1}
              step="any"
              value={packs}
              onChange={(e) => setPacks(Number(e.target.value))}
              className="w-full rounded-xl border border-slate-300 px-3 py-2 text-sm"
            />
          </div>
          <div>
            <label className="block text-xs font-medium text-slate-600 mb-1">Units / Pack</label>
            <input
              type="number"
              min={0.1}
              step="any"
              value={packSize}
              onChange={(e) => setPackSize(Number(e.target.value))}
              className="w-full rounded-xl border border-slate-300 px-3 py-2 text-sm"
            />
          </div>
          <div>
            <label className="block text-xs font-medium text-slate-600 mb-1">Unit</label>
            <input
              type="text"
              value={unit}
              onChange={(e) => setUnit(e.target.value)}
              className="w-full rounded-xl border border-slate-300 px-3 py-2 text-sm"
            />
          </div>
        </div>

        {extractionInfo && typeof extractionInfo.remaining_quantity === 'number' && (
          <div
            className={`text-xs rounded-xl px-3 py-2 flex items-center justify-between flex-wrap gap-2 ${
              extractionInfo.remaining_quantity === 0
                ? 'bg-amber-50 border border-amber-200 text-amber-800'
                : 'bg-indigo-50 border border-indigo-200 text-indigo-900'
            }`}
          >
            <span>
              {extractionInfo.remaining_quantity === 0 ? (
                <>
                  AI detected <strong>0</strong> unopened tablets/capsules remaining in this strip — adjust quantity manually if needed.
                </>
              ) : (
                <>
                  Detected <strong>{extractionInfo.remaining_quantity}</strong> remaining in strip
                  {extractionInfo.pack_size && extractionInfo.pack_size !== extractionInfo.remaining_quantity
                    ? ` (full pack printed: ${extractionInfo.pack_size})`
                    : ''}
                  .
                </>
              )}
            </span>
            {extractionInfo.pack_size &&
              extractionInfo.pack_size > 0 &&
              extractionInfo.remaining_quantity !== extractionInfo.pack_size && (
                <div className="flex items-center gap-2">
                  {extractionInfo.remaining_quantity > 0 && packs * packSize !== extractionInfo.remaining_quantity && (
                    <button
                      type="button"
                      onClick={() => {
                        setPacks(1);
                        setPackSize(extractionInfo.remaining_quantity!);
                      }}
                      className="underline font-medium hover:text-indigo-700"
                    >
                      Use detected ({extractionInfo.remaining_quantity})
                    </button>
                  )}
                  {packs * packSize !== extractionInfo.pack_size && (
                    <button
                      type="button"
                      onClick={() => {
                        setPacks(1);
                        setPackSize(extractionInfo.pack_size!);
                      }}
                      className="underline font-medium hover:text-indigo-700"
                    >
                      Use full pack ({extractionInfo.pack_size})
                    </button>
                  )}
                </div>
              )}
          </div>
        )}

        <div className="grid grid-cols-1 sm:grid-cols-2 gap-4">
          <div>
            <label className="block text-sm font-medium text-slate-700 mb-1">Storage Location</label>
            <select
              value={locationId}
              onChange={(e) => setLocationId(Number(e.target.value))}
              className="w-full rounded-xl border border-slate-300 px-3 py-2 text-sm bg-white"
            >
              {locations.map((l) => (
                <option key={l.id} value={l.id}>
                  {l.name}
                </option>
              ))}
            </select>
          </div>
          <div>
            <label className="block text-sm font-medium text-slate-700 mb-1">Shelf / Spot Note (optional)</label>
            <input
              type="text"
              value={subNote}
              onChange={(e) => setSubNote(e.target.value)}
              placeholder="e.g. Top shelf pouch"
              className="w-full rounded-xl border border-slate-300 px-3 py-2 text-sm"
            />
          </div>
        </div>

        <button
          type="submit"
          disabled={saving}
          className="w-full rounded-xl bg-teal-600 text-white py-2.5 text-sm font-semibold hover:bg-teal-700 disabled:opacity-60"
        >
          {saving ? 'Saving...' : `Save Batch (${Number((packs * packSize).toFixed(2))} ${unit})`}
        </button>
      </form>

      {scannerOpen && (
        <Suspense fallback={null}>
          <ScannerModal
            open={scannerOpen}
            initialMode={scannerMode}
            onClose={() => setScannerOpen(false)}
            onDetected={(raw) => void runLookup(brandName, raw)}
            onCapturePhotos={(files) => handleSelectedFiles(files, true)}
          />
        </Suspense>
      )}
    </div>
  );
}
