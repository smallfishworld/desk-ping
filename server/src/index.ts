import { networkInterfaces } from 'node:os';
import { isRoutingIPv4, loadConfig } from './config';
import { Gateway } from './gateway';

async function main(): Promise<void> {
  const cfg = loadConfig();
  const gateway = new Gateway(cfg);
  const port = await gateway.start();
  const host = cfg.host;
  const addresses = host === '0.0.0.0'
    ? [...new Set(Object.values(networkInterfaces()).flatMap(group => (group ?? [])
      .filter(i => !i.internal && isRoutingIPv4(i.address)).map(i => i.address)))]
    : [host];
  if (host === '0.0.0.0') addresses.unshift('127.0.0.1');
  const managementUrls = addresses.map(h => `http://${h}:${port}/admin`).join('、');
  gateway.logger.info(`网关启动 ${host}:${port} (HTTP/WS)，管理界面 ${managementUrls}`);
  gateway.logger.warn(host === '127.0.0.1'
    ? 'HTTP/WS 未加密，当前仅本机监听。'
    : 'HTTP/WS 未加密，只接受本机或可信私网 IPv4 直连。请限制防火墙范围，不要对公网或不可信网络开放。');
  if (gateway.routingTrustCode) {
    console.info('签名路由公开信任码（请通过可信渠道核对）: ' + gateway.routingTrustCode);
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
