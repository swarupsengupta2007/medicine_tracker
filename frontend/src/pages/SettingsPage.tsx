import { useEffect, useState, type FormEvent } from 'react';
import { startRegistration } from '@simplewebauthn/browser';
import {
  Bell,
  Copy,
  Database,
  Download,
  KeyRound,
  MapPin,
  Pencil,
  Send,
  ServerCog,
  Tags,
  Trash2,
  Upload,
  Users,
} from 'lucide-react';
import { api } from '../api/client';
import type {
  Category,
  InviteSummary,
  Location,
  NotificationChannel,
  PasskeyInfo,
  Role,
  User,
} from '../types/api';

export function SettingsPage({ user }: { user: User }) {
  const [passkeys, setPasskeys] = useState<PasskeyInfo[]>([]);
  const [passkeyLabel, setPasskeyLabel] = useState('This Device');

  const [channels, setChannels] = useState<NotificationChannel[]>([]);
  const [chType, setChType] = useState('ntfy');
  const [chLabel, setChLabel] = useState('My Phone (ntfy)');
  const [chTarget, setChTarget] = useState('');
  const [chFreq, setChFreq] = useState<'daily' | 'weekly' | 'disabled'>('daily');
  const [chLeadDays, setChLeadDays] = useState('90,30,0');
  const [chNotifyLow, setChNotifyLow] = useState(true);
  const [editingChannelId, setEditingChannelId] = useState<number | null>(null);
  const [editChLabel, setEditChLabel] = useState('');
  const [editChTarget, setEditChTarget] = useState('');
  const [editChFreq, setEditChFreq] = useState<'daily' | 'weekly' | 'disabled'>('daily');
  const [editChLead, setEditChLead] = useState('90,30,0');
  const [editChLow, setEditChLow] = useState(true);

  const [locations, setLocations] = useState<Location[]>([]);
  const [newLoc, setNewLoc] = useState('');
  const [editLocId, setEditLocId] = useState<number | null>(null);
  const [editLocName, setEditLocName] = useState('');
  const [mergeFrom, setMergeFrom] = useState<number>(0);
  const [mergeTo, setMergeTo] = useState<number>(0);

  const [categories, setCategories] = useState<Category[]>([]);
  const [newCatName, setNewCatName] = useState('');
  const [newCatColor, setNewCatColor] = useState('#0d9488');
  const [editCatId, setEditCatId] = useState<number | null>(null);
  const [editCatName, setEditCatName] = useState('');
  const [editCatColor, setEditCatColor] = useState('#0d9488');

  const [users, setUsers] = useState<User[]>([]);
  const [invites, setInvites] = useState<InviteSummary[]>([]);
  const [resetPwUserId, setResetPwUserId] = useState<number | null>(null);
  const [resetPwValue, setResetPwValue] = useState('');
  const [newUserName, setNewUserName] = useState('');
  const [newUserDisplay, setNewUserDisplay] = useState('');
  const [newUserPass, setNewUserPass] = useState('');
  const [newUserRole, setNewUserRole] = useState<Role>('member');
  const [inviteRole, setInviteRole] = useState<Role>('member');
  const [inviteURL, setInviteURL] = useState('');

  const [catalogCount, setCatalogCount] = useState<number>(0);
  const [csvFile, setCsvFile] = useState<File | null>(null);
  const [csvReplace, setCsvReplace] = useState(false);
  const [mergeCsvFile, setMergeCsvFile] = useState<File | null>(null);
  const [showColOverrides, setShowColOverrides] = useState(false);
  const [colOverrides, setColOverrides] = useState({
    col_brand: '',
    col_composition: '',
    col_manufacturer: '',
    col_form: '',
    col_pack_size: '',
    col_category: '',
    col_barcode: '',
  });

  const [llmBaseUrl, setLlmBaseUrl] = useState('');
  const [llmModel, setLlmModel] = useState('');
  const [llmApiKey, setLlmApiKey] = useState('');

  const [statusMsg, setStatusMsg] = useState('');
  const [errorMsg, setErrorMsg] = useState('');

  async function load() {
    const [pk, ch, loc, cats] = await Promise.all([
      api.myPasskeys(),
      api.myNotifications(),
      api.locations(),
      api.categories(),
    ]);
    setPasskeys(pk.passkeys);
    setChannels(ch.channels);
    setLocations(loc.locations);
    setCategories(cats.categories);

    if (user.role === 'admin') {
      const [cfg, uList, invList, catStats] = await Promise.all([
        api.adminSettings(),
        api.users(),
        api.invites(),
        api.catalogStats(),
      ]);
      setLlmBaseUrl(cfg.llm_base_url ?? '');
      setLlmModel(cfg.llm_model ?? '');
      setUsers(uList.users);
      setInvites(invList.invites);
      setCatalogCount(catStats.count);
    }
  }

  useEffect(() => {
    void load();
  }, [user.role]);

  async function runAction(fn: () => Promise<void>, successMessage?: string) {
    setErrorMsg('');
    setStatusMsg('');
    try {
      await fn();
      if (successMessage) setStatusMsg(successMessage);
    } catch (err) {
      setErrorMsg(err instanceof Error ? err.message : 'Operation failed');
    }
  }

  async function registerPasskey(e: FormEvent) {
    e.preventDefault();
    await runAction(async () => {
      const options = await api.passkeyRegisterBegin();
      const attResp = await startRegistration({ optionsJSON: options });
      await api.passkeyRegisterFinish(passkeyLabel, attResp);
      await load();
    }, 'Passkey registered successfully.');
  }

  async function addChannel(e: FormEvent) {
    e.preventDefault();
    await runAction(async () => {
      await api.createNotification({
        channel_type: chType,
        label: chLabel,
        target_url: chTarget,
        digest_frequency: chFreq,
        lead_days_csv: chLeadDays || '90,30,0',
        notify_low_stock: chNotifyLow,
      });
      setChTarget('');
      await load();
    }, 'Notification channel added.');
  }

  function startEditChannel(ch: NotificationChannel) {
    setEditingChannelId(ch.id);
    setEditChLabel(ch.label);
    setEditChTarget(ch.target_url);
    setEditChFreq(ch.digest_frequency);
    setEditChLead(ch.lead_days_csv);
    setEditChLow(ch.notify_low_stock);
  }

  async function saveEditChannel(e: FormEvent) {
    e.preventDefault();
    if (!editingChannelId) return;
    await runAction(async () => {
      await api.updateNotification(editingChannelId, {
        label: editChLabel,
        target_url: editChTarget,
        digest_frequency: editChFreq,
        lead_days_csv: editChLead,
        notify_low_stock: editChLow,
      });
      setEditingChannelId(null);
      await load();
    }, 'Notification channel updated.');
  }

  async function addLocation(e: FormEvent) {
    e.preventDefault();
    if (!newLoc.trim()) return;
    await runAction(async () => {
      await api.createLocation({ name: newLoc.trim() });
      setNewLoc('');
      await load();
    });
  }

  async function saveLocationEdit(e: FormEvent) {
    e.preventDefault();
    if (!editLocId || !editLocName.trim()) return;
    await runAction(async () => {
      await api.updateLocation(editLocId, { name: editLocName.trim() });
      setEditLocId(null);
      await load();
    }, 'Location renamed.');
  }

  async function mergeLocationPair(e: FormEvent) {
    e.preventDefault();
    if (!mergeFrom || !mergeTo || mergeFrom === mergeTo) return;
    await runAction(async () => {
      await api.mergeLocations(mergeFrom, mergeTo);
      setMergeFrom(0);
      setMergeTo(0);
      await load();
    }, 'Locations merged.');
  }

  async function addCategory(e: FormEvent) {
    e.preventDefault();
    if (!newCatName.trim()) return;
    await runAction(async () => {
      await api.createCategory({ name: newCatName.trim(), color: newCatColor });
      setNewCatName('');
      await load();
    }, 'Category created.');
  }

  async function saveCategoryEdit(e: FormEvent) {
    e.preventDefault();
    if (!editCatId || !editCatName.trim()) return;
    await runAction(async () => {
      await api.updateCategory(editCatId, { name: editCatName.trim(), color: editCatColor });
      setEditCatId(null);
      await load();
    }, 'Category updated.');
  }

  async function createUser(e: FormEvent) {
    e.preventDefault();
    await runAction(async () => {
      await api.createUser({
        username: newUserName,
        display_name: newUserDisplay || newUserName,
        password: newUserPass,
        role: newUserRole,
      });
      setNewUserName('');
      setNewUserDisplay('');
      setNewUserPass('');
      await load();
    }, 'Household user created.');
  }

  async function saveUserPasswordReset(e: FormEvent) {
    e.preventDefault();
    if (!resetPwUserId || resetPwValue.length < 8) return;
    await runAction(async () => {
      await api.updateUser(resetPwUserId, { password: resetPwValue });
      setResetPwUserId(null);
      setResetPwValue('');
    }, 'User password updated.');
  }

  async function generateInvite() {
    await runAction(async () => {
      const res = await api.createInvite({ role: inviteRole, expires_hours: 72 });
      setInviteURL(`${window.location.origin}/?invite=${res.token}`);
      await load();
    });
  }

  async function uploadCatalog(e: FormEvent) {
    e.preventDefault();
    if (!csvFile) return;
    await runAction(async () => {
      const fd = new FormData();
      fd.append('file', csvFile);
      if (csvReplace) fd.append('replace', 'true');
      for (const [k, v] of Object.entries(colOverrides)) {
        if (v.trim()) fd.append(k, v.trim());
      }
      const res = await api.importCatalogCSV(fd);
      setCsvFile(null);
      await load();
      setStatusMsg(`Imported ${res.imported} catalog entries (${res.skipped} skipped).`);
    });
  }

  async function exportMergedCatalog(e: FormEvent) {
    e.preventDefault();
    await runAction(async () => {
      const { blob, filename, total, appended } = await api.mergeExportCatalogCSV(
        mergeCsvFile,
        colOverrides,
      );
      const url = URL.createObjectURL(blob);
      const a = document.createElement('a');
      a.href = url;
      a.download = filename;
      document.body.appendChild(a);
      a.click();
      a.remove();
      URL.revokeObjectURL(url);
      setStatusMsg(
        mergeCsvFile
          ? `Merged CSV downloaded (${appended} newly cached entries appended, ${total} total rows).`
          : `Exported ${total} catalog entries.`,
      );
    });
  }

  async function saveLLM(e: FormEvent) {
    e.preventDefault();
    await runAction(async () => {
      const payload: Record<string, string> = {
        llm_base_url: llmBaseUrl,
        llm_model: llmModel,
      };
      if (llmApiKey.trim()) payload.llm_api_key = llmApiKey.trim();
      await api.updateAdminSettings(payload);
      setLlmApiKey('');
    }, 'LLM settings saved.');
  }

  return (
    <div className="space-y-6 max-w-3xl">
      <div>
        <h2 className="text-2xl font-bold text-slate-900">Settings</h2>
        <p className="text-sm text-slate-500">
          Passkeys, notifications, categories, locations, household users, catalog, and backups
        </p>
      </div>

      {statusMsg && (
        <div className="text-sm text-teal-800 bg-teal-50 border border-teal-200 rounded-xl p-3">
          {statusMsg}
        </div>
      )}
      {errorMsg && (
        <div className="text-sm text-red-700 bg-red-50 border border-red-200 rounded-xl p-3">
          {errorMsg}
        </div>
      )}

      <section className="bg-white rounded-2xl border border-slate-200 p-5 space-y-4">
        <div className="flex items-center gap-2 font-semibold text-slate-900">
          <KeyRound className="h-4 w-4 text-teal-600" />
          My Passkeys (WebAuthn)
        </div>
        {passkeys.length > 0 && (
          <div className="divide-y divide-slate-100">
            {passkeys.map((pk) => (
              <div key={pk.id} className="py-2 flex items-center justify-between text-sm">
                <div>
                  <p className="font-medium text-slate-900">{pk.label}</p>
                  <p className="text-xs text-slate-500">Added {pk.created_at.slice(0, 10)}</p>
                </div>
                <button
                  onClick={() => void runAction(() => api.deletePasskey(pk.id).then(load))}
                  className="p-1.5 text-slate-400 hover:text-red-600"
                >
                  <Trash2 className="h-4 w-4" />
                </button>
              </div>
            ))}
          </div>
        )}
        <form onSubmit={(e) => void registerPasskey(e)} className="flex gap-2">
          <input
            type="text"
            value={passkeyLabel}
            onChange={(e) => setPasskeyLabel(e.target.value)}
            placeholder="Passkey label e.g. Pixel Phone"
            className="flex-1 rounded-xl border border-slate-300 px-3 py-2 text-sm"
          />
          <button
            type="submit"
            className="rounded-xl bg-teal-600 text-white text-sm font-medium px-4 py-2 hover:bg-teal-700"
          >
            Register Passkey
          </button>
        </form>
      </section>

      <section className="bg-white rounded-2xl border border-slate-200 p-5 space-y-4">
        <div className="flex items-center gap-2 font-semibold text-slate-900">
          <Bell className="h-4 w-4 text-teal-600" />
          My Expiry & Low-Stock Notification Channels
        </div>

        <div className="divide-y divide-slate-100">
          {channels.map((ch) =>
            editingChannelId === ch.id ? (
              <form key={ch.id} onSubmit={(e) => void saveEditChannel(e)} className="py-3 space-y-2">
                <div className="grid gap-2 sm:grid-cols-2">
                  <input
                    type="text"
                    required
                    value={editChLabel}
                    onChange={(e) => setEditChLabel(e.target.value)}
                    className="rounded-xl border border-slate-300 px-3 py-1.5 text-sm"
                  />
                  <input
                    type="text"
                    required
                    value={editChTarget}
                    onChange={(e) => setEditChTarget(e.target.value)}
                    className="rounded-xl border border-slate-300 px-3 py-1.5 text-sm"
                  />
                  <select
                    value={editChFreq}
                    onChange={(e) =>
                      setEditChFreq(e.target.value as 'daily' | 'weekly' | 'disabled')
                    }
                    className="rounded-xl border border-slate-300 px-3 py-1.5 text-sm bg-white"
                  >
                    <option value="daily">Daily digest</option>
                    <option value="weekly">Weekly digest (Mondays)</option>
                    <option value="disabled">Paused</option>
                  </select>
                  <input
                    type="text"
                    value={editChLead}
                    onChange={(e) => setEditChLead(e.target.value)}
                    placeholder="Lead days e.g. 90,30,0"
                    className="rounded-xl border border-slate-300 px-3 py-1.5 text-sm"
                  />
                </div>
                <div className="flex items-center justify-between flex-wrap gap-2">
                  <label className="flex items-center gap-2 text-xs text-slate-600">
                    <input
                      type="checkbox"
                      checked={editChLow}
                      onChange={(e) => setEditChLow(e.target.checked)}
                    />
                    Include low-stock alerts
                  </label>
                  <div className="flex gap-2">
                    <button
                      type="button"
                      onClick={() => setEditingChannelId(null)}
                      className="px-3 py-1 rounded-lg border border-slate-200 text-xs"
                    >
                      Cancel
                    </button>
                    <button
                      type="submit"
                      className="px-3 py-1 rounded-lg bg-teal-600 text-white text-xs font-medium"
                    >
                      Save
                    </button>
                  </div>
                </div>
              </form>
            ) : (
              <div key={ch.id} className="py-2.5 flex items-center justify-between text-sm gap-2">
                <div>
                  <p className="font-medium text-slate-900">
                    {ch.label}{' '}
                    {!ch.is_enabled && (
                      <span className="text-[11px] text-amber-700 bg-amber-100 px-1.5 py-0.5 rounded">
                        Disabled
                      </span>
                    )}
                  </p>
                  <p className="text-xs text-slate-500">
                    {ch.channel_type} • {ch.digest_frequency} • lead days: {ch.lead_days_csv} •{' '}
                    {ch.notify_low_stock ? 'low-stock on' : 'expiry only'}
                  </p>
                </div>
                <div className="flex items-center gap-1 flex-wrap">
                  <button
                    onClick={() =>
                      void runAction(() =>
                        api.updateNotification(ch.id, { is_enabled: !ch.is_enabled }).then(load),
                      )
                    }
                    className="px-2 py-1 rounded-lg border border-slate-200 text-xs text-slate-700 hover:bg-slate-50"
                  >
                    {ch.is_enabled ? 'Mute' : 'Enable'}
                  </button>
                  <button
                    onClick={() => startEditChannel(ch)}
                    className="p-1.5 text-slate-500 hover:text-slate-800"
                    title="Edit channel"
                  >
                    <Pencil className="h-3.5 w-3.5" />
                  </button>
                  <button
                    onClick={() =>
                      void runAction(
                        () => api.testNotification(ch.id).then(() => undefined),
                        'Test notification dispatched!',
                      )
                    }
                    className="px-2.5 py-1 rounded-lg border border-slate-200 text-xs text-slate-700 hover:bg-slate-50 flex items-center gap-1"
                  >
                    <Send className="h-3 w-3" /> Test
                  </button>
                  <button
                    onClick={() => void runAction(() => api.deleteNotification(ch.id).then(load))}
                    className="p-1.5 text-slate-400 hover:text-red-600"
                  >
                    <Trash2 className="h-4 w-4" />
                  </button>
                </div>
              </div>
            ),
          )}
        </div>

        <form onSubmit={(e) => void addChannel(e)} className="space-y-2 pt-2 border-t border-slate-100">
          <div className="grid gap-2 sm:grid-cols-3">
            <select
              value={chType}
              onChange={(e) => setChType(e.target.value)}
              className="rounded-xl border border-slate-300 px-3 py-2 text-sm bg-white"
            >
              <option value="ntfy">ntfy</option>
              <option value="webhook">Webhook</option>
              <option value="gotify">Gotify (Shoutrrr)</option>
              <option value="telegram">Telegram (Shoutrrr)</option>
              <option value="discord">Discord (Shoutrrr)</option>
              <option value="smtp">Email SMTP (Shoutrrr)</option>
            </select>
            <input
              type="text"
              value={chLabel}
              onChange={(e) => setChLabel(e.target.value)}
              placeholder="Label"
              className="rounded-xl border border-slate-300 px-3 py-2 text-sm"
            />
            <input
              type="text"
              required
              value={chTarget}
              onChange={(e) => setChTarget(e.target.value)}
              placeholder="https://ntfy.sh/topic or gotify://..."
              className="rounded-xl border border-slate-300 px-3 py-2 text-sm"
            />
          </div>
          <div className="grid gap-2 sm:grid-cols-3 items-center">
            <select
              value={chFreq}
              onChange={(e) => setChFreq(e.target.value as 'daily' | 'weekly' | 'disabled')}
              className="rounded-xl border border-slate-300 px-3 py-2 text-sm bg-white"
            >
              <option value="daily">Daily digest</option>
              <option value="weekly">Weekly digest (Mondays)</option>
              <option value="disabled">Paused</option>
            </select>
            <input
              type="text"
              value={chLeadDays}
              onChange={(e) => setChLeadDays(e.target.value)}
              placeholder="Lead days e.g. 90,30,0"
              className="rounded-xl border border-slate-300 px-3 py-2 text-sm"
            />
            <div className="flex items-center justify-between gap-2">
              <label className="flex items-center gap-1.5 text-xs text-slate-600">
                <input
                  type="checkbox"
                  checked={chNotifyLow}
                  onChange={(e) => setChNotifyLow(e.target.checked)}
                />
                Low-stock alerts
              </label>
              <button
                type="submit"
                className="rounded-xl bg-teal-600 text-white text-sm font-medium px-4 py-2 hover:bg-teal-700"
              >
                Add
              </button>
            </div>
          </div>
        </form>
      </section>

      {user.role !== 'viewer' && (
        <section className="bg-white rounded-2xl border border-slate-200 p-5 space-y-4">
          <div className="flex items-center gap-2 font-semibold text-slate-900">
            <MapPin className="h-4 w-4 text-teal-600" />
            Storage Locations
          </div>
          <div className="divide-y divide-slate-100">
            {locations.map((l) =>
              editLocId === l.id ? (
                <form key={l.id} onSubmit={(e) => void saveLocationEdit(e)} className="py-2 flex gap-2">
                  <input
                    type="text"
                    required
                    value={editLocName}
                    onChange={(e) => setEditLocName(e.target.value)}
                    className="flex-1 rounded-xl border border-slate-300 px-3 py-1.5 text-sm"
                  />
                  <button
                    type="button"
                    onClick={() => setEditLocId(null)}
                    className="px-3 py-1 rounded-lg border border-slate-200 text-xs"
                  >
                    Cancel
                  </button>
                  <button
                    type="submit"
                    className="px-3 py-1 rounded-lg bg-teal-600 text-white text-xs font-medium"
                  >
                    Save
                  </button>
                </form>
              ) : (
                <div key={l.id} className="py-2 flex items-center justify-between text-sm">
                  <span className="font-medium text-slate-800">{l.name}</span>
                  {user.role === 'admin' && (
                    <div className="flex items-center gap-1">
                      <button
                        onClick={() => {
                          setEditLocId(l.id);
                          setEditLocName(l.name);
                        }}
                        className="p-1.5 text-slate-500 hover:text-slate-800"
                        title="Rename location"
                      >
                        <Pencil className="h-3.5 w-3.5" />
                      </button>
                      <button
                        onClick={() =>
                          void runAction(() => api.deleteLocation(l.id).then(load), 'Location deleted.')
                        }
                        className="p-1.5 text-slate-400 hover:text-red-600"
                        title="Delete unused location"
                      >
                        <Trash2 className="h-3.5 w-3.5" />
                      </button>
                    </div>
                  )}
                </div>
              ),
            )}
          </div>
          <form onSubmit={(e) => void addLocation(e)} className="flex gap-2">
            <input
              type="text"
              value={newLoc}
              onChange={(e) => setNewLoc(e.target.value)}
              placeholder="New location e.g. Travel Pouch"
              className="flex-1 rounded-xl border border-slate-300 px-3 py-2 text-sm"
            />
            <button
              type="submit"
              className="rounded-xl border border-slate-300 px-4 py-2 text-sm font-medium hover:bg-slate-50"
            >
              Add Location
            </button>
          </form>

          {user.role === 'admin' && locations.length >= 2 && (
            <form
              onSubmit={(e) => void mergeLocationPair(e)}
              className="grid gap-2 sm:grid-cols-3 pt-2 border-t border-slate-100"
            >
              <select
                value={mergeFrom}
                onChange={(e) => setMergeFrom(Number(e.target.value))}
                className="rounded-xl border border-slate-300 px-3 py-2 text-xs bg-white"
              >
                <option value={0}>Merge from location...</option>
                {locations.map((l) => (
                  <option key={l.id} value={l.id}>
                    {l.name}
                  </option>
                ))}
              </select>
              <select
                value={mergeTo}
                onChange={(e) => setMergeTo(Number(e.target.value))}
                className="rounded-xl border border-slate-300 px-3 py-2 text-xs bg-white"
              >
                <option value={0}>Into target location...</option>
                {locations.map((l) => (
                  <option key={l.id} value={l.id}>
                    {l.name}
                  </option>
                ))}
              </select>
              <button
                type="submit"
                className="rounded-xl border border-slate-300 px-3 py-2 text-xs font-medium hover:bg-slate-50"
              >
                Merge Locations
              </button>
            </form>
          )}
        </section>
      )}

      {user.role === 'admin' && (
        <>
          <section className="bg-white rounded-2xl border border-slate-200 p-5 space-y-4">
            <div className="flex items-center gap-2 font-semibold text-slate-900">
              <Tags className="h-4 w-4 text-teal-600" />
              Therapeutic Categories
            </div>
            <div className="divide-y divide-slate-100">
              {categories.map((c) =>
                editCatId === c.id ? (
                  <form key={c.id} onSubmit={(e) => void saveCategoryEdit(e)} className="py-2 flex gap-2">
                    <input
                      type="color"
                      value={editCatColor}
                      onChange={(e) => setEditCatColor(e.target.value)}
                      className="h-8 w-10 rounded border border-slate-300"
                    />
                    <input
                      type="text"
                      required
                      value={editCatName}
                      onChange={(e) => setEditCatName(e.target.value)}
                      className="flex-1 rounded-xl border border-slate-300 px-3 py-1 text-sm"
                    />
                    <button
                      type="button"
                      onClick={() => setEditCatId(null)}
                      className="px-2.5 py-1 rounded-lg border border-slate-200 text-xs"
                    >
                      Cancel
                    </button>
                    <button
                      type="submit"
                      className="px-3 py-1 rounded-lg bg-teal-600 text-white text-xs font-medium"
                    >
                      Save
                    </button>
                  </form>
                ) : (
                  <div key={c.id} className="py-2 flex items-center justify-between text-sm">
                    <div className="flex items-center gap-2.5">
                      <span className="h-3 w-3 rounded-full" style={{ backgroundColor: c.color }} />
                      <span className="font-medium text-slate-800">{c.name}</span>
                    </div>
                    <div className="flex items-center gap-1">
                      <button
                        onClick={() => {
                          setEditCatId(c.id);
                          setEditCatName(c.name);
                          setEditCatColor(c.color);
                        }}
                        className="p-1.5 text-slate-500 hover:text-slate-800"
                      >
                        <Pencil className="h-3.5 w-3.5" />
                      </button>
                      <button
                        onClick={() =>
                          void runAction(() => api.deleteCategory(c.id).then(load), 'Category deleted.')
                        }
                        className="p-1.5 text-slate-400 hover:text-red-600"
                        title="Delete unused category"
                      >
                        <Trash2 className="h-3.5 w-3.5" />
                      </button>
                    </div>
                  </div>
                ),
              )}
            </div>
            <form onSubmit={(e) => void addCategory(e)} className="flex gap-2">
              <input
                type="color"
                value={newCatColor}
                onChange={(e) => setNewCatColor(e.target.value)}
                className="h-9 w-11 rounded border border-slate-300"
              />
              <input
                type="text"
                value={newCatName}
                onChange={(e) => setNewCatName(e.target.value)}
                placeholder="New category e.g. Pediatric"
                className="flex-1 rounded-xl border border-slate-300 px-3 py-2 text-sm"
              />
              <button
                type="submit"
                className="rounded-xl border border-slate-300 px-4 py-2 text-sm font-medium hover:bg-slate-50"
              >
                Add Category
              </button>
            </form>
          </section>

          <section className="bg-white rounded-2xl border border-slate-200 p-5 space-y-4">
            <div className="flex items-center gap-2 font-semibold text-slate-900">
              <Users className="h-4 w-4 text-teal-600" />
              Household Users & Invites
            </div>

            <div className="divide-y divide-slate-100">
              {users.map((u) => (
                <div key={u.id} className="py-2 space-y-2">
                  <div className="flex items-center justify-between gap-2 text-sm flex-wrap">
                    <div>
                      <span className="font-medium text-slate-900">{u.display_name}</span>
                      <span className="text-xs text-slate-500 ml-2">@{u.username}</span>
                    </div>
                    <div className="flex items-center gap-2">
                      <select
                        value={u.role}
                        disabled={u.id === user.id}
                        onChange={(e) =>
                          void runAction(() =>
                            api.updateUser(u.id, { role: e.target.value as Role }).then(load),
                          )
                        }
                        className="rounded-lg border border-slate-300 px-2 py-1 text-xs bg-white"
                      >
                        <option value="admin">admin</option>
                        <option value="member">member</option>
                        <option value="viewer">viewer</option>
                      </select>
                      <button
                        onClick={() => {
                          setResetPwUserId(resetPwUserId === u.id ? null : u.id);
                          setResetPwValue('');
                        }}
                        className="text-xs px-2 py-1 rounded-lg border border-slate-200 text-slate-700 hover:bg-slate-50"
                      >
                        Reset PW
                      </button>
                      <button
                        disabled={u.id === user.id}
                        onClick={() =>
                          void runAction(() =>
                            api.updateUser(u.id, { is_active: !u.is_active }).then(load),
                          )
                        }
                        className={`text-xs px-2.5 py-1 rounded-lg border ${
                          u.is_active
                            ? 'border-slate-200 text-slate-700'
                            : 'border-red-200 bg-red-50 text-red-700'
                        }`}
                      >
                        {u.is_active ? 'Active' : 'Disabled'}
                      </button>
                    </div>
                  </div>
                  {resetPwUserId === u.id && (
                    <form onSubmit={(e) => void saveUserPasswordReset(e)} className="flex gap-2">
                      <input
                        type="password"
                        required
                        minLength={8}
                        value={resetPwValue}
                        onChange={(e) => setResetPwValue(e.target.value)}
                        placeholder={`New password for @${u.username} (8+ chars)`}
                        className="flex-1 rounded-xl border border-slate-300 px-3 py-1.5 text-xs"
                      />
                      <button
                        type="submit"
                        className="px-3 py-1.5 rounded-xl bg-slate-900 text-white text-xs font-medium"
                      >
                        Update Password
                      </button>
                    </form>
                  )}
                </div>
              ))}
            </div>

            <div className="pt-2 border-t border-slate-100 space-y-2">
              <p className="text-xs font-medium text-slate-600">Generate Single-Use Invite Link</p>
              <div className="flex gap-2">
                <select
                  value={inviteRole}
                  onChange={(e) => setInviteRole(e.target.value as Role)}
                  className="rounded-xl border border-slate-300 px-3 py-2 text-sm bg-white"
                >
                  <option value="member">Member</option>
                  <option value="viewer">Viewer (Read-only)</option>
                  <option value="admin">Admin</option>
                </select>
                <button
                  type="button"
                  onClick={() => void generateInvite()}
                  className="rounded-xl bg-slate-900 text-white px-4 py-2 text-sm font-medium hover:bg-slate-800"
                >
                  Create Invite
                </button>
              </div>
              {inviteURL && (
                <div className="flex items-center gap-2 bg-slate-50 border border-slate-200 rounded-xl p-2.5 text-xs">
                  <code className="flex-1 truncate">{inviteURL}</code>
                  <button
                    type="button"
                    onClick={() => void navigator.clipboard.writeText(inviteURL)}
                    className="px-2 py-1 rounded-lg bg-white border border-slate-200 flex items-center gap-1"
                  >
                    <Copy className="h-3 w-3" /> Copy
                  </button>
                </div>
              )}
              {invites.length > 0 && (
                <div className="pt-2 space-y-1">
                  <p className="text-[11px] font-medium text-slate-500 uppercase">Recent Invites</p>
                  {invites.slice(0, 5).map((inv) => {
                    const expired = !inv.used_at && new Date(inv.expires_at) < new Date();
                    return (
                      <div key={inv.id} className="text-xs flex items-center justify-between text-slate-600">
                        <span>
                          Role: <strong className="capitalize">{inv.role}</strong> • Expires{' '}
                          {inv.expires_at.slice(0, 10)}
                        </span>
                        <span
                          className={`px-2 py-0.5 rounded-full text-[11px] ${
                            inv.used_at
                              ? 'bg-teal-100 text-teal-800'
                              : expired
                                ? 'bg-slate-100 text-slate-500'
                                : 'bg-amber-100 text-amber-800'
                          }`}
                        >
                          {inv.used_at ? `Used by @${inv.used_by}` : expired ? 'Expired' : 'Pending'}
                        </span>
                      </div>
                    );
                  })}
                </div>
              )}
            </div>

            <form
              onSubmit={(e) => void createUser(e)}
              className="grid gap-2 sm:grid-cols-4 pt-2 border-t border-slate-100"
            >
              <input
                type="text"
                required
                value={newUserName}
                onChange={(e) => setNewUserName(e.target.value)}
                placeholder="Username"
                className="rounded-xl border border-slate-300 px-3 py-2 text-sm"
              />
              <input
                type="text"
                value={newUserDisplay}
                onChange={(e) => setNewUserDisplay(e.target.value)}
                placeholder="Display name"
                className="rounded-xl border border-slate-300 px-3 py-2 text-sm"
              />
              <input
                type="password"
                required
                minLength={8}
                value={newUserPass}
                onChange={(e) => setNewUserPass(e.target.value)}
                placeholder="Password (8+ chars)"
                className="rounded-xl border border-slate-300 px-3 py-2 text-sm"
              />
              <div className="flex gap-1.5">
                <select
                  value={newUserRole}
                  onChange={(e) => setNewUserRole(e.target.value as Role)}
                  className="rounded-xl border border-slate-300 px-2 py-2 text-xs bg-white"
                >
                  <option value="member">Member</option>
                  <option value="viewer">Viewer</option>
                  <option value="admin">Admin</option>
                </select>
                <button
                  type="submit"
                  className="flex-1 rounded-xl border border-slate-300 px-3 py-2 text-xs font-medium hover:bg-slate-50"
                >
                  Add
                </button>
              </div>
            </form>
          </section>

          <section className="bg-white rounded-2xl border border-slate-200 p-5 space-y-4">
            <div className="flex items-center justify-between flex-wrap gap-2">
              <div className="flex items-center gap-2 font-semibold text-slate-900">
                <Upload className="h-4 w-4 text-teal-600" />
                Indian Medicine CSV Catalog & Cache
              </div>
              <span className="text-xs font-medium text-slate-600">
                {catalogCount.toLocaleString()} entries cached
              </span>
            </div>
            <p className="text-xs text-slate-500">
              Confirmed medicines you add (manual or AI-resolved) are automatically cached here. Import and export share the same format (
              <code>brand_name,composition_raw,manufacturer,dosage_form,pack_size,suggested_category,barcode</code>).
            </p>

            <div>
              <button
                type="button"
                onClick={() => setShowColOverrides((v) => !v)}
                className="text-xs text-teal-700 font-medium hover:underline"
              >
                {showColOverrides ? 'Hide custom CSV column overrides' : 'Optional: customize CSV column header names'}
              </button>
              {showColOverrides && (
                <div className="mt-2 grid grid-cols-2 sm:grid-cols-3 gap-2 bg-slate-50 p-3 rounded-xl border border-slate-200">
                  {(
                    [
                      ['col_brand', 'Brand column'],
                      ['col_composition', 'Composition column'],
                      ['col_manufacturer', 'Manufacturer column'],
                      ['col_form', 'Dosage form column'],
                      ['col_pack_size', 'Pack size column'],
                      ['col_category', 'Category column'],
                      ['col_barcode', 'Barcode column'],
                    ] as const
                  ).map(([key, label]) => (
                    <input
                      key={key}
                      type="text"
                      value={colOverrides[key]}
                      onChange={(e) =>
                        setColOverrides((prev) => ({ ...prev, [key]: e.target.value }))
                      }
                      placeholder={label}
                      className="rounded-lg border border-slate-300 bg-white px-2.5 py-1.5 text-xs"
                    />
                  ))}
                </div>
              )}
            </div>

            <form onSubmit={(e) => void uploadCatalog(e)} className="space-y-3">
              <input
                type="file"
                accept=".csv,text/csv"
                onChange={(e) => setCsvFile(e.target.files?.[0] ?? null)}
                className="block w-full text-sm text-slate-600 file:mr-3 file:py-1.5 file:px-3 file:rounded-lg file:border file:border-slate-300 file:bg-slate-50"
              />
              <div className="flex items-center justify-between flex-wrap gap-2">
                <label className="flex items-center gap-2 text-xs text-slate-600">
                  <input
                    type="checkbox"
                    checked={csvReplace}
                    onChange={(e) => setCsvReplace(e.target.checked)}
                  />
                  Replace existing catalog before import
                </label>
                <div className="flex gap-2">
                  {catalogCount > 0 && (
                    <button
                      type="button"
                      onClick={() => void runAction(() => api.clearCatalog().then(load))}
                      className="px-3 py-1.5 rounded-xl border border-red-200 text-red-700 text-xs font-medium hover:bg-red-50"
                    >
                      Clear Catalog
                    </button>
                  )}
                  <button
                    type="submit"
                    disabled={!csvFile}
                    className="px-4 py-1.5 rounded-xl bg-teal-600 text-white text-xs font-medium hover:bg-teal-700 disabled:opacity-50"
                  >
                    Import CSV
                  </button>
                </div>
              </div>
            </form>

            <form onSubmit={(e) => void exportMergedCatalog(e)} className="pt-3 border-t border-slate-100 space-y-2.5">
              <div className="flex items-center justify-between flex-wrap gap-2">
                <span className="text-xs font-medium text-slate-700">
                  Export Cache or Merge Into Existing CSV (optional base file)
                </span>
                <a
                  href="/api/v1/admin/catalog/export.csv"
                  className="text-xs text-teal-700 font-medium hover:underline flex items-center gap-1"
                >
                  <Download className="h-3.5 w-3.5" /> Export Cache CSV
                </a>
              </div>
              <div className="flex flex-col sm:flex-row gap-2">
                <input
                  type="file"
                  accept=".csv,text/csv"
                  onChange={(e) => setMergeCsvFile(e.target.files?.[0] ?? null)}
                  className="flex-1 text-xs text-slate-600 file:mr-3 file:py-1.5 file:px-3 file:rounded-lg file:border file:border-slate-300 file:bg-slate-50"
                />
                <button
                  type="submit"
                  className="px-4 py-1.5 rounded-xl bg-slate-900 text-white text-xs font-medium hover:bg-slate-800 flex items-center justify-center gap-1.5"
                >
                  <Download className="h-3.5 w-3.5" />
                  {mergeCsvFile ? 'Merge & Export CSV' : 'Export Catalog CSV'}
                </button>
              </div>
            </form>
          </section>

          <section className="bg-white rounded-2xl border border-slate-200 p-5 space-y-4">
            <div className="flex items-center gap-2 font-semibold text-slate-900">
              <ServerCog className="h-4 w-4 text-indigo-600" />
              OpenAI-Compatible LLM Fallback (Admin)
            </div>
            <form onSubmit={(e) => void saveLLM(e)} className="grid gap-3 sm:grid-cols-2">
              <input
                type="url"
                value={llmBaseUrl}
                onChange={(e) => setLlmBaseUrl(e.target.value)}
                placeholder="Base URL e.g. http://ollama:11434/v1"
                className="rounded-xl border border-slate-300 px-3 py-2 text-sm"
              />
              <input
                type="text"
                value={llmModel}
                onChange={(e) => setLlmModel(e.target.value)}
                placeholder="Model e.g. gpt-4o-mini or llama3.2"
                className="rounded-xl border border-slate-300 px-3 py-2 text-sm"
              />
              <input
                type="password"
                value={llmApiKey}
                onChange={(e) => setLlmApiKey(e.target.value)}
                placeholder="API Key (leave blank to keep existing)"
                className="rounded-xl border border-slate-300 px-3 py-2 text-sm"
              />
              <button
                type="submit"
                className="rounded-xl bg-indigo-600 text-white text-sm font-medium px-4 py-2 hover:bg-indigo-700"
              >
                Save LLM Config
              </button>
            </form>
          </section>

          <section className="bg-white rounded-2xl border border-slate-200 p-5 flex items-center justify-between flex-wrap gap-3">
            <div className="flex items-center gap-2 font-semibold text-slate-900">
              <Database className="h-4 w-4 text-slate-700" />
              Backups & Data Export
            </div>
            <div className="flex gap-2">
              <a
                href="/api/v1/export/inventory.json"
                className="px-3.5 py-2 rounded-xl border border-slate-300 text-xs font-medium hover:bg-slate-50 flex items-center gap-1.5"
              >
                <Download className="h-3.5 w-3.5" /> Export JSON
              </a>
              <a
                href="/api/v1/admin/backup.db"
                className="px-3.5 py-2 rounded-xl bg-slate-900 text-white text-xs font-medium hover:bg-slate-800 flex items-center gap-1.5"
              >
                <Download className="h-3.5 w-3.5" /> SQLite Backup (.db)
              </a>
            </div>
          </section>
        </>
      )}
    </div>
  );
}
