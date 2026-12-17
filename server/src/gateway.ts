import * as crypto from 'node:crypto';
import * as dgram from 'node:dgram';
import * as fs from 'node:fs';
import * as http from 'node:http';
import * as https from 'node:https';
import { WebSocket, WebSocketServer } from 'ws';
import type { GatewayConfig } from './config';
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
import { ADMIN_HTML } from './admin';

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
}

export class Gateway {
  private cfg: GatewayConfig;
  private store: Store;
  private server: http.Server | https.Server;
  private wss: WebSocketServer;
  private agents = new Map<string, Set<AgentConn>>();
  private heartbeatTimer: NodeJS.Timeout | null = null;
  private purgeTimer: NodeJS.Timeout | null = null;
  private udp: dgram.Socket | null = null;
  readonly tlsEnabled: boolean;
  readonly certFingerprint: string | null;

  constructor(cfg: GatewayConfig) {
    this.cfg = cfg;
    this.store = new Store(cfg.dataDir);
    this.tlsEnabled = Boolean(cfg.tls?.cert && cfg.tls?.key);
    if (this.tlsEnabled) {
      const certPem = fs.readFileSync(cfg.tls!.cert, 'utf8');
      const keyPem = fs.readFileSync(cfg.tls!.key, 'utf8');
      this.certFingerprint = fingerprintOfPem(certPem);
      this.server = https.createServer({ cert: certPem, key: keyPem }, (req, res) => this.handleHttp(req, res));
    } else {
      this.certFingerprint = null;
      this.server = http.createServer((req, res) => this.handleHttp(req, res));
    }
    this.wss = new WebSocketServer({ server: this.server, path: '/ws' });
    this.wss.on('connection', (ws, req) => this.handleConnection(ws, req));
  }

  async start(): Promise<number> {
    await new Promise<void>((resolve) => this.server.listen(this.cfg.port, this.cfg.host, resolve));
    const addr = this.server.address();
    const port = typeof addr === 'object' && addr ? addr.port : this.cfg.port;
    this.heartbeatTimer = setInterval(() => this.heartbeatTick(), this.cfg.heartbeatSec * 1000);
    this.purgeTimer = setInterval(() => this.store.purgeExpired(Date.now()), 3600_000);
    this.store.purgeExpired(Date.now());
    this.startDiscovery();
    return port;
  }

  async stop(): Promise<void> {
    if (this.heartbeatTimer) clearInterval(this.heartbeatTimer);
    if (this.purgeTimer) clearInterval(this.purgeTimer);
    if (this.udp) this.udp.close();
    for (const set of this.agents.values()) for (const a of set) a.ws.terminate();
    await new Promise<void>((resolve) => this.wss.close(() => resolve()));
    await new Promise<void>((resolve) => this.server.close(() => resolve()));
    this.store.close();
  }

  onlineCount(): number {
    let n = 0;
    for (const set of this.agents.values()) n += set.size;
    return n;
  }

  // ---------- HTTP ----------
  private handleHttp(req: http.IncomingMessage, res: http.ServerResponse): void {
    const url = new URL(req.url ?? '/', 'http://localhost');
    if (req.method === 'GET' && url.pathname === '/healthz') {
      return json(res, 200, { ok: true, online: this.onlineCount() });
    }
    if (req.method === 'POST' && url.pathname === '/api/v1/notify') {
      return this.handleNotify(req, res);
    }
    if (req.method === 'POST' && url.pathname === '/api/v1/admin/migrate') {
      return this.handleMigrate(req, res);
    }
    if (req.method === 'GET' && (url.pathname === '/admin' || url.pathname === '/')) {
      res.writeHead(200, { 'content-type': 'text/html; charset=utf-8' });
      res.end(ADMIN_HTML);
      return;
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
          url: item.url ?? null,
          level: item.level ?? 'info',
          priority: item.priority ?? 'normal',
          createdAt: now,
          expiresAt: now + this.cfg.queueTtlDays * 86400_000,
        };
        this.store.enqueue(msg);
        this.deliver(msg);
        this.store.audit('test_notify', `${receiver}: ${item.title}`);
        json(res, 200, { online: (this.agents.get(receiver)?.size ?? 0) > 0 });
      });
    }
    json(res, 404, { error: 'not found' });
  }

  private appForKey(req: http.IncomingMessage): string | null {
    const key = req.headers['x-api-key'];
    if (typeof key !== 'string') return null;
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
        if (this.store.countForUser(receiver) >= this.cfg.maxQueuePerUser) {
          rejected.push({ index, reason: 'queue full for receiver' });
          return;
        }
        const msg: StoredMessage = {
          id: crypto.randomUUID(),
          app,
          receiver,
          title: item.title,
          body: item.body ?? '',
          url: item.url ?? null,
          level: item.level ?? 'info',
          priority: item.priority ?? 'normal',
          createdAt: now,
          expiresAt: now + this.cfg.queueTtlDays * 86400_000,
        };
        this.store.enqueue(msg);
        this.deliver(msg);
      });
      json(res, 200, { rejected });
    });
  }

  private checkAdmin(req: http.IncomingMessage, res: http.ServerResponse): boolean {
    const key = req.headers['x-admin-key'];
    if (typeof key !== 'string' || !timingSafeEqual(this.cfg.adminKey, key)) {
      json(res, 401, { error: 'invalid admin key' });
      return false;
    }
    return true;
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
      if (!target.host || !target.port) return json(res, 400, { error: 'host and port required' });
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

  // ---------- WebSocket ----------
  private handleConnection(ws: WebSocket, req: http.IncomingMessage): void {
    let conn: AgentConn | null = null;
    const registerTimeout = setTimeout(() => {
      if (!conn) ws.close(4001, 'register timeout');
    }, 10_000);

    ws.on('message', (data) => {
      let msg: AgentMessage;
      try {
        msg = JSON.parse(data.toString()) as AgentMessage;
      } catch {
        return;
      }
      if (!conn) {
        if (msg.type !== 'register' || !msg.username) {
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
        };
        if (!this.agents.has(username)) this.agents.set(username, new Set());
        this.agents.get(username)!.add(conn);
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
        // offline flush, in order
        for (const m of this.store.listForUser(username)) {
          if (m.expiresAt > Date.now()) send(ws, toNotifyMessage(m));
        }
        return;
      }
      conn.lastSeen = Date.now();
      if (msg.type === 'ack' && msg.id) {
        this.store.deleteById(msg.id);
      }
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
    for (const a of set) send(a.ws, toNotifyMessage(msg));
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
  private startDiscovery(): void {
    if (!this.cfg.discoveryPort) return;
    this.udp = dgram.createSocket('udp4');
    this.udp.on('message', (data, rinfo) => {
      if (!data.toString().startsWith('DESKPING_DISCOVER')) return;
      const reply = JSON.stringify({
        service: 'desk-ping',
        v: PROTOCOL_VERSION,
        port: this.cfg.port,
        tls: this.tlsEnabled,
        fingerprint: this.certFingerprint,
      });
      this.udp?.send(reply, rinfo.port, rinfo.address);
    });
    this.udp.on('error', () => {
      /* discovery is best-effort */
    });
    this.udp.bind(this.cfg.discoveryPort);
  }
}

function validateItem(item: NotifyItem): string | null {
  if (!item || typeof item.receiverUid !== 'string' || !item.receiverUid.trim()) return 'receiverUid required';
  if (typeof item.title !== 'string' || !item.title.trim()) return 'title required';
  if (item.title.length > MAX_TITLE) return 'title too long';
  if (item.body !== undefined && (typeof item.body !== 'string' || item.body.length > MAX_BODY))
    return 'body too long';
  if (item.url !== undefined && typeof item.url !== 'string') return 'url must be string';
  if (item.level !== undefined && !LEVELS.includes(item.level)) return 'invalid level';
  if (item.priority !== undefined && !PRIORITIES.includes(item.priority)) return 'invalid priority';
  return null;
}

function send(ws: WebSocket, msg: GatewayMessage): void {
  if (ws.readyState === WebSocket.OPEN) ws.send(JSON.stringify(msg));
}

function json(res: http.ServerResponse, status: number, body: unknown): void {
  const data = JSON.stringify(body);
  res.writeHead(status, { 'content-type': 'application/json' });
  res.end(data);
}

function readBody(req: http.IncomingMessage, cb: (err: Error | null, body: string) => void): void {
  const chunks: Buffer[] = [];
  let size = 0;
  req.on('data', (c: Buffer) => {
    size += c.length;
    if (size > 1_000_000) {
      cb(new Error('body too large'), '');
      req.destroy();
      return;
    }
    chunks.push(c);
  });
  req.on('end', () => cb(null, Buffer.concat(chunks).toString('utf8')));
  req.on('error', (e) => cb(e, ''));
}

function timingSafeEqual(a: string, b: string): boolean {
  const ba = Buffer.from(a);
  const bb = Buffer.from(b);
  return ba.length === bb.length && crypto.timingSafeEqual(ba, bb);
}

export function fingerprintOfPem(pem: string): string {
  const der = Buffer.from(pem.replace(/-----[^-]+-----/g, '').replace(/\s+/g, ''), 'base64');
  return crypto.createHash('sha256').update(der).digest('hex').toUpperCase();
}
