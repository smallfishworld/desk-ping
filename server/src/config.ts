import * as fs from 'node:fs';
import * as path from 'node:path';
import { BlockList, isIP } from 'node:net';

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
  tls?: { cert: string; key: string };
  transport?: 'http' | 'https';
  allowHttpLan?: boolean | 'trusted';
  queueTtlDays: number;
  maxQueuePerUser: number;
  heartbeatSec: number;
  discoveryPort: number;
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
  discoveryPort: 0,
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
      !Number.isInteger(cfg.discoveryPort) || cfg.discoveryPort < 0 || cfg.discoveryPort > 65535 ||
      !Number.isSafeInteger(cfg.maxQueuePerUser) || cfg.maxQueuePerUser <= 0 ||
      !Number.isSafeInteger(cfg.heartbeatSec) || cfg.heartbeatSec < 1 || cfg.heartbeatSec > 86400 ||
      !Number.isSafeInteger(cfg.queueTtlDays) || cfg.queueTtlDays <= 0)
    throw new Error('请检查端口、心跳、队列上限及保留天数配置');
  validateTransport(cfg);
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

export function validateTransport(cfg: GatewayConfig): boolean {
  if (cfg.transport !== undefined && cfg.transport !== 'http' && cfg.transport !== 'https')
    throw new Error('transport 必须是 http 或 https');
  if (cfg.allowHttpLan !== undefined && cfg.allowHttpLan !== 'trusted' && typeof cfg.allowHttpLan !== 'boolean')
    throw new Error('allowHttpLan 必须是 false、true（旧版纯文本联调）或 "trusted"（可信局域网完整 HTTP）');
  if (cfg.tls && (!cfg.tls.cert || !cfg.tls.key)) throw new Error('TLS requires both cert and key');
  if (cfg.transport === 'https' && !cfg.tls)
    throw new Error('HTTPS 需要 tls.cert 和 tls.key，不会自动降级');
  if (cfg.transport === 'http' && cfg.tls)
    throw new Error('HTTP 模式不能同时配置 tls；请明确选择一个协议');
  if (!cfg.tls && !isLoopback(cfg.host) && !cfg.allowHttpLan)
    throw new Error('HTTP 默认只监听本机；要在可信局域网使用，请设置 allowHttpLan: "trusted"');
  return Boolean(cfg.tls);
}
