import { useState, useEffect } from 'react';
import { Outlet, useLocation, useNavigate } from 'react-router-dom';
import Sidebar from './Sidebar';
import Settings from '../modals/Settings';
import BypassApps from '../modals/BypassApps';
import VKAuth from '../modals/VKAuth';
import { EventsOn } from '../../wailsjs/runtime/runtime';

export default function Layout() {
  const [settingsOpen, setSettingsOpen] = useState(false);
  const [bypassOpen, setBypassOpen] = useState(false);
  const [vkOpen, setVkOpen] = useState(false);
  const loc = useLocation();
  const navigate = useNavigate();

  useEffect(() => {
    if (loc.pathname !== '/' && loc.pathname !== '/logs' && loc.pathname !== '/settings') {
      navigate('/');
    }
  }, [loc.pathname, navigate]);

  useEffect(() => {
    const openVK = () => setVkOpen(true);
    const offWails = EventsOn('vk_session_invalid', openVK);
    window.addEventListener('fturn:open-vk', openVK);
    return () => {
      offWails();
      window.removeEventListener('fturn:open-vk', openVK);
    };
  }, []);

  return (
    <>
      <style>{`
        .layout { display: flex; height: 100vh; background: var(--primary); color: var(--text); overflow: hidden; }
        .content { flex: 1; position: relative; overflow-y: auto; overflow-x: hidden; display: flex; flex-direction: column; }
      `}</style>
      <div className="layout">
        <Sidebar
          onSettings={() => setSettingsOpen(true)}
          onBypass={() => setBypassOpen(true)}
          onVK={() => setVkOpen(true)}
        />
        <div className="content">
          <Outlet />
        </div>
      </div>
      {settingsOpen && <Settings onClose={() => setSettingsOpen(false)} onVK={() => setVkOpen(true)} />}
      {bypassOpen && <BypassApps onClose={() => setBypassOpen(false)} />}
      {vkOpen && <VKAuth onClose={() => setVkOpen(false)} />}
    </>
  );
}
