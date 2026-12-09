import { useState, useEffect } from 'react';
import { SaveProfile, GetProfile } from '../../wailsjs/go/backend/App';
import type { Server } from '../lib/types';
import { serverStore } from '../lib/store';
import { toastStore } from '../lib/stores/toastStore';
import { isVkCallUrl, isWorkspaceUrl, resolveRelaySource, type RelaySource } from '../lib/utils/relayLink';

interface Props {
  server: Server;
  onClose: () => void;
  onSave?: (updated: Server) => void;
}

export function ViewServer({ server, onClose, onSave }: Props) {
  const [links, setLinks] = useState(server.links || '');
  // Активная ссылка (links), резервная (otherLink) и текст поля ввода.
  const [otherLink, setOtherLink] = useState(server.otherRelayLink || '');
  const [source, setSource] = useState<RelaySource>(resolveRelaySource(server.provider, server.links));
  const [linkInput, setLinkInput] = useState(server.links || '');
  const [power, setPower] = useState(String(Math.max(10, server.power || 10)));
  const [streams, setStreams] = useState(String(server.streamsPerCred || 5));
  
  const [peer, setPeer] = useState(server.peer || '');
  const [provider, setProvider] = useState(server.provider || '');
  const [transport, setTransport] = useState(server.transport || 'tcp');
  const [obf, setObf] = useState(server.obf || '');
  const [obfKey, setObfKey] = useState(server.key || '');
  const [cid, setCid] = useState(server.cid || '');
  const [wg, setWg] = useState(server.wg || '');
  const [sb, setSb] = useState(() => {
    if (!server.sb) return '';
    if (typeof server.sb === 'string') return server.sb;
    return JSON.stringify(server.sb, null, 2);
  });

  const [devMode, setDevMode] = useState(false);

  const [profile, setProfile] = useState<Server>(server);

  useEffect(() => {
    GetProfile(server.name).then((data: any) => {
      if (!data) return;
      const full: Server = { ...server, ...data };
      setProfile(full);
      setLinks(data.links || server.links || '');
      setOtherLink(data.otherRelayLink || '');
      setSource(resolveRelaySource(data.provider || server.provider, data.links || server.links));
      setLinkInput(data.links || server.links || '');
      setPower(String(Math.max(10, data.power || server.power || 10)));
      setStreams(String(data.streamsPerCred || server.streamsPerCred || 5));
      setPeer(data.peer || server.peer || '');
      setProvider(data.provider || server.provider || '');
      setTransport(data.transport || server.transport || 'tcp');
      setObf(data.obf || server.obf || '');
      setObfKey(data.key || server.key || '');
      setCid(data.cid || server.cid || '');
      setWg(data.wg || server.wg || '');
      
      const sbData = data.sb || server.sb;
      setSb(sbData ? (typeof sbData === 'string' ? sbData : JSON.stringify(sbData, null, 2)) : '');
    }).catch(console.error);
  }, [server.name]);

  // Переключение источника: активная и резервная ссылки меняются местами.
  // Сторону без сохранённой ссылки выбрать нельзя, чтобы не потерять активную.
  const switchSource = (next: RelaySource) => {
    if (next === source) return;
    const reserve = otherLink.trim();
    if (!reserve) return;
    const prev = links.trim();
    setSource(next);
    setLinks(reserve);
    setOtherLink(prev);
    setLinkInput(reserve);
  };

  const handleSave = async () => {
    try {
      let pNum = parseInt(power, 10);
      if (isNaN(pNum)) pNum = 10;
      pNum = Math.max(10, pNum);
      if (!devMode && pNum > 20) pNum = 20;

      const sNum = parseInt(streams, 10);
      
      let parsedSb: any = undefined;
      if (sb.trim()) {
        try {
          parsedSb = JSON.parse(sb.trim());
        } catch {
          parsedSb = sb.trim(); // fallback to string (URI)
        }
      }

      // Вставка ссылки другого типа переключает источник (withCallLink как в Android):
      // прежняя активная ссылка уходит в резерв.
      const typed = linkInput.trim();
      const isDirect = provider.trim().toLowerCase() === 'direct';
      let nextSource: RelaySource = source;
      let nextOther = otherLink.trim();
      if (!isDirect) {
        if (isWorkspaceUrl(typed)) {
          if (source !== 'workspace') nextOther = links.trim();
          nextSource = 'workspace';
        } else if (isVkCallUrl(typed)) {
          if (source !== 'vk') nextOther = links.trim();
          nextSource = 'vk';
        }
      }

      const next: Server = {
        ...profile,
        links: typed,
        otherRelayLink: isDirect ? otherLink.trim() : nextOther,
        power: pNum,
        streamsPerCred: isNaN(sNum) ? 5 : sNum,
        peer: peer.trim(),
        provider: isDirect ? provider.trim() : nextSource,
        transport: transport.trim(),
        obf: obf.trim(),
        key: obfKey.trim(),
        cid: cid.trim(),
        wg: wg.trim(),
        sb: parsedSb,
      };

      await SaveProfile(next.name, next as any);

      // Бэкенд мог применить пул по Client ID — берём сохранённое состояние.
      let applied: any = next;
      try {
        applied = (await GetProfile(next.name)) || next;
      } catch {
        // Профиль сохранён; оставляем введённые значения.
      }
      const saved: Server = {
        ...next,
        provider: applied.provider || next.provider,
        links: applied.links || next.links,
        otherRelayLink: applied.otherRelayLink || next.otherRelayLink,
        mode: applied.mode || next.mode,
        power: applied.power ?? next.power,
        streamsPerCred: applied.streamsPerCred ?? next.streamsPerCred,
      };

      // Update store
      serverStore.update(saved);

      if (onSave) {
        onSave(saved);
      }
      
      toastStore.show('Профиль сохранен');
      onClose();
    } catch (e: any) {
      toastStore.show('Ошибка сохранения: ' + e);
    }
  };

  return (
    <>
      <style>{`
        .modal-overlay {
          position: fixed;
          inset: 0;
          background: var(--overlay-bg);
          display: flex;
          align-items: center;
          justify-content: center;
          z-index: 100;
          animation: overlay-in 0.3s ease-out;
        }
        .modal {
          background: var(--popup-bg);
          border-radius: var(--border-radius);
          padding: 20px;
          width: 340px;
          max-width: 90vw;
          box-shadow: var(--shadow);
          border: 1px solid var(--border);
          max-height: 85vh;
          display: flex;
          flex-direction: column;
          animation: modal-in 0.3s ease-out;
          color: var(--text);
          box-sizing: border-box;
        }
        .modal-header {
          display: flex;
          align-items: center;
          justify-content: space-between;
          margin-bottom: 15px;
          color: var(--text);
        }
        .modal-header h2 {
          margin: 0;
          font-weight: 600;
        }
        .modal-body {
          flex: 1;
          overflow-y: auto;
          display: flex;
          flex-direction: column;
          gap: 1rem;
          max-height: 65vh;
          padding-right: 4px;
        }
        .modal-footer {
          display: flex;
          justify-content: flex-end;
          gap: 10px;
          margin-top: 15px;
          padding-top: 10px;
          border-top: 1px solid var(--border);
        }
        .form-group {
          display: flex;
          flex-direction: column;
          gap: 6px;
        }
        .form-group.row {
          flex-direction: row;
          align-items: center;
          justify-content: space-between;
        }
        .form-group label {
          font-size: 13px;
          color: var(--text-2);
        }
        .form-group.row label {
          flex: 1;
        }
        .form-group.row .input {
          flex: 2;
        }
        .input {
          padding: 8px 12px;
          border: 1.5px solid var(--input-border);
          border-radius: var(--border-radius);
          font-size: 13px;
          background: var(--input-bg);
          color: var(--text);
          outline: none;
          width: 100%;
          box-sizing: border-box;
          transition: border-color 0.15s;
        }
        .input:focus {
          border-color: var(--input-focus);
        }
        .btn {
          padding: 8px 16px;
          border-radius: var(--border-radius);
          font-size: 13px;
          font-weight: 600;
          cursor: pointer;
          border: none;
          transition: background-color 0.2s;
        }
        .btn:not(.accent-button):hover {
          background: var(--button-hover);
        }
        .btn-close {
          background: none;
          border: none;
          cursor: pointer;
          font-size: 18px;
          color: var(--text-3);
          display: flex;
          align-items: center;
          justify-content: center;
          padding: 4px;
        }
        .btn-close:hover {
          color: var(--text);
        }
        .src-toggle { display: flex; gap: 6px; }
        .src-toggle button { flex: 1; padding: 8px 10px; border: 1.5px solid var(--input-border); border-radius: var(--border-radius); background: var(--input-bg); color: var(--text-3); font-size: 12px; font-family: var(--font); cursor: pointer; }
        .src-toggle button.active { border-color: var(--accent); color: var(--text); background: var(--button-hover); }
        .src-toggle button:disabled { opacity: 0.4; cursor: not-allowed; }
        hr {
          border: 0;
          border-top: 1px solid var(--border);
          margin: 0.5rem 0;
        }
      `}</style>
      <div className="modal-overlay" onMouseDown={onClose}>
        <div className="modal" onMouseDown={e => e.stopPropagation()}>
          <div className="modal-header">
            <h2 style={{fontSize: 20}}>Профиль: {profile.name}</h2>
            <button className="btn-close" onClick={onClose}>✕</button>
          </div>
          <div className="modal-body">
            
            <div className="form-group row">
              <label>Threads (-n):</label>
              <input 
                type="number" 
                className="input" 
                value={power} 
                onChange={e => {
                  let val = Number(e.target.value);
                  if (!devMode && val > 20) val = 20;
                  setPower(String(Math.max(10, val)));
                }}
                min="10"
                max={devMode ? "100" : "20"}
              />
            </div>

            <div className="form-group row">
              <label>Streams/cred:</label>
              <input 
                type="number" 
                className="input" 
                value={streams} 
                onChange={e => setStreams(e.target.value)}
                min="1"
                max="20"
              />
            </div>

            {provider.trim().toLowerCase() !== 'direct' && (
              <>
                <div className="form-group">
                  <label>Источник звонка</label>
                  <div className="src-toggle">
                    <button
                      type="button"
                      className={source === 'vk' ? 'active' : ''}
                      onClick={() => switchSource('vk')}
                      disabled={source !== 'vk' && !otherLink.trim()}
                      title={source !== 'vk' && !otherLink.trim() ? 'Нет сохранённой VK-ссылки' : undefined}
                    >
                      Звонок VK
                    </button>
                    <button
                      type="button"
                      className={source === 'workspace' ? 'active' : ''}
                      onClick={() => switchSource('workspace')}
                      disabled={source !== 'workspace' && !otherLink.trim()}
                      title={source !== 'workspace' && !otherLink.trim() ? 'Нет сохранённой ссылки WorkSpace' : undefined}
                    >
                      VK WorkSpace
                    </button>
                  </div>
                </div>

                <div className="form-group">
                  <label>{source === 'workspace' ? 'Ссылка VK WorkSpace' : 'Ссылка VK Calls'}</label>
                  <input
                    type="text"
                    className="input"
                    value={linkInput}
                    onChange={e => setLinkInput(e.target.value)}
                    placeholder={source === 'workspace'
                      ? 'https://calls.myteam.mail.ru/join/...'
                      : 'https://vk.ru/call/join/...'}
                  />
                  <span style={{ fontSize: 11, color: 'var(--text-3)', lineHeight: 1.4 }}>
                    {source === 'workspace'
                      ? 'Гостевая ссылка WorkSpace — вход без аккаунта VK. Обычно подтягивается из пула по Client ID.'
                      : 'Ссылка обычного звонка VK — нужна VK-сессия. Обычно подтягивается из пула по Client ID.'}
                    {otherLink.trim() ? ' Вторая ссылка сохранена: переключение источника её не потеряет.' : ''}
                  </span>
                </div>
              </>
            )}

            <div className="form-group row" style={{ marginTop: 14, marginBottom: 4 }}>
              <label style={{ display: 'flex', alignItems: 'center', gap: '8px', cursor: 'pointer', fontSize: '13px', fontWeight: 600, color: 'var(--text-3)' }}>
                <input 
                  type="checkbox" 
                  checked={devMode} 
                  onChange={e => setDevMode(e.target.checked)} 
                  style={{ width: 16, height: 16, cursor: 'pointer' }}
                />
                <span>Режим разработчика</span>
              </label>
            </div>

            {devMode && (
              <>
                <hr />

                <div className="form-group row">
                  <label>Peer (Address):</label>
                  <input type="text" className="input" value={peer} onChange={e => setPeer(e.target.value)} />
                </div>

                <div className="form-group row">
                  <label>Provider:</label>
                  <input type="text" className="input" value={provider} onChange={e => setProvider(e.target.value)} />
                </div>

                <div className="form-group row">
                  <label>Transport:</label>
                  <input type="text" className="input" value={transport} onChange={e => setTransport(e.target.value)} />
                </div>

                <div className="form-group row">
                  <label>Obf Profile:</label>
                  <input type="text" className="input" value={obf} onChange={e => setObf(e.target.value)} />
                </div>

                <div className="form-group row">
                  <label>Obf Key:</label>
                  <input type="text" className="input" value={obfKey} onChange={e => setObfKey(e.target.value)} />
                </div>

                <div className="form-group row">
                  <label>Client ID:</label>
                  <input type="text" className="input" value={cid} onChange={e => setCid(e.target.value)} />
                </div>

                <hr />

                <div className="form-group" style={{flexDirection: 'column', alignItems: 'flex-start'}}>
                  <label style={{marginBottom: '0.5rem'}}>WG Config:</label>
                  <textarea 
                    className="input" 
                    value={wg} 
                    onChange={e => setWg(e.target.value)}
                    style={{height: 120, width: '100%', fontFamily: 'monospace', resize: 'none', whiteSpace: 'pre', fontSize: '11px'}} 
                  />
                </div>

                <div className="form-group" style={{flexDirection: 'column', alignItems: 'flex-start', marginTop: '1rem'}}>
                  <label style={{marginBottom: '0.5rem'}}>SB Config / URI:</label>
                  <textarea 
                    className="input" 
                    value={sb} 
                    onChange={e => setSb(e.target.value)}
                    style={{height: 120, width: '100%', fontFamily: 'monospace', resize: 'none', whiteSpace: 'pre', fontSize: '11px'}} 
                  />
                </div>
              </>
            )}

          </div>
          <div className="modal-footer">
            <button className="btn" onClick={onClose} style={{background: 'transparent', border: '1px solid var(--border)', color: 'var(--text)'}}>Закрыть</button>
            <button className="btn accent-button" onClick={handleSave}>Сохранить</button>
          </div>
        </div>
      </div>
    </>
  );
}
