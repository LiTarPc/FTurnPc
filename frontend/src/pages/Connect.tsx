import { useState, useEffect, useRef } from 'react';
import {
  IconPlus, IconSettings, IconTrash, IconChevronUp, IconPower,
  IconPlugConnected,
} from '@tabler/icons-react';
import { EventsOn } from '../../wailsjs/runtime/runtime';
import AddServer from '../modals/Add-server';
import { ViewServer } from '../modals/View-server';
import { serverStore } from '../lib/store';
import { tunnelStore } from '../lib/stores/tunnelStore';
import { settingsStore } from '../lib/store';
import { toastStore } from '../lib/stores/toastStore';
import { logStore } from '../lib/stores/logStore';
import { wdttLinkStore } from '../lib/utils/wdttLink';
import { SaveProfile, GetProfile } from '../../wailsjs/go/backend/App';
import type { Server, TunnelState } from '../lib/types';
import { Connect as WailsConnect, Disconnect as WailsDisconnect, ListProfiles, DeleteProfile, NetworkReady } from '../../wailsjs/go/backend/App';
import { ServerIcon, SERVER_ICONS } from '../components/ServerIcon';
import { formatBytes, formatSpeed, pingColor } from '../lib/utils/format';

const TUNNEL_LABEL: Record<TunnelState, string> = {
  idle: 'Подключить',
  connecting: 'Подключение...',
  connected: 'Отключить',
  disconnecting: 'Отключение...',
};

// Routing to Logs remounts this page. Startup auto-connect must run at most
// once per app process, including after a manual disconnect.
let startupAutoConnectAttempted = false;

export default function Connect() {
  const [servers, setServers] = useState<Server[]>(() => serverStore.getAll());
  const [selected, setSelected] = useState<Server | null>(() => {
    const all = serverStore.getAll();
    if (all.length === 0) return null;
    const lastId = serverStore.getLastSelectedId();
    return all.find(s => s.id === lastId) ?? all[0];
  });
  const [listOpen, setListOpen] = useState(false);
  const [profilesLoaded, setProfilesLoaded] = useState(false);

  const [stats, setStats] = useState<{ rx: number; tx: number; downSpeed: number; upSpeed: number } | null>(null);
  const prevStatsRef = useRef<{ rx: number; tx: number; time: number; downSpeed: number; upSpeed: number } | null>(null);

  useEffect(() => {
    const handleStats = (data: any) => {
      if (!data) return;
      const rx = data.rx || 0;
      const tx = data.tx || 0;
      const now = Date.now();
      
      if (prevStatsRef.current) {
        const timeDiff = (now - prevStatsRef.current.time) / 1000;
        if (timeDiff >= 0.2) {
          const rawDown = Math.max(0, (rx - prevStatsRef.current.rx) / timeDiff);
          const rawUp = Math.max(0, (tx - prevStatsRef.current.tx) / timeDiff);

          // Экспоненциальное сглаживание скорости для предотвращения моргания
          const prevDown = prevStatsRef.current.downSpeed || 0;
          const prevUp = prevStatsRef.current.upSpeed || 0;
          const downSpeed = rawDown === 0 ? prevDown * 0.4 : prevDown * 0.3 + rawDown * 0.7;
          const upSpeed = rawUp === 0 ? prevUp * 0.4 : prevUp * 0.3 + rawUp * 0.7;

          const finalDown = downSpeed < 50 ? 0 : downSpeed;
          const finalUp = upSpeed < 50 ? 0 : upSpeed;

          setStats({ rx, tx, downSpeed: finalDown, upSpeed: finalUp });
          prevStatsRef.current = { rx, tx, time: now, downSpeed: finalDown, upSpeed: finalUp };
        }
      } else {
        setStats({ rx, tx, downSpeed: 0, upSpeed: 0 });
        prevStatsRef.current = { rx, tx, time: now, downSpeed: 0, upSpeed: 0 };
      }
    };

    const unsubscribe = EventsOn('stats', handleStats);
    return unsubscribe;
  }, []);

  useEffect(() => {
    ListProfiles().then((profiles: any) => {
      if (!profiles) {
        setSelected(null);
        setProfilesLoaded(true);
        return;
      }
      const existing = serverStore.getAll();
      let changed = false;
      
      const updatedServers = existing
        .filter(s => !!profiles[s.name])
        .map(s => {
          const bp = profiles[s.name];
          const merged = {
            ...s,
            host: bp.peer || s.host,
            password: bp.key || s.password,
            provider: bp.provider || s.provider,
            peer: bp.peer || s.peer,
            transport: bp.transport || s.transport,
            obf: bp.obf || s.obf,
            key: bp.key || s.key,
            cid: bp.cid || s.cid,
            wg: bp.wg || s.wg,
            links: bp.links || s.links,
            otherRelayLink: bp.otherRelayLink || s.otherRelayLink,
            mode: bp.mode || s.mode,
            power: bp.power ?? s.power,
            streamsPerCred: bp.streamsPerCred ?? s.streamsPerCred,
          };
          if (JSON.stringify(s) !== JSON.stringify(merged)) {
            changed = true;
          }
          return merged;
        });

      if (existing.length !== updatedServers.length) {
        changed = true;
      }

      // Add profiles that are on disk but not in localStorage
      for (const [name, p] of Object.entries(profiles as any)) {
        if (!existing.some(s => s.name === name)) {
          const bp = p as any;
          const host = bp.peer || '';
          if (!host) continue;
          updatedServers.push({
            id: crypto.randomUUID(),
            name,
            host,
            password: bp.key || '',
            provider: bp.provider || '',
            peer: bp.peer || '',
            transport: bp.transport || '',
            obf: bp.obf || '',
            key: bp.key || '',
            cid: bp.cid || '',
            wg: bp.wg || '',
            links: bp.links || '',
            otherRelayLink: bp.otherRelayLink || '',
            mode: bp.mode || '',
            power: bp.power,
            streamsPerCred: bp.streamsPerCred,
          });
          changed = true;
        }
      }

      if (changed) {
        serverStore.save(updatedServers);
        setServers(updatedServers);
      }
      
      const currentList = changed ? updatedServers : existing;
      if (currentList.length > 0) {
        const lastId = serverStore.getLastSelectedId();
        const currentSelected = currentList.find(s => s.id === lastId) ?? currentList[0];
        if (!selectedRef.current || !currentList.some(s => s.id === selectedRef.current?.id)) {
          setSelected(currentSelected || null);
        }
      } else {
        setSelected(null);
      }
      setProfilesLoaded(true);
    }).catch((err: unknown) => {
      logStore.push('ERROR', `Не удалось загрузить профили: ${String(err)}`);
    });
  }, []);

  const [tunnelState, setTunnelState] = useState<TunnelState>(() => tunnelStore.get());
  useEffect(() => tunnelStore.subscribe(setTunnelState), []);

  useEffect(() => {
    if (tunnelState !== 'connected') {
      setStats(null);
      prevStatsRef.current = null;
    }
  }, [tunnelState]);

  const selectedRef = useRef(selected);
  selectedRef.current = selected;

  const tunnelStateRef = useRef(tunnelState);
  tunnelStateRef.current = tunnelState;

  useEffect(() => {
    if (!profilesLoaded) return;
    serverStore.setLastSelectedId(selected?.id ?? null);
  }, [selected?.id, profilesLoaded]);

  useEffect(() => {
    if (!profilesLoaded || startupAutoConnectAttempted) return;
    const s = settingsStore.get();
    if (!s.autoConnect || !selectedRef.current) return;
    let cancelled = false;
    let retryTimer: ReturnType<typeof setTimeout> | undefined;
    const connectWhenOnline = async () => {
      if (cancelled || startupAutoConnectAttempted) return;
      if (tunnelStateRef.current !== 'idle') {
        startupAutoConnectAttempted = true;
        return;
      }
      let ready = false;
      try {
        ready = await NetworkReady();
      } catch (err) {
        logStore.push('WARN', `Проверка сети перед автоподключением: ${String(err)}`);
      }
      if (cancelled || startupAutoConnectAttempted) return;
      if (!ready) {
        retryTimer = setTimeout(() => void connectWhenOnline(), 3000);
        return;
      }
      startupAutoConnectAttempted = true;
      void doConnect();
    };
    void connectWhenOnline();
    return () => {
      cancelled = true;
      if (retryTimer) clearTimeout(retryTimer);
    };
  }, [profilesLoaded, selected?.id]);

  const [addServerOpen, setAddServerOpen] = useState(false);
  const [viewServer, setViewServer] = useState<Server | null>(null);

  useEffect(() => {
    return wdttLinkStore.subscribe((link) => {
      if (!link) return;
      const consumed = wdttLinkStore.consume();
      if (!consumed) return;
      const name = consumed.name;

      const applyLink = async () => {
        const fullProfile = {
          name: name,
          provider: consumed.provider || '',
          peer: consumed.peer || '',
          transport: consumed.transport || '',
          mode: consumed.mode || '',
          obf: consumed.obf || '',
          key: consumed.key || '',
          cid: consumed.cid || '',
          wg: consumed.wg || '',
          links: consumed.links || '',
          power: consumed.power,
          streamsPerCred: consumed.streamsPerCred,
        };
        await SaveProfile(name, fullProfile as any);
        // Бэкенд мог подтянуть ссылки и источник из пула по Client ID —
        // показываем в списке то, что реально сохранено на диск.
        let applied: any = fullProfile;
        try {
          applied = (await GetProfile(name)) || fullProfile;
        } catch {
          // Профиль сохранён; для UI остаётся то, что пришло из ссылки.
        }
        const stored = {
          ...fullProfile,
          provider: applied.provider || fullProfile.provider,
          links: applied.links || fullProfile.links,
          otherRelayLink: applied.otherRelayLink || '',
          mode: applied.mode || fullProfile.mode,
          power: applied.power ?? fullProfile.power,
          streamsPerCred: applied.streamsPerCred ?? fullProfile.streamsPerCred,
        };
        const existing = serverStore.getAll().find(s => s.name === name);
        let s;
        if (existing) {
          s = {
            ...existing,
            ...stored,
            host: stored.peer || existing.host,
            password: stored.key || existing.password,
          };
          serverStore.update(s);
        } else {
          s = serverStore.add({
            ...stored,
            host: stored.peer || '',
            password: stored.key || '',
          });
        }
        setServers(serverStore.getAll());
        setSelected({ ...s });
        toastStore.show(existing ? `Профиль обновлён: ${name}` : `Профиль добавлен: ${name}`, 3000);
      };
      applyLink();
    });
  }, []);

  const doConnect = async () => {
    const cur = selectedRef.current;
    if (!cur) return;
    
    tunnelStore.set('connecting');
    logStore.clear();
    logStore.push('INFO', `Подключение к профилю: ${cur.name}`);
    try {
      const workers = Math.max(10, cur.power || 10);
      const bypassRu = settingsStore.get().bypassRu;
      const mtu = Number(settingsStore.get().mtu) || 1300;
      await WailsConnect({
        profile: cur.name,
        workers,
        mtu,
        bypassRu,
        dnsServer: settingsStore.get().dnsServer.trim(),
      });
      logStore.push('INFO', 'WailsConnect вернул OK (процесс запущен)');
    } catch (e: any) {
      const msg = e?.message || String(e);
      logStore.push('ERROR', `Ошибка Connect: ${msg}`);
      toastStore.show(`Ошибка: ${msg}`, 5000);
      if (/сессия vk|vk-сессия|vk_session/i.test(msg)) {
        window.dispatchEvent(new Event('fturn:open-vk'));
      }
      tunnelStore.set('idle');
    }
  };

  const [reconnectAt, setReconnectAt] = useState(0); // timestamp когда можно снова подключиться

  const handleTunnel = async () => {
    if (!selectedRef.current) return;
    startupAutoConnectAttempted = true;
    if (tunnelState === 'idle') {
      if (Date.now() < reconnectAt) {
        const secs = Math.ceil((reconnectAt - Date.now()) / 1000);
        toastStore.show(`Подождите ${secs} сек.`, 2000);
        return;
      }
      await doConnect();
    } else if (tunnelState === 'connected' || tunnelState === 'connecting') {
      tunnelStore.set('disconnecting');
      await WailsDisconnect();
      tunnelStore.set('idle');
      setReconnectAt(Date.now() + 4000);
    }
  };

  const handleAdd = (data: Omit<Server, 'id'>) => {
    const s = serverStore.add(data);
    setServers(serverStore.getAll());
    setSelected(s);
  };

  const handleDelete = async (id: string) => {
    const target = serverStore.getAll().find(s => s.id === id);
    if (target) {
      try {
        await DeleteProfile(target.name);
      } catch (e) {
        console.error("Failed to delete profile from disk:", e);
      }
    }
    serverStore.remove(id);
    const all = serverStore.getAll();
    setServers(all);
    if (selected?.id === id) setSelected(all[0] ?? null);
  };

  const [iconMenu, setIconMenu] = useState<{ server: Server; x: number; y: number } | null>(null);

  const handleIconClick = (e: React.MouseEvent, server: Server) => {
    e.stopPropagation();
    const rect = (e.currentTarget as HTMLElement).getBoundingClientRect();
    setIconMenu({ server, x: rect.left, y: rect.top });
  };

  const handlePickIcon = (key: string) => {
    if (!iconMenu) return;
    const updated = { ...iconMenu.server, icon: key };
    serverStore.update(updated);
    const all = serverStore.getAll();
    setServers(all);
    if (selected?.id === iconMenu.server.id) setSelected(updated);
    setIconMenu(null);
  };

  const isActive = tunnelState === 'connected';
  const isSpinning = tunnelState === 'connecting' || tunnelState === 'disconnecting';
  const isBusy = tunnelState === 'disconnecting';

  return (
    <>
      <style>{`
        .main {
          flex: 1;
          display: flex;
          flex-direction: column;
          align-items: center;
          justify-content: space-between;
          padding: 16px 20px 24px 20px;
          animation: page-in 0.25s ease-out;
          background: var(--primary);
          overflow: hidden;
          height: 100%;
        }
        .header-bar {
          width: 100%;
          display: flex;
          align-items: center;
          justify-content: space-between;
          padding: 0 4px;
        }
        .brand-title {
          font-size: 16px;
          font-weight: 700;
          color: var(--text);
          display: flex;
          align-items: center;
          gap: 8px;
        }
        .brand-icon {
          width: 30px;
          height: 30px;
          display: inline-flex;
          align-items: center;
          justify-content: center;
          border-radius: 9px;
          background: var(--accent);
          color: var(--accent-fg);
        }
        .btn-add {
          background: var(--button);
          border: 1px solid var(--border);
          cursor: pointer;
          color: var(--text);
          padding: 8px;
          border-radius: var(--border-radius);
          display: flex;
          align-items: center;
          justify-content: center;
          transition: background 0.15s, transform 0.1s;
        }
        .btn-add:hover {
          background: var(--button-hover);
        }
        .btn-add:active {
          background: var(--button-press);
          transform: scale(0.95);
        }
        .center-area {
          flex: 1;
          display: flex;
          flex-direction: column;
          align-items: center;
          justify-content: center;
          width: 100%;
          gap: 20px;
        }
        .power-btn {
          width: 140px;
          height: 140px;
          border-radius: 36px;
          background: var(--accent);
          color: var(--accent-fg);
          border: 1px solid var(--accent);
          box-shadow: none;
          display: flex;
          align-items: center;
          justify-content: center;
          cursor: pointer;
          transition: all 0.25s cubic-bezier(0.4, 0, 0.2, 1);
        }
        .power-btn:hover:not(:disabled) {
          background: var(--accent-hover);
          border-color: var(--accent-hover);
          transform: translateY(-1px);
        }
        .power-btn:active:not(:disabled) {
          background: var(--accent-press);
          border-color: var(--accent-press);
          transform: translateY(0);
        }
        .power-btn:disabled {
          background: var(--button);
          color: var(--text-3);
          border-color: var(--border);
          cursor: not-allowed;
        }
        .power-btn--active {
          background: var(--accent-press);
          border-color: var(--accent-press);
        }
        .power-btn--spinning {
          cursor: progress;
        }
        .power-icon--spinning {
          animation: spin 1.5s linear infinite;
        }
        @keyframes spin {
          from { transform: rotate(0deg); }
          to { transform: rotate(360deg); }
        }
        .tunnel-label {
          font-size: 13px;
          color: var(--text-3);
          font-weight: 600;
          text-align: center;
          letter-spacing: 0.2px;
        }
        .stats-card {
          display: flex;
          align-items: center;
          justify-content: space-between;
          width: 100%;
          max-width: 320px;
          background: var(--button);
          border: 1px solid var(--border);
          border-radius: var(--border-radius);
          padding: 12px 16px;
          box-shadow: var(--shadow);
          animation: slide-down 0.2s ease-out;
          height: 76px;
        }
        .stats-col {
          flex: 1;
          display: flex;
          flex-direction: column;
          align-items: center;
        }
        .stats-divider {
          width: 1px;
          height: 36px;
          background: var(--border);
          margin: 0 12px;
        }
        .stats-speed {
          font-size: 13px;
          font-weight: 700;
          font-variant-numeric: tabular-nums;
          color: var(--text);
          margin-bottom: 2px;
          white-space: nowrap;
        }
        .stats-label {
          font-size: 9px;
          text-transform: uppercase;
          letter-spacing: 0.5px;
          color: var(--text-3);
          margin-bottom: 1px;
          white-space: nowrap;
        }
        .stats-value {
          font-size: 11px;
          font-weight: 600;
          color: var(--text-2);
          white-space: nowrap;
        }
        .status-bar {
          width: 100%;
          max-width: 320px;
          display: flex;
          flex-direction: column;
          align-items: stretch;
          z-index: 10;
        }
        .server-list {
          border: 1px solid var(--border);
          border-radius: var(--border-radius);
          overflow-y: auto;
          max-height: 180px;
          margin-bottom: 8px;
          background: var(--primary);
          box-shadow: var(--shadow);
          animation: slide-down 0.28s ease-out;
        }
        .server-item {
          display: flex;
          align-items: center;
          gap: 10px;
          width: 100%;
          padding: 10px 16px;
          background: transparent;
          font-size: 13px;
          color: var(--text);
          font-weight: 500;
          border-bottom: 1px solid var(--border);
          border-top: none;
          border-left: none;
          border-right: none;
        }
        .server-item:last-child {
          border-bottom: none;
        }
        .server-item:hover {
          background: var(--button);
        }
        .server-item--active {
          background: var(--accent);
          color: var(--accent-fg);
        }
        .server-item--active:hover {
          background: var(--accent-hover);
        }
        .server-icon-btn {
          background: none;
          border: none;
          cursor: pointer;
          padding: 0;
          display: flex;
          align-items: center;
          color: inherit;
        }
        .server-edit-btn {
          background: none;
          border: none;
          cursor: pointer;
          padding: 4px;
          display: flex;
          align-items: center;
          color: inherit;
          opacity: 0.7;
          transition: opacity 0.15s, color 0.15s;
        }
        .server-edit-btn:hover {
          opacity: 1;
        }
        .status-server {
          display: flex;
          align-items: center;
          gap: 10px;
          background: var(--button);
          border: 1px solid var(--border);
          border-radius: var(--border-radius);
          padding: 10px 16px;
          font-size: 13px;
          color: var(--text);
          cursor: pointer;
          width: 100%;
          font-weight: 600;
          box-shadow: var(--shadow);
          transition: background 0.2s;
        }
        .status-server:hover {
          background: var(--button-hover);
        }
        .status-server--selected {
          background: var(--accent);
          border-color: var(--accent);
          color: var(--accent-fg);
        }
        .status-server--selected:hover {
          background: var(--accent-hover);
          border-color: var(--accent-hover);
        }
        .status-server--selected:active {
          background: var(--accent-press);
          border-color: var(--accent-press);
        }
        .status-server--empty {
          color: var(--text-4);
        }
        .status-name {
          flex: 1;
          text-align: left;
          white-space: nowrap;
          overflow: hidden;
          text-overflow: ellipsis;
        }
        .status-ping {
          display: flex;
          align-items: center;
          gap: 6px;
          font-size: 12px;
        }
        .ping-dot {
          width: 6px;
          height: 6px;
          border-radius: 50%;
        }
        .icon-picker {
          position: fixed;
          z-index: 200;
          background: var(--primary);
          border: 1px solid var(--border);
          border-radius: var(--border-radius);
          padding: 10px;
          box-shadow: var(--shadow);
          display: grid;
          grid-template-columns: repeat(6, 36px);
          gap: 4px;
          animation: modal-in 0.15s ease-out;
        }
        .icon-picker-btn {
          width: 36px;
          height: 36px;
          display: flex;
          align-items: center;
          justify-content: center;
          background: none;
          border: 1px solid transparent;
          border-radius: 8px;
          cursor: pointer;
          color: var(--text);
          font-size: 18px;
        }
        .icon-picker-btn:hover {
          background: var(--button);
        }
        .icon-picker-btn--active {
          background: var(--accent);
          color: var(--accent-fg);
          border-color: var(--accent);
        }
        .icon-picker-btn--active:hover {
          background: var(--accent-hover);
        }
        @media (max-height: 550px) {
          .power-btn {
            width: 110px;
            height: 110px;
            border-radius: 28px;
          }
          .center-area {
            gap: 12px;
          }
        }
      `}</style>
      <main className="main">
        <div className="header-bar">
          <div className="brand-title">
            <span className="brand-icon"><IconPlugConnected size={19} stroke={2} /></span>
            <span>FreeTurn</span>
          </div>
          <button className="btn-add" aria-label="Добавить сервер" onClick={() => setAddServerOpen(true)}>
            <IconPlus stroke={2} size={22} />
          </button>
        </div>

        <div className="center-area">
          <button
            className={`power-btn${isActive ? ' power-btn--active' : ''}${isSpinning ? ' power-btn--spinning' : ''}`}
            onClick={handleTunnel}
            disabled={!selected || isBusy}
            title={selected ? TUNNEL_LABEL[tunnelState] : 'Добавьте сервер'}
          >
            <IconPower size={48} stroke={2} className={isSpinning ? 'power-icon--spinning' : ''} />
          </button>

          <span className="tunnel-label">{selected ? TUNNEL_LABEL[tunnelState] : 'Нет серверов'}</span>

          {isActive && (
            <div className="stats-card">
              <div className="stats-col">
                <span className="stats-speed">{formatSpeed(stats?.downSpeed ?? 0)} ↓</span>
                <span className="stats-label">Скачано</span>
                <span className="stats-value">{formatBytes(stats?.rx ?? 0)}</span>
              </div>
              <div className="stats-divider" />
              <div className="stats-col">
                <span className="stats-speed">{formatSpeed(stats?.upSpeed ?? 0)} ↑</span>
                <span className="stats-label">Отправлено</span>
                <span className="stats-value">{formatBytes(stats?.tx ?? 0)}</span>
              </div>
            </div>
          )}
        </div>

        <div className="status-bar">
          {listOpen && servers.length > 0 && (
            <div className="server-list">
              {servers.map(s => (
                <div
                  key={s.id}
                  className={`server-item${s.id === selected?.id ? ' server-item--active' : ''}`}
                  style={{ cursor: 'pointer' }}
                  onClick={() => { setSelected({ ...s }); setListOpen(false); }}
                >
                  <button className="server-icon-btn" onClick={(e) => { e.stopPropagation(); handleIconClick(e, s); }}>
                    <ServerIcon iconKey={s.icon} size={20} />
                  </button>
                  <span className="status-name">
                    {s.name}
                  </span>
                  {s.ping != null && (
                    <span className="status-ping">
                      <span className="ping-dot" style={{ background: pingColor(s.ping) }} />
                      {s.ping}
                    </span>
                  )}
                  <button className="server-edit-btn" onClick={(e) => { e.stopPropagation(); setViewServer(s); }} title="Просмотр профиля">
                    <IconSettings size={15} stroke={2} />
                  </button>
                  <button className="server-edit-btn" onClick={(e) => { e.stopPropagation(); handleDelete(s.id); }} title="Удалить">
                    <IconTrash size={15} stroke={2} />
                  </button>
                </div>
              ))}
            </div>
          )}

          <button className={`status-server${selected ? ' status-server--selected' : ' status-server--empty'}`} aria-expanded={listOpen} onClick={() => setListOpen(o => !o)}>
            <ServerIcon iconKey={selected?.icon} size={20} />
            <span className="status-name">{selected ? selected.name : 'Нет серверов'}</span>
            {selected?.ping != null && (
              <span className="status-ping">
                <span className="ping-dot" style={{ background: pingColor(selected.ping) }} />
                {selected.ping}
              </span>
            )}
            <IconChevronUp
              size={16}
              style={{ transform: listOpen ? 'rotate(0deg)' : 'rotate(180deg)', transition: 'transform 0.2s' }}
            />
          </button>
        </div>

        {addServerOpen && <AddServer onClose={() => setAddServerOpen(false)} onAdd={handleAdd} />}
        {viewServer && (
          <ViewServer 
            server={viewServer} 
            onClose={() => setViewServer(null)} 
            onSave={(updated) => {
              const all = serverStore.getAll();
              setServers(all);
              if (selected?.id === updated.id) {
                setSelected({ ...updated });
              }
            }}
          />
        )}

        {iconMenu && (
          <>
            <div style={{ position: 'fixed', inset: 0, zIndex: 199 }} onClick={() => setIconMenu(null)} />
            <div
              className="icon-picker"
              style={{
                left: Math.min(iconMenu.x, window.innerWidth - 256),
                top: iconMenu.y - 4 - (Math.ceil(SERVER_ICONS.length / 6) * 40 + 20),
              }}
            >
              {SERVER_ICONS.map(ic => (
                <button
                  key={ic.key}
                  className={`icon-picker-btn${(iconMenu.server.icon ?? 'clover') === ic.key ? ' icon-picker-btn--active' : ''}`}
                  onClick={() => handlePickIcon(ic.key)}
                  title={ic.key}
                >
                  {ic.render(18)}
                </button>
              ))}
            </div>
          </>
        )}
      </main>

    </>
  );
}
