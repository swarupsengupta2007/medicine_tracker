import { type ReactNode } from 'react';
import { Link, useLocation } from 'react-router-dom';
import { LayoutDashboard, Layers, PlusCircle, History, Settings, LogOut, Pill } from 'lucide-react';
import type { User } from '../types/api';

interface LayoutProps {
  user: User;
  onLogout: () => void;
  children: ReactNode;
}

const navItems = [
  { to: '/', label: 'Dashboard', icon: LayoutDashboard },
  { to: '/inventory', label: 'Medicines', icon: Layers },
  { to: '/add', label: 'Add Med', icon: PlusCircle, writeOnly: true },
  { to: '/activity', label: 'Activity', icon: History },
  { to: '/settings', label: 'Settings', icon: Settings },
];

export function Layout({ user, onLogout, children }: LayoutProps) {
  const { pathname } = useLocation();
  const visibleItems = navItems.filter((item) => !item.writeOnly || user.role !== 'viewer');

  return (
    <div className="min-h-screen flex flex-col md:flex-row bg-slate-50">
      <aside className="hidden md:flex md:w-64 md:flex-col bg-white border-r border-slate-200 p-4 justify-between">
        <div>
          <div className="flex items-center gap-2.5 px-2 py-3 mb-6">
            <div className="h-9 w-9 rounded-xl bg-teal-600 text-white flex items-center justify-center">
              <Pill className="h-5 w-5" />
            </div>
            <div>
              <h1 className="font-semibold text-slate-900 leading-tight">MedTracker</h1>
              <p className="text-xs text-slate-500">Household Cabinet</p>
            </div>
          </div>

          <nav className="space-y-1">
            {visibleItems.map((item) => {
              const Icon = item.icon;
              const active = pathname === item.to;
              return (
                <Link
                  key={item.to}
                  to={item.to}
                  className={`flex items-center gap-3 px-3 py-2.5 rounded-xl text-sm font-medium transition-colors ${
                    active
                      ? 'bg-teal-50 text-teal-700'
                      : 'text-slate-600 hover:bg-slate-100 hover:text-slate-900'
                  }`}
                >
                  <Icon className="h-4 w-4" />
                  {item.label}
                </Link>
              );
            })}
          </nav>
        </div>

        <div className="border-t border-slate-200 pt-4 flex items-center justify-between px-2">
          <div>
            <p className="text-sm font-medium text-slate-900">{user.display_name}</p>
            <p className="text-xs text-slate-500 capitalize">{user.role}</p>
          </div>
          <button
            onClick={onLogout}
            title="Sign out"
            className="p-2 rounded-lg text-slate-500 hover:bg-slate-100 hover:text-slate-800"
          >
            <LogOut className="h-4 w-4" />
          </button>
        </div>
      </aside>

      <header className="md:hidden sticky top-0 z-20 bg-white border-b border-slate-200 px-4 py-3 flex items-center justify-between">
        <div className="flex items-center gap-2">
          <div className="h-8 w-8 rounded-lg bg-teal-600 text-white flex items-center justify-center">
            <Pill className="h-4 w-4" />
          </div>
          <span className="font-semibold text-slate-900">MedTracker</span>
        </div>
        <button onClick={onLogout} className="text-xs text-slate-500 flex items-center gap-1">
          <LogOut className="h-3.5 w-3.5" /> Sign out
        </button>
      </header>

      <main className="flex-1 p-4 md:p-8 pb-24 md:pb-8 max-w-5xl w-full mx-auto">{children}</main>

      <nav className="md:hidden fixed bottom-0 inset-x-0 z-20 bg-white border-t border-slate-200 flex justify-around py-2">
        {visibleItems.map((item) => {
          const Icon = item.icon;
          const active = pathname === item.to;
          return (
            <Link
              key={item.to}
              to={item.to}
              className={`flex flex-col items-center gap-0.5 text-xs px-3 py-1 rounded-lg ${
                active ? 'text-teal-700 font-medium' : 'text-slate-500'
              }`}
            >
              <Icon className="h-5 w-5" />
              {item.label}
            </Link>
          );
        })}
      </nav>
    </div>
  );
}
