import * as fs from 'node:fs';
import * as path from 'node:path';
import { BlockList, isIP } from 'node:net';
import { networkInterfaces } from 'node:os';

export interface AppConfig {
  id: string;
  key: string;
}

export interface GatewayConfig {
  host: string;
  port: number;
  dataDir: string;
  apps: AppConfig[];
  adminKey: string;
  allowHttpLan?: false | 'trusted';
  routing?: { advertiseHost: string; discoveryPort: number };
  queueTtlDays: number;
  maxQueuePerUser: number;
  heartbeatSec: number;
  logRetentionDays: number;
  historyRetentionDays: number;
  suppressSuccess: boolean;
}

const DEFAULTS: GatewayConfig = {
  host: '127.0.0.1',
  port: 8443,
  dataDir: './data',
  apps: [],
  adminKey: '',
  queueTtlDays: 7,
  maxQueuePerUser: 200,
  heartbeatSec: 30,
  logRetentionDays: 30,
  historyRetentionDays: 90,
  // 评审成功无缺陷（level=success）默认不弹窗，只记录不推送
  suppressSuccess: true,
};

export function loadConfig(configPath?: string): GatewayConfig {
  const file = configPath ?? process.env.DESKPING_CONFIG ?? path.join(process.cwd(), 'config.json');
  let fromFile: Partial<GatewayConfig> = {};
  if (configPath || process.env.DESKPING_CONFIG || fs.existsSync(file)) {
    fromFile = JSON.parse(fs.readFileSync(file, 'utf8').replace(/^\uFEFF/, '')) as Partial<GatewayConfig>;
    if (!fromFile || typeof fromFile !== 'object' || Array.isArray(fromFile))
      throw new Error('配置文件必须是 JSON 对象');
    rejectRetiredConfig(fromFile);
  }
  const cfg: GatewayConfig = { ...DEFAULTS, ...fromFile };
  if (process.env.DESKPING_PORT) cfg.port = Number(process.env.DESKPING_PORT);
  if (process.env.DESKPING_HOST) cfg.host = process.env.DESKPING_HOST;
  if (process.env.DESKPING_DATA_DIR) cfg.dataDir = process.env.DESKPING_DATA_DIR;
  if (typeof cfg.host !== 'string' || !cfg.host.trim() || typeof cfg.adminKey !== 'string' ||
      typeof cfg.suppressSuccess !== 'boolean' ||
      [cfg.logRetentionDays, cfg.historyRetentionDays].some((n) => !Number.isSafeInteger(n) || n < 0))
    throw new Error('请检查 host、adminKey、抑制开关及日志/历史保留天数');
  if (!Array.isArray(cfg.apps) || cfg.apps.some((app) => !app || typeof app.id !== 'string' || !app.id.trim() ||
      typeof app.key !== 'string' || !app.key.trim() || ['change-me', '请改成随机长密钥'].includes(app.key)) ||
      new Set(cfg.apps.map((app) => app.key)).size !== cfg.apps.length)
    throw new Error('请为每个应用配置不同的 apps[].key，不能使用示例密钥');
  if (!Number.isInteger(cfg.port) || cfg.port < 0 || cfg.port > 65535 ||
      !Number.isSafeInteger(cfg.maxQueuePerUser) || cfg.maxQueuePerUser <= 0 ||
      !Number.isSafeInteger(cfg.heartbeatSec) || cfg.heartbeatSec < 1 || cfg.heartbeatSec > 86400 ||
      !Number.isSafeInteger(cfg.queueTtlDays) || cfg.queueTtlDays <= 0)
    throw new Error('请检查端口、心跳、队列上限及保留天数配置');
  validateLanBinding(cfg);
  validateRoutingBinding(cfg);
  return cfg;
}

export function isLoopback(address: string): boolean {
  const name = address.trim().toLowerCase().replace(/^\[|\]$/g, '');
  if (name === 'localhost' || name === '::1' || name === '0:0:0:0:0:0:0:1') return true;
  const ipv4 = name.startsWith('::ffff:') ? name.slice(7) : name;
  return isIP(ipv4) === 4 && ipv4.startsWith('127.');
}

const privateLan = new BlockList();
privateLan.addSubnet('127.0.0.0', 8, 'ipv4');
privateLan.addSubnet('10.0.0.0', 8, 'ipv4');
privateLan.addSubnet('172.16.0.0', 12, 'ipv4');
privateLan.addSubnet('192.168.0.0', 16, 'ipv4');
privateLan.addSubnet('169.254.0.0', 16, 'ipv4');
privateLan.addSubnet('fc00::', 7, 'ipv6');
privateLan.addSubnet('fe80::', 10, 'ipv6');

// For actual socket IPs only. Do not classify an arbitrary hostname as LAN.
export function isPrivateLanAddress(address: string | undefined): boolean {
  const ip = (address ?? '').toLowerCase().split('%', 1)[0];
  const family = isIP(ip);
  if (!family) return false;
  return isLoopback(ip) || privateLan.check(ip, family === 4 ? 'ipv4' : 'ipv6');
}

function rejectRetiredConfig(config: object): void {
  const old = config as Record<string, unknown>;
  if (Object.hasOwn(old, 'tls') || (Object.hasOwn(old, 'transport') && old.transport !== 'http'))
    throw new Error('旧 TLS 或传输配置不会自动降级。请备份配置和数据目录，参照 config.example.json 明确改为 HTTP，再更换管理和发送地址。');
  if (old.allowHttpLan === true)
    throw new Error('旧版 allowHttpLan: true 不会自动扩大权限。需要跨设备使用时，请确认网络可信，并显式改为 allowHttpLan: "trusted"。');
  if (Object.hasOwn(old, 'discoveryPort') && old.discoveryPort !== 0)
    throw new Error('旧版无签名 UDP 自动发现已停用，请移除顶层 discoveryPort；如需签名发现，请参照 routing 配置。');
}

export function validateLanBinding(cfg: GatewayConfig): void {
  rejectRetiredConfig(cfg);
  if (cfg.allowHttpLan !== undefined && cfg.allowHttpLan !== false && cfg.allowHttpLan !== 'trusted')
    throw new Error('allowHttpLan 必须是 false 或 "trusted"');
  if (isLoopback(cfg.host)) return;
  if (cfg.allowHttpLan !== 'trusted')
    throw new Error('HTTP 默认只监听本机；要在可信局域网使用，请设置 allowHttpLan: "trusted"');
  const binding = cfg.host.split('%', 1)[0];
  if (!['0.0.0.0', '::'].includes(binding) && !isPrivateLanAddress(binding))
    throw new Error('HTTP 网关只能监听私网 IP 或受来源限制的通配地址 0.0.0.0 / ::');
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
      !isRoutingIPv4(routing.advertiseHost) || !Number.isInteger(routing.discoveryPort) ||
      routing.discoveryPort < 0 || routing.discoveryPort > 65535) {
    throw new Error('routing 需要本机私网 IPv4 advertiseHost 和 0–65535 的 discoveryPort；0 关闭 UDP 发现');
  }
  if (cfg.allowHttpLan !== 'trusted' ||
      !['0.0.0.0', '::', routing.advertiseHost].includes(cfg.host)) {
    throw new Error('签名路由需要 allowHttpLan: "trusted"，并监听 advertiseHost 或通配地址');
  }
  const nic = routingInterface(routing.advertiseHost);
  if (!nic) throw new Error('routing.advertiseHost 必须是本机非回环网卡的 IPv4 地址');
  if (routing.discoveryPort && (!nic.cidr || Number(nic.cidr.split('/')[1]) > 30))
    throw new Error('签名 UDP 发现需要可用的 IPv4 子网广播；仅需迁移时请将 discoveryPort 设置为 0');
}

export function routingInterface(host: string) {
  return Object.values(networkInterfaces()).flatMap(group => group ?? [])
    .find(nic => !nic.internal && nic.family === 'IPv4' && nic.address === host);
}
