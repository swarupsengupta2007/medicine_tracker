import { useEffect, useState } from 'react';
import { AlertTriangle, Clock, MapPin, PackageMinus, Trash2 } from 'lucide-react';
import { api } from '../api/client';
import type { DashboardResponse, User } from '../types/api';

export function DashboardPage({ user }: { user: User }) {
  const [data, setData] = useState<DashboardResponse | null>(null);
  const [error, setError] = useState('');

  async function load() {
    try {
      setData(await api.dashboard());
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to load dashboard');
    }
  }

  useEffect(() => {
    void load();
  }, []);

  async function handleConsume(id: number) {
    await api.consumeBatch(id, 1);
    await load();
  }

  async function handleDispose(id: number) {
    await api.disposeBatch(id);
    await load();
  }

  if (error) {
    return <p className="text-sm text-red-600">{error}</p>;
  }
  if (!data) {
    return <p className="text-sm text-slate-500">Loading dashboard...</p>;
  }

  const canWrite = user.role !== 'viewer';

  return (
    <div className="space-y-6">
      <div>
        <h2 className="text-2xl font-bold text-slate-900">Household Overview</h2>
        <p className="text-sm text-slate-500">Expiring batches (FEFO) and low-stock composition groups</p>
      </div>

      <div className="grid grid-cols-2 md:grid-cols-4 gap-3">
        <StatCard label="Active Batches" value={data.summary.total_active_batches} tone="slate" />
        <StatCard label="Expiring Soon" value={data.summary.expiring_soon_count} tone="amber" />
        <StatCard label="Expired" value={data.summary.expired_count} tone="red" />
        <StatCard label="Low Stock" value={data.summary.low_stock_count} tone="indigo" />
      </div>

      <section className="bg-white rounded-2xl border border-slate-200 p-5 space-y-4">
        <div className="flex items-center gap-2 font-semibold text-slate-900">
          <Clock className="h-4 w-4 text-amber-600" />
          Expiring & Expired Queue
        </div>

        {data.expiring_batches.length === 0 ? (
          <p className="text-sm text-slate-500">No batches are expired or expiring within 90 days.</p>
        ) : (
          <div className="divide-y divide-slate-100">
            {data.expiring_batches.map((b) => (
              <div key={b.id} className="py-3 flex flex-col sm:flex-row sm:items-center justify-between gap-3">
                <div>
                  <div className="flex items-center gap-2 flex-wrap">
                    <span className="font-semibold text-slate-900">{b.brand_name}</span>
                    <span className="text-xs px-2 py-0.5 rounded-full bg-slate-100 text-slate-700">
                      {b.composition}
                    </span>
                    <span
                      className={`text-xs font-medium px-2 py-0.5 rounded-full ${
                        b.expiry_state === 'expired'
                          ? 'bg-red-100 text-red-700'
                          : 'bg-amber-100 text-amber-800'
                      }`}
                    >
                      EXP {b.expiry_display}
                    </span>
                  </div>
                  <p className="text-xs text-slate-500 mt-1 flex items-center gap-2">
                    <span className="inline-flex items-center gap-1">
                      <MapPin className="h-3.5 w-3.5" /> {b.location_name}
                      {b.sub_note ? ` (${b.sub_note})` : ''}
                    </span>
                    <span>•</span>
                    <span>
                      {b.quantity} {b.unit}
                    </span>
                  </p>
                </div>

                {canWrite && (
                  <div className="flex items-center gap-2">
                    <button
                      onClick={() => handleConsume(b.id)}
                      className="px-2.5 py-1.5 rounded-lg border border-slate-300 text-xs font-medium hover:bg-slate-50"
                    >
                      -1
                    </button>
                    <button
                      onClick={() => handleDispose(b.id)}
                      className="px-2.5 py-1.5 rounded-lg border border-red-200 text-red-700 text-xs font-medium hover:bg-red-50 flex items-center gap-1"
                    >
                      <Trash2 className="h-3.5 w-3.5" /> Dispose
                    </button>
                  </div>
                )}
              </div>
            ))}
          </div>
        )}
      </section>

      <section className="bg-white rounded-2xl border border-slate-200 p-5 space-y-4">
        <div className="flex items-center gap-2 font-semibold text-slate-900">
          <PackageMinus className="h-4 w-4 text-indigo-600" />
          Low-Stock Composition Groups
        </div>

        {data.low_stock_groups.length === 0 ? (
          <p className="text-sm text-slate-500">All tracked composition groups are above threshold.</p>
        ) : (
          <div className="grid gap-3 sm:grid-cols-2">
            {data.low_stock_groups.map((g) => (
              <div key={g.group_id} className="rounded-xl border border-indigo-200 bg-indigo-50/40 p-3.5">
                <div className="flex items-center justify-between">
                  <span className="font-medium text-slate-900">{g.display_name}</span>
                  <AlertTriangle className="h-4 w-4 text-indigo-600" />
                </div>
                <p className="text-xs text-slate-600 mt-1">
                  {g.total_quantity} {g.unit} left (threshold: {g.threshold})
                </p>
              </div>
            ))}
          </div>
        )}
      </section>
    </div>
  );
}

function StatCard({
  label,
  value,
  tone,
}: {
  label: string;
  value: number;
  tone: 'slate' | 'amber' | 'red' | 'indigo';
}) {
  const styles = {
    slate: 'bg-white border-slate-200 text-slate-900',
    amber: 'bg-amber-50 border-amber-200 text-amber-900',
    red: 'bg-red-50 border-red-200 text-red-900',
    indigo: 'bg-indigo-50 border-indigo-200 text-indigo-900',
  }[tone];

  return (
    <div className={`rounded-2xl border p-4 ${styles}`}>
      <p className="text-xs font-medium opacity-75">{label}</p>
      <p className="text-2xl font-bold mt-1">{value}</p>
    </div>
  );
}
