import * as fs from 'node:fs';
import * as path from 'node:path';
import { isIP } from 'node:net';
import { homedir, networkInterfaces } from 'node:os';

export interface AppConfig {
  id: string;
  key: string;
}

export interface GatewayConfig {
  host: string;
  port: number;
  adminHost?: string;
  adminPort?: number;
  dataDir: string;
  apps: AppConfig[];
  adminKey: string;
  routing?: { advertiseHost?: string; discoveryPort: number };
  queueTtlDays: number;
  maxQueuePerUser: number;
  heartbeatSec: number;
  logRetentionDays: number;
  historyRetentionDays: number;
  suppressSuccess: boolean;
}

const DEFAULTS: GatewayConfig = {
  host: '0.0.0.0',
  port: 3303,
  adminPort: 3304,
  dataDir: './data',
  apps: [],
  adminKey: '',
  queueTtlDays: 7,
  maxQueuePerUser: 200,
  heartbeatSec: 30,
  logRetentionDays: 365,
  historyRetentionDays: 365,
  // 评审成功无缺陷（level=success）默认不弹窗，只记录不推送
  suppressSuccess: true,
};

function expandHome(value: string): string {
  if (process.platform !== 'linux' || !value.startsWith('~/')) return value;
  return path.join(homedir(), value.slice(2));
}

export function loadConfig(configPath?: string): GatewayConfig {
  const userRoot = process.platform === 'linux' && process.env.DESKPING_USER_ROOT
    ? expandHome(process.env.DESKPING_USER_ROOT) : undefined;
  const userConfig = userRoot && path.join(userRoot, 'config.json');
  const file = expandHome(configPath ?? process.env.DESKPING_CONFIG ??
    (userConfig && fs.existsSync(userConfig) ? userConfig : path.join(process.cwd(), 'config.json')));
  let fromFile: Partial<GatewayConfig> = {};
  if (configPath || process.env.DESKPING_CONFIG || fs.existsSync(file)) {
    fromFile = JSON.parse(fs.readFileSync(file, 'utf8').replace(/^\uFEFF/, '')) as Partial<GatewayConfig>;
    if (!fromFile || typeof fromFile !== 'object' || Array.isArray(fromFile))
      throw new Error('配置文件必须是 JSON 对象');
  }
  const cfg: GatewayConfig = { ...DEFAULTS, ...fromFile };
  if (userRoot && fromFile.dataDir === undefined) cfg.dataDir = path.join(userRoot, 'data');
  if (process.env.DESKPING_PORT) cfg.port = Number(process.env.DESKPING_PORT);
  if (process.env.DESKPING_HOST) cfg.host = process.env.DESKPING_HOST;
  if (process.env.DESKPING_ADMIN_PORT) cfg.adminPort = Number(process.env.DESKPING_ADMIN_PORT);
  if (process.env.DESKPING_ADMIN_HOST) cfg.adminHost = process.env.DESKPING_ADMIN_HOST;
  if (process.env.DESKPING_DATA_DIR) cfg.dataDir = process.env.DESKPING_DATA_DIR;
  if (typeof cfg.dataDir !== 'string' || !cfg.dataDir.trim()) throw new Error('dataDir 必须是非空路径');
  cfg.dataDir = expandHome(cfg.dataDir);
  if (typeof cfg.host !== 'string' || !cfg.host.trim() || typeof cfg.adminKey !== 'string')
    throw new Error('请检查 host、adminKey');
  const minPort = process.env.DESKPING_TEST_EPHEMERAL === '1' ? 0 : 1;
  if (!Number.isInteger(cfg.port) || cfg.port < minPort || cfg.port > 65535)
    throw new Error('端口必须为 1–65535');
  if (cfg.adminPort !== undefined) {
    if (!Number.isInteger(cfg.adminPort) || cfg.adminPort < minPort || cfg.adminPort > 65535)
      throw new Error('管理界面端口 adminPort 必须为 1–65535');
    if (cfg.adminPort > 0 && cfg.port > 0 && cfg.adminPort === cfg.port)
      throw new Error('管理界面端口 adminPort 不能与 API 端口 port 相同');
  }
  if (cfg.adminHost !== undefined && (typeof cfg.adminHost !== 'string' || !cfg.adminHost.trim()))
    throw new Error('adminHost 必须是有效的本机或私网 IPv4 地址');
  validateLanBinding(cfg);
  for (const key of Object.keys(fromFile)) {
    if (!['host','port','adminHost','adminPort','dataDir','adminKey','routing'].includes(key))
      throw new Error('未知配置字段 ' + key + '；可用字段：' + 'host、port、adminHost、adminPort、dataDir、adminKey、routing。应用与业务策略请在管理后台配置');
  }
  if (cfg.routing === undefined && !isLoopback(cfg.host)) cfg.routing = { discoveryPort: 38443 };
  validateRoutingBinding(cfg);
  return cfg;
}

export function isLoopback(address: string | undefined): boolean {
  const ip = routingSocketIPv4(address);
  return isIP(ip) === 4 && ip.startsWith('127.');
}

// Only socket addresses can authorize a request. IPv4-mapped addresses are
// normalized, but native IPv6, link-local, and public IPv4 are not allowed.
export function isPrivateLanAddress(address: string | undefined): boolean {
  return isLoopback(address) || isRoutingIPv4(routingSocketIPv4(address));
}

export function validateLanBinding(cfg: GatewayConfig): void {
  const obsolete = { allowhttplan: 'allowHttpLan', transport: 'transport', tls: 'tls', discoveryport: 'discoveryPort' } as const;
  for (const key of Object.keys(cfg)) {
    const lower = key.toLowerCase() as keyof typeof obsolete;
    if (Object.hasOwn(obsolete, lower))
      throw new Error(`配置项 ${obsolete[lower]} 已移除，请删除并参照 config.example.json；不会自动迁移旧配置。`);
  }
  if (cfg.host !== '0.0.0.0' && cfg.host !== '127.0.0.1' && (!isRoutingIPv4(cfg.host) || !routingInterface(cfg.host)))
    throw new Error('host 只允许 0.0.0.0、127.0.0.1 或分配给本机的 RFC1918 私网 IPv4 地址');
  if (cfg.adminHost !== undefined && cfg.adminHost !== '0.0.0.0' && cfg.adminHost !== '127.0.0.1' &&
      (!isRoutingIPv4(cfg.adminHost) || !routingInterface(cfg.adminHost)))
    throw new Error('adminHost 只允许 0.0.0.0、127.0.0.1 或分配给本机的 RFC1918 私网 IPv4 地址');
}

export function isRoutingIPv4(address: unknown): address is string {
  if (typeof address !== 'string' || isIP(address) !== 4) return false;
  const [a, b] = address.split('.').map(Number);
  return a === 10 || (a === 172 && b >= 16 && b <= 31) || (a === 192 && b === 168);
}

export function routingSocketIPv4(address?: string): string {
  return (address ?? '').replace(/^::ffff:/i, '');
}

export function validateRoutingBinding(cfg: GatewayConfig): void {
  if (cfg.routing === undefined) return;
  const routing = cfg.routing;
  if (!routing || typeof routing !== 'object' || Array.isArray(routing) ||
      Object.keys(routing).some(k => k !== 'advertiseHost' && k !== 'discoveryPort') ||
      !Number.isInteger(routing.discoveryPort) || routing.discoveryPort < 0 || routing.discoveryPort > 65535) {
    throw new Error('routing 需要 0–65535 的 discoveryPort；0 关闭 UDP 发现');
  }
  if (routing.advertiseHost !== undefined && !isRoutingIPv4(routing.advertiseHost))
    throw new Error('可省略 routing.advertiseHost；若填写，必须是本机的 RFC1918 私网 IPv4 地址');
  if (isLoopback(cfg.host) || (cfg.host !== '0.0.0.0' && routing.advertiseHost !== undefined &&
      cfg.host !== routing.advertiseHost)) {
    throw new Error('签名路由需要默认监听全部 IPv4 或监听所选的本机私网 IPv4');
  }
  const selected = routing.advertiseHost ?? (cfg.host === '0.0.0.0' ? undefined : cfg.host);
  if (selected !== undefined) {
    const nic = routingInterface(selected);
    if (!nic) throw new Error('签名路由选定的 IPv4 必须属于本机非回环网卡');
    if (routing.discoveryPort && discoveryPrefix(nic.cidr) === null)
      throw new Error('签名 UDP 发现需要可用的 IPv4 子网广播；仅需迁移时请将 discoveryPort 设置为 0');
  }
}

function privateInterfaces() {
  let interfaces: ReturnType<typeof networkInterfaces>;
  try { interfaces = networkInterfaces(); } catch { return []; }
  return Object.values(interfaces).flatMap(group => group ?? [])
    .filter(nic => !nic.internal && nic.family === 'IPv4' && isRoutingIPv4(nic.address));
}

export function routingInterface(host: string) {
  return privateInterfaces().find(nic => nic.address === host);
}

export function routingAddressAllowed(cfg: GatewayConfig, host: string): boolean {
  return cfg.routing !== undefined && isRoutingIPv4(host) &&
    (cfg.host === '0.0.0.0' || cfg.host === host) &&
    (cfg.routing.advertiseHost === undefined || cfg.routing.advertiseHost === host);
}

export function routingInterfaces(cfg: GatewayConfig) {
  return privateInterfaces().filter(nic => routingAddressAllowed(cfg, nic.address));
}

export function discoveryPrefix(cidr: string | null): number | null {
  const prefix = Number(cidr?.split('/')[1]);
  return Number.isInteger(prefix) && prefix >= 8 && prefix <= 30 ? prefix : null;
}

export function managementHosts(host: string, interfaces = networkInterfaces): string[] {
  if (host !== '0.0.0.0') return [host];
  try {
    return ['127.0.0.1', ...new Set(Object.values(interfaces()).flatMap(group => (group ?? [])
      .filter(i => !i.internal && isRoutingIPv4(i.address)).map(i => i.address)))];
  } catch {
    console.warn('无法枚举网卡，仅显示本机管理地址；监听范围不变');
    return ['127.0.0.1'];
  }
}
