export interface WdttLink {
  v?: number;
  provider?: string;
  peer: string;
  transport?: string;
  obf?: string;
  key?: string;
  cid?: string;
  name: string;
  wg?: string;
  links?: string;
  mode?: string;
  power?: number;
  streamsPerCred?: number;
  sb?: any;     // sing-box конфигурация (endpoints/outbounds или URI)
  // Поля upstream freeturn://, которые переносятся в поля FTurnPc ниже.
  vk?: string;
  n?: number;
  spc?: number;
}

// normalizeUpstreamFields переносит ключи upstream freeturn:// (vk, n, spc, mode)
// в поля, которые понимает FTurnPc. Без ссылки VK Calls ядро 5.x не запускается.
function normalizeUpstreamFields(parsed: WdttLink): WdttLink {
  if (!parsed.links && parsed.vk) parsed.links = parsed.vk;
  if (!parsed.power && parsed.n) parsed.power = parsed.n;
  if (!parsed.streamsPerCred && parsed.spc) parsed.streamsPerCred = parsed.spc;
  return parsed;
}

function decodeB64String(b64: string): string | null {
  try {
    let clean = b64.trim();
    clean = clean.replace(/-/g, '+').replace(/_/g, '/');
    while (clean.length % 4 !== 0) {
      clean += '=';
    }
    const binString = atob(clean);
    const bytes = Uint8Array.from(binString, (m) => m.codePointAt(0) || 0);
    return new TextDecoder().decode(bytes);
  } catch {
    return null;
  }
}

export function parseWdttUrl(raw: string): WdttLink | null {
  try {
    let str = raw.trim();
    if (!str) return null;

    // 1. Direct raw JSON object check
    if (str.startsWith('{') && str.endsWith('}')) {
      try {
        const parsed = JSON.parse(str) as WdttLink;
        if (parsed && (parsed.peer || parsed.wg)) {
          normalizeUpstreamFields(parsed);
          if (!parsed.name) parsed.name = "Server";
          return parsed;
        }
      } catch {}
    }

    let linksUrl = "";
    const linksIdx = str.indexOf("-links");
    if (linksIdx !== -1) {
      let urlPart = str.slice(linksIdx + 6).trim();
      if ((urlPart.startsWith('"') && urlPart.endsWith('"')) || (urlPart.startsWith("'") && urlPart.endsWith("'"))) {
        urlPart = urlPart.slice(1, -1);
      }
      linksUrl = urlPart.trim();
      str = str.slice(0, linksIdx).trim();
    }

    if (str.startsWith('"') && str.endsWith('"')) {
      str = str.slice(1, -1);
    }
    if (str.startsWith('wdtt://')) {
      str = str.replace('wdtt://', '');
    } else if (str.startsWith('freeturn://')) {
      str = str.replace('freeturn://', '');
    }

    // 2. Base64 JSON decode
    const jsonStr = decodeB64String(str);
    if (jsonStr) {
      try {
        const parsed = JSON.parse(jsonStr) as WdttLink;
        if (parsed && typeof parsed === 'object') {
          normalizeUpstreamFields(parsed);
          if (linksUrl) parsed.links = linksUrl;
          if (!parsed.name) parsed.name = "Server";
          return parsed;
        }
      } catch (e) {
        console.warn("JSON parse error after Base64 decode:", e);
      }
    }

    // 3. WireGuard .conf format check
    if (str.includes('[Interface]') || str.includes('[Peer]')) {
      return {
        name: "WG Server",
        peer: "127.0.0.1:9000",
        wg: str,
        links: linksUrl
      };
    }

    return null;
  } catch (e) {
    console.error("parseWdttUrl error", e);
    return null;
  }
}

type Listener = (link: WdttLink | null) => void;
let pending: WdttLink | null = null;
const listeners = new Set<Listener>();

export const wdttLinkStore = {
  subscribe: (fn: Listener) => { listeners.add(fn); fn(pending); return () => { listeners.delete(fn); }; },
  set: (link: WdttLink | null) => { pending = link; listeners.forEach(fn => fn(link)); },
  consume: () => { const l = pending; pending = null; listeners.forEach(fn => fn(null)); return l; },
};
