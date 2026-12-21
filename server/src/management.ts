import { createHash, randomBytes } from 'node:crypto';
import type { GatewayConfig } from './config';
import type { Store } from './store';

const limits = {
  logRetentionDays: [0, 36500], historyRetentionDays: [0, 36500], auditRetentionDays: [1, 36500],
  queueTtlDays: [1, 36500], maxQueuePerUser: [1, 100000], heartbeatSec: [1, 86400],
  clientDurationSec: [3, 60], clientHistoryDays: [1, 3650],
} as const;
const CLIENT_POLICY_KEYS = new Set(['clientDurationSec', 'clientSound', 'clientSystemNotify', 'clientHistoryDays', 'clientPolicyForce']);
type Policy = Record<keyof typeof limits, number> & {
  suppressSuccess: boolean;
  testUser: string;
  clientSound: boolean;
  clientSystemNotify: boolean;
  clientPolicyForce: boolean;
  clientPolicyRev: number;
};
type Sender = { id: string; enabled: boolean; digest: string };
const digest = (key: string) => createHash('sha256').update(key).digest('hex');
const DEFAULT_TEST_USER = 'test_user';

export class Management {
  policy: Policy;
  private managed: Sender[];
  private store: Store;

  constructor(store: Store, cfg: GatewayConfig) {
    this.store = store;
    const initial = cfg.apps.map(a => ({ id:a.id, digest:digest(a.key), enabled:true }));
    this.managed = JSON.parse(store.getSetting('senders.v1') ?? JSON.stringify(initial));
    const saved = store.getSetting('policy.v1');
    const defaults: Policy = {
      logRetentionDays: cfg.logRetentionDays,
      historyRetentionDays: cfg.historyRetentionDays,
      suppressSuccess: cfg.suppressSuccess,
      queueTtlDays: cfg.queueTtlDays, maxQueuePerUser: cfg.maxQueuePerUser,
      heartbeatSec: cfg.heartbeatSec, auditRetentionDays: 365,
      testUser: DEFAULT_TEST_USER,
      clientDurationSec: 60,
      clientSound: false,
      clientSystemNotify: true,
      clientHistoryDays: 365,
      clientPolicyForce: false,
      clientPolicyRev: 1,
    };
    this.policy = saved ? { ...defaults, ...JSON.parse(saved) } : defaults;
    if (typeof this.policy.testUser !== 'string' || !this.policy.testUser.trim()) {
      this.policy.testUser = DEFAULT_TEST_USER;
    }
    if (!saved) store.setSetting('policy.v1', JSON.stringify(this.policy));
    this.apply(cfg, true);
  }

  private apply(cfg: GatewayConfig, startup: boolean) {
    const {
      auditRetentionDays, heartbeatSec, testUser: _testUser,
      clientDurationSec: _cd, clientSound: _cs, clientSystemNotify: _csn,
      clientHistoryDays: _chd, clientPolicyForce: _cpf, clientPolicyRev: _cpr,
      ...live
    } = this.policy;
    Object.assign(cfg, live);
    if (startup) cfg.heartbeatSec = heartbeatSec;
  }

  update(input: unknown, cfg: GatewayConfig): boolean {
    if (!input || typeof input !== 'object' || Array.isArray(input)) return false;
    const normalized: Record<string, unknown> = {};
    let touchedClientPolicy = false;
    for (const [k, v] of Object.entries(input)) {
      if (k === 'suppressSuccess' || k === 'clientSound' || k === 'clientSystemNotify' || k === 'clientPolicyForce') {
        if (typeof v !== 'boolean') return false;
        normalized[k] = v;
        if (CLIENT_POLICY_KEYS.has(k)) touchedClientPolicy = true;
      } else if (k === 'testUser') {
        if (typeof v !== 'string') return false;
        const trimmed = v.trim();
        if (!trimmed || trimmed.length > 120 || /[\x00-\x1f\x7f]/.test(trimmed)) return false;
        normalized[k] = trimmed;
      } else {
        if (!Object.hasOwn(limits, k)) return false;
        const [min, max] = limits[k as keyof typeof limits];
        if (typeof v !== 'number' || !Number.isSafeInteger(v) || v < min || v > max) return false;
        normalized[k] = v;
        if (CLIENT_POLICY_KEYS.has(k)) touchedClientPolicy = true;
      }
    }
    if (touchedClientPolicy) {
      normalized.clientPolicyRev = Math.max(Date.now(), (this.policy.clientPolicyRev || 0) + 1);
    }
    const next = { ...this.policy, ...normalized } as Policy;
    this.store.setSetting('policy.v1', JSON.stringify(next));
    this.policy = next;
    this.apply(cfg, false);
    return true;
  }

  list() {
    return this.managed.map(({id, enabled}) => ({ id, enabled }));
  }

  identify(key: string): string | null {
    const hash = digest(key);
    return this.managed.find(a => a.enabled && a.digest === hash)?.id ?? null;
  }

  change(input: unknown) {
    if (!input || typeof input !== 'object') return null;
    const { id, action } = input as Record<string, unknown>;
    if (typeof id !== 'string' || typeof action !== 'string') return null;
    const current = this.list().find(a => a.id === id);
    if (action === 'create') {
      if (current || !/^[a-zA-Z0-9._-]{1,64}$/.test(id) || this.managed.length >= 512) return null;
    } else if (!current || !['rotate','enable','disable'].includes(action)) return null;
    const key = action === 'create' || action === 'rotate' ? randomBytes(32).toString('base64url') : undefined;
    const entry = { id, enabled: action === 'enable' || (action !== 'disable' && (current?.enabled ?? true)),
      digest: key ? digest(key) : this.managed.find(a => a.id === id)!.digest };
    const next = [...this.managed.filter(a => a.id !== id), entry];
    this.store.setSetting('senders.v1', JSON.stringify(next));
    this.managed = next;
    this.store.audit('app_' + action, id);
    return { apps: this.list(), key };
  }
}
