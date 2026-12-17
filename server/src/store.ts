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
      CREATE TABLE IF NOT EXISTS audit_log (
        id INTEGER PRIMARY KEY AUTOINCREMENT,
        ts INTEGER NOT NULL,
        event TEXT NOT NULL,
        detail TEXT NOT NULL DEFAULT ''
      );
    `);
  }

  enqueue(m: StoredMessage): void {
    this.db
      .prepare(
        `INSERT INTO messages (id, app, receiver, title, body, url, level, priority, created_at, expires_at)
         VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
      )
      .run(m.id, m.app, m.receiver, m.title, m.body, m.url, m.level, m.priority, m.createdAt, m.expiresAt);
  }

  listForUser(receiver: string): StoredMessage[] {
    const rows = this.db
      .prepare(`SELECT * FROM messages WHERE receiver = ? ORDER BY created_at ASC`)
      .all(receiver) as Record<string, unknown>[];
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

  countForUser(receiver: string): number {
    const row = this.db.prepare(`SELECT COUNT(*) AS c FROM messages WHERE receiver = ?`).get(receiver) as {
      c: number;
    };
    return Number(row.c);
  }

  deleteById(id: string): void {
    this.db.prepare(`DELETE FROM messages WHERE id = ?`).run(id);
  }

  purgeExpired(now: number): number {
    const res = this.db.prepare(`DELETE FROM messages WHERE expires_at <= ?`).run(now);
    return Number(res.changes);
  }

  queueStats(): { receiver: string; count: number; oldest: number }[] {
    const rows = this.db
      .prepare(`SELECT receiver, COUNT(*) AS c, MIN(created_at) AS oldest FROM messages GROUP BY receiver ORDER BY c DESC`)
      .all() as Record<string, unknown>[];
    return rows.map((r) => ({ receiver: String(r.receiver), count: Number(r.c), oldest: Number(r.oldest) }));
  }

  recentAudit(limit = 50): { ts: number; event: string; detail: string }[] {
    const rows = this.db
      .prepare(`SELECT ts, event, detail FROM audit_log ORDER BY id DESC LIMIT ?`)
      .all(limit) as Record<string, unknown>[];
    return rows.map((r) => ({ ts: Number(r.ts), event: String(r.event), detail: String(r.detail) }));
  }

  audit(event: string, detail: string): void {
    this.db.prepare(`INSERT INTO audit_log (ts, event, detail) VALUES (?, ?, ?)`).run(Date.now(), event, detail);
  }

  close(): void {
    this.db.close();
  }
}
