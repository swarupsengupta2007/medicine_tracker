import { useEffect, useState } from 'react';
import { History } from 'lucide-react';
import { api } from '../api/client';
import type { ActivityEntry } from '../types/api';

const actionBadge: Record<ActivityEntry['action'], string> = {
  add: 'bg-teal-100 text-teal-800',
  consume: 'bg-sky-100 text-sky-800',
  restock: 'bg-emerald-100 text-emerald-800',
  edit: 'bg-amber-100 text-amber-800',
  dispose: 'bg-red-100 text-red-700',
};

export function ActivityPage() {
  const [entries, setEntries] = useState<ActivityEntry[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState('');

  useEffect(() => {
    void api
      .activity()
      .then((res) => setEntries(res.activity))
      .catch((err) => setError(err instanceof Error ? err.message : 'Failed to load activity log'))
      .finally(() => setLoading(false));
  }, []);

  if (loading) {
    return <p className="text-sm text-slate-500">Loading activity history...</p>;
  }
  if (error) {
    return <p className="text-sm text-red-600">{error}</p>;
  }

  return (
    <div className="space-y-6 max-w-3xl">
      <div>
        <h2 className="text-2xl font-bold text-slate-900">Household Activity</h2>
        <p className="text-sm text-slate-500">Recent additions, doses taken, edits, restocks, and disposals</p>
      </div>

      <div className="bg-white rounded-2xl border border-slate-200 divide-y divide-slate-100">
        {entries.length === 0 ? (
          <div className="p-8 text-center text-sm text-slate-500 flex flex-col items-center gap-2">
            <History className="h-6 w-6 text-slate-400" />
            No activity recorded yet.
          </div>
        ) : (
          entries.map((entry) => (
            <div key={entry.id} className="p-4 flex items-center justify-between gap-3">
              <div className="space-y-0.5">
                <div className="flex items-center gap-2 flex-wrap">
                  <span
                    className={`text-[11px] font-semibold uppercase px-2 py-0.5 rounded-full ${
                      actionBadge[entry.action] ?? 'bg-slate-100 text-slate-700'
                    }`}
                  >
                    {entry.action}
                  </span>
                  <span className="font-medium text-sm text-slate-900">
                    {entry.brand_name || 'Medicine'}
                  </span>
                  {entry.delta_quantity !== 0 && (
                    <span className="text-xs font-medium text-slate-600">
                      ({entry.delta_quantity > 0 ? `+${entry.delta_quantity}` : entry.delta_quantity})
                    </span>
                  )}
                </div>
                <p className="text-xs text-slate-500">
                  {entry.user_name}
                  {entry.details ? ` • ${entry.details}` : ''}
                </p>
              </div>
              <time className="text-xs text-slate-400 whitespace-nowrap">
                {new Date(entry.created_at).toLocaleString()}
              </time>
            </div>
          ))
        )}
      </div>
    </div>
  );
}
