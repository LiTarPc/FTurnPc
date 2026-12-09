import { useRef, useState } from 'react';
import { IconCircleHalf2, IconX } from '@tabler/icons-react';
import type { Server } from '../lib/types';
import { SaveProfile, GetProfile, PreviewRelayLinks } from '../../wailsjs/go/backend/App';
import { parseWdttUrl } from '../lib/utils/wdttLink';
import {
  isVkCallUrl, isWorkspaceUrl, isRelayLinkOf, oppositeRelaySource, resolveRelaySource, type RelaySource,
} from '../lib/utils/relayLink';

interface Props {
  onClose: () => void;
  onAdd: (server: Omit<Server, 'id'>) => void;
}

export default function AddServer({ onClose, onAdd }: Props) {
  const [link, setLink] = useState('');
  const [parsed, setParsed] = useState<any>(null);
  const [name, setName] = useState('');
  const [vkLink, setVkLink] = useState('');
  const [otherLink, setOtherLink] = useState('');
  const [source, setSource] = useState<RelaySource>('vk');
  const [poolLinks, setPoolLinks] = useState<{ workspace: string; vk: string }>({ workspace: '', vk: '' });
  // Нужен, чтобы поздний ответ пула не перезаписал уже изменённую вручную ссылку.
  const linkRef = useRef('');
  const touchedRef = useRef(false);

  const poolLinkFor = (src: RelaySource) =>
    (src === 'workspace' ? poolLinks.workspace : poolLinks.vk).trim();

  const applyLink = (raw: string) => {
    linkRef.current = raw;
    touchedRef.current = false;
    setLink(raw);
    const p = parseWdttUrl(raw.trim());
    setPoolLinks({ workspace: '', vk: '' });
    if (!p) {
      setParsed(null);
      setVkLink('');
      setOtherLink('');
      setSource('vk');
      return;
    }
    setParsed(p);
    setName(p.name || 'Server');
    const link0 = (p.links || '').trim();
    const rawOther = ((p as any).otherRelayLink || '').trim();

    // Та же нормализация, что в бэкенде: старый ключ без резерва — WorkSpace
    // по умолчанию, явный VK (ссылка + WorkSpace-резерв) не трогаем.
    let src = resolveRelaySource(p.provider, link0);
    let active = link0;
    let reserve = rawOther;
    const explicitVK = isVkCallUrl(active) && isWorkspaceUrl(reserve);
    if (!explicitVK) {
      if (!isWorkspaceUrl(active) && !reserve) {
        src = 'workspace';
        if (isVkCallUrl(active)) {
          reserve = active;
          active = '';
        }
      } else if (isWorkspaceUrl(active)) {
        src = 'workspace';
      }
    }
    setVkLink(active);
    setOtherLink(reserve);
    setSource(src);

    // Предпросмотр пула: ссылка показывается сразу при вставке ключа, ещё до
    // сохранения профиля. Direct и ключи без Client ID пул не используют.
    const isDirectKey = (p.provider || '').trim().toLowerCase() === 'direct';
    const cid = (p.cid || '').trim();
    if (isDirectKey || !cid || explicitVK) return;
    PreviewRelayLinks(cid)
      .then((preview: any) => {
        if (linkRef.current !== raw) return;
        const ws = ((preview?.workspace as string) || '').trim();
        const vk = ((preview?.vk as string) || '').trim();
        if (!ws && !vk) return;
        setPoolLinks({ workspace: ws, vk });
        if (touchedRef.current) return;
        if (!active) {
          const picked = src === 'workspace' ? ws : vk;
          if (picked) setVkLink(picked);
        }
        if (!reserve) {
          const other = src === 'workspace' ? vk : ws;
          if (other && other !== active) setOtherLink(other);
        }
      })
      .catch(() => {});
  };

  // Вставка ссылки другого типа сама выбирает источник (как в Android).
  const onCallLinkInput = (value: string) => {
    touchedRef.current = true;
    setVkLink(value);
    if (isWorkspaceUrl(value)) {
      setSource('workspace');
      if (isWorkspaceUrl(otherLink)) setOtherLink('');
    } else if (isVkCallUrl(value)) {
      setSource('vk');
      if (isVkCallUrl(otherLink)) setOtherLink('');
    }
  };

  // Переключение источника меняет активную и резервную ссылки местами.
  // Если ссылки выбранного типа ещё нет, она подставляется из пула.
  const switchSource = (next: RelaySource) => {
    if (next === source) return;
    touchedRef.current = true;
    const typed = vkLink.trim();
    const reserve = otherLink.trim();

    const nextActive = isRelayLinkOf(next, typed)
      ? typed
      : isRelayLinkOf(next, reserve)
        ? reserve
        : poolLinkFor(next);

    let nextReserve = '';
    if (typed && !isRelayLinkOf(next, typed)) nextReserve = typed;
    else if (reserve && !isRelayLinkOf(next, reserve)) nextReserve = reserve;

    if (!nextReserve) {
      const fromPool = poolLinkFor(oppositeRelaySource(next));
      if (fromPool && fromPool !== nextActive) nextReserve = fromPool;
    }

    setVkLink(nextActive);
    setOtherLink(nextReserve);
    setSource(next);
  };

  const isDirect = (parsed?.provider || '').trim().toLowerCase() === 'direct';

  const handleAdd = async () => {
    if (!parsed || !name.trim()) return;

    const typed = vkLink.trim();
    let active = typed;
    let reserve = otherLink.trim();
    let relaySource: RelaySource = source;
    if (!isDirect) {
      const typedWorkspace = isWorkspaceUrl(typed);
      const typedVK = isVkCallUrl(typed);
      if (typedWorkspace) relaySource = 'workspace';
      else if (typedVK) relaySource = 'vk';
      if ((typedWorkspace || typedVK) && !isRelayLinkOf(relaySource, typed)) {
        // Ссылка другого типа: оставляем её резервной, активную подставит пул.
        reserve = typed;
        active = isRelayLinkOf(relaySource, otherLink) ? otherLink.trim() : '';
      } else if (!typed && isRelayLinkOf(relaySource, reserve)) {
        active = reserve;
        reserve = '';
      }
      // Подставляем уже полученный предпросмотр, чтобы сохранение не зависело
      // от повторного запроса к пулу.
      if (!active) {
        const fromPool = poolLinkFor(relaySource);
        if (fromPool) active = fromPool;
      }
      if (!reserve) {
        const fromPool = poolLinkFor(oppositeRelaySource(relaySource));
        if (fromPool && fromPool !== active) reserve = fromPool;
      }
    }

    const profile = {
      name: name.trim(),
      provider: isDirect ? 'direct' : relaySource,
      peer: parsed.peer || '',
      transport: parsed.transport || '',
      mode: parsed.mode || '',
      obf: parsed.obf || '',
      key: parsed.key || '',
      cid: parsed.cid || '',
      wg: parsed.wg || '',
      sb: parsed.sb || undefined,
      links: active,
      otherRelayLink: isDirect ? '' : reserve,
      power: parsed.power || 9,
      streamsPerCred: parsed.streamsPerCred || 5,
    };

    try {
      // Бэкенд подтянет ссылки из пула по Client ID (WorkSpace по умолчанию).
      await SaveProfile(name.trim(), profile as any);
    } catch (e) {
      console.warn('SaveProfile failed:', e);
    }

    // Показываем в списке то, что реально сохранено (пул мог сменить источник).
    let applied: any = profile;
    try {
      applied = (await GetProfile(name.trim())) || profile;
    } catch {
      // Оставляем данные из вставленной ссылки.
    }

    const stored = {
      ...profile,
      provider: applied.provider || profile.provider,
      links: applied.links || profile.links,
      otherRelayLink: applied.otherRelayLink || '',
      mode: applied.mode || profile.mode,
      power: applied.power ?? profile.power,
      streamsPerCred: applied.streamsPerCred ?? profile.streamsPerCred,
    };

    onAdd({
      ...stored,
      host: stored.peer || '',
      password: stored.key || '',
    });
    onClose();
  };

  return (
    <>
      <style>{`
        .as-overlay { position: fixed; inset: 0; background: var(--overlay-bg); display: flex; align-items: center; justify-content: center; z-index: 100; animation: overlay-in 0.3s ease-out; }
        .as-modal { background: var(--popup-bg); border-radius: var(--border-radius); padding: 20px; width: 340px; max-width: 90vw; box-shadow: var(--shadow); border: 1px solid var(--border); max-height: 85vh; overflow-y: auto; animation: modal-in 0.3s ease-out; }
        .as-header { display: flex; align-items: center; gap: 10px; margin-bottom: 18px; color: var(--text); }
        .as-title { font-size: 15px; font-weight: 600; flex: 1; color: var(--text); }
        .as-close { background: none; border: none; cursor: pointer; font-size: 18px; color: var(--text); line-height: 1; padding: 0; }
        .as-input { width: 100%; padding: 11px 14px; border: 1.5px solid var(--input-border); border-radius: var(--border-radius); font-size: 13px; font-family: var(--font); outline: none; margin-bottom: 10px; box-sizing: border-box; color: var(--text); background: var(--input-bg); transition: border-color 0.15s; }
        .as-input:focus { border-color: var(--input-focus); }
        .as-input::placeholder { color: var(--text-4); }
        .as-src { display: flex; gap: 6px; margin-bottom: 10px; }
        .as-src button { flex: 1; padding: 9px 8px; border: 1.5px solid var(--input-border); border-radius: var(--border-radius); background: var(--input-bg); color: var(--text-3); font-size: 12px; font-family: var(--font); cursor: pointer; }
        .as-src button.active { border-color: var(--accent); color: var(--text); background: var(--button-hover); }
        .as-hint { font-size: 11px; color: var(--text-3); line-height: 1.45; margin-bottom: 6px; }
        .as-btn { width: 100%; padding: 13px; border: none; border-radius: var(--border-radius); background: var(--accent); color: var(--accent-fg); font-size: 13px; font-family: var(--font); font-weight: 600; cursor: pointer; margin-top: 4px; }
        .as-btn:disabled { opacity: 0.4; cursor: not-allowed; }
      `}</style>
      <div className="as-overlay">
        <div className="as-modal" onClick={e => e.stopPropagation()}>
          <div className="as-header">
            <IconCircleHalf2 stroke={2} size={22} />
            <span className="as-title">Добавление сервера</span>
            <button className="as-close" onClick={onClose}><IconX size={18} /></button>
          </div>

          <input
            className="as-input"
            placeholder="Вставьте ссылку freeturn://..."
            value={link}
            onChange={e => applyLink(e.target.value)}
          />

          {parsed && (
            <>
              <input
                className="as-input"
                placeholder="Название сервера"
                value={name}
                onChange={e => setName(e.target.value)}
              />
              {!isDirect && (
                <div className="as-src">
                  <button
                    type="button"
                    className={source === 'vk' ? 'active' : ''}
                    onClick={() => switchSource('vk')}
                  >
                    Звонок VK
                  </button>
                  <button
                    type="button"
                    className={source === 'workspace' ? 'active' : ''}
                    onClick={() => switchSource('workspace')}
                  >
                    VK WorkSpace
                  </button>
                </div>
              )}
              <input
                className="as-input"
                placeholder={source === 'workspace'
                  ? 'Ссылка VK WorkSpace: https://calls.myteam.mail.ru/join/...'
                  : 'Ссылка VK Calls: https://vk.ru/call/join/...'}
                value={vkLink}
                onChange={e => onCallLinkInput(e.target.value)}
              />
              <div className="as-hint">
                {source === 'workspace'
                  ? 'WorkSpace — гостевой звонок без аккаунта VK. Ссылку подтягивает пул по Client ID; можно вставить вручную.'
                  : 'Обычный звонок VK требует VK-сессию. Ссылку подтягивает пул по Client ID; можно вставить вручную.'}
              </div>
              {otherLink.trim() && (
                <div className="as-hint">
                  Резервная ссылка: {otherLink.trim()}
                </div>
              )}
            </>
          )}

          <button className="as-btn accent-button" onClick={handleAdd} disabled={!parsed || !name.trim()}>Добавить сервер</button>
        </div>
      </div>
    </>
  );
}
