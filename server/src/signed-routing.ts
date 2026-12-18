import * as crypto from 'node:crypto';
import * as dgram from 'node:dgram';
import * as fs from 'node:fs';
import { BlockList } from 'node:net';
import * as path from 'node:path';
import { WebSocket } from 'ws';
import { isRoutingIPv4, routingInterface, type GatewayConfig } from './config';
import type { RoutingMigration, RoutingProof } from './protocol';

const PROOF_TTL_MS = 10_000;
const CLOCK_SKEW_MS = 30_000;
export const MIGRATION_TTL_MS = 24 * 60 * 60 * 1000;
const WS_PROOF_TIMEOUT_MS = 3500;
const MAX_UDP_BYTES = 256;
const SPKI_PREFIX = Buffer.from('302a300506032b6570032100', 'hex');

export function isRecord(input: unknown): input is Record<string, unknown> {
  return Boolean(input && typeof input === 'object' && !Array.isArray(input));
}

function strictBytes(input: unknown, length: number): Buffer | null {
  if (typeof input !== 'string' || input.length !== Math.ceil(length * 4 / 3) ||
      !/^[A-Za-z0-9_-]+$/.test(input)) return null;
  const bytes = Buffer.from(input, 'base64url');
  return bytes.length === length && bytes.toString('base64url') === input ? bytes : null;
}

export function isRoutingNonce(nonce: unknown): nonce is string {
  return strictBytes(nonce, 16) !== null;
}

export function isRoutingPort(port: unknown): port is number {
  return typeof port === 'number' && Number.isSafeInteger(port) && port > 0 && port <= 65535;
}

function positiveInteger(value: unknown): value is number {
  return typeof value === 'number' && Number.isSafeInteger(value) && value > 0;
}

export function normalizeRoutingLabel(value: unknown): string | null {
  if (typeof value !== 'string' || /[\p{Cc}\p{Cs}\u2028\u2029]/u.test(value)) return null;
  const label = value.trim().toLowerCase();
  return Buffer.byteLength(label) <= 128 ? label : null;
}

function proofBytes(f: Omit<RoutingProof, 'sig'>): Buffer {
  return Buffer.from(['DeskPing/route-proof/v1', f.purpose, f.nonce, f.host, f.port,
    f.issuedAt, f.expiresAt].join('\n'));
}

function migrationBytes(f: Omit<RoutingMigration, 'sig'>): Buffer {
  return Buffer.from(['DeskPing/route-migration/v1', f.host, f.port, f.sequence,
    f.issuedAt, f.expiresAt, f.targetUid, f.targetMachine].join('\n'));
}

function validWindow(issuedAt: unknown, expiresAt: unknown, limit: number, now: number, historical = false): boolean {
  return positiveInteger(issuedAt) && positiveInteger(expiresAt) &&
    expiresAt > issuedAt && expiresAt - issuedAt <= limit &&
    issuedAt <= now + CLOCK_SKEW_MS && (historical || expiresAt >= now - CLOCK_SKEW_MS);
}

export function publicRoutingPlan(plan: RoutingMigration): Omit<RoutingMigration, 'sig' | 'type' | 'v'> {
  const { host, port, sequence, issuedAt, expiresAt, targetUid, targetMachine } = plan;
  return { host, port, sequence, issuedAt, expiresAt, targetUid, targetMachine };
}

export function matchesRoutingPlan(plan: RoutingMigration, username: string, machine: string): boolean {
  const uid = normalizeRoutingLabel(username);
  const device = normalizeRoutingLabel(machine);
  return uid !== null && device !== null &&
    (!plan.targetUid || plan.targetUid === uid) && (!plan.targetMachine || plan.targetMachine === device);
}

export class RoutingIdentity {
  private readonly key: crypto.KeyObject;
  private readonly publicKey: crypto.KeyObject;
  readonly fingerprint: string;
  readonly trustCode: string;

  constructor(dataDir: string, discoveryPort: number, knownFingerprint: string | null) {
    const keyPath = path.join(dataDir, 'routing-ed25519.pem');
    if (!fs.existsSync(keyPath)) {
      if (knownFingerprint) throw new Error('网关签名私钥丢失；请恢复已备份的原私钥，不会自动更换客户端身份');
      createRoutingKey(keyPath);
    }
    try {
      const stat = fs.lstatSync(keyPath);
      if (!stat.isFile() || stat.size > 4096) throw new Error('invalid private key file');
      if (process.platform !== 'win32' && (stat.mode & 0o077)) fs.chmodSync(keyPath, 0o600);
      this.key = crypto.createPrivateKey(fs.readFileSync(keyPath));
      if (this.key.asymmetricKeyType !== 'ed25519') throw new Error('invalid key type');
      this.publicKey = crypto.createPublicKey(this.key);
      const bytes = this.publicKey.export({ type: 'spki', format: 'der' });
      if (bytes.length !== SPKI_PREFIX.length + 32 || !bytes.subarray(0, SPKI_PREFIX.length).equals(SPKI_PREFIX))
        throw new Error('invalid public key');
      this.fingerprint = bytes.subarray(SPKI_PREFIX.length).toString('base64url');
    } catch {
      throw new Error('网关签名私钥无效或不可读；请恢复正确的 routing-ed25519.pem');
    }
    if (knownFingerprint && this.fingerprint !== knownFingerprint)
      throw new Error('网关签名私钥与已登记身份不一致；请恢复原私钥，不会自动更换客户端身份');
    this.trustCode = ['DP1', this.fingerprint, discoveryPort].join('.');
  }

  proof(purpose: RoutingProof['purpose'], nonce: string, host: string, port: number, now = Date.now()): RoutingProof {
    const unsigned = { type: 'routing_proof', v: 1, purpose, nonce, host, port,
      issuedAt: now, expiresAt: now + PROOF_TTL_MS } as const;
    return { ...unsigned, sig: crypto.sign(null, proofBytes(unsigned), this.key).toString('base64url') };
  }

  verifyProof(input: unknown, purpose: RoutingProof['purpose'], nonce: string, host: string, port: number, now = Date.now()): boolean {
    if (!isRecord(input) || input.type !== 'routing_proof' || input.v !== 1 || input.purpose !== purpose ||
        input.nonce !== nonce || input.host !== host || input.port !== port ||
        !validWindow(input.issuedAt, input.expiresAt, PROOF_TTL_MS, now)) return false;
    const sig = strictBytes(input.sig, 64);
    return !!sig && crypto.verify(null, proofBytes(input as unknown as RoutingProof), this.publicKey, sig);
  }

  migration(host: string, port: number, sequence: number, targetUid: string, targetMachine: string, now: number): RoutingMigration {
    const unsigned = { type: 'routing_migration', v: 1, host, port, sequence,
      issuedAt: now, expiresAt: now + MIGRATION_TTL_MS, targetUid, targetMachine } as const;
    return { ...unsigned, sig: crypto.sign(null, migrationBytes(unsigned), this.key).toString('base64url') };
  }

  verifyMigration(input: unknown, localHost: string, localPort: number, now = Date.now()): input is RoutingMigration {
    if (!isRecord(input) || input.type !== 'routing_migration' || input.v !== 1 ||
        input.host !== localHost || input.port !== localPort ||
        !positiveInteger(input.sequence) || !positiveInteger(input.issuedAt) || input.sequence < input.issuedAt ||
        !validWindow(input.issuedAt, input.expiresAt, MIGRATION_TTL_MS, now, true) ||
        input.targetUid !== normalizeRoutingLabel(input.targetUid) ||
        input.targetMachine !== normalizeRoutingLabel(input.targetMachine)) return false;
    const sig = strictBytes(input.sig, 64);
    return !!sig && crypto.verify(null, migrationBytes(input as unknown as RoutingMigration), this.publicKey, sig);
  }
}

function createRoutingKey(keyPath: string): void {
  const temp = keyPath + '.' + crypto.randomUUID() + '.tmp';
  const pem = crypto.generateKeyPairSync('ed25519').privateKey.export({ type: 'pkcs8', format: 'pem' });
  try {
    const fd = fs.openSync(temp, 'wx', 0o600);
    try { fs.writeFileSync(fd, pem); fs.fsyncSync(fd); } finally { fs.closeSync(fd); }
    // Atomic install without replacing an identity created by another process.
    try { fs.linkSync(temp, keyPath); } catch (err) {
      if ((err as NodeJS.ErrnoException).code !== 'EEXIST') throw err;
    }
  } finally {
    fs.rmSync(temp, { force: true });
  }
}

export function preflightRouting(identity: RoutingIdentity, host: string, port: number, signal: AbortSignal): Promise<boolean> {
  if (!isRoutingIPv4(host) || !isRoutingPort(port) || signal.aborted) return Promise.resolve(false);
  return new Promise(resolve => {
    // One directly specified private literal only. No redirects, DNS, credentials or registration.
    const socket = new WebSocket('ws://' + host + ':' + port + '/ws', {
      followRedirects: false, handshakeTimeout: WS_PROOF_TIMEOUT_MS, maxPayload: 2048,
    });
    const nonce = crypto.randomBytes(16).toString('base64url');
    let settled = false;
    const timer = setTimeout(() => finish(false), WS_PROOF_TIMEOUT_MS);
    const abort = () => finish(false);
    signal.addEventListener('abort', abort, { once: true });
    function finish(ok: boolean): void {
      if (settled) return;
      settled = true;
      clearTimeout(timer);
      signal.removeEventListener('abort', abort);
      socket.terminate();
      resolve(ok);
    }
    socket.on('error', () => finish(false));
    socket.on('close', () => finish(false));
    socket.once('open', () => socket.send(JSON.stringify({ type: 'routing_verify', v: 1, nonce })));
    socket.once('message', (data, isBinary) => {
      try {
        finish(!isBinary && identity.verifyProof(JSON.parse(data.toString()), 'identity', nonce, host, port));
      } catch {
        finish(false);
      }
    });
  });
}

export async function startRoutingDiscovery(
  cfg: NonNullable<GatewayConfig['routing']>, port: number, identity: RoutingIdentity, warn: (msg: string) => void,
): Promise<() => void> {
  const nic = routingInterface(cfg.advertiseHost);
  if (!nic?.cidr) throw new Error('签名 UDP 发现的网卡地址已不可用');
  const prefix = Number(nic.cidr.split('/')[1]);
  const subnet = new BlockList();
  subnet.addSubnet(cfg.advertiseHost, prefix, 'ipv4');

  // Receive broadcasts on wildcard; a separate sender fixes the reply's source IP on multihomed gateways.
  const receiver = dgram.createSocket('udp4');
  const sender = dgram.createSocket('udp4');
  const bind = (socket: dgram.Socket, socketPort: number, address: string): Promise<void> =>
    new Promise((resolve, reject) => {
      socket.once('error', reject);
      socket.bind(socketPort, address, () => { socket.off('error', reject); resolve(); });
    });
  const close = (socket: dgram.Socket): void => { try { socket.close(); } catch { /* not bound */ } };
  const stop = (): void => { close(receiver); close(sender); };
  try {
    await bind(sender, 0, cfg.advertiseHost);
    sender.on('error', () => warn('签名 UDP 发现无法发送回应；请检查网卡与防火墙'));
    await bind(receiver, cfg.discoveryPort, '0.0.0.0');
    receiver.on('error', () => warn('签名 UDP 发现无法接收探测；请检查网卡与防火墙'));
  } catch {
    stop();
    throw new Error('签名 UDP 发现端口无法监听；请检查 routing.discoveryPort，或设为 0 仅启用迁移');
  }
  let windowAt = 0;
  let replies = 0;
  const peers = new Map<string, number>();
  receiver.on('message', (data, remote) => {
    if (data.length > MAX_UDP_BYTES || !isRoutingIPv4(remote.address) ||
        !subnet.check(remote.address, 'ipv4') || !remote.port) return;
    const now = Date.now();
    if (now - windowAt >= 1000 || now < windowAt) { windowAt = now; replies = 0; peers.clear(); }
    const peerReplies = peers.get(remote.address) ?? 0;
    if (peerReplies >= 3 || replies >= 64) return;
    let input: unknown;
    try { input = JSON.parse(data.toString()); } catch { return; }
    if (!isRecord(input) || input.type !== 'routing_discover' || input.v !== 1 ||
        !isRoutingNonce(input.nonce) || Object.keys(input).length !== 3) return;
    peers.set(remote.address, peerReplies + 1);
    replies++;
    const response = identity.proof('discovery', input.nonce, cfg.advertiseHost, port, now);
    sender.send(JSON.stringify(response), remote.port, remote.address, () => { /* transient sends can be retried by clients */ });
  });
  return stop;
}
