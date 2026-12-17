import * as fs from 'node:fs';
import * as path from 'node:path';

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
  return cfg;
}
