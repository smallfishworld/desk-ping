import * as path from 'node:path';
import { managementHosts, loadConfig } from './config';
import { Gateway } from './gateway';

async function main(): Promise<void> {
  const cfg = loadConfig();
  console.info('[desk-ping] database=' + JSON.stringify(path.resolve(cfg.dataDir, 'desk-ping.db')));
  const gateway = new Gateway(cfg);
  const port = await gateway.start();
  const adminPort = gateway.adminPort;
  const host = cfg.host;
  const adminHost = cfg.adminHost ?? host;
  const addresses = managementHosts(adminHost);
  const managementUrls = addresses.map(h => `http://${h}:${adminPort}/admin`).join('、');
  gateway.logger.info(`网关启动 API/WS=${host}:${port}，管理界面=${adminHost}:${adminPort} (${managementUrls})`);
  gateway.logger.warn(host === '127.0.0.1'
    ? 'HTTP/WS 未加密，当前仅本机监听。'
    : 'HTTP/WS 未加密，只接受本机或可信私网 IPv4 直连。请限制防火墙范围，不要对公网或不可信网络开放。');
  if (gateway.routingTrustCode) {
    console.info('签名路由公开信任码（请通过可信渠道核对）: ' + gateway.routingTrustCode);
  }
  if (!gateway.management.list().some(app => app.enabled)) {
    gateway.logger.warn('未配置发送方，推送接口已禁用；请在管理后台添加或启用应用');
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
