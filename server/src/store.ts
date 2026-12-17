import * as fs from 'node:fs';
import * as path from 'node:path';
import { DatabaseSync } from 'node:sqlite';
import type { StoredMessage } from './protocol';

export class Store {
  private db: DatabaseSync;

  constructor(dataDir: string) {
    fs.mkdirSync(dataDir, { recursive: true });
    this.db = new DatabaseSync(path.join(dataDir, 'desk-ping.db'));
    this.db.exec(`
      PRAGMA journal_mode = WAL;
      CREATE TABLE IF NOT EXISTS messages (
        id TEXT PRIMARY KEY,
        app TEXT NOT NULL,
        receiver TEXT NOT NULL,
        title TEXT NOT NULL,
        body TEXT NOT NULL DEFAULT '',
        url TEXT,
        level TEXT NOT NULL DEFAULT 'info',
        priority TEXT NOT NULL DEFAULT 'normal',
        created_at INTEGER NOT NULL,
        expires_at INTEGER NOT NULL
      );
      CREATE INDEX IF NOT EXISTS idx_messages_receiver ON messages(receiver, created_at);
      CREATE TABLE IF NOT EXISTS message_history (
        id TEXT PRIMARY KEY,
        app TEXT NOT NULL,
        receiver TEXT NOT NULL,
        title TEXT NOT NULL,
        body TEXT NOT NULL DEFAULT '',
        url TEXT,
        level TEXT NOT NULL DEFAULT 'info',
        priority TEXT NOT NULL DEFAULT 'normal',
        status TEXT NOT NULL DEFAULT 'queued',
        created_at INTEGER NOT NULL,
        delivered_at INTEGER
      );
      CREATE INDEX IF NOT EXISTS idx_history_receiver ON message_history(receiver, created_at);
      CREATE TABLE IF NOT EXISTS settings (
        key TEXT PRIMARY KEY,
        value TEXT NOT NULL
      );
      CREATE TABLE IF NOT EXISTS audit_log (
        id INTEGER PRIMARY KEY AUTOINCREMENT,
        ts INTEGER NOT NULL,
        event TEXT NOT NULL,
        detail TEXT NOT NULL DEFAULT ''
      );
    `);
  }

  private transaction<T>(fn: () => T): T {
    this.db.exec('BEGIN IMMEDIATE');
    try {
      const result = fn();
      this.db.exec('COMMIT');
      return result;
    } catch (err) {
      this.db.exec('ROLLBACK');
      throw err;
    }
  }

  /** 历史与队列必须同步提交；被抑制的消息不占队列名额。 */
  accept(m: StoredMessage, maxQueue: number, suppress: boolean): boolean {
    return this.transaction(() => {
      if (!suppress && this.countForUser(m.receiver, m.createdAt) >= maxQueue) return false;
      this.recordHistory(m);
      if (suppress) this.markSuppressed(m.id);
      else this.enqueue(m);
      return true;
    });
  }

  acknowledge(receiver: string, id: string, now = Date.now()): boolean {
    return this.transaction(() => {
      const result = this.db.prepare(
        'DELETE FROM messages WHERE id = ? AND receiver = ? AND expires_at > ?',
      ).run(id, receiver, now);
      if (!result.changes) return false;
      this.db.prepare(
        "UPDATE message_history SET status = 'delivered', delivered_at = ? WHERE id = ? AND receiver = ? AND status = 'queued'",
      ).run(now, id, receiver);
      return true;
    });
  }

  private enqueue(m: StoredMessage): void {
    this.db
      .prepare(
        `INSERT INTO messages (id, app, receiver, title, body, url, level, priority, created_at, expires_at)
         VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
      )
      .run(m.id, m.app, m.receiver, m.title, m.body, m.url, m.level, m.priority, m.createdAt, m.expiresAt);
  }

  listForUser(receiver: string): StoredMessage[] {
    const rows = this.db
      .prepare(`SELECT * FROM messages WHERE receiver = ? AND expires_at > ? ORDER BY created_at ASC, rowid ASC`)
      .all(receiver, Date.now()) as Record<string, unknown>[];
    return rows.map((r) => ({
      id: String(r.id),
      app: String(r.app),
      receiver: String(r.receiver),
      title: String(r.title),
      body: String(r.body),
      url: r.url === null ? null : String(r.url),
      level: String(r.level) as StoredMessage['level'],
      priority: String(r.priority) as StoredMessage['priority'],
      createdAt: Number(r.created_at),
      expiresAt: Number(r.expires_at),
    }));
  }

  private countForUser(receiver: string, now: number): number {
    const row = this.db.prepare(`SELECT COUNT(*) AS c FROM messages WHERE receiver = ? AND expires_at > ?`).get(receiver, now) as {
      c: number;
    };
    return Number(row.c);
  }

  purgeExpired(now: number): number {
    return this.transaction(() => {
      this.markExpiredBefore(now);
      const res = this.db.prepare(`DELETE FROM messages WHERE expires_at <= ?`).run(now);
      return Number(res.changes);
    });
  }

  queueStats(): { receiver: string; count: number; oldest: number }[] {
    const rows = this.db
      .prepare(`SELECT receiver, COUNT(*) AS c, MIN(created_at) AS oldest FROM messages WHERE expires_at > ? GROUP BY receiver ORDER BY c DESC`)
      .all(Date.now()) as Record<string, unknown>[];
    return rows.map((r) => ({ receiver: String(r.receiver), count: Number(r.c), oldest: Number(r.oldest) }));
  }

  recentAudit(limit = 50): { ts: number; event: string; detail: string }[] {
    const rows = this.db
      .prepare(`SELECT ts, event, detail FROM audit_log ORDER BY id DESC LIMIT ?`)
      .all(limit) as Record<string, unknown>[];
    return rows.map((r) => ({ ts: Number(r.ts), event: String(r.event), detail: String(r.detail) }));
  }

  recordHistory(m: StoredMessage): void {
    this.db
      .prepare(
        `INSERT OR REPLACE INTO message_history (id, app, receiver, title, body, url, level, priority, status, created_at)
         VALUES (?, ?, ?, ?, ?, ?, ?, ?, 'queued', ?)`,
      )
      .run(m.id, m.app, m.receiver, m.title, m.body, m.url, m.level, m.priority, m.createdAt);
  }

  private markSuppressed(id: string): void {
    this.db.prepare(`UPDATE message_history SET status = 'suppressed' WHERE id = ?`).run(id);
  }

  private markExpiredBefore(now: number): void {
    this.db
      .prepare(
        `UPDATE message_history SET status = 'expired' WHERE status = 'queued' AND id IN (SELECT id FROM messages WHERE expires_at <= ?)`,
      )
      .run(now);
  }

  listHistory(opts: { receiver?: string; status?: string; limit?: number }): Record<string, unknown>[] {
    const where: string[] = [];
    const params: unknown[] = [];
    if (opts.receiver) { where.push('receiver = ?'); params.push(opts.receiver.toLowerCase()); }
    if (opts.status) { where.push('status = ?'); params.push(opts.status); }
    const sql = `SELECT id, app, receiver, title, body, url, level, priority, status, created_at AS createdAt, delivered_at AS deliveredAt
                 FROM message_history ${where.length ? 'WHERE ' + where.join(' AND ') : ''}
                 ORDER BY created_at DESC LIMIT ?`;
    const limit = opts.limit ?? 100;
    params.push(Number.isSafeInteger(limit) && limit > 0 ? Math.min(limit, 500) : 100);
    return this.db.prepare(sql).all(...(params as never[])) as Record<string, unknown>[];
  }

  /** 清理 retentionDays 天之前的推送记录，返回删除条数。 */
  cleanupHistory(retentionDays: number): number {
    if (!retentionDays || retentionDays <= 0) return 0;
    const cutoff = Date.now() - retentionDays * 86400_000;
    const res = this.db.prepare(`DELETE FROM message_history WHERE created_at < ?`).run(cutoff);
    return Number(res.changes);
  }

  getSetting(key: string): string | null {
    const row = this.db.prepare(`SELECT value FROM settings WHERE key = ?`).get(key) as { value: string } | undefined;
    return row ? row.value : null;
  }

  setSetting(key: string, value: string): void {
    this.db.prepare(`INSERT OR REPLACE INTO settings (key, value) VALUES (?, ?)`).run(key, value);
  }

  audit(event: string, detail: string): void {
    this.db.prepare(`INSERT INTO audit_log (ts, event, detail) VALUES (?, ?, ?)`).run(Date.now(), event, detail);
  }

  close(): void {
    this.db.close();
  }
}
