import { loadConfig } from './config';
import { Gateway } from './gateway';

async function main(): Promise<void> {
  const cfg = loadConfig();
  const gateway = new Gateway(cfg);
  const port = await gateway.start();
  gateway.logger.info(
    `网关启动 ${cfg.host}:${port} (${gateway.tlsEnabled ? 'HTTPS/WSS' : 'HTTP/WS - 仅限合成测试；管理员及发送仅网关本机'})，管理界面 /admin`,
  );
  if (gateway.certFingerprint) {
    gateway.logger.info(`证书指纹（写入 agent 配置 fingerprint）: ${gateway.certFingerprint}`);
  }
  if (!cfg.apps.length) {
    gateway.logger.warn('未配置发送方，推送接口已禁用；请在 config.json 中设置 apps');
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
