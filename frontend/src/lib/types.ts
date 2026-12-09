export interface Server {
  id: string;
  name: string;
  host: string;
  password: string;
  deviceId?: string;
  ping?: number;
  icon?: string;
  power?: number;
  provider?: string;
  peer?: string;
  transport?: string;
  obf?: string;
  key?: string;
  cid?: string;
  wg?: string;
  links?: string;
  /** Вторая ссылка (VK или WorkSpace), чтобы переключение источника не теряло активную. */
  otherRelayLink?: string;
  mode?: string;
  streamsPerCred?: number;
  sb?: any;     // sing-box конфигурация
}

export interface VKSessionStatus {
  configured: boolean;
  authorized: boolean;
  envConfigured: boolean;
  updatedAt?: string;
  cookieCount: number;
  hasUserAgent: boolean;
}

export interface AppSettings {
  bypassMode: 'РУЧ' | 'АВТ';
  power: number;
  mtu: number;
  tray: boolean;
  autoStart: boolean;
  autoConnect: boolean;
  hashes: [string, string, string, string];
  useGlobalHashes: boolean;
  bypassRu: boolean;
  dnsServer: string;
  autoUpdateCore: boolean;
}

export type TunnelState = 'idle' | 'connecting' | 'connected' | 'disconnecting';

export const DEFAULT_SETTINGS: AppSettings = {
  bypassMode: 'АВТ',
  power: 9,
  mtu: 1300,
  tray: true,
  autoStart: false,
  autoConnect: false,
  hashes: ['', '', '', ''],
  useGlobalHashes: false,
  bypassRu: false,
  dnsServer: '',
  autoUpdateCore: true,
};
