import { useEffect, useState } from 'react';
import { IconKey, IconX, IconRefresh, IconTrash } from '@tabler/icons-react';
import { ClearVKSession, GetVKSessionStatus, SaveVKSession } from '../../wailsjs/go/backend/App';
import type { VKSessionStatus } from '../lib/types';
import { toastStore } from '../lib/stores/toastStore';

interface Props {
  onClose: () => void;
}

export default function VKAuth({ onClose }: Props) {
  const [status, setStatus] = useState<VKSessionStatus | null>(null);
  const [cookies, setCookies] = useState('');
  const [userAgent, setUserAgent] = useState('');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');

  const refresh = async () => {
    try {
      const s = await GetVKSessionStatus();
      setStatus(s as VKSessionStatus);
    } catch (e: any) {
      setError(String(e));
    }
  };

  useEffect(() => {
    GetVKSessionStatus()
      .then((s: any) => setStatus(s as VKSessionStatus))
      .catch((e: unknown) => setError(String(e)));
  }, []);

  useEffect(() => {
    const onUpdated = () => void refresh();
    window.addEventListener('fturn:vk-updated', onUpdated);
    return () => window.removeEventListener('fturn:vk-updated', onUpdated);
  }, []);

  const handleSave = async () => {
    if (!cookies.trim()) return;
    setBusy(true);
    setError('');
    try {
      await SaveVKSession(cookies.trim(), userAgent.trim());
      setCookies('');
      setUserAgent('');
      toastStore.show('VK-сессия сохранена', 3000);
      window.dispatchEvent(new Event('fturn:vk-updated'));
      await refresh();
    } catch (e: any) {
      setError(String(e).replace(/^Error:\s*/, ''));
    } finally {
      setBusy(false);
    }
  };

  const handleClear = async () => {
    setBusy(true);
    setError('');
    try {
      await ClearVKSession();
      toastStore.show('VK-сессия удалена', 3000);
      window.dispatchEvent(new Event('fturn:vk-updated'));
      await refresh();
    } catch (e: any) {
      setError(String(e).replace(/^Error:\s*/, ''));
    } finally {
      setBusy(false);
    }
  };

  const statusText = status?.envConfigured
    ? 'настроена через VK_COOKIES'
    : status?.authorized
      ? 'подключена'
      : status?.configured
        ? 'файл есть, но remixsid не найден'
        : 'не настроена';
  const statusColor = status?.authorized ? 'var(--accent)' : 'var(--text-3)';

  return (
    <>
      <style>{`
        .vk-overlay { position: fixed; inset: 0; background: var(--overlay-bg); display: flex; align-items: center; justify-content: center; z-index: 120; animation: overlay-in 0.2s ease-out; }
        .vk-modal { background: var(--popup-bg); border-radius: var(--border-radius); padding: 20px; width: 440px; max-width: 95vw; max-height: 90vh; overflow-y: auto; box-shadow: var(--shadow); border: 1px solid var(--border); animation: modal-in 0.25s ease-out; color: var(--text); box-sizing: border-box; }
        .vk-header { display: flex; align-items: center; gap: 10px; margin-bottom: 14px; }
        .vk-title { font-size: 15px; font-weight: 600; flex: 1; }
        .vk-close { background: none; border: none; cursor: pointer; color: var(--text); padding: 0; display: flex; }
        .vk-status { font-size: 12px; padding: 9px 12px; background: var(--seg-bg); border-radius: var(--border-radius); margin-bottom: 12px; line-height: 1.45; }
        .vk-status b { color: var(--text); }
        .vk-steps { font-size: 12px; color: var(--text-2); line-height: 1.55; margin: 0 0 12px 18px; padding: 0; }
        .vk-steps li { margin-bottom: 3px; }
        .vk-note { font-size: 11px; color: var(--text-3); line-height: 1.45; margin-bottom: 12px; }
        .vk-label { display: block; font-size: 12px; font-weight: 600; margin: 0 0 6px; color: var(--text); }
        .vk-textarea { width: 100%; min-height: 92px; resize: vertical; padding: 10px 12px; border: 1.5px solid var(--input-border); border-radius: var(--border-radius); background: var(--input-bg); color: var(--text); font-size: 12px; font-family: ui-monospace, SFMono-Regular, Consolas, monospace; outline: none; box-sizing: border-box; }
        .vk-textarea:focus, .vk-input:focus { border-color: var(--input-focus); }
        .vk-input { width: 100%; padding: 10px 12px; border: 1.5px solid var(--input-border); border-radius: var(--border-radius); background: var(--input-bg); color: var(--text); font-size: 12px; outline: none; box-sizing: border-box; }
        .vk-error { margin-top: 10px; padding: 9px 12px; border-radius: var(--border-radius); background: var(--seg-bg); color: #d9534f; font-size: 12px; line-height: 1.45; }
        .vk-actions { display: flex; gap: 8px; margin-top: 12px; flex-wrap: wrap; }
        .vk-btn { flex: 1; min-width: 130px; padding: 10px 12px; border: 1px solid var(--border); border-radius: var(--border-radius); background: var(--button); color: var(--text); font-size: 12px; font-weight: 600; cursor: pointer; display: flex; align-items: center; justify-content: center; gap: 6px; }
        .vk-btn:hover:not(:disabled) { background: var(--button-hover); }
        .vk-btn:disabled { opacity: 0.45; cursor: not-allowed; }
        .vk-btn--accent { background: var(--accent); border-color: var(--accent); color: var(--accent-fg); }
        .vk-btn--accent:hover:not(:disabled) { background: var(--accent-hover); border-color: var(--accent-hover); }
        .vk-meta { font-size: 11px; color: var(--text-3); margin-top: 6px; }
      `}</style>
      <div className="vk-overlay" onClick={onClose}>
        <div className="vk-modal" onClick={e => e.stopPropagation()}>
          <div className="vk-header">
            <IconKey size={20} stroke={2} />
            <span className="vk-title">VK-сессия</span>
            <button className="vk-close" onClick={onClose} aria-label="Закрыть"><IconX size={18} /></button>
          </div>

          <div className="vk-status">
            Статус: <b style={{ color: statusColor }}>{statusText}</b>
            {status?.updatedAt && <span> · обновлена {status.updatedAt}</span>}
            {status?.cookieCount ? <span> · cookie: {status.cookieCount}</span> : null}
          </div>

          <ol className="vk-steps">
            <li>Откройте <b>vk.ru</b> в браузере и войдите в аккаунт.</li>
            <li>Нажмите <b>F12 → Network (Сеть)</b> и обновите страницу.</li>
            <li>Выберите любой запрос к vk.ru и откройте <b>Headers → Request Headers → Cookie</b>.</li>
            <li>Скопируйте всё значение заголовка — в нём должен быть <b>remixsid=...</b>.</li>
          </ol>

          <div className="vk-note">
            Можно вставить заголовок Cookie или готовый JSON <b>vk_session.json</b> (например, с Android).
            Cookie даёт доступ к аккаунту VK — не отправляйте его другим людям. Ядро хранит сессию
            локально и само обновляет ротированные cookie.
          </div>

          <label className="vk-label" htmlFor="vk-cookies">Заголовок Cookie</label>
          <textarea
            id="vk-cookies"
            className="vk-textarea"
            placeholder="remixsid=...; remixnsid=...; p=...; ..."
            spellCheck={false}
            autoComplete="off"
            value={cookies}
            onChange={e => setCookies(e.target.value)}
          />

          <div style={{ height: 10 }} />

          <label className="vk-label" htmlFor="vk-ua">User-Agent (необязательно)</label>
          <input
            id="vk-ua"
            className="vk-input"
            placeholder="Оставьте пустым, чтобы использовать профиль ядра"
            spellCheck={false}
            autoComplete="off"
            value={userAgent}
            onChange={e => setUserAgent(e.target.value)}
          />

          {error && <div className="vk-error">{error}</div>}

          <div className="vk-actions">
            <button className="vk-btn vk-btn--accent" onClick={handleSave} disabled={busy || !cookies.trim()}>
              <IconRefresh size={14} /> {busy ? 'Сохранение...' : 'Сохранить сессию'}
            </button>
            <button className="vk-btn" onClick={handleClear} disabled={busy || (!status?.configured && !status?.envConfigured)}>
              <IconTrash size={14} /> Удалить
            </button>
          </div>

          <div className="vk-meta">
            После сохранения подключитесь заново. Если VK отклонит сессию, приложение попросит обновить cookie.
          </div>
        </div>
      </div>
    </>
  );
}
