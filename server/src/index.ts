import { loadConfig } from './config';
import { Gateway } from './gateway';

async function main(): Promise<void> {
  const cfg = loadConfig();
  const gateway = new Gateway(cfg);
  const port = await gateway.start();
  gateway.logger.info(
    `网关启动 ${cfg.host}:${port} (${gateway.tlsEnabled ? 'HTTPS/WSS' : 'HTTP/WS - 仅开发模式，生产请配置 TLS'})，管理界面 /admin`,
  );
  if (gateway.certFingerprint) {
    gateway.logger.info(`证书指纹（写入 agent 配置 fingerprint）: ${gateway.certFingerprint}`);
  }
  if (cfg.apps.some((a) => a.key === 'change-me')) {
    gateway.logger.warn('仍在使用默认 app 密钥，请在 config.json 中修改 apps[].key');
  }
  const shutdown = async (): Promise<void> => {
    gateway.logger.info('网关关闭');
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
