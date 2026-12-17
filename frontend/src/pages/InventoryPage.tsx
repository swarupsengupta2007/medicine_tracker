import { useEffect, useMemo, useState, type FormEvent } from 'react';
import {
  MapPin,
  MinusCircle,
  Pencil,
  RotateCcw,
  Search,
  SlidersHorizontal,
  Sparkles,
  Trash2,
  X,
} from 'lucide-react';
import { api } from '../api/client';
import type { BatchView, Category, CategoryGroup, CompositionGroup, Location, User } from '../types/api';

type ViewMode = 'grouped' | 'expiry_flat' | 'alpha';

export function InventoryPage({ user }: { user: User }) {
  const [groups, setGroups] = useState<CategoryGroup[]>([]);
  const [categories, setCategories] = useState<Category[]>([]);
  const [locations, setLocations] = useState<Location[]>([]);
  const [query, setQuery] = useState('');
  const [categoryId, setCategoryId] = useState<number>(0);
  const [locationId, setLocationId] = useState<number>(0);
  const [status, setStatus] = useState<'active' | 'archived' | 'disposed'>('active');
  const [viewMode, setViewMode] = useState<ViewMode>('grouped');

  const [editingBatch, setEditingBatch] = useState<BatchView | null>(null);
  const [editQty, setEditQty] = useState('');
  const [editExpiry, setEditExpiry] = useState('');
  const [editLocId, setEditLocId] = useState<number>(1);
  const [editSubNote, setEditSubNote] = useState('');

  const [deductBatch, setDeductBatch] = useState<BatchView | null>(null);
  const [deductAmount, setDeductAmount] = useState('2');

  const [restockingBatch, setRestockingBatch] = useState<BatchView | null>(null);
  const [restockExpiry, setRestockExpiry] = useState('');
  const [restockQty, setRestockQty] = useState('');
  const [restockLocId, setRestockLocId] = useState<number>(1);

  const [editGroup, setEditGroup] = useState<CompositionGroup | null>(null);
  const [groupCategoryId, setGroupCategoryId] = useState<number>(1);
  const [groupThreshold, setGroupThreshold] = useState('');
  const [groupNotes, setGroupNotes] = useState('');

  async function loadFilters() {
    const [cats, locs] = await Promise.all([api.categories(), api.locations()]);
    setCategories(cats.categories);
    setLocations(locs.locations);
  }

  async function loadInventory() {
    const res = await api.inventory({
      q: query || undefined,
      category_id: categoryId || undefined,
      location_id: locationId || undefined,
      status,
    });
    setGroups(res.categories);
  }

  useEffect(() => {
    void loadFilters();
  }, []);

  useEffect(() => {
    void loadInventory();
  }, [query, categoryId, locationId, status]);

  const flatBatches = useMemo(() => {
    const rows: Array<{
      batch: BatchView;
      categoryName: string;
      categoryColor: string;
      compositionName: string;
    }> = [];
    for (const cat of groups) {
      for (const cg of cat.groups) {
        for (const batch of cg.batches) {
          rows.push({
            batch,
            categoryName: cat.category.name,
            categoryColor: cat.category.color,
            compositionName: cg.display_name,
          });
        }
      }
    }
    return rows.sort((a, b) => a.batch.expiry_ym.localeCompare(b.batch.expiry_ym));
  }, [groups]);

  const alphaGroups = useMemo(() => {
    const list: Array<{ group: CompositionGroup; categoryName: string; categoryColor: string }> = [];
    for (const cat of groups) {
      for (const cg of cat.groups) {
        list.push({
          group: cg,
          categoryName: cat.category.name,
          categoryColor: cat.category.color,
        });
      }
    }
    return list.sort((a, b) => a.group.display_name.localeCompare(b.group.display_name));
  }, [groups]);

  async function consumeAmount(batchId: number, amount: number) {
    await api.consumeBatch(batchId, amount);
    await loadInventory();
  }

  async function disposeOne(batchId: number) {
    await api.disposeBatch(batchId);
    await loadInventory();
  }

  function openEdit(b: BatchView) {
    setEditingBatch(b);
    setEditQty(String(b.quantity));
    setEditExpiry(b.expiry_display);
    setEditLocId(b.location_id);
    setEditSubNote(b.sub_note ?? '');
  }

  async function saveEdit(e: FormEvent) {
    e.preventDefault();
    if (!editingBatch) return;
    await api.updateBatch(editingBatch.id, {
      quantity: Number(editQty),
      expiry: editExpiry,
      location_id: editLocId,
      sub_note: editSubNote,
    });
    setEditingBatch(null);
    await loadInventory();
  }

  async function saveCustomDeduct(e: FormEvent) {
    e.preventDefault();
    if (!deductBatch) return;
    const amt = Number(deductAmount);
    if (amt <= 0) return;
    await consumeAmount(deductBatch.id, amt);
    setDeductBatch(null);
  }

  function openRestock(b: BatchView) {
    setRestockingBatch(b);
    setRestockExpiry('');
    setRestockQty(String(b.initial_quantity || 10));
    setRestockLocId(b.location_id);
  }

  async function saveRestock(e: FormEvent) {
    e.preventDefault();
    if (!restockingBatch) return;
    await api.restockBatch(restockingBatch.id, {
      expiry: restockExpiry,
      quantity: Number(restockQty),
      location_id: restockLocId,
    });
    setRestockingBatch(null);
    setStatus('active');
    await loadInventory();
  }

  function openGroupModal(cg: CompositionGroup) {
    setEditGroup(cg);
    setGroupCategoryId(cg.category_id);
    setGroupThreshold(
      cg.low_stock_threshold !== undefined ? String(cg.low_stock_threshold) : '',
    );
    setGroupNotes(cg.notes ?? '');
  }

  async function saveGroup(e: FormEvent) {
    e.preventDefault();
    if (!editGroup) return;
    const trimmed = groupThreshold.trim();
    await api.updateGroup(editGroup.id, {
      category_id: groupCategoryId,
      notes: groupNotes,
      ...(trimmed === ''
        ? { clear_low_stock: true }
        : {
            low_stock_threshold: Number(trimmed),
            low_stock_unit: editGroup.batches[0]?.unit ?? editGroup.low_stock_unit ?? 'tablets',
          }),
    });
    setEditGroup(null);
    await loadInventory();
  }

  const canWrite = user.role !== 'viewer';

  function renderBatchRow(b: BatchView, extraSubtitle?: string) {
    return (
      <div
        key={b.id}
        className={`py-2.5 flex flex-col sm:flex-row sm:items-center justify-between gap-2 ${
          b.is_earliest_fefo && status === 'active' && viewMode !== 'expiry_flat'
            ? 'bg-teal-50/50 -mx-2 px-2 rounded-xl'
            : ''
        }`}
      >
        <div className="space-y-0.5">
          <div className="flex items-center gap-2 flex-wrap">
            <span className="font-medium text-sm text-slate-900">{b.brand_name}</span>
            {extraSubtitle && (
              <span className="text-xs px-2 py-0.5 rounded-full bg-slate-100 text-slate-700">
                {extraSubtitle}
              </span>
            )}
            {b.is_earliest_fefo && status === 'active' && (
              <span className="inline-flex items-center gap-1 text-xs font-medium px-2 py-0.5 rounded-full bg-teal-100 text-teal-800">
                <Sparkles className="h-3 w-3" /> Use First (FEFO)
              </span>
            )}
            <span
              className={`text-xs font-medium px-2 py-0.5 rounded-full ${
                b.expiry_state === 'expired'
                  ? 'bg-red-100 text-red-700'
                  : b.expiry_state === 'critical' || b.expiry_state === 'soon'
                    ? 'bg-amber-100 text-amber-800'
                    : 'bg-slate-100 text-slate-700'
              }`}
            >
              EXP {b.expiry_display}
            </span>
          </div>
          <p className="text-xs text-slate-500 flex items-center gap-2">
            <span className="inline-flex items-center gap-1">
              <MapPin className="h-3.5 w-3.5" /> {b.location_name}
              {b.sub_note ? ` — ${b.sub_note}` : ''}
            </span>
            <span>•</span>
            <span>
              {b.quantity} {b.unit}
            </span>
          </p>
        </div>

        {canWrite && (
          <div className="flex items-center gap-1.5 flex-wrap">
            {status === 'active' ? (
              <>
                <button
                  onClick={() => void consumeAmount(b.id, 1)}
                  className="px-2.5 py-1.5 rounded-lg border border-slate-300 text-xs font-medium hover:bg-white"
                >
                  -1
                </button>
                <button
                  onClick={() => {
                    setDeductBatch(b);
                    setDeductAmount('2');
                  }}
                  className="px-2 py-1.5 rounded-lg border border-slate-200 text-slate-700 text-xs hover:bg-white flex items-center gap-1"
                >
                  <MinusCircle className="h-3 w-3" /> Deduct
                </button>
                <button
                  onClick={() => openEdit(b)}
                  className="px-2 py-1.5 rounded-lg border border-slate-200 text-slate-600 text-xs hover:bg-white flex items-center gap-1"
                >
                  <Pencil className="h-3 w-3" /> Edit
                </button>
                <button
                  onClick={() => void disposeOne(b.id)}
                  className="px-2 py-1.5 rounded-lg border border-red-200 text-red-700 text-xs hover:bg-red-50 flex items-center gap-1"
                >
                  <Trash2 className="h-3 w-3" /> Dispose
                </button>
              </>
            ) : (
              <button
                onClick={() => openRestock(b)}
                className="px-3 py-1.5 rounded-lg bg-teal-600 text-white text-xs font-medium hover:bg-teal-700 flex items-center gap-1.5"
              >
                <RotateCcw className="h-3.5 w-3.5" /> Restock
              </button>
            )}
          </div>
        )}
      </div>
    );
  }

  function renderCompositionCard(
    comp: CompositionGroup,
    categoryMeta?: { name: string; color: string },
  ) {
    return (
      <div key={comp.id} className="bg-white rounded-2xl border border-slate-200 p-4 space-y-3">
        <div className="flex items-center justify-between flex-wrap gap-2">
          <div>
            <div className="flex items-center gap-2 flex-wrap">
              <h4 className="font-semibold text-slate-900">{comp.display_name}</h4>
              {categoryMeta && (
                <span className="inline-flex items-center gap-1.5 text-xs px-2 py-0.5 rounded-full bg-slate-100 text-slate-700">
                  <span
                    className="h-2 w-2 rounded-full"
                    style={{ backgroundColor: categoryMeta.color }}
                  />
                  {categoryMeta.name}
                </span>
              )}
            </div>
            <p className="text-xs text-slate-500">
              Total ({status}): {comp.total_quantity} {comp.batches[0]?.unit ?? ''}
              {comp.low_stock_threshold !== undefined
                ? ` • Low-stock alert <= ${comp.low_stock_threshold}`
                : ''}
            </p>
            {comp.notes && <p className="text-xs text-slate-600 mt-1">{comp.notes}</p>}
          </div>
          <div className="flex items-center gap-2">
            {comp.is_low_stock && status === 'active' && (
              <span className="text-xs font-medium px-2.5 py-1 rounded-full bg-indigo-100 text-indigo-800">
                Low Stock
              </span>
            )}
            {canWrite && (
              <button
                onClick={() => openGroupModal(comp)}
                className="text-xs px-2.5 py-1 rounded-lg border border-slate-200 text-slate-600 hover:bg-slate-50 flex items-center gap-1"
              >
                <SlidersHorizontal className="h-3 w-3" /> Group Settings
              </button>
            )}
          </div>
        </div>

        <div className="divide-y divide-slate-100">
          {comp.batches.map((b) => renderBatchRow(b))}
        </div>
      </div>
    );
  }

  return (
    <div className="space-y-6">
      <div className="flex flex-col sm:flex-row sm:items-end justify-between gap-3">
        <div>
          <h2 className="text-2xl font-bold text-slate-900">Medicines by Composition</h2>
          <p className="text-sm text-slate-500">
            Grouped by therapeutic category and exact ingredient + strength, sorted FEFO.
          </p>
        </div>

        <div className="inline-flex rounded-xl bg-white border border-slate-200 p-1">
          {(['active', 'archived', 'disposed'] as const).map((s) => (
            <button
              key={s}
              onClick={() => setStatus(s)}
              className={`px-3 py-1.5 rounded-lg text-xs font-medium capitalize transition-colors ${
                status === s ? 'bg-teal-600 text-white' : 'text-slate-600 hover:bg-slate-50'
              }`}
            >
              {s}
            </button>
          ))}
        </div>
      </div>

      <div className="bg-white rounded-2xl border border-slate-200 p-4 grid gap-3 sm:grid-cols-5">
        <div className="sm:col-span-2 relative">
          <Search className="h-4 w-4 text-slate-400 absolute left-3 top-3" />
          <input
            type="text"
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            placeholder="Find brand, ingredient, or location..."
            className="w-full pl-9 pr-3 py-2 rounded-xl border border-slate-300 text-sm"
          />
        </div>
        <select
          value={categoryId}
          onChange={(e) => setCategoryId(Number(e.target.value))}
          className="rounded-xl border border-slate-300 px-3 py-2 text-sm bg-white"
        >
          <option value={0}>All Categories</option>
          {categories.map((c) => (
            <option key={c.id} value={c.id}>
              {c.name}
            </option>
          ))}
        </select>
        <select
          value={locationId}
          onChange={(e) => setLocationId(Number(e.target.value))}
          className="rounded-xl border border-slate-300 px-3 py-2 text-sm bg-white"
        >
          <option value={0}>All Locations</option>
          {locations.map((l) => (
            <option key={l.id} value={l.id}>
              {l.name}
            </option>
          ))}
        </select>
        <select
          value={viewMode}
          onChange={(e) => setViewMode(e.target.value as ViewMode)}
          className="rounded-xl border border-slate-300 px-3 py-2 text-sm bg-white"
        >
          <option value="grouped">Sort: Category (FEFO)</option>
          <option value="expiry_flat">Sort: Expiry Date (Flat)</option>
          <option value="alpha">Sort: Composition A–Z</option>
        </select>
      </div>

      {groups.length === 0 ? (
        <div className="bg-white rounded-2xl border border-slate-200 p-8 text-center text-sm text-slate-500">
          No {status} medicines found matching your filters.
        </div>
      ) : viewMode === 'expiry_flat' ? (
        <div className="bg-white rounded-2xl border border-slate-200 p-4 divide-y divide-slate-100">
          {flatBatches.map(({ batch, categoryName, compositionName }) =>
            renderBatchRow(batch, `${compositionName} • ${categoryName}`),
          )}
        </div>
      ) : viewMode === 'alpha' ? (
        <div className="grid gap-4">
          {alphaGroups.map(({ group, categoryName, categoryColor }) =>
            renderCompositionCard(group, { name: categoryName, color: categoryColor }),
          )}
        </div>
      ) : (
        <div className="space-y-6">
          {groups.map((catBlock) => (
            <section key={catBlock.category.id} className="space-y-3">
              <div className="flex items-center gap-2">
                <span
                  className="h-3 w-3 rounded-full"
                  style={{ backgroundColor: catBlock.category.color }}
                />
                <h3 className="text-lg font-semibold text-slate-900">{catBlock.category.name}</h3>
              </div>

              <div className="grid gap-4">
                {catBlock.groups.map((comp) => renderCompositionCard(comp))}
              </div>
            </section>
          ))}
        </div>
      )}

      {deductBatch && (
        <Modal title={`Deduct Stock: ${deductBatch.brand_name}`} onClose={() => setDeductBatch(null)}>
          <form onSubmit={(e) => void saveCustomDeduct(e)} className="space-y-3">
            <div>
              <label className="block text-xs font-medium text-slate-600 mb-1">
                Amount to deduct ({deductBatch.unit}) — available: {deductBatch.quantity}
              </label>
              <input
                type="number"
                min={0.1}
                step="any"
                required
                value={deductAmount}
                onChange={(e) => setDeductAmount(e.target.value)}
                className="w-full rounded-xl border border-slate-300 px-3 py-2 text-sm"
              />
            </div>
            <div className="flex gap-2">
              {[2, 3, 5, 10].map((preset) => (
                <button
                  key={preset}
                  type="button"
                  onClick={() => setDeductAmount(String(preset))}
                  className="px-2.5 py-1 rounded-lg border border-slate-200 text-xs hover:bg-slate-50"
                >
                  -{preset}
                </button>
              ))}
            </div>
            <button type="submit" className="w-full rounded-xl bg-teal-600 text-white py-2 text-sm font-medium">
              Deduct {deductAmount} {deductBatch.unit}
            </button>
          </form>
        </Modal>
      )}

      {editingBatch && (
        <Modal title={`Edit ${editingBatch.brand_name}`} onClose={() => setEditingBatch(null)}>
          <form onSubmit={(e) => void saveEdit(e)} className="space-y-3">
            <div className="grid grid-cols-2 gap-3">
              <div>
                <label className="block text-xs font-medium text-slate-600 mb-1">Quantity ({editingBatch.unit})</label>
                <input
                  type="number"
                  min={0}
                  step="any"
                  required
                  value={editQty}
                  onChange={(e) => setEditQty(e.target.value)}
                  className="w-full rounded-xl border border-slate-300 px-3 py-2 text-sm"
                />
              </div>
              <div>
                <label className="block text-xs font-medium text-slate-600 mb-1">Expiry (MM/YYYY)</label>
                <input
                  type="text"
                  required
                  value={editExpiry}
                  onChange={(e) => setEditExpiry(e.target.value)}
                  className="w-full rounded-xl border border-slate-300 px-3 py-2 text-sm"
                />
              </div>
            </div>
            <div>
              <label className="block text-xs font-medium text-slate-600 mb-1">Location</label>
              <select
                value={editLocId}
                onChange={(e) => setEditLocId(Number(e.target.value))}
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
              <label className="block text-xs font-medium text-slate-600 mb-1">Shelf / Spot Note</label>
              <input
                type="text"
                value={editSubNote}
                onChange={(e) => setEditSubNote(e.target.value)}
                className="w-full rounded-xl border border-slate-300 px-3 py-2 text-sm"
              />
            </div>
            <button type="submit" className="w-full rounded-xl bg-teal-600 text-white py-2 text-sm font-medium">
              Save Changes
            </button>
          </form>
        </Modal>
      )}

      {restockingBatch && (
        <Modal title={`Restock ${restockingBatch.brand_name}`} onClose={() => setRestockingBatch(null)}>
          <form onSubmit={(e) => void saveRestock(e)} className="space-y-3">
            <div className="grid grid-cols-2 gap-3">
              <div>
                <label className="block text-xs font-medium text-slate-600 mb-1">New Expiry (MM/YYYY)</label>
                <input
                  type="text"
                  required
                  placeholder="08/2028"
                  value={restockExpiry}
                  onChange={(e) => setRestockExpiry(e.target.value)}
                  className="w-full rounded-xl border border-slate-300 px-3 py-2 text-sm"
                />
              </div>
              <div>
                <label className="block text-xs font-medium text-slate-600 mb-1">Quantity ({restockingBatch.unit})</label>
                <input
                  type="number"
                  min={0.1}
                  step="any"
                  required
                  value={restockQty}
                  onChange={(e) => setRestockQty(e.target.value)}
                  className="w-full rounded-xl border border-slate-300 px-3 py-2 text-sm"
                />
              </div>
            </div>
            <div>
              <label className="block text-xs font-medium text-slate-600 mb-1">Location</label>
              <select
                value={restockLocId}
                onChange={(e) => setRestockLocId(Number(e.target.value))}
                className="w-full rounded-xl border border-slate-300 px-3 py-2 text-sm bg-white"
              >
                {locations.map((l) => (
                  <option key={l.id} value={l.id}>
                    {l.name}
                  </option>
                ))}
              </select>
            </div>
            <button type="submit" className="w-full rounded-xl bg-teal-600 text-white py-2 text-sm font-medium">
              Add Restock Batch
            </button>
          </form>
        </Modal>
      )}

      {editGroup && (
        <Modal title={`Group Settings: ${editGroup.display_name}`} onClose={() => setEditGroup(null)}>
          <form onSubmit={(e) => void saveGroup(e)} className="space-y-3">
            <div>
              <label className="block text-xs font-medium text-slate-600 mb-1">Therapeutic Category</label>
              <select
                value={groupCategoryId}
                onChange={(e) => setGroupCategoryId(Number(e.target.value))}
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
              <label className="block text-xs font-medium text-slate-600 mb-1">
                Low-stock threshold across all active batches (blank to disable)
              </label>
              <input
                type="number"
                min={0}
                step="any"
                value={groupThreshold}
                onChange={(e) => setGroupThreshold(e.target.value)}
                placeholder="e.g. 5"
                className="w-full rounded-xl border border-slate-300 px-3 py-2 text-sm"
              />
            </div>
            <div>
              <label className="block text-xs font-medium text-slate-600 mb-1">Group Notes (usage, dosage, warnings)</label>
              <textarea
                rows={2}
                value={groupNotes}
                onChange={(e) => setGroupNotes(e.target.value)}
                placeholder="e.g. Take after food"
                className="w-full rounded-xl border border-slate-300 px-3 py-2 text-sm"
              />
            </div>
            <button type="submit" className="w-full rounded-xl bg-indigo-600 text-white py-2 text-sm font-medium">
              Save Group Settings
            </button>
          </form>
        </Modal>
      )}
    </div>
  );
}

function Modal({
  title,
  onClose,
  children,
}: {
  title: string;
  onClose: () => void;
  children: React.ReactNode;
}) {
  return (
    <div className="fixed inset-0 z-50 bg-slate-900/50 flex items-center justify-center p-4">
      <div className="bg-white rounded-2xl max-w-md w-full p-5 shadow-xl space-y-4">
        <div className="flex items-center justify-between">
          <h3 className="font-semibold text-slate-900">{title}</h3>
          <button onClick={onClose} className="p-1 rounded-lg hover:bg-slate-100">
            <X className="h-4 w-4" />
          </button>
        </div>
        {children}
      </div>
    </div>
  );
}
