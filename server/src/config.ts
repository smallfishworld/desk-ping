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
}

const DEFAULTS: GatewayConfig = {
  host: '0.0.0.0',
  port: 8443,
  dataDir: './data',
  apps: [{ id: 'code-review-hub', key: 'change-me' }],
  adminKey: 'change-me-admin',
  queueTtlDays: 7,
  maxQueuePerUser: 200,
  heartbeatSec: 30,
  discoveryPort: 49321,
  logRetentionDays: 30,
  historyRetentionDays: 90,
};

export function loadConfig(configPath?: string): GatewayConfig {
  const file = configPath ?? process.env.DESKPING_CONFIG ?? path.join(process.cwd(), 'config.json');
  let fromFile: Partial<GatewayConfig> = {};
  if (fs.existsSync(file)) {
    fromFile = JSON.parse(fs.readFileSync(file, 'utf8')) as Partial<GatewayConfig>;
  }
  const cfg: GatewayConfig = { ...DEFAULTS, ...fromFile };
  if (process.env.DESKPING_PORT) cfg.port = Number(process.env.DESKPING_PORT);
  if (process.env.DESKPING_HOST) cfg.host = process.env.DESKPING_HOST;
  if (process.env.DESKPING_DATA_DIR) cfg.dataDir = process.env.DESKPING_DATA_DIR;
  return cfg;
}
