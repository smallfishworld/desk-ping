export const PROTOCOL_VERSION = 1;

export type Level = 'info' | 'success' | 'warning' | 'error';
export type Priority = 'normal' | 'high' | 'critical';

export interface NotifyItem {
  receiverUid: string;
  title: string;
  body?: string;
  url?: string;
  level?: Level;
  status?: string;
  priority?: Priority;
}

export interface StoredMessage {
  id: string;
  app: string;
  receiver: string;
  title: string;
  body: string;
  url: string | null;
  level: Level;
  priority: Priority;
  createdAt: number;
  expiresAt: number;
}

// ---- agent -> gateway ----
export interface RegisterMessage {
  type: 'register';
  v: number;
  username: string;
  machine: string;
  platform: string;
  agentVersion: string;
  arch?: string;
  binarySha256?: string;
}

export interface AckMessage {
  type: 'ack';
  v: number;
  id: string;
}

export interface PongMessage {
  type: 'pong';
  v: number;
}

export interface RoutingVerify {
  type: 'routing_verify';
  v: 1;
  nonce: string;
  migration?: RoutingMigration;
}

export const ROUTING_STATUSES = ['applied', 'unavailable', 'save_failed', 'expired', 'already_applied'] as const;
export type RoutingStatus = typeof ROUTING_STATUSES[number];

export interface RoutingResult {
  type: 'routing_result';
  v: 1;
  sequence: number;
  status: RoutingStatus;
}

export const UPGRADE_ARCHES = ['amd64', '386'] as const;
export type UpgradeArch = typeof UPGRADE_ARCHES[number];

export const UPGRADE_STATUSES = [
  'staged',
  'applied',
  'already_current',
  'download_failed',
  'verify_failed',
  'slot_failed',
  'permission_denied',
  'replace_failed',
  'downgrade_blocked',
  'expired',
] as const;
export type UpgradeStatus = typeof UPGRADE_STATUSES[number];

export interface UpgradeResult {
  type: 'upgrade_result';
  v: 1;
  sequence: number;
  status: UpgradeStatus;
  version?: string;
}

export type AgentMessage = RegisterMessage | AckMessage | PongMessage | RoutingVerify | RoutingResult | UpgradeResult;

export interface ClientPolicy {
  rev: number;
  durationSec: number;
  sound: boolean;
  systemNotify: boolean;
  historyDays: number;
  force: boolean;
}

export interface ClientPolicyMessage extends ClientPolicy {
  type: 'client_policy';
  v: number;
}

// ---- gateway -> agent ----
export interface RegisteredMessage {
  type: 'registered';
  v: number;
  serverTime: number;
  heartbeatSec: number;
  clientPolicy?: ClientPolicy;
}

export interface NotifyMessage {
  type: 'notify';
  v: number;
  id: string;
  app: string;
  title: string;
  body: string;
  url: string | null;
  level: Level;
  priority: Priority;
  createdAt: number;
  expiresAt: number;
}

export interface PingMessage {
  type: 'ping';
  v: number;
}

export interface RoutingProof {
  type: 'routing_proof';
  v: 1;
  purpose: 'discovery' | 'identity';
  nonce: string;
  host: string;
  port: number;
  issuedAt: number;
  expiresAt: number;
  sig: string;
}

export interface RoutingMigration {
  type: 'routing_migration';
  v: 1;
  host: string;
  port: number;
  sequence: number;
  issuedAt: number;
  expiresAt: number;
  targetUid: string;
  targetMachine: string;
  sig: string;
}

export interface ClientUpgrade {
  type: 'client_upgrade';
  v: 1;
  version: string;
  arch: UpgradeArch;
  sha256: string;
  size: number;
  sequence: number;
  issuedAt: number;
  expiresAt: number;
  targetUid: string;
  targetMachine: string;
  sig: string;
}

export type GatewayMessage =
  | RegisteredMessage
  | NotifyMessage
  | PingMessage
  | RoutingProof
  | RoutingMigration
  | ClientUpgrade
  | ClientPolicyMessage;

export function toNotifyMessage(m: StoredMessage): NotifyMessage {
  return {
    type: 'notify',
    v: PROTOCOL_VERSION,
    id: m.id,
    app: m.app,
    title: m.title,
    body: m.body,
    url: m.url,
    level: m.level,
    priority: m.priority,
    createdAt: m.createdAt,
    expiresAt: m.expiresAt,
  };
}
