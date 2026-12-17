import { useEffect, useState, type FormEvent } from 'react';
import { startAuthentication } from '@simplewebauthn/browser';
import { KeyRound, Pill } from 'lucide-react';
import { api } from '../api/client';
import type { Role, User } from '../types/api';

interface LoginPageProps {
  needsSetup: boolean;
  inviteToken?: string;
  onAuthenticated: (user: User) => void;
}

export function LoginPage({ needsSetup, inviteToken, onAuthenticated }: LoginPageProps) {
  const [username, setUsername] = useState('');
  const [displayName, setDisplayName] = useState('');
  const [password, setPassword] = useState('');
  const [inviteRole, setInviteRole] = useState<Role | null>(null);
  const [error, setError] = useState('');
  const [submitting, setSubmitting] = useState(false);

  useEffect(() => {
    if (!inviteToken) return;
    void api
      .checkInvite(inviteToken)
      .then((info) => setInviteRole(info.role))
      .catch((err) => setError(err instanceof Error ? err.message : 'Invalid invite link'));
  }, [inviteToken]);

  async function handleSubmit(e: FormEvent) {
    e.preventDefault();
    setError('');
    setSubmitting(true);
    try {
      let user: User;
      if (needsSetup) {
        user = await api.setup({ username, display_name: displayName || username, password });
      } else if (inviteToken && inviteRole) {
        user = await api.acceptInvite({
          token: inviteToken,
          username,
          display_name: displayName || username,
          password,
        });
      } else {
        user = await api.login({ username, password });
      }
      onAuthenticated(user);
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Authentication failed');
    } finally {
      setSubmitting(false);
    }
  }

  async function handlePasskeyLogin() {
    setError('');
    setSubmitting(true);
    try {
      const options = await api.passkeyLoginBegin(username.trim() || undefined);
      const assertion = await startAuthentication({ optionsJSON: options });
      const user = await api.passkeyLoginFinish(assertion);
      onAuthenticated(user);
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Passkey authentication failed');
    } finally {
      setSubmitting(false);
    }
  }

  const isRegistering = needsSetup || Boolean(inviteToken && inviteRole);

  return (
    <div className="min-h-screen flex items-center justify-center bg-slate-50 p-4">
      <div className="bg-white border border-slate-200 rounded-2xl shadow-sm max-w-md w-full p-6 space-y-6">
        <div className="flex items-center gap-3">
          <div className="h-11 w-11 rounded-xl bg-teal-600 text-white flex items-center justify-center">
            <Pill className="h-6 w-6" />
          </div>
          <div>
            <h1 className="text-xl font-bold text-slate-900">
              {needsSetup
                ? 'Initialize Household Admin'
                : inviteRole
                  ? `Join Household (${inviteRole})`
                  : 'Sign in to MedTracker'}
            </h1>
            <p className="text-sm text-slate-500">
              {needsSetup
                ? 'Create your primary admin account to get started.'
                : inviteRole
                  ? 'Accept your household invite to create your account.'
                  : 'Shared household medicine inventory'}
            </p>
          </div>
        </div>

        {error && (
          <div className="text-sm text-red-700 bg-red-50 border border-red-200 rounded-xl p-3">
            {error}
          </div>
        )}

        <form onSubmit={handleSubmit} className="space-y-4">
          <div>
            <label className="block text-sm font-medium text-slate-700 mb-1">Username</label>
            <input
              type="text"
              required
              value={username}
              onChange={(e) => setUsername(e.target.value)}
              className="w-full rounded-xl border border-slate-300 px-3.5 py-2.5 text-sm"
              placeholder="e.g. swarup"
            />
          </div>

          {isRegistering && (
            <div>
              <label className="block text-sm font-medium text-slate-700 mb-1">Display Name</label>
              <input
                type="text"
                value={displayName}
                onChange={(e) => setDisplayName(e.target.value)}
                className="w-full rounded-xl border border-slate-300 px-3.5 py-2.5 text-sm"
                placeholder="e.g. Swarup"
              />
            </div>
          )}

          <div>
            <label className="block text-sm font-medium text-slate-700 mb-1">Password</label>
            <input
              type="password"
              required
              minLength={8}
              value={password}
              onChange={(e) => setPassword(e.target.value)}
              className="w-full rounded-xl border border-slate-300 px-3.5 py-2.5 text-sm"
              placeholder="Minimum 8 characters"
            />
          </div>

          <button
            type="submit"
            disabled={submitting}
            className="w-full rounded-xl bg-teal-600 text-white py-2.5 text-sm font-semibold hover:bg-teal-700 disabled:opacity-60"
          >
            {submitting
              ? 'Please wait...'
              : needsSetup
                ? 'Create Admin Account'
                : inviteRole
                  ? 'Accept Invite & Join'
                  : 'Sign In'}
          </button>
        </form>

        {!isRegistering && (
          <button
            type="button"
            disabled={submitting}
            onClick={() => void handlePasskeyLogin()}
            className="w-full rounded-xl border border-slate-300 py-2.5 text-sm font-medium text-slate-700 flex items-center justify-center gap-2 hover:bg-slate-50 disabled:opacity-60"
          >
            <KeyRound className="h-4 w-4 text-teal-600" />
            Sign in with Passkey
          </button>
        )}
      </div>
    </div>
  );
}
