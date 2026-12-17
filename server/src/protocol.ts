export const PROTOCOL_VERSION = 1;

export type Level = 'info' | 'success' | 'warning' | 'error';
export type Priority = 'normal' | 'high' | 'critical';

export interface NotifyItem {
  receiverUid: string;
  title: string;
  body?: string;
  url?: string;
  level?: Level;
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
  notificationPolicy?: boolean;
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

export interface NotificationPolicyAck {
  type: 'notificationPolicyAck';
  v: number;
  revision: number;
}

export type AgentMessage = RegisterMessage | AckMessage | PongMessage | NotificationPolicyAck;

// ---- gateway -> agent ----
export interface RegisteredMessage {
  type: 'registered';
  v: number;
  serverTime: number;
  heartbeatSec: number;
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

export interface MigrateMessage {
  type: 'migrate';
  v: number;
  host: string;
  port: number;
}

export interface NoticeMessage {
  type: 'notice';
  v: number;
  text: string;
}

export interface NotificationPolicyMessage {
  type: 'notificationPolicy';
  v: number;
  revision: number;
  durationSec: number | null;
  sound: boolean | null;
}

export type GatewayMessage = RegisteredMessage | NotifyMessage | PingMessage | MigrateMessage | NoticeMessage | NotificationPolicyMessage;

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
