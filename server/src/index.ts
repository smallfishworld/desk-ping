import { networkInterfaces } from 'node:os';
import { isPrivateLanAddress, loadConfig } from './config';
import { Gateway } from './gateway';

async function main(): Promise<void> {
  const cfg = loadConfig();
  const gateway = new Gateway(cfg);
  const port = await gateway.start();
  const scheme = gateway.tlsEnabled ? 'https' : 'http';
  const host = cfg.host.includes(':') ? '[' + cfg.host + ']' : cfg.host;
  const wildcard = cfg.host === '0.0.0.0' || cfg.host === '::';
  const addresses = wildcard && !gateway.tlsEnabled && cfg.allowHttpLan === 'trusted'
    ? [...new Set(Object.values(networkInterfaces()).flatMap(group => (group ?? [])
      .filter(i => !i.internal && isPrivateLanAddress(i.address) &&
        (i.family === 'IPv4' || (cfg.host === '::' && !i.address.toLowerCase().startsWith('fe80:'))))
      .map(i => i.family === 'IPv6' ? '[' + i.address + ']' : i.address)))]
    : [];
  const displayHosts = addresses.length ? addresses : [wildcard
    ? (gateway.tlsEnabled || cfg.allowHttpLan === 'trusted' ? '<网关实际局域网 IP>' : '127.0.0.1')
    : host];
  const managementUrls = displayHosts.map(h => `${scheme}://${h}:${port}/admin`).join('、');
  gateway.logger.info(`网关启动 ${host}:${port} (${gateway.tlsEnabled ? 'HTTPS/WSS' : 'HTTP/WS'})，管理界面 ${managementUrls}`);
  if (!gateway.tlsEnabled)
    gateway.logger.warn(cfg.allowHttpLan === 'trusted'
      ? 'HTTP/WS 未加密：管理与发送仅允许直接可信局域网。不要对公网或不可信网络开放。'
      : 'HTTP/WS 联调：管理和发送限网关本机；完整的内网 HTTP 功能请设置 allowHttpLan: "trusted"。');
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
