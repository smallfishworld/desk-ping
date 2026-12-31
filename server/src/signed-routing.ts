import * as crypto from 'node:crypto';
import * as dgram from 'node:dgram';
import * as fs from 'node:fs';
import { BlockList } from 'node:net';
import * as path from 'node:path';
import { WebSocket } from 'ws';
import { discoveryPrefix, isRoutingIPv4, routingInterfaces, type GatewayConfig } from './config';
import { UPGRADE_ARCHES, type ClientUpgrade, type RoutingMigration, type RoutingProof, type UpgradeArch } from './protocol';

const PROOF_TTL_MS = 10_000;
const CLOCK_SKEW_MS = 30_000;
export const MIGRATION_TTL_MS = 24 * 60 * 60 * 1000;
export const UPGRADE_TTL_MS = 7 * 24 * 60 * 60 * 1000;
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

export function normalizeUpgradeVersion(value: unknown): string | null {
  if (typeof value !== 'string') return null;
  let version = value.trim();
  if (/^[vV][0-9]/.test(version)) version = version.slice(1);
  return /^[A-Za-z0-9][A-Za-z0-9._+-]{0,63}$/.test(version) ? version : null;
}

interface SemverParts {
  nums: [number, number, number];
  pre: string[];
}

function parseSemver(raw: string): SemverParts | null {
  const v = normalizeUpgradeVersion(raw);
  if (!v) return null;
  const noBuild = v.split('+', 1)[0];
  const dash = noBuild.indexOf('-');
  const coreStr = dash >= 0 ? noBuild.slice(0, dash) : noBuild;
  const preStr = dash >= 0 ? noBuild.slice(dash + 1) : '';
  if (dash >= 0 && !preStr) return null;
  const core = coreStr.split('.');
  if (core.length !== 3 || !core.every(part => /^[0-9]+$/.test(part))) return null;
  const nums: [number, number, number] = [Number(core[0]), Number(core[1]), Number(core[2])];
  if (!nums.every(n => Number.isSafeInteger(n) && n >= 0)) return null;
  return { nums, pre: preStr ? preStr.split('.') : [] };
}

/**
 * SemVer 2.0.0 comparison after stripping an optional leading "v"/"V".
 * A non-semver current version (e.g. "dev") sorts older than any valid semver target.
 */
export function compareUpgradeVersions(a: string, b: string): number {
  const na = normalizeUpgradeVersion(a) ?? a.trim();
  const nb = normalizeUpgradeVersion(b) ?? b.trim();
  if (na === nb) return 0;
  const pa = parseSemver(na);
  const pb = parseSemver(nb);
  if ((pa !== null) !== (pb !== null)) return pa !== null ? 1 : -1;
  if (!pa || !pb) return na < nb ? -1 : 1;
  for (let i = 0; i < 3; i++) {
    if (pa.nums[i] !== pb.nums[i]) return pa.nums[i] < pb.nums[i] ? -1 : 1;
  }
  if (!pa.pre.length && !pb.pre.length) return 0;
  if (!pa.pre.length) return 1;
  if (!pb.pre.length) return -1;
  const limit = Math.min(pa.pre.length, pb.pre.length);
  for (let i = 0; i < limit; i++) {
    const ia = pa.pre[i];
    const ib = pb.pre[i];
    if (ia === ib) continue;
    const da = /^[0-9]+$/.test(ia);
    const db = /^[0-9]+$/.test(ib);
    if (da && db) {
      const av = BigInt(ia);
      const bv = BigInt(ib);
      return av < bv ? -1 : 1;
    }
    if (da !== db) return da ? -1 : 1;
    return ia < ib ? -1 : 1;
  }
  if (pa.pre.length === pb.pre.length) return 0;
  return pa.pre.length < pb.pre.length ? -1 : 1;
}

export type UpgradeAction = 'upgrade' | 'already_current' | 'downgrade_blocked';

export function upgradeActionForAgent(
  plan: Pick<ClientUpgrade, 'version' | 'sha256'>,
  agentVersion: string,
  binarySha256: string,
): UpgradeAction {
  const cmp = compareUpgradeVersions(plan.version, agentVersion);
  if (cmp < 0) return 'downgrade_blocked';
  if (cmp > 0) return 'upgrade';
  if (isSha256Hex(binarySha256) && binarySha256 !== plan.sha256) return 'upgrade';
  return 'already_current';
}

export function isUpgradeArch(value: unknown): value is UpgradeArch {
  return typeof value === 'string' && (UPGRADE_ARCHES as readonly string[]).includes(value);
}

export function isSha256Hex(value: unknown): value is string {
  return typeof value === 'string' && /^[0-9a-f]{64}$/.test(value);
}

export function publicUpgradePlan(plan: ClientUpgrade): Omit<ClientUpgrade, 'sig' | 'type' | 'v'> {
  const { version, arch, sha256, size, sequence, issuedAt, expiresAt, targetUid, targetMachine } = plan;
  return { version, arch, sha256, size, sequence, issuedAt, expiresAt, targetUid, targetMachine };
}

export function matchesUpgradePlan(plan: ClientUpgrade, username: string, machine: string, arch: string): boolean {
  const uid = normalizeRoutingLabel(username);
  const device = normalizeRoutingLabel(machine);
  return uid !== null && device !== null && isUpgradeArch(arch) && plan.arch === arch &&
    (!plan.targetUid || plan.targetUid === uid) && (!plan.targetMachine || plan.targetMachine === device);
}

function upgradeBytes(f: Omit<ClientUpgrade, 'sig'>): Buffer {
  return Buffer.from([
    'DeskPing/client-upgrade/v1',
    f.version,
    f.arch,
    f.sha256,
    f.size,
    f.sequence,
    f.issuedAt,
    f.expiresAt,
    f.targetUid,
    f.targetMachine,
  ].join('\n'));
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

  upgrade(params: {
    version: string;
    arch: UpgradeArch;
    sha256: string;
    size: number;
    sequence: number;
    targetUid: string;
    targetMachine: string;
    now: number;
  }): ClientUpgrade {
    const unsigned: Omit<ClientUpgrade, 'sig'> = {
      type: 'client_upgrade',
      v: 1,
      version: params.version,
      arch: params.arch,
      sha256: params.sha256,
      size: params.size,
      sequence: params.sequence,
      issuedAt: params.now,
      expiresAt: params.now + UPGRADE_TTL_MS,
      targetUid: params.targetUid,
      targetMachine: params.targetMachine,
    };
    return { ...unsigned, sig: crypto.sign(null, upgradeBytes(unsigned), this.key).toString('base64url') };
  }

  verifyUpgrade(input: unknown, now = Date.now()): input is ClientUpgrade {
    if (!isRecord(input) || input.type !== 'client_upgrade' || input.v !== 1 ||
        typeof input.version !== 'string' || normalizeUpgradeVersion(input.version) !== input.version ||
        !isUpgradeArch(input.arch) || !isSha256Hex(input.sha256) ||
        !positiveInteger(input.size) || !positiveInteger(input.sequence) ||
        !positiveInteger(input.issuedAt) || input.sequence < input.issuedAt ||
        !validWindow(input.issuedAt, input.expiresAt, UPGRADE_TTL_MS, now, true) ||
        input.targetUid !== normalizeRoutingLabel(input.targetUid) ||
        input.targetMachine !== normalizeRoutingLabel(input.targetMachine)) return false;
    const sig = strictBytes(input.sig, 64);
    return !!sig && crypto.verify(null, upgradeBytes(input as unknown as ClientUpgrade), this.publicKey, sig);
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


export function selectDiscoveryInterfaces<T extends { prefix: number; subnet: BlockList }>(
  senders: Iterable<T>, source: string,
): T[] {
  if (!isRoutingIPv4(source)) return [];
  return [...senders].filter(sender => sender.subnet.check(source, 'ipv4'))
    .sort((a, b) => b.prefix - a.prefix).slice(0, 2);
}

export async function startRoutingDiscovery(
  cfg: GatewayConfig, port: number, identity: RoutingIdentity, warn: (msg: string) => void,
): Promise<() => void> {
  const udpPort = cfg.routing?.discoveryPort ?? 0;
  if (!udpPort) return () => {};
  type Sender = { host: string; prefix: number; subnet: BlockList; socket: dgram.Socket };
  const receiver = dgram.createSocket('udp4');
  const senders = new Map<string, Sender>();
  let running = true;
  let refreshing = false;
  let missing = false;
  let timer: NodeJS.Timeout | undefined;

  const bind = (socket: dgram.Socket, socketPort: number, address: string): Promise<void> =>
    new Promise((resolve, reject) => {
      socket.once('error', reject);
      socket.bind(socketPort, address, () => { socket.off('error', reject); resolve(); });
    });
  const close = (socket: dgram.Socket): void => { try { socket.close(); } catch { /* not bound */ } };
  const stop = (): void => {
    running = false;
    if (timer) clearInterval(timer);
    close(receiver);
    for (const sender of senders.values()) close(sender.socket);
    senders.clear();
  };

  const refresh = async (): Promise<void> => {
    if (refreshing || !running) return;
    refreshing = true;
    try {
      const wanted = new Map<string, number>();
      for (const nic of routingInterfaces(cfg)) {
        const prefix = discoveryPrefix(nic.cidr);
        if (prefix !== null) wanted.set(nic.address, prefix);
      }
      for (const [host, sender] of senders) {
        if (wanted.get(host) === sender.prefix) continue;
        close(sender.socket);
        senders.delete(host);
      }
      for (const [host, prefix] of wanted) {
        if (!running || senders.has(host)) continue;
        const subnet = new BlockList();
        subnet.addSubnet(host, prefix, 'ipv4');
        const socket = dgram.createSocket('udp4');
        try {
          await bind(socket, 0, host);
          if (!running) { close(socket); break; }
          const sender = { host, prefix, subnet, socket };
          socket.on('error', () => {
            if (senders.get(host) !== sender) return;
            senders.delete(host);
            close(socket);
            warn('签名 UDP 发现无法从 ' + host + ' 回应；请检查网卡与防火墙');
          });
          senders.set(host, sender);
        } catch {
          close(socket); // A disappearing DHCP/interface address may be available next time.
        }
      }
      if (running && !senders.size && !missing) warn('签名 UDP 发现正在等待可用的本机私网 IPv4 网卡');
      missing = senders.size === 0;
    } finally {
      refreshing = false;
    }
  };
  const refreshSafely = (): void => {
    void refresh().catch(() => {
      if (running && !missing) warn('无法更新签名 UDP 发现网卡，稍后重试');
      missing = true;
    });
  };

  try {
    await bind(receiver, udpPort, '0.0.0.0');
    receiver.on('error', () => warn('签名 UDP 发现无法接收探测；请检查网卡与防火墙'));
    await refresh();
    timer = setInterval(refreshSafely, 5000);
    timer.unref();
  } catch {
    stop();
    throw new Error('签名 UDP 发现端口无法监听；请在后台更换 UDP 端口');
  }
  let windowAt = 0;
  let replies = 0;
  const peers = new Map<string, number>();
  receiver.on('message', (data, remote) => {
    if (data.length > MAX_UDP_BYTES || !remote.port) return;
    const now = Date.now();
    if (now - windowAt >= 1000 || now < windowAt) { windowAt = now; replies = 0; peers.clear(); }
    const peerReplies = peers.get(remote.address) ?? 0;
    if (peerReplies >= 3 || replies >= 64) return;
    const matches = selectDiscoveryInterfaces(senders.values(), remote.address)
      .filter(s => !cfg.routing?.advertiseHost || cfg.routing.advertiseHost === s.host);
    if (!matches.length) return;
    let input: unknown;
    try { input = JSON.parse(data.toString()); } catch { return; }
    if (!isRecord(input) || input.type !== 'routing_discover' || input.v !== 1 ||
        !isRoutingNonce(input.nonce) || Object.keys(input).length !== 3) return;
    const count = Math.min(matches.length, 3 - peerReplies, 64 - replies);
    peers.set(remote.address, peerReplies + count);
    replies += count;
    for (const sender of matches.slice(0, count)) {
      const response = identity.proof('discovery', input.nonce, sender.host, port, now);
      sender.socket.send(JSON.stringify(response), remote.port, remote.address,
        () => { /* transient sends can be retried by clients */ });
    }
  });
  return stop;
}
