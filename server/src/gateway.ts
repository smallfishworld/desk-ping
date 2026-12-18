import * as crypto from 'node:crypto';
import * as dgram from 'node:dgram';
import * as fs from 'node:fs';
import * as http from 'node:http';
import * as https from 'node:https';
import { WebSocket, WebSocketServer } from 'ws';
import { isLoopback, isPrivateLanAddress, validateTransport, type GatewayConfig } from './config';
import {
  PROTOCOL_VERSION,
  toNotifyMessage,
  type AgentMessage,
  type GatewayMessage,
  type Level,
  type NotifyItem,
  type Priority,
  type StoredMessage,
} from './protocol';
import { Store } from './store';
import { MAX_POLICY_REVISION, parsePreferences, readNotificationPolicy, type NotificationPolicy } from './notification-policy';
import { ADMIN_HTML } from './admin';
import { ADMIN_JS } from './admin-script';
import { AdminAuth } from './admin-auth';
import { Logger, type LogEntry } from './logger';

const LEVELS: Level[] = ['info', 'success', 'warning', 'error'];
const PRIORITIES: Priority[] = ['normal', 'high', 'critical'];
const MAX_TITLE = 200;
const MAX_BODY = 2000;

interface AgentConn {
  ws: WebSocket;
  username: string;
  machine: string;
  platform: string;
  agentVersion: string;
  ip: string;
  connectedAt: number;
  lastSeen: number;
  supportsPolicy: boolean;
  policyAckRevision: number | null;
}

export class Gateway {
  private cfg: GatewayConfig;
  private store: Store;
  private policy: NotificationPolicy;
  readonly logger: Logger;
  readonly adminAuth: AdminAuth;
  private server: http.Server | https.Server;
  private wss: WebSocketServer;
  private agents = new Map<string, Set<AgentConn>>();
  private heartbeatTimer: NodeJS.Timeout | null = null;
  private purgeTimer: NodeJS.Timeout | null = null;
  private udp: dgram.Socket | null = null;
  private readonly streams = new Set<http.ServerResponse>();
  private stopping = false;
  readonly tlsEnabled: boolean;
  readonly certFingerprint: string | null;

  constructor(cfg: GatewayConfig) {
    this.tlsEnabled = validateTransport(cfg);
    this.cfg = cfg;
    this.store = new Store(cfg.dataDir);
    this.policy = readNotificationPolicy(this.store.getSetting("notificationPolicy"));
    this.logger = new Logger(cfg.dataDir);
    this.adminAuth = new AdminAuth(cfg.dataDir);
    // 管理界面保存的保留天数覆盖配置文件默认值
    const logDays = this.store.getSetting('logRetentionDays');
    if (logDays) cfg.logRetentionDays = Number(logDays);
    const histDays = this.store.getSetting('historyRetentionDays');
    if (histDays) cfg.historyRetentionDays = Number(histDays);
    const suppress = this.store.getSetting('suppressSuccess');
    if (suppress !== null) cfg.suppressSuccess = suppress === '1';
    if (this.tlsEnabled) {
      const certPem = fs.readFileSync(cfg.tls!.cert, 'utf8');
      const keyPem = fs.readFileSync(cfg.tls!.key, 'utf8');
      this.certFingerprint = fingerprintOfPem(certPem);
      this.server = https.createServer({ cert: certPem, key: keyPem }, (req, res) => this.handleHttp(req, res));
    } else {
      this.certFingerprint = null;
      this.server = http.createServer((req, res) => this.handleHttp(req, res));
    }
    this.wss = new WebSocketServer({ server: this.server, path: '/ws', maxPayload: 64 * 1024 });
    this.wss.on('connection', (ws, req) => this.handleConnection(ws, req));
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
    this.heartbeatTimer = setInterval(() => this.heartbeatTick(), this.cfg.heartbeatSec * 1000);
    this.purgeTimer = setInterval(() => this.retentionTick(), 3600_000);
    this.retentionTick();
    if (this.adminAuth.generatedInitialPassword) {
      this.logger.warn(`首次启动：管理员初始密码已生成并保存到 ${this.adminAuth.initialPasswordPath}，登录管理界面后须立即修改`);
    }
    await this.startDiscovery(port);
    return port;
  }

  async stop(): Promise<void> {
    this.stopping = true;
    for (const res of this.streams) res.end();
    if (this.heartbeatTimer) clearInterval(this.heartbeatTimer);
    if (this.purgeTimer) clearInterval(this.purgeTimer);
    if (this.udp) this.udp.close();
    for (const set of this.agents.values()) for (const a of set) a.ws.terminate();
    for (const client of this.wss.clients) client.terminate();
    await new Promise<void>((resolve) => this.wss.close(() => resolve()));
    await new Promise<void>((resolve) => this.server.close(() => resolve()));
    this.store.close();
  }

  private retentionTick(): void {
    const purged = this.store.purgeExpired(Date.now());
    const histRemoved = this.store.cleanupHistory(this.cfg.historyRetentionDays);
    const logRemoved = this.logger.cleanup(this.cfg.logRetentionDays);
    if (purged || histRemoved || logRemoved) {
      this.logger.info(`自动清理：过期队列 ${purged} 条，推送记录 ${histRemoved} 条，日志文件 ${logRemoved} 个`);
    }
  }

  onlineCount(): number {
    let n = 0;
    for (const set of this.agents.values()) n += set.size;
    return n;
  }

  // ---------- HTTP ----------
  private handleHttp(req: http.IncomingMessage, res: http.ServerResponse): void {
    if (this.stopping) return json(res, 503, { error: 'shutting down' });
    let url: URL;
    try {
      url = new URL(req.url ?? '/', 'http://localhost');
    } catch {
      return json(res, 400, { error: 'invalid URL' });
    }
    const allowedHttpSource = isLocalAdminRequest(req) ||
      (this.cfg.allowHttpLan === 'trusted' && isDirectPrivateRequest(req) && sameHttpOrigin(req));
    if (!this.tlsEnabled && !allowedHttpSource && !(
      req.method === 'GET' && url.pathname === '/healthz' && this.cfg.allowHttpLan === true && isDirectPrivateRequest(req)
    )) {
      if (req.method === 'GET' && (url.pathname === '/' || url.pathname === '/admin')) {
        res.writeHead(403, { 'content-type': 'text/html; charset=utf-8', 'cache-control': 'no-store' });
        res.end('<!doctype html><html lang="zh-CN"><meta charset="utf-8"><title>DeskPing · HTTP 访问限制</title>' +
          '<main><h1>当前不允许这个来源访问 HTTP 管理</h1><p>在网关本机使用 http://127.0.0.1:&lt;端口&gt;/admin。' +
          '需要从另一台电脑使用时，请在可信局域网配置 allowHttpLan: "trusted"，或使用 HTTPS。</p></main></html>');
        return;
      }
      return json(res, 403, { error: 'HTTP 访问未启用或来源不在允许范围；可信局域网请设置 allowHttpLan: "trusted"' });
    }
    if (req.method === 'GET' && url.pathname === '/healthz') {
      return json(res, 200, { ok: true, online: this.onlineCount() });
    }
    if (req.method === 'POST' && url.pathname === '/api/v1/notify') {
      return this.handleNotify(req, res);
    }
    if (req.method === 'POST' && url.pathname === '/api/v1/admin/migrate') {
      if (!this.tlsEnabled) return json(res, 403, { error: '地址迁移仅支持 HTTPS/WSS' });
      return this.handleMigrate(req, res);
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
      return readBody(req, (err, body) => {
        if (err) return json(res, 400, { error: err.message });
        let password = '';
        try {
          password = (JSON.parse(body) as { password?: string }).password ?? '';
        } catch {
          return json(res, 400, { error: 'bad json' });
        }
        if (typeof password !== 'string') return json(res, 400, { error: 'invalid password' });
        const result = this.adminAuth.login(password);
        if (!result) {
          this.logger.warn(`管理员登录失败 ip=${req.socket.remoteAddress ?? ''}`);
          this.store.audit('admin_login_failed', req.socket.remoteAddress ?? '');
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
      return readBody(req, (err, body) => {
        if (err) return json(res, 400, { error: err.message });
        let newPassword = '';
        try {
          newPassword = (JSON.parse(body) as { newPassword?: string }).newPassword ?? '';
        } catch {
          return json(res, 400, { error: 'bad json' });
        }
        if (!this.checkAdmin(req, res, true)) return;
        if (typeof newPassword !== 'string' || newPassword.length < 8) return json(res, 400, { error: '新密码至少 8 位' });
        if (this.adminAuth.verify(newPassword)) return json(res, 400, { error: '新密码须不同于原密码' });
        this.adminAuth.changePassword(newPassword, req.headers.authorization?.slice(7));
        for (const stream of this.streams) stream.end();
        this.logger.info('管理员密码已修改，初始密码文件已删除');
        this.store.audit('admin_password_changed', '');
        json(res, 200, { ok: true });
      });
    }
    if (req.method === 'GET' && url.pathname === '/api/v1/admin/logs/stream') {
      const token = url.searchParams.get('token') ?? '';
      if (this.adminAuth.mustChange || !this.adminAuth.checkToken(token)) return json(res, 401, { error: 'unauthorized' });
      res.writeHead(200, {
        'content-type': 'text/event-stream',
        'cache-control': 'no-cache',
        connection: 'keep-alive',
      });
      this.streams.add(res);
      const sendEntry = (e: LogEntry): void => {
        if (res.writableEnded || res.destroyed) return;
        if (!this.adminAuth.checkToken(token)) { res.end(); return; }
        res.write(`data: ${JSON.stringify(e)}\n\n`);
      };
      for (const e of this.logger.recent(200)) sendEntry(e);
      const onEntry = (e: LogEntry): void => sendEntry(e);
      this.logger.on('entry', onEntry);
      const keepAlive = setInterval(() => {
        if (res.writableEnded || res.destroyed) return;
        if (this.adminAuth.checkToken(token)) res.write(': ping\n\n');
        else res.end();
      }, 25000);
      res.on('close', () => {
        this.streams.delete(res);
        this.logger.off('entry', onEntry);
        clearInterval(keepAlive);
      });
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
    if (url.pathname === '/api/v1/admin/notification-policy' && (req.method === 'GET' || req.method === 'POST')) {
      if (!this.checkPolicyAdmin(req, res)) return;
      if (req.method === 'GET') return json(res, 200, this.policyStatus());
      return readBody(req, (err, body) => {
        if (err) return json(res, 400, { error: err.message });
        if (!this.checkPolicyAdmin(req, res)) return;
        let preferences;
        try { preferences = parsePreferences(JSON.parse(body)); }
        catch { return json(res, 400, { error: 'bad json' }); }
        if (preferences === undefined) return json(res, 400, { error: '只允许声音和 3–60 秒显示时长' });
        if (this.policy.revision >= MAX_POLICY_REVISION)
          return json(res, 409, { error: '通知设置版本已达到上限，请联系管理员' });
        const updated = { revision: this.policy.revision + 1, preferences };
        this.store.setSetting('notificationPolicy', JSON.stringify(updated));
        this.policy = updated;
        for (const set of this.agents.values()) for (const agent of set) this.sendPolicy(agent);
        this.store.audit('notification_policy_updated', `revision=${updated.revision} enabled=${preferences !== null}`);
        json(res, 200, this.policyStatus());
      });
    }
    if (req.method === 'GET' && url.pathname === '/api/v1/admin/settings') {
      if (!this.checkAdmin(req, res)) return;
      return json(res, 200, {
        logRetentionDays: this.cfg.logRetentionDays,
        historyRetentionDays: this.cfg.historyRetentionDays,
        queueTtlDays: this.cfg.queueTtlDays,
        suppressSuccess: this.cfg.suppressSuccess,
      });
    }
    if (req.method === 'POST' && url.pathname === '/api/v1/admin/settings') {
      if (!this.checkAdmin(req, res)) return;
      return readBody(req, (err, body) => {
        if (err) return json(res, 400, { error: err.message });
        let input: { logRetentionDays?: number; historyRetentionDays?: number; suppressSuccess?: boolean };
        try {
          input = JSON.parse(body) as typeof input;
        } catch {
          return json(res, 400, { error: 'bad json' });
        }
        if (!input || typeof input !== 'object' || Array.isArray(input) ||
            [input.logRetentionDays, input.historyRetentionDays].some(
              (d) => d !== undefined && (!Number.isSafeInteger(d) || d < 0)) ||
            (input.suppressSuccess !== undefined && typeof input.suppressSuccess !== 'boolean')) {
          return json(res, 400, { error: 'invalid settings' });
        }
        if (input.logRetentionDays !== undefined) {
          this.cfg.logRetentionDays = Math.max(0, Math.floor(input.logRetentionDays));
          this.store.setSetting('logRetentionDays', String(this.cfg.logRetentionDays));
        }
        if (input.historyRetentionDays !== undefined) {
          this.cfg.historyRetentionDays = Math.max(0, Math.floor(input.historyRetentionDays));
          this.store.setSetting('historyRetentionDays', String(this.cfg.historyRetentionDays));
        }
        if (input.suppressSuccess !== undefined) {
          this.cfg.suppressSuccess = Boolean(input.suppressSuccess);
          this.store.setSetting('suppressSuccess', this.cfg.suppressSuccess ? '1' : '0');
        }
        this.logger.info(
          `设置更新：日志保留 ${this.cfg.logRetentionDays} 天，记录保留 ${this.cfg.historyRetentionDays} 天，成功通知抑制 ${this.cfg.suppressSuccess ? '开' : '关'}`,
        );
        this.retentionTick();
        json(res, 200, {
          logRetentionDays: this.cfg.logRetentionDays,
          historyRetentionDays: this.cfg.historyRetentionDays,
          suppressSuccess: this.cfg.suppressSuccess,
        });
      });
    }
    if (req.method === 'GET' && url.pathname === '/api/v1/admin/overview') {
      if (!this.checkAdmin(req, res)) return;
      const agents = [...this.agents.values()].flatMap((set) =>
        [...set].map((a) => ({
          username: a.username,
          machine: a.machine,
          platform: a.platform,
          agentVersion: a.agentVersion,
          ip: a.ip,
          connectedAt: a.connectedAt,
          supportsPolicy: a.supportsPolicy,
          policyApplied: a.supportsPolicy && a.policyAckRevision === this.policy.revision,
        })),
      );
      return json(res, 200, {
        tls: this.tlsEnabled,
        agents,
        queue: this.store.queueStats(),
        audit: this.store.recentAudit(50),
      });
    }
    if (req.method === 'POST' && url.pathname === '/api/v1/admin/test-notify') {
      if (!this.checkAdmin(req, res)) return;
      return readBody(req, (err, body) => {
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
          url: this.canDeliverLinks() ? item.url || null : null,
          level: item.level ?? 'info',
          priority: item.priority ?? 'normal',
          createdAt: now,
          expiresAt: now + this.cfg.queueTtlDays * 86400_000,
        };
        if (!this.store.accept(msg, this.cfg.maxQueuePerUser, false))
          return json(res, 409, { error: 'queue full for receiver' });
        this.deliver(msg);
        this.store.audit('test_notify', `${receiver}: ${item.title}`);
        this.logger.info(`管理界面测试通知 receiver=${receiver} title=${item.title}`);
        json(res, 200, { online: (this.agents.get(receiver)?.size ?? 0) > 0 });
      });
    }
    json(res, 404, { error: 'not found' });
  }

  private appForKey(req: http.IncomingMessage): string | null {
    const key = req.headers['x-api-key'];
    if (typeof key !== 'string' || !key.trim() || key === 'change-me' || key === '请改成随机长密钥') return null;
    const app = this.cfg.apps.find((a) => timingSafeEqual(a.key, key));
    return app ? app.id : null;
  }

  private handleNotify(req: http.IncomingMessage, res: http.ServerResponse): void {
    const app = this.appForKey(req);
    if (!app) {
      this.store.audit('notify_auth_failed', req.socket.remoteAddress ?? '');
      return json(res, 401, { error: 'invalid api key' });
    }
    readBody(req, (err, body) => {
      if (err) return json(res, 400, { error: err.message });
      let items: NotifyItem[];
      try {
        const parsed = JSON.parse(body) as { items?: NotifyItem[] };
        if (!Array.isArray(parsed.items)) throw new Error('items must be an array');
        items = parsed.items;
      } catch (e) {
        return json(res, 400, { error: `bad request: ${(e as Error).message}` });
      }
      const rejected: { index: number; reason: string }[] = [];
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
          url: this.canDeliverLinks() ? item.url || null : null,
          level: item.level ?? 'info',
          priority: item.priority ?? 'normal',
          createdAt: now,
          expiresAt: now + this.cfg.queueTtlDays * 86400_000,
        };
        const suppress = this.cfg.suppressSuccess && msg.level === 'success' && msg.priority === 'normal';
        if (!this.store.accept(msg, this.cfg.maxQueuePerUser, suppress)) {
          rejected.push({ index, reason: 'queue full for receiver' });
          return;
        }
        if (suppress) {
          this.logger.info(`成功通知已抑制 app=${app} receiver=${receiver} title=${item.title}`);
          return;
        }
        this.deliver(msg);
        this.logger.info(`推送入队 app=${app} receiver=${receiver} title=${item.title}`);
      });
      // Hub v0.2.8 读取 message；保留 reason 兼容已有调用方。
      json(res, 200, { rejected: rejected.map((entry) => ({ ...entry, message: entry.reason })) });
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

  private handleMigrate(req: http.IncomingMessage, res: http.ServerResponse): void {
    if (!this.checkAdmin(req, res)) return;
    readBody(req, (err, body) => {
      if (err) return json(res, 400, { error: err.message });
      let target: { host?: string; port?: number };
      try {
        target = JSON.parse(body) as { host?: string; port?: number };
      } catch {
        return json(res, 400, { error: 'bad json' });
      }
      if (!target || typeof target.host !== 'string' || !/^[\p{L}\p{N}._:-]+$/u.test(target.host) ||
          typeof target.port !== 'number' || !Number.isInteger(target.port) || target.port < 1 || target.port > 65535)
        return json(res, 400, { error: 'invalid host or port' });
      const msg: GatewayMessage = { type: 'migrate', v: PROTOCOL_VERSION, host: target.host, port: target.port };
      let sent = 0;
      for (const set of this.agents.values()) {
        for (const a of set) {
          send(a.ws, msg);
          sent++;
        }
      }
      this.store.audit('migrate', `${target.host}:${target.port} -> ${sent} agents`);
      json(res, 200, { sent });
    });
  }

  private checkPolicyAdmin(req: http.IncomingMessage, res: http.ServerResponse): boolean {
    if (!this.tlsEnabled) {
      json(res, 403, { error: '通知设置管理仅支持 HTTPS' });
      return false;
    }
    const auth = req.headers.authorization;
    if (typeof auth !== 'string' || !auth.startsWith('Bearer ') || !this.adminAuth.checkToken(auth.slice(7))) {
      json(res, 401, { error: '请用管理员账号登录' });
      return false;
    }
    return this.checkAdmin(req, res);
  }

  private policyStatus(): NotificationPolicy & { supportedOnline: number; appliedOnline: number } {
    let supportedOnline = 0;
    let appliedOnline = 0;
    for (const set of this.agents.values()) for (const agent of set) {
      if (!agent.supportsPolicy) continue;
      supportedOnline++;
      if (agent.policyAckRevision === this.policy.revision) appliedOnline++;
    }
    return { ...this.policy, supportedOnline, appliedOnline };
  }

  private sendPolicy(agent: AgentConn): void {
    if (!agent.supportsPolicy) return;
    send(agent.ws, {
      type: 'notificationPolicy', v: PROTOCOL_VERSION, revision: this.policy.revision,
      durationSec: this.policy.preferences?.durationSec ?? null,
      sound: this.policy.preferences?.sound ?? null,
    });
  }

  // ---------- WebSocket ----------
  private handleConnection(ws: WebSocket, req: http.IncomingMessage): void {
    if (!this.tlsEnabled && (req.headers.origin !== undefined || hasForwardingHeaders(req) ||
      !(this.cfg.allowHttpLan ? isDirectPrivateRequest(req) : isLoopback(req.socket.remoteAddress ?? '')))) {
      ws.close(1008, 'unencrypted recipient connections must come directly from the permitted LAN');
      return;
    }
    let conn: AgentConn | null = null;
    const registerTimeout = setTimeout(() => {
      if (!conn) ws.close(4001, 'register timeout');
    }, 10_000);

    ws.on('error', () => ws.terminate());
    ws.on('message', (data) => {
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
        if (msg.type !== 'register' || typeof msg.username !== 'string' || !msg.username.trim() ||
            [msg.machine, msg.platform, msg.agentVersion].some((v) => v !== undefined && typeof v !== 'string')) {
          ws.close(4002, 'first message must be register');
          return;
        }
        clearTimeout(registerTimeout);
        const username = msg.username.trim().toLowerCase();
        conn = {
          ws,
          username,
          machine: msg.machine ?? '',
          platform: msg.platform ?? '',
          agentVersion: msg.agentVersion ?? '',
          ip: req.socket.remoteAddress ?? '',
          connectedAt: Date.now(),
          lastSeen: Date.now(),
          supportsPolicy: this.tlsEnabled && msg.notificationPolicy === true,
          policyAckRevision: null,
        };
        if (!this.agents.has(username)) this.agents.set(username, new Set());
        this.agents.get(username)!.add(conn);
        this.logger.info(`agent 注册 ${username}@${conn.machine} ip=${conn.ip}`);
        this.store.audit(
          'register',
          `${username}@${conn.machine} platform=${msg.platform ?? ''} agent=${msg.agentVersion ?? ''} ip=${req.socket.remoteAddress ?? ''}`,
        );
        send(ws, {
          type: 'registered',
          v: PROTOCOL_VERSION,
          serverTime: Date.now(),
          heartbeatSec: this.cfg.heartbeatSec,
        });
        this.sendPolicy(conn);
        // offline flush, in order
        for (const m of this.store.listForUser(username)) {
          if (m.expiresAt > Date.now()) send(ws, this.clientNotification(m));
        }
        return;
      }
      conn.lastSeen = Date.now();
      if (msg.type === 'ack' && typeof msg.id === 'string' && msg.id) {
        this.store.acknowledge(conn.username, msg.id);
      }
      if (msg.type === 'notificationPolicyAck' && conn.supportsPolicy && msg.revision === this.policy.revision)
        conn.policyAckRevision = msg.revision;
      // pong: lastSeen already updated
    });

    ws.on('close', () => {
      clearTimeout(registerTimeout);
      if (conn) {
        this.agents.get(conn.username)?.delete(conn);
        if (this.agents.get(conn.username)?.size === 0) this.agents.delete(conn.username);
      }
    });
  }

  private deliver(msg: StoredMessage): void {
    const set = this.agents.get(msg.receiver);
    if (!set) return;
    for (const a of set) send(a.ws, this.clientNotification(msg));
  }

  private canDeliverLinks(): boolean {
    return this.tlsEnabled || this.cfg.allowHttpLan === 'trusted';
  }

  private clientNotification(message: StoredMessage): GatewayMessage {
    return toNotifyMessage(this.canDeliverLinks() ? message : { ...message, url: null });
  }

  private heartbeatTick(): void {
    const now = Date.now();
    const timeoutMs = this.cfg.heartbeatSec * 2.5 * 1000;
    for (const set of this.agents.values()) {
      for (const a of [...set]) {
        if (now - a.lastSeen > timeoutMs) {
          a.ws.terminate();
        } else {
          send(a.ws, { type: 'ping', v: PROTOCOL_VERSION });
        }
      }
    }
  }

  // ---------- UDP discovery (fallback only) ----------
  private startDiscovery(port: number): Promise<void> {
    if (!this.tlsEnabled || !this.cfg.discoveryPort) return Promise.resolve();
    this.udp = dgram.createSocket('udp4');
    this.udp.on('message', (data, rinfo) => {
      if (!data.toString().startsWith('DESKPING_DISCOVER')) return;
      const reply = JSON.stringify({
        service: 'desk-ping',
        v: PROTOCOL_VERSION,
        port,
        tls: this.tlsEnabled,
        fingerprint: this.certFingerprint,
      });
      this.udp?.send(reply, rinfo.port, rinfo.address);
    });
    this.udp.on('error', () => {
      /* discovery is best-effort */
    });
    return new Promise((resolve) => {
      const socket = this.udp!;
      const failed = (): void => {
        this.logger.warn('UDP 探测端口不可用，网关将继续运行');
        this.udp = null;
        socket.close();
        resolve();
      };
      socket.once('error', failed);
      socket.bind(this.cfg.discoveryPort, () => {
        socket.off('error', failed);
        resolve();
      });
    });
  }
}

function validateItem(item: NotifyItem): string | null {
  if (!item || typeof item.receiverUid !== 'string' || !item.receiverUid.trim()) return 'receiverUid required';
  if (typeof item.title !== 'string' || !item.title.trim()) return 'title required';
  if (item.title.length > MAX_TITLE) return 'title too long';
  if (item.body !== undefined && (typeof item.body !== 'string' || item.body.length > MAX_BODY))
    return 'body too long';
  if (item.url !== undefined && item.url !== '') {
    const url = typeof item.url === 'string' && URL.parse(item.url);
    if (!url || !['http:', 'https:'].includes(url.protocol) || url.username || url.password)
      return 'url must be an HTTP(S) link';
  }
  if (item.level !== undefined && !LEVELS.includes(item.level)) return 'invalid level';
  if (item.priority !== undefined && !PRIORITIES.includes(item.priority)) return 'invalid priority';
  return null;
}

function send(ws: WebSocket, msg: GatewayMessage): void {
  if (ws.readyState === WebSocket.OPEN) ws.send(JSON.stringify(msg));
}

function hasForwardingHeaders(req: http.IncomingMessage): boolean {
  return Object.keys(req.headers).some(name => name === 'forwarded' || name.startsWith('x-forwarded-'));
}

function isDirectPrivateRequest(req: http.IncomingMessage): boolean {
  return !hasForwardingHeaders(req) &&
    isPrivateLanAddress(req.socket.remoteAddress) && isPrivateLanAddress(req.socket.localAddress);
}

function sameHttpOrigin(req: http.IncomingMessage): boolean {
  if (req.headers.origin === undefined) return true; // native clients and service processes
  try {
    return req.headers.origin === new URL('http://' + (req.headers.host ?? '')).origin;
  } catch {
    return false;
  }
}

function isLocalAdminRequest(req: http.IncomingMessage): boolean {
  if (!isLoopback(req.socket.remoteAddress ?? '') || hasForwardingHeaders(req) || !sameHttpOrigin(req)) return false;
  try {
    return isLoopback(new URL('http://' + (req.headers.host ?? '')).hostname);
  } catch {
    return false;
  }
}

function json(res: http.ServerResponse, status: number, body: unknown): void {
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
      finish(new Error('body too large'));
      return;
    }
    chunks.push(c);
  });
  req.on('end', () => finish(null, Buffer.concat(chunks).toString('utf8')));
  req.on('error', (e) => finish(e));
}

function timingSafeEqual(a: string, b: string): boolean {
  const ba = Buffer.from(a);
  const bb = Buffer.from(b);
  return ba.length === bb.length && crypto.timingSafeEqual(ba, bb);
}

export function fingerprintOfPem(pem: string): string {
  return new crypto.X509Certificate(pem).fingerprint256.replaceAll(':', '');
}
