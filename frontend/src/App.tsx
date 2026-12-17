import { useEffect, useState } from 'react';
import { BrowserRouter, Navigate, Route, Routes } from 'react-router-dom';
import { api } from './api/client';
import { Layout } from './components/Layout';
import { ActivityPage } from './pages/ActivityPage';
import { AddMedicinePage } from './pages/AddMedicinePage';
import { DashboardPage } from './pages/DashboardPage';
import { InventoryPage } from './pages/InventoryPage';
import { LoginPage } from './pages/LoginPage';
import { SettingsPage } from './pages/SettingsPage';
import type { User } from './types/api';

export function App() {
  const [user, setUser] = useState<User | null>(null);
  const [needsSetup, setNeedsSetup] = useState(false);
  const [loading, setLoading] = useState(true);

  const inviteToken = new URLSearchParams(window.location.search).get('invite') ?? undefined;

  useEffect(() => {
    async function boot() {
      try {
        const status = await api.setupStatus();
        setNeedsSetup(status.needs_setup);
        if (!status.needs_setup) {
          try {
            setUser(await api.me());
          } catch {
            setUser(null);
          }
        }
      } finally {
        setLoading(false);
      }
    }
    void boot();
  }, []);

  if (loading) {
    return (
      <div className="min-h-screen flex items-center justify-center text-sm text-slate-500">
        Loading Medicine Tracker...
      </div>
    );
  }

  if (!user) {
    return (
      <LoginPage
        needsSetup={needsSetup}
        inviteToken={inviteToken}
        onAuthenticated={(u) => {
          setNeedsSetup(false);
          if (inviteToken) {
            window.history.replaceState({}, '', '/');
          }
          setUser(u);
        }}
      />
    );
  }

  return (
    <BrowserRouter>
      <Layout
        user={user}
        onLogout={() => {
          void api.logout().then(() => setUser(null));
        }}
      >
        <Routes>
          <Route path="/" element={<DashboardPage user={user} />} />
          <Route path="/inventory" element={<InventoryPage user={user} />} />
          {user.role !== 'viewer' && <Route path="/add" element={<AddMedicinePage />} />}
          <Route path="/activity" element={<ActivityPage />} />
          <Route path="/settings" element={<SettingsPage user={user} />} />
          <Route path="*" element={<Navigate to="/" replace />} />
        </Routes>
      </Layout>
    </BrowserRouter>
  );
}
export default App;
