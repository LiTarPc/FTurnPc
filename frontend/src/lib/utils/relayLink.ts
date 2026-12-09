// Ссылки звонка и источник relay: обычный VK или гостевой VK WorkSpace.
// Семантика совпадает с Android-клиентом (ClientConfig.withCallLink).

export type RelaySource = 'vk' | 'workspace';

/** Гостевая ссылка звонка VK WorkSpace (VK Teams): вход без аккаунта VK. */
export function isWorkspaceUrl(raw: string): boolean {
  try {
    const u = new URL(raw.trim());
    return u.protocol === 'https:' && u.hostname.toLowerCase() === 'calls.myteam.mail.ru';
  } catch {
    return false;
  }
}

/** Обычная ссылка звонка VK. */
export function isVkCallUrl(raw: string): boolean {
  try {
    const u = new URL(raw.trim());
    if (u.protocol !== 'https:') return false;
    const host = u.hostname.toLowerCase();
    const okHost = ['vk.com', 'vk.ru', 'vk.me'].some(h => host === h || host.endsWith('.' + h));
    return okHost && u.pathname.includes('join');
  } catch {
    return false;
  }
}

/** Источник по профилю: явный provider=workspace или ссылка WorkSpace. */
export function resolveRelaySource(provider?: string, link?: string): RelaySource {
  if ((provider || '').trim().toLowerCase() === 'workspace') return 'workspace';
  if (isWorkspaceUrl(link || '')) return 'workspace';
  return 'vk';
}

/** Ссылка относится к выбранному источнику. */
export function isRelayLinkOf(source: RelaySource, raw: string): boolean {
  return source === 'workspace' ? isWorkspaceUrl(raw) : isVkCallUrl(raw);
}

/** Противоположный источник для резервной ссылки. */
export function oppositeRelaySource(source: RelaySource): RelaySource {
  return source === 'workspace' ? 'vk' : 'workspace';
}
