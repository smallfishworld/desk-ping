import { loadConfig } from './config';
import { Gateway } from './gateway';

async function main(): Promise<void> {
  const cfg = loadConfig();
  const gateway = new Gateway(cfg);
  const port = await gateway.start();
  console.log(`[desk-ping] gateway listening on ${cfg.host}:${port} (${gateway.tlsEnabled ? 'HTTPS/WSS' : 'HTTP/WS - 仅开发模式，生产请配置 TLS'})`);
  if (gateway.certFingerprint) {
    console.log(`[desk-ping] 证书指纹（写入 agent 配置 fingerprint）: ${gateway.certFingerprint}`);
  }
  if (cfg.apps.some((a) => a.key === 'change-me') || cfg.adminKey === 'change-me-admin') {
    console.warn('[desk-ping] 警告: 仍在使用默认密钥，请在 config.json 中修改 apps[].key 与 adminKey');
  }
  const shutdown = async (): Promise<void> => {
    console.log('[desk-ping] shutting down');
    await gateway.stop();
    process.exit(0);
  };
  process.on('SIGINT', shutdown);
  process.on('SIGTERM', shutdown);
}

main().catch((e) => {
  console.error('[desk-ping] fatal', e);
  process.exit(1);
});
