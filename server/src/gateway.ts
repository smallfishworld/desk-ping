import * as crypto from 'node:crypto';
import * as fs from 'node:fs';
import * as http from 'node:http';
import * as path from 'node:path';
import { pipeline } from 'node:stream';
import { WebSocket, WebSocketServer } from 'ws';
import {
  isLoopback, isPrivateLanAddress, isRoutingIPv4, routingAddressAllowed, routingInterfaces, routingSocketIPv4,
  validateLanBinding, validateRoutingBinding, type GatewayConfig,
} from './config';
import {
  PROTOCOL_VERSION,
  ROUTING_STATUSES,
  UPGRADE_STATUSES,
  toNotifyMessage,
  type AgentMessage,
  type ClientUpgrade,
  type GatewayMessage,
  type Level,
  type NotifyItem,
  type Priority,
  type RoutingMigration,
  type StoredMessage,
  type UpgradeArch,
} from './protocol';
import { Management } from './management';
import { inspectUpgradeBinary, MAX_UPGRADE_BYTES, UpgradeStorage } from './client-upgrade';
import { Store } from './store';
import { ADMIN_HTML } from './admin';
import { ADMIN_JS } from './admin-script';
import { DESKPING_ICO, DESKPING_SVG } from './icon';
import { AdminAuth } from './admin-auth';
import { Logger, type LogEntry } from './logger';
import {
  compareUpgradeVersions, isRecord, isRoutingNonce, isRoutingPort, isSha256Hex, isUpgradeArch,
  matchesRoutingPlan, matchesUpgradePlan, normalizeRoutingLabel, normalizeUpgradeVersion,
  preflightRouting, publicRoutingPlan, publicUpgradePlan, RoutingIdentity, startRoutingDiscovery,
  upgradeActionForAgent,
} from './signed-routing';

const LEVELS: Level[] = ['info', 'success', 'warning', 'error'];
const PRIORITIES: Priority[] = ['normal', 'high', 'critical'];
const MAX_TITLE = 200;
const MAX_BODY = 2000;
const MAX_FRAME_BYTES = 64 * 1024;
const MAX_WS_BUFFER_BYTES = 1024 * 1024;
const MAX_ACKED_INITIALS_PER_PEER = 512;
const MAX_SSE_BUFFER_BYTES = 1024 * 1024;
const MAX_SSE_STREAMS = 64;
const MAX_UPGRADE_DOWNLOADS = 16;
const UPGRADE_IDLE_TIMEOUT_MS = 60_000;
const MAX_UPGRADE_DOWNLOAD_MS = 15 * 60_000;

interface AgentConn {
  ws: WebSocket;
  username: string;
  machine: string;
  platform: string;
  arch: string;
  agentVersion: string;
  binarySha256: string;
  ip: string;
  connectedAt: number;
  lastSeen: number;
  retry: Map<string, { due: number; delay: number; initial?: StoredMessage; acknowledged?: boolean }>;
  acknowledgedInitials: number;
  routingSent: Set<number> | null;
  upgradeSent: Map<number, { version: string; arch: UpgradeArch; sha256: string }> | null;
}

export class Gateway {
  readonly management: Management;
  private cfg: GatewayConfig;
  private store: Store;
  private readonly upgradeStorage: UpgradeStorage;
  readonly logger: Logger;
  readonly adminAuth: AdminAuth;
  private server: http.Server;
  private adminServer: http.Server | null = null;
  private wsServer: WebSocketServer;
  private agents = new Map<string, Set<AgentConn>>();
  private heartbeatTimer: NodeJS.Timeout | null = null;
  private retryTimer: NodeJS.Timeout | null = null;
  private purgeTimer: NodeJS.Timeout | null = null;
  private readonly streams = new Set<http.ServerResponse>();
  private readonly attempts = new Map<string, { until: number; count: number }>();
  private virtualInbox: Array<StoredMessage & { receivedAt: number }> = [];
  private activeLogins = 0;
  private activeUpgradeUploads = 0;
  private readonly downloads = new Set<http.ServerResponse>();
  private shutdownPromise?: Promise<void>;
  private stopping = false;
  private readonly routing: RoutingIdentity | null = null;
  private routingPort = 0;
  private listeningAdminPort = 0;
  private stopDiscovery?: () => void;
  private readonly routingAbort = new AbortController();
  private routingPending = false;
  private changingDiscovery = false;
  private discoveryError = '';
  private preferredPort = 38443;

  get routingTrustCode(): string | null { return this.routing ? ['DP1', this.routing.fingerprint, this.stopDiscovery ? this.cfg.routing?.discoveryPort : 0].join('.') : null; }
  get adminPort(): number { return this.listeningAdminPort || this.routingPort; }
  get apiPort(): number { return this.routingPort; }

  constructor(cfg: GatewayConfig) {
    validateLanBinding(cfg);
    validateRoutingBinding(cfg);
    cfg = { ...cfg, routing: cfg.routing ? { ...cfg.routing } : undefined };
    if (!cfg.routing && !isLoopback(cfg.host)) cfg.routing = { discoveryPort: 38443 };
    this.cfg = cfg;
    this.store = new Store(cfg.dataDir);
    this.upgradeStorage = new UpgradeStorage(cfg.dataDir);
    if (cfg.routing) {
      try {
        const saved = this.store.getSetting('discovery.v1');
        if (saved) {
          const { enabled, port, host } = JSON.parse(saved);
          if (typeof enabled !== 'boolean' || !isRoutingPort(port) || (host !== null && !isRoutingIPv4(host)))
            throw new Error('无效的发现配置');
          this.preferredPort = port;
          cfg.routing = { discoveryPort: enabled ? port : 0, advertiseHost: host ?? undefined };
        } else this.preferredPort = cfg.routing.discoveryPort || 38443;
        const fingerprint = this.store.getSetting('routingIdentity');
        this.routing = new RoutingIdentity(cfg.dataDir, cfg.routing.discoveryPort, fingerprint);
        if (!fingerprint) this.store.setSetting('routingIdentity', this.routing.fingerprint);
      } catch (err) {
        this.store.close();
        throw err;
      }
    }
    this.logger = new Logger(cfg.dataDir);
    this.adminAuth = new AdminAuth(cfg.dataDir);
    this.management = new Management(this.store, cfg);
    const separateAdmin = cfg.adminPort !== undefined;
    this.server = http.createServer((req, res) => this.httpBoundary(req, res, separateAdmin ? 'api' : 'both'));
    this.server.requestTimeout = 30_000;
    this.server.headersTimeout = 15_000;
    if (separateAdmin) {
      this.adminServer = http.createServer((req, res) => this.httpBoundary(req, res, 'admin'));
      this.adminServer.headersTimeout = 15_000;
      this.adminServer.requestTimeout = 30_000;
    }
    this.wsServer = new WebSocketServer({ noServer: true, path: '/ws', maxPayload: MAX_FRAME_BYTES, autoPong: false });
    this.server.on('upgrade', (req, socket, head) => {
      if (this.stopping || req.headers.origin !== undefined || !isDirectPrivateRequest(req)) {
        socket.end('HTTP/1.1 403 Forbidden\r\nConnection: close\r\nContent-Length: 0\r\n\r\n');
        return;
      }
      this.wsServer.handleUpgrade(req, socket, head, ws => this.handleConnection(ws, req));
    });
  }

  async start(): Promise<number> {
    await new Promise<void>((resolve, reject) => {
      this.server.once('error', reject);
      this.server.listen(this.cfg.port, this.cfg.host, () => {
        this.server.off('error', reject);
        resolve();
      });
    });
    const addr = this.server.address();
    const port = typeof addr === 'object' && addr ? addr.port : this.cfg.port;
    this.routingPort = port;
    if (this.adminServer) {
      try {
        await new Promise<void>((resolve, reject) => {
          this.adminServer!.once('error', reject);
          this.adminServer!.listen(this.cfg.adminPort!, this.cfg.adminHost ?? this.cfg.host, () => {
            this.adminServer!.off('error', reject);
            resolve();
          });
        });
        const adminAddr = this.adminServer.address();
        this.listeningAdminPort = typeof adminAddr === 'object' && adminAddr ? adminAddr.port : this.cfg.adminPort!;
      } catch (err) {
        await new Promise<void>((resolve) => this.server.close(() => resolve()));
        throw err;
      }
    } else {
      this.listeningAdminPort = port;
    }
    if (this.routing && this.cfg.routing?.discoveryPort) {
      try {
        this.stopDiscovery = await startRoutingDiscovery(this.cfg, port, this.routing, (msg) => this.logger.warn(msg));
      } catch (err) {
        this.discoveryError = (err as Error).message;
        this.logger.warn(this.discoveryError);
      }
    }
    this.heartbeatTimer = setInterval(() => this.runSafe('heartbeat', () => this.heartbeatTick()), this.cfg.heartbeatSec * 1000);
    this.retryTimer = setInterval(() => this.runSafe('retry', () => this.retryPending()), 5000);
    this.purgeTimer = setInterval(() => this.runSafe('retention', () => this.retentionTick()), 3600_000);
    this.runSafe('retention', () => this.retentionTick());
    if (this.adminAuth.generatedInitialPassword) {
      this.logger.warn(`首次启动：管理员初始密码已生成并保存到 ${this.adminAuth.initialPasswordPath}，登录管理界面后须立即修改`);
    }
    return port;
  }

  stop(): Promise<void> {
    return this.shutdownPromise ??= this.shutdown();
  }

  private async shutdown(): Promise<void> {
    this.stopping = true;
    this.routingAbort.abort();
    this.stopDiscovery?.();
    for (const res of this.streams) {
      if (res.writableNeedDrain) res.destroy();
      else res.end();
    }
    for (const res of this.downloads) res.destroy();
    if (this.heartbeatTimer) clearInterval(this.heartbeatTimer);
    if (this.retryTimer) clearInterval(this.retryTimer);
    if (this.purgeTimer) clearInterval(this.purgeTimer);
    for (const set of this.agents.values()) for (const a of set) a.ws.terminate();
    for (const client of this.wsServer.clients) client.terminate();
    await new Promise<void>((resolve) => this.wsServer.close(() => resolve()));
    const closeHttp = (server: http.Server) => new Promise<void>(resolve => {
      // Let healthy SSE/HTTP clients observe a normal EOF; bound shutdown for stalled sockets.
      const deadline = setTimeout(() => server.closeAllConnections(), 2000);
      server.close(() => { clearTimeout(deadline); resolve(); });
    });
    await Promise.all([closeHttp(this.server), ...(this.adminServer ? [closeHttp(this.adminServer)] : [])]);
    this.store.close();
  }

  private retentionTick(): void {
    const purged = this.runSafe('purge expired', () => this.store.purgeExpired(Date.now())) ?? 0;
    for (const [ip, a] of this.attempts) if (a.until <= Date.now()) this.attempts.delete(ip);
    this.runSafe('cleanup audit', () => this.store.cleanupAudit(this.management.policy.auditRetentionDays));
    const histRemoved = this.runSafe('cleanup history', () => this.store.cleanupHistory(this.cfg.historyRetentionDays)) ?? 0;
    const logRemoved = this.runSafe('cleanup logs', () => this.logger.cleanup(this.cfg.logRetentionDays)) ?? 0;
    const upgradesRemoved = this.runSafe('cleanup upgrade files', () =>
      this.upgradeStorage.cleanupUnreferenced(new Set(this.store.listUpgradePackages().map(p => p.sha256)))) ?? 0;
    if (purged || histRemoved || logRemoved || upgradesRemoved) {
      this.logger.info(`自动清理：过期队列 ${purged} 条，推送记录 ${histRemoved} 条，日志文件 ${logRemoved} 个，孤立升级文件 ${upgradesRemoved} 个`);
    }
  }

  private runSafe<T>(operation: string, fn: () => T): T | undefined {
    try { return fn(); } catch (err) {
      this.logger.error(`${operation} 失败：${(err as Error).message}`);
      return undefined;
    }
  }

  private audit(event: string, detail: string): void {
    this.runSafe('audit ' + event, () => this.store.audit(event, detail));
  }

  private httpError(res: http.ServerResponse, err: unknown): void {
    this.logger.error('HTTP 请求失败：' + (err as Error).message);
    if (res.destroyed || res.writableEnded) return;
    if (res.headersSent) res.destroy();
    else json(res, 503, { error: '网关暂时无法处理请求，请检查存储和网络后重试' });
  }

  private httpBoundary(req: http.IncomingMessage, res: http.ServerResponse, mode: 'api' | 'admin' | 'both'): void {
    try { this.handleHttp(req, res, mode); }
    catch (err) { this.httpError(res, err); }
  }

  private readBody(req: http.IncomingMessage, res: http.ServerResponse,
      callback: (err: Error | null, body: string) => unknown): void {
    readBody(req, (err, body) => {
      if (res.destroyed || res.writableEnded || this.stopping) return;
      try { void Promise.resolve(callback(err, body)).catch(e => this.httpError(res, e)); }
      catch (e) { this.httpError(res, e); }
    });
  }

  onlineCount(): number {
    let n = 0;
    for (const set of this.agents.values()) n += set.size;
    return n;
  }

  private async configureDiscovery(req: http.IncomingMessage, res: http.ServerResponse, body: string): Promise<void> {
    const routing = this.cfg.routing;
    if (!this.routing || !routing) return json(res, 409, { error:'仅本机监听时无法开启局域网发现' });
    if (this.changingDiscovery || this.routingPending || this.stopping)
      return json(res, 409, { error:'正在更新路由，请稍后重试' });
    let input: unknown;
    try { input = JSON.parse(body); } catch { return json(res, 400, { error:'配置格式错误' }); }
    if (!isRecord(input) || typeof input.enabled !== 'boolean' || !isRoutingPort(input.port) ||
        (input.host !== null && !isRoutingIPv4(input.host)) ||
        Object.keys(input).some(k => !['enabled','port','host'].includes(k)))
      return json(res, 400, { error:'请检查开关、UDP 端口和网卡地址' });
    const {enabled, port, host} = input;
    const next = { discoveryPort: enabled ? port : 0, advertiseHost: host ?? undefined };
    try { validateRoutingBinding({ ...this.cfg, routing: next }); }
    catch (err) { return json(res, 400, { error: (err as Error).message }); }
    this.changingDiscovery = true;
    const reuse = enabled && this.stopDiscovery && port === routing.discoveryPort;
    let candidate: (() => void) | undefined;
    try {
      if (enabled && !reuse) {
        candidate = await startRoutingDiscovery({ ...this.cfg, routing: next }, this.routingPort,
          this.routing, msg => this.logger.warn(msg));
      }
      if (this.stopping || !this.checkAdmin(req, res)) return;
      this.store.setSetting('discovery.v1', JSON.stringify({enabled, port, host}));
      if (!reuse) {
        this.stopDiscovery?.();
        this.stopDiscovery = candidate;
        candidate = undefined;
        this.cfg.routing = next;
      } else Object.assign(routing, next);
      this.preferredPort = port;
      this.discoveryError = '';
      this.logger.info('自动发现已更新，UDP ' + next.discoveryPort + '，网卡 ' + (host ?? '自动'));
      console.info('签名路由公开信任码（请通过可信渠道核对）: ' + this.routingTrustCode);
      json(res, 200, this.routingStatus());
    } catch {
      json(res, 409, { error:'无法应用设置，请检查端口占用和存储权限。原配置保留。' });
    } finally {
      candidate?.();
      this.changingDiscovery = false;
    }
  }

  private routingStatus(): unknown {
    const plans = this.routing ? this.store.activeRoutingPlans().map(publicRoutingPlan) : [];
    return {
      discoveryEnabled: !!this.cfg.routing?.discoveryPort, listening: !!this.stopDiscovery,
      configuredPort: this.preferredPort, discoveryError: this.discoveryError,
      interfaces: routingInterfaces({ ...this.cfg, routing: { discoveryPort: 0 } }).map(n => n.address),
      enabled: this.routing !== null, trustCode: this.routingTrustCode,
      advertiseHost: this.cfg.routing?.advertiseHost ?? null,
      addresses: [...new Set(routingInterfaces(this.cfg).map(nic => nic.address))],
      port: this.routingPort, discoveryPort: this.cfg.routing?.discoveryPort ?? 0,
      eligible: this.routing ? [...this.agents.values()].flatMap(set => [...set])
        .filter(agent => agent.routingSent && normalizeRoutingLabel(agent.username) && normalizeRoutingLabel(agent.machine) !== null).length : 0,
      latest: plans[0] ?? null, plans, reports: this.routing ? this.store.recentRoutingReports() : [],
    };
  }

  private handleRoutingAdmin(req: http.IncomingMessage, res: http.ServerResponse, publish: boolean): void {
    const identity = this.routing;
    const routing = this.cfg.routing;
    if (!identity || !routing) return json(res, 403, {
      error: '仅本机监听时不支持签名路由。',
    });
    res.setHeader('cache-control', 'no-store');
    this.readBody(req, res, (err, body) => {
      if (err || body.length > 1024) return json(res, 400, { error: '请求过大或无效' });
      if (!this.checkAdmin(req, res)) return;
      let input: unknown;
      try { input = JSON.parse(body); } catch { return json(res, 400, { error: '请求不是有效的 JSON' }); }
      if (!isRecord(input) || !isRoutingIPv4(input.host) || !isRoutingPort(input.port) ||
          Object.keys(input).some(k => !(publish
            ? ['host', 'port', 'targetUid', 'targetMachine', 'confirmAll']
            : ['host', 'port']).includes(k))) {
        return json(res, 400, { error: '目标必须是一个私网 IPv4 地址和有效端口' });
      }
      const { host, port } = input;
      if (port === this.routingPort && routingInterfaces(this.cfg).some(nic => nic.address === host))
        return json(res, 400, { error: '目标已经是当前网关地址，无需迁移' });
      const targetUid = normalizeRoutingLabel(input.targetUid === undefined ? '' : input.targetUid);
      const targetMachine = normalizeRoutingLabel(input.targetMachine === undefined ? '' : input.targetMachine);
      if (publish && (targetUid === null || targetMachine === null ||
          (input.confirmAll !== undefined && typeof input.confirmAll !== 'boolean') ||
          (!targetUid && !targetMachine && input.confirmAll !== true) ||
          ((targetUid || targetMachine) && input.confirmAll === true))) {
        return json(res, 400, { error: '填写要灰度的用户名或机器名，或显式确认全量；请勿同时使用两种范围' });
      }
      if (this.routingPending || this.changingDiscovery) return json(res, 409, { error: '正在验证另一个目标，请稍后重试' });
      this.routingPending = true;
      void (async () => {
        const verified = await preflightRouting(identity, host, port, this.routingAbort.signal);
        if (this.stopping || res.destroyed) return;
        if (!this.checkAdmin(req, res)) return;
        if (!verified) {
          this.audit('routing_preflight_failed', host + ':' + port);
          return json(res, 409, { error: '目标无法连接、未启用签名路由，或签名身份不同' });
        }
        if (!publish) return json(res, 200, { ok: true, host, port });
        const now = Date.now();
        const plan = this.store.publishRoutingPlan(
          sequence => identity.migration(host, port, sequence, targetUid!, targetMachine!, now), now);
        if (!plan) return json(res, 409, { error: '在途灰度范围过多；请等待旧计划过期或更新同一范围' });
        let eligible = 0;
        for (const set of this.agents.values()) {
          for (const agent of set) if (this.sendRoutingPlan(agent, plan)) eligible++;
        }
        const audience = targetUid || targetMachine ? JSON.stringify({ targetUid, targetMachine }) : 'all';
        this.audit('routing_migration', '#' + plan.sequence + ' ' + host + ':' + port + ' target=' + audience + ' eligible=' + eligible);
        json(res, 200, { sequence: plan.sequence, eligible, latest: publicRoutingPlan(plan) });
      })().catch(() => {
        if (!this.stopping && !res.destroyed && !res.headersSent) json(res, 500, { error: '签名迁移暂无法保存或验证' });
        if (!this.stopping) this.logger.error('签名迁移无法保存或验证；请检查网关数据目录');
      }).finally(() => { this.routingPending = false; });
    });
  }

  private sendRoutingPlan(agent: AgentConn, plan: RoutingMigration): boolean {
    const sent = agent.routingSent;
    if (!sent || agent.ws.readyState !== WebSocket.OPEN || !matchesRoutingPlan(plan, agent.username, agent.machine)) return false;
    if (!send(agent.ws, plan)) return false;
    sent.add(plan.sequence);
    if (sent.size > 32) sent.delete(sent.values().next().value!);
    return true;
  }

  private sendUpgradePlan(agent: AgentConn, plan: ClientUpgrade): boolean {
    const sent = agent.upgradeSent;
    if (!sent || agent.ws.readyState !== WebSocket.OPEN || !matchesUpgradePlan(plan, agent.username, agent.machine, agent.arch)) {
      return false;
    }
    if (!send(agent.ws, plan)) return false;
    sent.set(plan.sequence, { version: plan.version, arch: plan.arch, sha256: plan.sha256 });
    if (sent.size > 32) sent.delete(sent.keys().next().value!);
    return true;
  }

  private upgradeStatus(): unknown {
    let total = 0;
    let amd64 = 0;
    let x86 = 0;
    for (const set of this.agents.values()) {
      for (const a of set) {
        if (!a.upgradeSent) continue;
        total++;
        if (a.arch === 'amd64') amd64++;
        else if (a.arch === '386') x86++;
      }
    }
    return {
      enabled: this.routing !== null,
      packages: this.store.listUpgradePackages(),
      plans: this.routing ? this.store.activeUpgradePlans().map(publicUpgradePlan) : [],
      reports: this.store.recentUpgradeReports(),
      eligible: { total, amd64, '386': x86 },
    };
  }

  private handleUpgradeDownload(res: http.ServerResponse, url: URL): void {
    res.setHeader('cache-control', 'no-store');
    res.setHeader('x-content-type-options', 'nosniff');
    const sha256 = (url.searchParams.get('sha256') ?? '').trim().toLowerCase();
    if (!isSha256Hex(sha256)) return json(res, 400, { error: 'invalid sha256' });
    const pkg = this.store.findUpgradePackageBySha256(sha256);
    const filePath = pkg ? this.upgradeStorage.filePath(sha256) : null;
    if (!pkg || !filePath) return json(res, 404, { error: 'upgrade package not found' });
    let stat: fs.Stats;
    try {
      stat = fs.statSync(filePath);
    } catch {
      return json(res, 404, { error: 'upgrade package missing' });
    }
    if (stat.size !== pkg.size) {
      return json(res, 409, { error: 'upgrade package corrupted on disk' });
    }
    if (this.downloads.size >= MAX_UPGRADE_DOWNLOADS) {
      res.setHeader('retry-after', '5');
      return json(res, 429, { error: 'upgrade downloads busy; retry later' });
    }
    this.downloads.add(res);
    res.writeHead(200, {
      'content-type': 'application/octet-stream',
      'content-length': String(stat.size),
      'content-disposition': 'attachment; filename="DeskPing.exe"',
      'cache-control': 'no-store',
      'x-content-type-options': 'nosniff',
    });
    const stream = fs.createReadStream(filePath);
    const abort = () => { stream.destroy(); res.destroy(); };
    const deadline = setTimeout(abort, MAX_UPGRADE_DOWNLOAD_MS);
    res.setTimeout(UPGRADE_IDLE_TIMEOUT_MS, abort);
    res.once('close', () => { if (!res.writableFinished) stream.destroy(); });
    pipeline(stream, res, () => {
      clearTimeout(deadline);
      res.setTimeout(0);
      res.off('timeout', abort);
      this.downloads.delete(res);
    });
  }

  private handleUpgradeUpload(req: http.IncomingMessage, res: http.ServerResponse, url: URL): void {
    res.setHeader('cache-control', 'no-store');
    const rawVersion = url.searchParams.get('version') ?? req.headers['x-upgrade-version'];
    const version = normalizeUpgradeVersion(rawVersion);
    if (!version) {
      return json(res, 400, { error: '版本号格式无效，例如 0.1.0-preview.11' });
    }
    const contentLength = Number(req.headers['content-length']);
    if (Number.isFinite(contentLength) && contentLength > MAX_UPGRADE_BYTES) {
      res.setHeader('connection', 'close');
      return json(res, 413, { error: '客户端文件超过 32 MiB 上限' });
    }
    if (this.activeUpgradeUploads >= 2) {
      return json(res, 429, { error: '已有升级包正在上传，请稍后重试' });
    }
    const rawName = url.searchParams.get('filename') ?? req.headers['x-upgrade-filename'];
    const filename = typeof rawName === 'string' && rawName.trim()
      ? path.basename(rawName.trim()).slice(0, 120)
      : 'DeskPingNative.exe';
    this.activeUpgradeUploads++;
    readBinaryBody(req, MAX_UPGRADE_BYTES, (err, body, tooLarge) => {
      try {
        if (err) {
          if (tooLarge) {
            res.setHeader('connection', 'close');
            json(res, 413, { error: '客户端文件超过 32 MiB 上限' });
            return;
          }
          if (!res.destroyed && !res.headersSent) json(res, 400, { error: err.message });
          return;
        }
        if (this.stopping || res.destroyed || !this.checkAdmin(req, res)) return;
        const inspected = inspectUpgradeBinary(body);
        if (!inspected.ok) return json(res, 400, { error: inspected.error });
        const existed = this.upgradeStorage.filePath(inspected.sha256) !== null ||
          this.store.findUpgradePackageBySha256(inspected.sha256) !== null;
        let metadataCommitted = false;
        try {
          this.upgradeStorage.save(inspected.sha256, body);
          const pkg = {
            version,
            arch: inspected.arch,
            sha256: inspected.sha256,
            size: inspected.size,
            filename,
            uploadedAt: Date.now(),
          };
          const { previousSha256ToDelete } = this.store.upsertUpgradePackage(pkg);
          metadataCommitted = true;
          if (previousSha256ToDelete) {
            this.runSafe('remove old upgrade', () => this.upgradeStorage.remove(previousSha256ToDelete));
          }
          this.audit('upgrade_upload', `${pkg.version} ${pkg.arch} sha256=${pkg.sha256.slice(0, 12)} size=${pkg.size}`);
          this.logger.info(`已上传客户端升级包 version=${pkg.version} arch=${pkg.arch} size=${pkg.size}`);
          json(res, 200, { package: pkg });
        } catch {
          if (!metadataCommitted && !existed) {
            this.runSafe('remove uncommitted upgrade', () => this.upgradeStorage.remove(inspected.sha256));
          }
          this.logger.error('保存客户端升级包失败；请检查数据目录权限');
          json(res, 503, { error: '保存升级包失败，请检查网关数据目录权限' });
        }
      } catch (err) {
        this.httpError(res, err);
      } finally {
        this.activeUpgradeUploads--;
      }
    });
  }

  private handleUpgradeDelete(req: http.IncomingMessage, res: http.ServerResponse): void {
    res.setHeader('cache-control', 'no-store');
    this.readBody(req, res, (err, body) => {
      if (err || body.length > 1024) return json(res, 400, { error: '请求过大或无效' });
      if (!this.checkAdmin(req, res)) return;
      let input: unknown;
      try { input = JSON.parse(body); } catch { return json(res, 400, { error: '请求不是有效的 JSON' }); }
      if (!isRecord(input)) return json(res, 400, { error: '无效的删除请求' });
      const version = normalizeUpgradeVersion(input.version);
      if (!version || !isUpgradeArch(input.arch)) return json(res, 400, { error: '请提供有效的版本号和架构' });
      try {
        const result = this.store.deleteUpgradePackage(version, input.arch);
        if (!result.removed) return json(res, 404, { error: '未找到该升级包' });
        if (!result.stillReferencedSha256) this.runSafe('remove upgrade', () => this.upgradeStorage.remove(result.removed!.sha256));
        this.audit('upgrade_delete', `${version} ${input.arch}`);
        this.logger.info(`已删除客户端升级包 version=${version} arch=${input.arch}`);
        json(res, 200, { ok: true });
      } catch {
        json(res, 500, { error: '删除升级包失败' });
      }
    });
  }

  private handleUpgradePublish(req: http.IncomingMessage, res: http.ServerResponse): void {
    const identity = this.routing;
    if (!identity) {
      return json(res, 403, { error: '仅本机监听未启用签名身份时，不允许下发自动升级。' });
    }
    res.setHeader('cache-control', 'no-store');
    this.readBody(req, res, (err, body) => {
      if (err || body.length > 2048) return json(res, 400, { error: '请求过大或无效' });
      if (!this.checkAdmin(req, res)) return;
      let input: unknown;
      try { input = JSON.parse(body); } catch { return json(res, 400, { error: '请求不是有效的 JSON' }); }
      if (!isRecord(input) || Object.keys(input).some(k => !['version', 'arches', 'targetUid', 'targetMachine', 'confirmAll'].includes(k))) {
        return json(res, 400, { error: '请检查下发参数' });
      }
      const version = normalizeUpgradeVersion(input.version);
      if (!version) return json(res, 400, { error: '请选择有效的目标版本' });
      const targetUid = normalizeRoutingLabel(input.targetUid === undefined ? '' : input.targetUid);
      const targetMachine = normalizeRoutingLabel(input.targetMachine === undefined ? '' : input.targetMachine);
      if (targetUid === null || targetMachine === null ||
          (input.confirmAll !== undefined && typeof input.confirmAll !== 'boolean') ||
          (!targetUid && !targetMachine && input.confirmAll !== true) ||
          ((targetUid || targetMachine) && input.confirmAll === true)) {
        return json(res, 400, { error: '填写要灰度的用户名或机器名，或显式确认全量；请勿同时使用两种范围' });
      }
      let packages = this.store.listUpgradePackagesByVersion(version);
      if (input.arches !== undefined) {
        if (!Array.isArray(input.arches) || !input.arches.length || !input.arches.every(a => isUpgradeArch(a))) {
          return json(res, 400, { error: '架构筛选无效' });
        }
        const wanted = new Set(input.arches);
        packages = packages.filter(p => wanted.has(p.arch));
      }
      if (!packages.length) return json(res, 404, { error: `版本 ${version} 暂无已上传的通用版客户端安装包` });
      for (const pkg of packages) {
        if (!this.upgradeStorage.filePath(pkg.sha256)) {
          return json(res, 409, { error: `安装包 ${pkg.version} (${pkg.arch}) 磁盘文件缺失，请重新上传` });
        }
      }
      const now = Date.now();
      let plans: ClientUpgrade[];
      try {
        const created = this.store.publishUpgradePlans(
          packages.map(pkg => (sequence: number) => identity.upgrade({
            version: pkg.version,
            arch: pkg.arch,
            sha256: pkg.sha256,
            size: pkg.size,
            sequence,
            targetUid,
            targetMachine,
            now,
          })),
          now,
        );
        if (!created) return json(res, 409, { error: '在途升级计划过多；请先取消旧计划或清理过期项' });
        plans = created;
      } catch (err) {
        if ((err as Error).message === 'UPGRADE_PLANS_FULL') {
          return json(res, 409, { error: '在途升级计划过多；请先取消旧计划或清理过期项' });
        }
        return json(res, 500, { error: '签发升级计划失败，请检查数据目录' });
      }
      let eligible = 0;
      let alreadyCurrent = 0;
      let downgradeBlocked = 0;
      for (const set of this.agents.values()) {
        for (const agent of set) {
          for (const plan of plans) {
            if (!matchesUpgradePlan(plan, agent.username, agent.machine, agent.arch)) continue;
            const action = upgradeActionForAgent(plan, agent.agentVersion, agent.binarySha256);
            if (action === 'downgrade_blocked') {
              downgradeBlocked++;
              continue;
            }
            if (action === 'already_current') {
              alreadyCurrent++;
              continue;
            }
            if (this.sendUpgradePlan(agent, plan)) eligible++;
          }
        }
      }
      const audience = targetUid || targetMachine ? JSON.stringify({ targetUid, targetMachine }) : 'all';
      this.audit(
        'client_upgrade',
        `version=${version} arches=${packages.map(p => p.arch).join(',')} target=${audience} eligible=${eligible} downgradeBlocked=${downgradeBlocked}`,
      );
      this.logger.info(`已签发客户端静默升级 version=${version} target=${audience} eligible=${eligible} downgradeBlocked=${downgradeBlocked}`);
      json(res, 200, { plans: plans.map(publicUpgradePlan), eligible, alreadyCurrent, downgradeBlocked });
    });
  }

  // ---------- HTTP ----------
  private handleHttp(req: http.IncomingMessage, res: http.ServerResponse, mode: 'api' | 'admin' | 'both' = 'both'): void {
    if (this.stopping) return json(res, 503, { error: 'shutting down' });
    let url: URL;
    try {
      url = new URL(req.url ?? '/', 'http://localhost');
    } catch {
      return json(res, 400, { error: 'invalid URL' });
    }
    const allowedHttpSource = isDirectPrivateRequest(req) && sameHttpOrigin(req) &&
      (!isLoopback(req.socket.localAddress) || hasLoopbackHost(req));
    if (!allowedHttpSource) {
      if (mode !== 'api' && req.method === 'GET' && (url.pathname === '/' || url.pathname === '/admin')) {
        res.writeHead(403, { 'content-type': 'text/html; charset=utf-8', 'cache-control': 'no-store' });
        res.end('<!doctype html><html lang="zh-CN"><meta charset="utf-8"><title>DeskPing · HTTP 访问限制</title>' +
          '<main><h1>当前不允许这个来源访问 HTTP 管理</h1><p>在网关本机使用 http://127.0.0.1:&lt;端口&gt;/admin。' +
          '从另一台电脑使用时，请在可信局域网打开网关实际的私网 IPv4 和端口。</p></main></html>');
        return;
      }
      return json(res, 403, { error: '仅允许本机或私网 IPv4 直接访问；拒绝跨域和转发请求' });
    }
    if (req.method === 'GET' && url.pathname === '/healthz') {
      return json(res, 200, { ok: true, online: this.onlineCount(), role: mode });
    }
    if (mode !== 'admin' && req.method === 'POST' && url.pathname === '/api/v1/notify') {
      return this.handleNotify(req, res);
    }
    if (mode !== 'admin' && req.method === 'GET' && url.pathname === '/api/v1/upgrade/download') {
      return this.handleUpgradeDownload(res, url);
    }
    if (mode === 'api') {
      return json(res, 404, { error: 'not found' });
    }
    if (req.method === 'GET' && url.pathname === '/favicon.ico') {
      res.writeHead(200, {
        'content-type': 'image/x-icon', 'cache-control': 'public, max-age=86400',
        'x-content-type-options': 'nosniff',
      });
      res.end(DESKPING_ICO);
      return;
    }
    if (req.method === 'GET' && url.pathname === '/favicon.svg') {
      res.writeHead(200, {
        'content-type': 'image/svg+xml; charset=utf-8', 'cache-control': 'public, max-age=86400',
        'x-content-type-options': 'nosniff',
      });
      res.end(DESKPING_SVG);
      return;
    }
    if (req.method === 'POST' && url.pathname === '/api/v1/admin/discovery') {
      if (!this.checkAdmin(req, res)) return;
      res.setHeader('cache-control', 'no-store');
      return this.readBody(req, res, (err, body) => {
        if (err) return json(res, 400, {error: err.message});
        if (this.checkAdmin(req, res)) return this.configureDiscovery(req, res, body);
      });
    }
    if (req.method === 'GET' && url.pathname === '/api/v1/admin/routing') {
      if (!this.checkAdmin(req, res)) return;
      res.setHeader('cache-control', 'no-store');
      return json(res, 200, this.routingStatus());
    }
    if (req.method === 'POST' && (url.pathname === '/api/v1/admin/migrate' || url.pathname === '/api/v1/admin/routing/preflight')) {
      if (!this.checkAdmin(req, res)) return;
      return this.handleRoutingAdmin(req, res, url.pathname.endsWith('/migrate'));
    }
    if (req.method === 'GET' && url.pathname === '/api/v1/admin/upgrades') {
      if (!this.checkAdmin(req, res)) return;
      res.setHeader('cache-control', 'no-store');
      return json(res, 200, this.upgradeStatus());
    }
    if (req.method === 'POST' && url.pathname === '/api/v1/admin/upgrades/upload') {
      if (!this.checkAdmin(req, res)) return;
      return this.handleUpgradeUpload(req, res, url);
    }
    if (req.method === 'POST' && url.pathname === '/api/v1/admin/upgrades/delete') {
      if (!this.checkAdmin(req, res)) return;
      return this.handleUpgradeDelete(req, res);
    }
    if (req.method === 'POST' && url.pathname === '/api/v1/admin/upgrades/publish') {
      if (!this.checkAdmin(req, res)) return;
      return this.handleUpgradePublish(req, res);
    }
    if (req.method === 'POST' && url.pathname === '/api/v1/admin/upgrades/cancel') {
      if (!this.checkAdmin(req, res)) return;
      res.setHeader('cache-control', 'no-store');
      const cleared = this.store.cancelUpgradePlans();
      this.audit('upgrade_cancel', `cleared=${cleared}`);
      return json(res, 200, { cleared });
    }
    if (req.method === 'GET' && url.pathname === '/admin/app.js') {
      res.writeHead(200, {
        'content-type': 'text/javascript; charset=utf-8', 'cache-control': 'no-store',
        'x-content-type-options': 'nosniff',
      });
      res.end(ADMIN_JS);
      return;
    }
    if (req.method === 'GET' && (url.pathname === '/admin' || url.pathname === '/')) {
      res.writeHead(200, { 'content-type': 'text/html; charset=utf-8', 'cache-control': 'no-store' });
      res.end(ADMIN_HTML);
      return;
    }
    if (req.method === 'POST' && url.pathname === '/api/v1/admin/login') {
      return this.readBody(req, res, async (err, body) => {
        if (err) return json(res, 400, { error: err.message });
        let password = '';
        try {
          password = (JSON.parse(body) as { password?: string }).password ?? '';
        } catch {
          return json(res, 400, { error: 'bad json' });
        }
        if (typeof password !== 'string') return json(res, 400, { error: 'invalid password' });
        const ip = req.socket.remoteAddress ?? '';
        const now = Date.now();
        let bucket = this.attempts.get(ip);
        if (!bucket || bucket.until <= now) {
          bucket = { until: now + 60_000, count: 0 };
          this.attempts.set(ip, bucket);
        }
        if (bucket.count >= 10 || this.activeLogins >= 4)
          return json(res, 429, { error: '登录频繁，请稍后重试' });
        bucket.count++;
        this.activeLogins++;
        let result;
        try {
          result = await this.adminAuth.login(password);
          if (result) this.attempts.delete(ip);
        } catch {
          return json(res, 503, { error: '暂时无法验证密码' });
        } finally {
          this.activeLogins--;
        }
        if (this.stopping || res.destroyed) return;
        if (!result) {
          this.logger.warn(`管理员登录失败 ip=${req.socket.remoteAddress ?? ''}`);
          this.audit('admin_login_failed', req.socket.remoteAddress ?? '');
          return setTimeout(() => json(res, 401, { error: '密码不正确' }), 500);
        }
        this.logger.info('管理员登录成功');
        res.setHeader('cache-control', 'no-store');
        json(res, 200, result);
      });
    }
    if ((req.method === 'GET' && url.pathname === '/api/v1/admin/session') ||
        (req.method === 'POST' && url.pathname === '/api/v1/admin/logout')) {
      const auth = req.headers['authorization'];
      const token = typeof auth === 'string' && auth.startsWith('Bearer ') ? auth.slice(7) : '';
      res.setHeader('cache-control', 'no-store');
      if (!this.adminAuth.checkToken(token)) return json(res, 401, { error: '请重新登录' });
      if (req.method === 'POST') {
        this.adminAuth.logout(token);
        return json(res, 200, { ok: true });
      }
      return json(res, 200, { mustChange: this.adminAuth.mustChange });
    }
    if (req.method === 'POST' && url.pathname === '/api/v1/admin/change-password') {
      if (!this.checkAdmin(req, res, true)) return;
      return this.readBody(req, res, async (err, body) => {
        if (err) return json(res, 400, { error: err.message });
        let newPassword = '';
        try {
          newPassword = (JSON.parse(body) as { newPassword?: string }).newPassword ?? '';
        } catch {
          return json(res, 400, { error: 'bad json' });
        }
        if (!this.checkAdmin(req, res, true)) return;
        if (typeof newPassword !== 'string' || newPassword.length < 8) return json(res, 400, { error: '新密码至少 8 位' });
        try {
          const auth = req.headers.authorization;
          const token = auth?.startsWith('Bearer ') && this.adminAuth.checkToken(auth.slice(7)) ? auth.slice(7) : undefined;
          const result = await this.adminAuth.changePassword(newPassword, token);
          if (result === 'same') return json(res, 400, { error: '新密码须不同于原密码' });
          if (result === 'stale') return json(res, 401, { error: '请重新登录' });
        } catch {
          return json(res, 503, { error: '暂时无法修改密码' });
        }
        if (this.stopping || res.destroyed) return;
        for (const stream of this.streams) stream.end();
        this.logger.info('管理员密码已修改，初始密码文件已删除');
        this.audit('admin_password_changed', '');
        json(res, 200, { ok: true });
      });
    }
    if (req.method === 'GET' && url.pathname === '/api/v1/admin/logs/stream') {
      const token = url.searchParams.get('token') ?? '';
      if (this.adminAuth.mustChange || !this.adminAuth.checkToken(token)) return json(res, 401, { error: 'unauthorized' });
      if (this.streams.size >= MAX_SSE_STREAMS)
        return json(res, 429, { error: '实时日志连接过多，请稍后重试' });
      res.writeHead(200, {
        'content-type': 'text/event-stream',
        'cache-control': 'no-cache',
        connection: 'keep-alive',
      });
      this.streams.add(res);
      const write = (chunk: string): void => {
        if (res.writableEnded || res.destroyed) return;
        if (res.writableLength + Buffer.byteLength(chunk) > MAX_SSE_BUFFER_BYTES) {
          res.destroy();
          return;
        }
        res.write(chunk);
      };
      const sendEntry = (e: LogEntry): void => {
        if (res.writableEnded || res.destroyed) return;
        if (!this.adminAuth.checkToken(token)) { res.end(); return; }
        write(`data: ${JSON.stringify(e)}\n\n`);
      };
      const onEntry = (e: LogEntry): void => sendEntry(e);
      this.logger.on('entry', onEntry);
      const keepAlive = setInterval(() => {
        if (res.writableEnded || res.destroyed) return;
        if (this.adminAuth.checkToken(token)) write(': ping\n\n');
        else res.end();
      }, 25000);
      res.on('close', () => {
        this.streams.delete(res);
        this.logger.off('entry', onEntry);
        clearInterval(keepAlive);
      });
      for (const e of this.logger.recent(200)) sendEntry(e);
      return;
    }
    if (req.method === 'GET' && url.pathname === '/api/v1/admin/history') {
      if (!this.checkAdmin(req, res)) return;
      return json(res, 200, {
        history: this.store.listHistory({
          receiver: url.searchParams.get('receiver') ?? undefined,
          status: url.searchParams.get('status') ?? undefined,
          limit: Number(url.searchParams.get('limit') ?? 100),
        }),
      });
    }
    const apps = url.pathname === '/api/v1/admin/apps';
    if (apps || url.pathname === '/api/v1/admin/settings') {
      if (!this.checkAdmin(req, res)) return;
      res.setHeader('cache-control', 'no-store');
      const settings = () => ({ ...this.management.policy, activeHeartbeatSec: this.cfg.heartbeatSec,
        host: this.cfg.host, port: this.routingPort, apiPort: this.routingPort,
        adminHost: this.cfg.adminHost ?? this.cfg.host, adminPort: this.adminPort,
        separateAdminPort: this.adminServer !== null,
        discoveryPort: this.stopDiscovery ? this.preferredPort : 0,
        apps: this.management.list() });
      if (req.method === 'GET') return json(res, 200, apps ? { apps: this.management.list() } : settings());
      if (req.method !== 'POST') return json(res, 405, { error: 'method' });
      return this.readBody(req, res, (err, body) => {
        if (err) return json(res, 400, { error: err.message });
        if (!this.checkAdmin(req, res)) return;
        let data: unknown;
        try { data = JSON.parse(body); } catch { return json(res, 400, { error: 'bad json' }); }
        try {
          if (apps) {
            const result = this.management.change(data);
            if (!result) return json(res, 400, { error: '请检查应用标识是否重复、操作是否有效' });
            return json(res, 200, result);
          }
          const prevPolicyRev = this.management.policy.clientPolicyRev;
          if (!this.management.update(data, this.cfg)) return json(res, 400, { error: 'invalid settings' });
          this.retentionTick();
          if (this.management.policy.clientPolicyRev !== prevPolicyRev) {
            this.broadcastClientPolicy();
          }
          this.logger.info('管理后台已更新通知与清理策略');
          json(res, 200, settings());
        } catch { json(res, 503, { error: '请检查存储并重新载入设置' }); }
      });
    }
    if (req.method === 'GET' && url.pathname === '/api/v1/admin/overview') {
      if (!this.checkAdmin(req, res)) return;
      const agents = [...this.agents.values()].flatMap((set) =>
        [...set].map((a) => ({
          username: a.username,
          machine: a.machine,
          platform: a.platform,
          arch: a.arch,
          agentVersion: a.agentVersion,
          enrolled: a.routingSent !== null,
          ip: a.ip,
          connectedAt: a.connectedAt,
        })),
      );
      return json(res, 200, {
        agents,
        queue: this.store.queueStats(),
        audit: this.store.recentAudit(50),
      });
    }
    if (req.method === 'GET' && url.pathname === '/api/v1/admin/test-inbox') {
      if (!this.checkAdmin(req, res)) return;
      res.setHeader('cache-control', 'no-store');
      return json(res, 200, { testUser: this.management.policy.testUser, items: this.virtualInbox });
    }
    if (req.method === 'POST' && url.pathname === '/api/v1/admin/test-inbox/clear') {
      if (!this.checkAdmin(req, res)) return;
      res.setHeader('cache-control', 'no-store');
      this.virtualInbox = [];
      return json(res, 200, { ok: true, items: [] });
    }
    if (req.method === 'POST' && url.pathname === '/api/v1/admin/api-test') {
      if (!this.checkAdmin(req, res)) return;
      res.setHeader('cache-control', 'no-store');
      return this.readBody(req, res, (err, body) => {
        if (err) return json(res, 400, { error: err.message });
        let payload: unknown;
        try {
          payload = body.trim() ? JSON.parse(body) : {};
        } catch {
          return json(res, 400, { error: 'bad json' });
        }
        if (!isRecord(payload)) return json(res, 400, { error: 'body must be a JSON object' });
        const receiverUid = (typeof payload.receiverUid === 'string' && payload.receiverUid.trim())
          ? payload.receiverUid.trim()
          : this.management.policy.testUser;
        const apiKey = typeof payload.apiKey === 'string' ? payload.apiKey.trim() : '';
        const title = (typeof payload.title === 'string' && payload.title.trim())
          ? payload.title.trim()
          : 'DeskPing API 可达性测试';
        const msgBody = typeof payload.body === 'string' ? payload.body : '此消息由管理后台 API 可达性测试发出';
        const level: Level = typeof payload.level === 'string' && LEVELS.includes(payload.level as Level) ? payload.level as Level : 'info';
        const probeHost = this.cfg.host === '0.0.0.0' ? '127.0.0.1' : this.cfg.host;
        const apiBase = `http://${probeHost}:${this.routingPort}`;
        void (async () => {
          const healthStart = Date.now();
          let health: { ok: boolean; status: number; latencyMs: number; body: unknown; error?: string };
          try {
            const r = await fetch(`${apiBase}/healthz`, { signal: AbortSignal.timeout(5000) });
            const parsed = await r.json().catch(() => null);
            health = { ok: r.ok, status: r.status, latencyMs: Date.now() - healthStart, body: parsed };
          } catch (e) {
            health = { ok: false, status: 0, latencyMs: Date.now() - healthStart, body: null, error: (e as Error).message };
          }
          let notify: { ok: boolean; status: number; latencyMs: number; body: unknown; error?: string } | null = null;
          if (apiKey) {
            const notifyStart = Date.now();
            try {
              const r = await fetch(`${apiBase}/api/v1/notify`, {
                method: 'POST',
                headers: { 'content-type': 'application/json', 'x-api-key': apiKey },
                body: JSON.stringify({ items: [{ receiverUid, title, body: msgBody, level }] }),
                signal: AbortSignal.timeout(5000),
              });
              const parsed = await r.json().catch(() => null);
              notify = { ok: r.ok, status: r.status, latencyMs: Date.now() - notifyStart, body: parsed };
            } catch (e) {
              notify = { ok: false, status: 0, latencyMs: Date.now() - notifyStart, body: null, error: (e as Error).message };
            }
          }
          if (!res.destroyed && !res.headersSent) {
            json(res, 200, { apiBase, apiPort: this.routingPort, receiverUid, health, notify });
          }
        })().catch(err => this.httpError(res, err));
      });
    }
    if (req.method === 'POST' && url.pathname === '/api/v1/admin/test-notify') {
      if (!this.checkAdmin(req, res)) return;
      return this.readBody(req, res, (err, body) => {
        if (err) return json(res, 400, { error: err.message });
        let item: NotifyItem;
        try {
          item = JSON.parse(body) as NotifyItem;
        } catch {
          return json(res, 400, { error: 'bad json' });
        }
        const reason = validateItem(item);
        if (reason) return json(res, 400, { error: reason });
        const receiver = item.receiverUid.trim().toLowerCase();
        const now = Date.now();
        const msg: StoredMessage = {
          id: crypto.randomUUID(),
          app: 'admin',
          receiver,
          title: item.title,
          body: item.body ?? '',
          url: item.url || null,
          level: item.level ?? levelFromStatus(item.status) ?? 'info',
          priority: item.priority ?? 'normal',
          createdAt: now,
          expiresAt: now + this.cfg.queueTtlDays * 86400_000,
        };
        if (frameTooLarge(msg)) return json(res, 400, { error: 'notification exceeds 64 KiB' });
        if (!this.store.accept(msg, this.cfg.maxQueuePerUser, false))
          return json(res, 409, { error: 'queue full for receiver' });
        this.deliver(msg);
        const virtualHit = this.receiveVirtualTest(msg);
        this.audit('test_notify', `${receiver}: ${item.title}`);
        this.logger.info(`管理界面测试通知 receiver=${receiver} title=${item.title}`);
        json(res, 200, { online: virtualHit || (this.agents.get(receiver)?.size ?? 0) > 0, virtual: virtualHit });
      });
    }
    json(res, 404, { error: 'not found' });
  }

  private appForKey(req: http.IncomingMessage): string | null {
    const key = req.headers['x-api-key'];
    if (typeof key !== 'string' || !key.trim() || key === 'change-me' || key === '请改成随机长密钥') return null;
    return this.management.identify(key);
  }

  private handleNotify(req: http.IncomingMessage, res: http.ServerResponse): void {
    const app = this.appForKey(req);
    if (!app) {
      this.audit('notify_auth_failed', req.socket.remoteAddress ?? '');
      return json(res, 401, { error: 'invalid api key' });
    }
    this.readBody(req, res, (err, body) => {
      if (err) return json(res, 400, { error: err.message });
      let items: NotifyItem[];
      try {
        const parsed: unknown = JSON.parse(body);
        if (!isRecord(parsed) || !Array.isArray(parsed.items)) throw new Error('items must be an array');
        items = parsed.items;
      } catch (e) {
        return json(res, 400, { error: `bad request: ${(e as Error).message}` });
      }
      const rejected: { index: number; reason: string }[] = [];
      let storageFailures = 0;
      let accepted = 0;
      const now = Date.now();
      items.forEach((item, index) => {
        const reason = validateItem(item);
        if (reason) {
          rejected.push({ index, reason });
          return;
        }
        const receiver = item.receiverUid.trim().toLowerCase();
        const msg: StoredMessage = {
          id: crypto.randomUUID(),
          app,
          receiver,
          title: item.title,
          body: item.body ?? '',
          url: item.url || null,
          level: item.level ?? levelFromStatus(item.status) ?? 'info',
          priority: item.priority ?? 'normal',
          createdAt: now,
          expiresAt: now + this.cfg.queueTtlDays * 86400_000,
        };
        if (frameTooLarge(msg)) {
          rejected.push({ index, reason: 'notification exceeds 64 KiB' });
          return;
        }
        const isVirtual = this.isTestUser(receiver);
        const suppress = !isVirtual && this.cfg.suppressSuccess && msg.level === 'success' && msg.priority === 'normal';
        try {
          if (!this.store.accept(msg, this.cfg.maxQueuePerUser, suppress)) {
            rejected.push({ index, reason: 'queue full for receiver' });
            return;
          }
          accepted++;
        } catch (err) {
          this.logger.error('notification storage unavailable: ' + (err as Error).message);
          storageFailures++;
          rejected.push({ index, reason: 'storage unavailable; retry this item' });
          return;
        }
        if (suppress) {
          this.logger.info(`成功通知已抑制 app=${app} receiver=${receiver} title=${item.title}`);
          return;
        }
        if (isVirtual) {
          this.deliver(msg);
          this.receiveVirtualTest(msg);
          this.logger.info(`虚拟测试用户已接收推送 app=${app} receiver=${receiver} title=${item.title}`);
          return;
        }
        this.deliver(msg);
        this.logger.info(`推送入队 app=${app} receiver=${receiver} title=${item.title}`);
      });
      // Hub v0.2.8 读取 message；保留 reason 兼容已有调用方。
      json(res, storageFailures > 0 && accepted === 0 ? 503 : 200,
        { rejected: rejected.map((entry) => ({ ...entry, message: entry.reason })) });
    });
  }

  private checkAdmin(req: http.IncomingMessage, res: http.ServerResponse, changingPassword = false): boolean {
    const auth = req.headers['authorization'];
    if (typeof auth === 'string' && auth.startsWith('Bearer ') && this.adminAuth.checkToken(auth.slice(7))) {
      if (this.adminAuth.mustChange && !changingPassword) {
        json(res, 403, { error: '请先修改初始密码' });
        return false;
      }
      return true;
    }
    // 兼容脚本调用：config.json 中显式配置的 adminKey（非默认值时有效）
    const key = req.headers['x-admin-key'];
    if (
      typeof key === 'string' &&
      this.cfg.adminKey &&
      this.cfg.adminKey !== 'change-me-admin' && this.cfg.adminKey !== '请改成另一个随机长密钥' &&
      timingSafeEqual(this.cfg.adminKey, key)
    ) {
      return true;
    }
    json(res, 401, { error: 'unauthorized' });
    return false;
  }

  // ---------- WebSocket ----------
  private handleConnection(ws: WebSocket, req: http.IncomingMessage): void {
    let conn: AgentConn | null = null;
    let routingVerified = false;
    const registerTimeout = setTimeout(() => {
      if (!conn) ws.close(4001, 'register timeout');
    }, 10_000);

    ws.on('error', () => ws.terminate());
    ws.on('ping', data => {
      // ws automatic protocol PONG would bypass the application-frame buffer cap.
      writeBounded(ws, data.length, callback => ws.pong(data, false, callback));
    });
    ws.on('message', (data, isBinary) => {
      try {
        if (isBinary) return;
        let msg: AgentMessage;
        try {
          msg = JSON.parse(data.toString()) as AgentMessage;
        } catch {
          return;
        }
        if (!msg || typeof msg !== 'object' || msg.v !== PROTOCOL_VERSION || typeof msg.type !== 'string') {
          ws.close(4002, 'invalid protocol message');
          return;
        }
        if (!conn) {
          if ((msg as {type:string}).type === 'probe') {
            sendFrame(ws, JSON.stringify({ type: 'deskping_ready', v: PROTOCOL_VERSION }));
            return;
          }
          if (msg.type === 'routing_verify') {
            const host = routingSocketIPv4(req.socket.localAddress);
            if (!this.routing || !routingAddressAllowed(this.cfg, host) || routingVerified ||
                !isRoutingNonce(msg.nonce)) {
              ws.close(4002, 'routing verification not available');
              return;
            }
            if (msg.migration !== undefined) {
              if (!this.routing.verifyMigration(msg.migration, host, this.routingPort)) {
                ws.close(4002, 'invalid routing migration history');
                return;
              }
              try {
                this.store.raiseRoutingFloor(msg.migration.sequence);
              } catch {
                this.logger.error('无法保存签名迁移序号；请检查网关数据目录');
                ws.close(1011, 'routing storage unavailable');
                return;
              }
            }
            routingVerified = send(ws, this.routing.proof('identity', msg.nonce, host, this.routingPort));
            return;
          }
          if (msg.type !== 'register' || typeof msg.username !== 'string' || !msg.username.trim() ||
              [msg.machine, msg.platform, msg.agentVersion, msg.arch, msg.binarySha256].some((v) => v !== undefined && typeof v !== 'string')) {
            ws.close(4002, 'first message must be register');
            return;
          }
          clearTimeout(registerTimeout);
          const username = msg.username.trim().toLowerCase();
          const arch = isUpgradeArch(msg.arch) ? msg.arch : '';
          const rawSha = typeof msg.binarySha256 === 'string' ? msg.binarySha256.trim().toLowerCase() : '';
          const binarySha256 = isSha256Hex(rawSha) ? rawSha : '';
          conn = {
            ws,
            username,
            machine: msg.machine ?? '',
            platform: msg.platform ?? '',
            arch,
            agentVersion: msg.agentVersion ?? '',
            binarySha256,
            ip: req.socket.remoteAddress ?? '',
            connectedAt: Date.now(),
            lastSeen: Date.now(),
            retry: new Map(),
            acknowledgedInitials: 0,
            routingSent: routingVerified ? new Set<number>() : null,
            upgradeSent: routingVerified ? new Map() : null,
          };
          if (!this.agents.has(username)) this.agents.set(username, new Set());
          this.agents.get(username)!.add(conn);
          if (routingVerified && isUpgradeArch(conn.arch)) {
            const uid = normalizeRoutingLabel(username);
            const machine = normalizeRoutingLabel(conn.machine);
            const version = normalizeUpgradeVersion(conn.agentVersion);
            if (uid && machine !== null && version)
              this.store.confirmUpgradeRegistration(uid, machine, conn.arch, version, conn.binarySha256);
          }
          this.logger.info(`agent 注册 ${username}@${conn.machine} ip=${conn.ip}`);
          this.audit(
            'register',
            `${username}@${conn.machine} platform=${msg.platform ?? ''}${arch ? '/' + arch : ''} agent=${msg.agentVersion ?? ''} ip=${req.socket.remoteAddress ?? ''}`,
          );
          if (!send(ws, {
            type: 'registered',
            v: PROTOCOL_VERSION,
            serverTime: Date.now(),
            heartbeatSec: this.cfg.heartbeatSec,
            clientPolicy: this.currentClientPolicy(),
          })) return;
          if (routingVerified) {
            const uid = normalizeRoutingLabel(username);
            const machine = normalizeRoutingLabel(conn.machine);
            let sentMigration = false;
            if (uid && machine !== null) {
              const plan = this.store.nextRoutingPlan(uid, machine);
              if (plan) sentMigration = this.sendRoutingPlan(conn, plan);
              if (!sentMigration && isUpgradeArch(conn.arch)) {
                const upgradePlan = this.store.nextUpgradePlan(uid, machine, conn.arch);
                if (upgradePlan && upgradeActionForAgent(upgradePlan, conn.agentVersion, conn.binarySha256) === 'upgrade') {
                  this.sendUpgradePlan(conn, upgradePlan);
                }
              }
            }
          }
          // offline flush, in order
          for (const m of this.store.listForUser(username)) {
            this.sendNotice(conn, m);
          }
          return;
        }
        conn.lastSeen = Date.now();
        if (msg.type === 'ack' && typeof msg.id === 'string' && msg.id) {
          this.acknowledge(conn.username, msg.id, conn);
        }
        if (msg.type === 'routing_result' && conn.routingSent?.has(msg.sequence) && ROUTING_STATUSES.includes(msg.status)) {
          const uid = normalizeRoutingLabel(conn.username);
          const machine = normalizeRoutingLabel(conn.machine);
          if (uid && machine !== null) {
            this.store.recordRoutingReport(msg.sequence, uid, machine, msg.status);
            conn.routingSent.delete(msg.sequence);
          }
        }
        if (msg.type === 'upgrade_result' && conn.upgradeSent?.has(msg.sequence) && UPGRADE_STATUSES.includes(msg.status)) {
          const uid = normalizeRoutingLabel(conn.username);
          const machine = normalizeRoutingLabel(conn.machine);
          const meta = conn.upgradeSent.get(msg.sequence);
          if (uid && machine !== null && meta) {
            // A report from an old process is only a handoff, not proof the replacement ran.
            const sameBuild = compareUpgradeVersions(meta.version, conn.agentVersion) === 0 &&
              (!isSha256Hex(conn.binarySha256) || conn.binarySha256 === meta.sha256);
            const status = msg.status === 'applied' || (msg.status === 'already_current' && !sameBuild)
              ? 'staged'
              : msg.status;
            this.store.recordUpgradeReport(msg.sequence, uid, machine, meta.arch, meta.version, status, meta.sha256);
            conn.upgradeSent.delete(msg.sequence);
            this.logger.info(`客户端升级反馈 ${uid}@${machine} #${msg.sequence} v=${meta.version} (${meta.arch}) status=${status}`);
          }
        }
        // pong: lastSeen already updated
      } catch (err) {
        this.logger.error('WebSocket 消息处理失败：' + (err as Error).message);
        // The durable queue survives; reconnect replays uncommitted acknowledgements.
        ws.terminate();
      }
    });

    ws.on('close', () => {
      clearTimeout(registerTimeout);
      if (conn) {
        this.agents.get(conn.username)?.delete(conn);
        if (this.agents.get(conn.username)?.size === 0) this.agents.delete(conn.username);
      }
    });
  }

  private isTestUser(receiver: string): boolean {
    const target = (this.management.policy.testUser || '').trim().toLowerCase();
    return Boolean(target) && receiver.trim().toLowerCase() === target;
  }

  private receiveVirtualTest(msg: StoredMessage): boolean {
    if (!this.isTestUser(msg.receiver)) return false;
    this.virtualInbox.unshift({ ...msg, receivedAt: Date.now() });
    if (this.virtualInbox.length > 50) this.virtualInbox.length = 50;
    this.runSafe('virtual inbox acknowledgement', () => this.acknowledge(msg.receiver, msg.id));
    return true;
  }

  private acknowledge(uid: string, id: string, source?: AgentConn): void {
    if (!this.store.acknowledge(uid, id)) {
      if (source) this.dropRetry(source, id);
      return;
    }
    for (const peer of this.agents.get(uid) ?? []) {
      const pending = peer.retry.get(id);
      if (peer !== source && pending?.initial) {
        if (!pending.acknowledged) peer.acknowledgedInitials++;
        pending.acknowledged = true;
        pending.due = Date.now();
        if (peer.acknowledgedInitials > MAX_ACKED_INITIALS_PER_PEER) peer.ws.terminate();
      } else this.dropRetry(peer, id);
    }
  }

  private dropRetry(peer: AgentConn, id: string): void {
    if (peer.retry.get(id)?.acknowledged) peer.acknowledgedInitials--;
    peer.retry.delete(id);
  }

  private currentClientPolicy() {
    const p = this.management.policy;
    return {
      rev: p.clientPolicyRev,
      durationSec: p.clientDurationSec,
      sound: p.clientSound,
      systemNotify: p.clientSystemNotify,
      historyDays: p.clientHistoryDays,
      force: p.clientPolicyForce,
    };
  }

  private clientPolicyFrame(): GatewayMessage {
    return {
      type: 'client_policy',
      v: PROTOCOL_VERSION,
      ...this.currentClientPolicy(),
    };
  }

  private broadcastClientPolicy(): void {
    const frame = this.clientPolicyFrame();
    for (const set of this.agents.values()) {
      for (const agent of set) {
        send(agent.ws, frame);
      }
    }
  }

  private deliver(msg: StoredMessage): void {
    const set = this.agents.get(msg.receiver);
    if (!set) return;
    for (const a of set) this.sendNotice(a, msg);
  }

  private sendNotice(agent: AgentConn, m: StoredMessage, now = Date.now()): void {
    if (m.expiresAt <= now || agent.ws.readyState !== WebSocket.OPEN) return;
    const frame = JSON.stringify(toNotifyMessage(m));
    if (Buffer.byteLength(frame) > MAX_FRAME_BYTES) {
      this.store.rejectOversize(m.id);
      return;
    }
    const old = agent.retry.get(m.id);
    if (agent.ws.bufferedAmount + Buffer.byteLength(frame) + 10 > MAX_WS_BUFFER_BYTES) {
      agent.retry.set(m.id, { due: now + 5000, delay: old?.delay ?? 15_000,
        initial: !old || old.initial ? m : undefined, acknowledged: old?.acknowledged });
      return;
    }
    if (!sendFrame(agent.ws, frame)) return;
    if (old?.acknowledged) this.dropRetry(agent, m.id);
    else {
      const delay = Math.min(300_000, (old?.delay ?? 15_000) * 2);
      agent.retry.set(m.id, { due: now + delay, delay });
    }
  }

  private retryPending(now = Date.now()): void {
    for (const [uid, peers] of this.agents) {
      this.runSafe('retry pending', () => {
        let pending: Map<string, StoredMessage> | undefined;
        for (const peer of peers) {
          for (const [id, state] of peer.retry) {
            if (state.initial && state.initial.expiresAt <= now) { this.dropRetry(peer, id); continue; }
            if (state.due > now) continue;
            let m: StoredMessage | undefined;
            if (state.acknowledged) m = state.initial;
            else {
              pending ??= new Map(this.store.listForUser(uid).map(m => [m.id, m]));
              m = pending.get(id);
            }
            if (!m || m.expiresAt <= now) this.dropRetry(peer, id);
            else this.sendNotice(peer, m, now);
          }
        }
      });
    }
  }

  private heartbeatTick(): void {
    const now = Date.now();
    const timeoutMs = this.cfg.heartbeatSec * 2.5 * 1000;
    for (const set of this.agents.values()) {
      for (const a of [...set]) {
        if (now - a.lastSeen > timeoutMs) {
          a.ws.terminate();
        } else if (a.ws.bufferedAmount < MAX_WS_BUFFER_BYTES - 128) {
          send(a.ws, { type: 'ping', v: PROTOCOL_VERSION });
        }
      }
    }
  }

}

function frameTooLarge(m: StoredMessage): boolean {
  return Buffer.byteLength(JSON.stringify(toNotifyMessage(m))) > MAX_FRAME_BYTES;
}

function levelFromStatus(status: unknown): Level | undefined {
  const value = typeof status === 'string' ? status.trim().toLowerCase() : '';
  if (!value) return undefined;
  switch (value) {
    case 'error':
    case 'failed':
    case 'fail':
    case 'failure':
    case '失败':
    case '异常':
    case '阻塞':
      return 'error';
    case 'warning':
    case 'warn':
    case '警告':
    case '提醒':
      return 'warning';
    case 'success':
    case 'passed':
    case 'pass':
    case '通过':
      return 'success';
    default:
      // Deliberately keep '成功'/'succeeded' on 'info' so legacy Hub templates
      // carrying defects do not trigger suppressSuccess.
      return undefined;
  }
}

function validateItem(item: NotifyItem): string | null {
  if (!item || typeof item.receiverUid !== 'string' || !item.receiverUid.trim()) return 'receiverUid required';
  if (typeof item.title !== 'string' || !item.title.trim()) return 'title required';
  if (item.title.length > MAX_TITLE) return 'title too long';
  if (item.body !== undefined && (typeof item.body !== 'string' || item.body.length > MAX_BODY))
    return 'body too long';
  if (item.url !== undefined && item.url !== '') {
    if (typeof item.url === 'string' && Buffer.byteLength(item.url) > 4096) return 'url too long';
    const url = typeof item.url === 'string' && URL.parse(item.url);
    if (!url || !['http:', 'https:'].includes(url.protocol) || url.username || url.password)
      return 'url must be an HTTP(S) link';
  }
  if (item.level !== undefined && !LEVELS.includes(item.level)) return 'invalid level';
  if (item.status !== undefined && (typeof item.status !== 'string' || item.status.length > 64))
    return 'invalid status';
  if (item.priority !== undefined && !PRIORITIES.includes(item.priority)) return 'invalid priority';
  return null;
}

function send(ws: WebSocket, msg: GatewayMessage): boolean {
  return sendFrame(ws, JSON.stringify(msg));
}

function sendFrame(ws: WebSocket, frame: string): boolean {
  return writeBounded(ws, Buffer.byteLength(frame), callback => ws.send(frame, callback));
}

function writeBounded(ws: WebSocket, bytes: number, write: (callback: (err?: Error) => void) => void): boolean {
  if (ws.readyState !== WebSocket.OPEN) return false;
  // Control frames cannot be silently dropped; reconnect obtains authoritative state.
  if (ws.bufferedAmount + bytes + 10 > MAX_WS_BUFFER_BYTES) {
    ws.terminate();
    return false;
  }
  try {
    write(err => { if (err) ws.terminate(); });
    return true;
  } catch {
    ws.terminate();
    return false;
  }
}

function hasForwardingHeaders(req: http.IncomingMessage): boolean {
  return Object.keys(req.headers).some(name => name === 'forwarded' || name.startsWith('x-forwarded-'));
}

function isDirectPrivateRequest(req: http.IncomingMessage): boolean {
  return !hasForwardingHeaders(req) &&
    isPrivateLanAddress(req.socket.remoteAddress) && isPrivateLanAddress(req.socket.localAddress) &&
    (!isLoopback(req.socket.localAddress) || isLoopback(req.socket.remoteAddress));
}

function sameHttpOrigin(req: http.IncomingMessage): boolean {
  if (req.headers.origin === undefined) return true; // native clients and service processes
  try {
    return req.headers.origin === new URL('http://' + (req.headers.host ?? '')).origin;
  } catch {
    return false;
  }
}

function hasLoopbackHost(req: http.IncomingMessage): boolean {
  try {
    const hostname = new URL('http://' + (req.headers.host ?? '')).hostname;
    return hostname === 'localhost' || isLoopback(hostname);
  } catch {
    return false;
  }
}

function json(res: http.ServerResponse, status: number, body: unknown): void {
  if (res.destroyed || res.writableEnded) return;
  const data = JSON.stringify(body);
  res.writeHead(status, { 'content-type': 'application/json' });
  res.end(data);
}

function readBody(req: http.IncomingMessage, cb: (err: Error | null, body: string) => void): void {
  let finished = false;
  const finish = (err: Error | null, body = ''): void => {
    if (finished) return;
    finished = true;
    cb(err, body);
  };
  const chunks: Buffer[] = [];
  let size = 0;
  req.on('data', (c: Buffer) => {
    if (finished) return;
    size += c.length;
    if (size > 1_000_000) {
      chunks.length = 0;
      finish(new Error('body too large'));
      return;
    }
    chunks.push(c);
  });
  req.on('end', () => finish(null, Buffer.concat(chunks).toString('utf8')));
  req.on('error', (e) => finish(e));
}

function readBinaryBody(
  req: http.IncomingMessage,
  maxBytes: number,
  cb: (err: Error | null, body: Buffer, tooLarge: boolean) => void,
): void {
  let finished = false;
  const chunks: Buffer[] = [];
  let size = 0;
  const finish = (err: Error | null, body = Buffer.alloc(0), tooLarge = false): void => {
    if (finished) return;
    finished = true;
    chunks.length = 0;
    cb(err, body, tooLarge);
  };
  req.on('data', (c: Buffer) => {
    if (finished) return;
    size += c.length;
    if (size > maxBytes) {
      req.pause();
      finish(new Error('body too large'), Buffer.alloc(0), true);
      return;
    }
    chunks.push(c);
  });
  req.on('end', () => finish(null, Buffer.concat(chunks), false));
  req.on('error', (e) => finish(e, Buffer.alloc(0), false));
  req.on('close', () => {
    if (!req.complete) finish(new Error('upload aborted'), Buffer.alloc(0), false);
  });
}

function timingSafeEqual(a: string, b: string): boolean {
  const ba = Buffer.from(a);
  const bb = Buffer.from(b);
  return ba.length === bb.length && crypto.timingSafeEqual(ba, bb);
}
