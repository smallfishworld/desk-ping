import * as fs from 'node:fs';
import * as path from 'node:path';
import { DatabaseSync } from 'node:sqlite';
import type { ClientUpgrade, RoutingMigration, RoutingStatus, StoredMessage, UpgradeArch, UpgradeStatus } from './protocol';
import type { UpgradePackage } from './client-upgrade';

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
      CREATE INDEX IF NOT EXISTS idx_history_created ON message_history(created_at);
      CREATE TABLE IF NOT EXISTS settings (
        key TEXT PRIMARY KEY,
        value TEXT NOT NULL
      );
      CREATE TABLE IF NOT EXISTS routing_plans (
        target_uid TEXT NOT NULL,
        target_machine TEXT NOT NULL,
        sequence INTEGER NOT NULL,
        expires_at INTEGER NOT NULL,
        envelope TEXT NOT NULL,
        PRIMARY KEY (target_uid, target_machine)
      );
      CREATE TABLE IF NOT EXISTS routing_reports (
        sequence INTEGER NOT NULL,
        username TEXT NOT NULL,
        machine TEXT NOT NULL,
        status TEXT NOT NULL,
        at INTEGER NOT NULL,
        PRIMARY KEY (sequence, username, machine)
      );
      CREATE TABLE IF NOT EXISTS upgrade_packages (
        version TEXT NOT NULL,
        arch TEXT NOT NULL,
        sha256 TEXT NOT NULL,
        size INTEGER NOT NULL,
        filename TEXT NOT NULL,
        uploaded_at INTEGER NOT NULL,
        PRIMARY KEY (version, arch)
      );
      CREATE TABLE IF NOT EXISTS upgrade_plans (
        arch TEXT NOT NULL,
        target_uid TEXT NOT NULL,
        target_machine TEXT NOT NULL,
        sequence INTEGER NOT NULL,
        expires_at INTEGER NOT NULL,
        envelope TEXT NOT NULL,
        PRIMARY KEY (arch, target_uid, target_machine)
      );
      CREATE TABLE IF NOT EXISTS upgrade_reports (
        sequence INTEGER NOT NULL,
        username TEXT NOT NULL,
        machine TEXT NOT NULL,
        arch TEXT NOT NULL,
        version TEXT NOT NULL,
        sha256 TEXT NOT NULL DEFAULT '',
        status TEXT NOT NULL,
        at INTEGER NOT NULL,
        PRIMARY KEY (sequence, username, machine)
      );
      CREATE TABLE IF NOT EXISTS audit_log (
        id INTEGER PRIMARY KEY AUTOINCREMENT,
        ts INTEGER NOT NULL,
        event TEXT NOT NULL,
        detail TEXT NOT NULL DEFAULT ''
      );
      CREATE INDEX IF NOT EXISTS idx_audit_ts ON audit_log(ts);
    `);
    const reportCols = this.db.prepare('PRAGMA table_info(upgrade_reports)').all() as Array<{ name: string }>;
    if (!reportCols.some(c => c.name === 'sha256')) {
      this.db.exec("ALTER TABLE upgrade_reports ADD COLUMN sha256 TEXT NOT NULL DEFAULT ''");
    }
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

  private routingFloor(): number {
    const floor = Number(this.getSetting('routingSequence') ?? 0);
    if (!Number.isSafeInteger(floor) || floor < 0) throw new Error('invalid stored routing floor');
    return floor;
  }

  raiseRoutingFloor(sequence: number): void {
    this.transaction(() => {
      if (sequence > this.routingFloor()) this.setSetting('routingSequence', String(sequence));
    });
  }

  publishRoutingPlan(make: (sequence: number) => RoutingMigration, now: number): RoutingMigration | null {
    return this.transaction(() => {
      const sequence = Math.max(now, this.routingFloor() + 1);
      if (!Number.isSafeInteger(sequence)) throw new Error('invalid next routing sequence');
      const plan = make(sequence);
      // Keep expired tombstones for one more validity window so a superseded plan cannot reappear.
      this.db.prepare('DELETE FROM routing_plans WHERE expires_at < ?').run(now - 86_400_000);
      const existing = this.db.prepare('SELECT 1 FROM routing_plans WHERE target_uid = ? AND target_machine = ?')
        .get(plan.targetUid, plan.targetMachine);
      if (!existing && Number(this.db.prepare('SELECT COUNT(*) AS n FROM routing_plans').get()?.n) >= 512) return null;
      this.db.prepare(
        'INSERT INTO routing_plans (target_uid, target_machine, sequence, expires_at, envelope) VALUES (?, ?, ?, ?, ?) ' +
        'ON CONFLICT (target_uid, target_machine) DO UPDATE SET sequence=excluded.sequence, expires_at=excluded.expires_at, envelope=excluded.envelope',
      ).run(plan.targetUid, plan.targetMachine, plan.sequence, plan.expiresAt, JSON.stringify(plan));
      this.setSetting('routingSequence', String(sequence));
      return plan;
    });
  }

  activeRoutingPlans(now = Date.now()): RoutingMigration[] {
    return this.db.prepare('SELECT envelope FROM routing_plans WHERE expires_at >= ? ORDER BY sequence DESC LIMIT 512')
      .all(now).map(row => JSON.parse(String(row.envelope)) as RoutingMigration);
  }

  nextRoutingPlan(uid: string, machine: string, now = Date.now()): RoutingMigration | null {
    const row = this.db.prepare(
      "SELECT expires_at, envelope FROM routing_plans WHERE (target_uid = '' OR target_uid = ?) AND " +
      "(target_machine = '' OR target_machine = ?) ORDER BY sequence DESC LIMIT 1",
    ).get(uid, machine);
    return row && Number(row.expires_at) >= now ? JSON.parse(String(row.envelope)) as RoutingMigration : null;
  }

  recordRoutingReport(sequence: number, username: string, machine: string, status: RoutingStatus): void {
    this.transaction(() => {
      this.db.prepare(
        'INSERT INTO routing_reports (sequence, username, machine, status, at) VALUES (?, ?, ?, ?, ?) ' +
        "ON CONFLICT (sequence, username, machine) DO UPDATE SET status=excluded.status, at=excluded.at WHERE routing_reports.status != 'applied'",
      ).run(sequence, username, machine, status, Date.now());
      this.db.exec('DELETE FROM routing_reports WHERE rowid NOT IN (SELECT rowid FROM routing_reports ORDER BY at DESC, rowid DESC LIMIT 300)');
    });
  }

  recentRoutingReports() {
    return this.db.prepare(
      'SELECT sequence, username, machine, status, at FROM routing_reports ORDER BY at DESC, rowid DESC LIMIT 50',
    ).all();
  }

  saveUpgradePackage(pkg: UpgradePackage): void {
    this.db.prepare(
      `INSERT INTO upgrade_packages (version, arch, sha256, size, filename, uploaded_at)
       VALUES (?, ?, ?, ?, ?, ?)
       ON CONFLICT (version, arch) DO UPDATE SET sha256=excluded.sha256, size=excluded.size, filename=excluded.filename, uploaded_at=excluded.uploaded_at`,
    ).run(pkg.version, pkg.arch, pkg.sha256, pkg.size, pkg.filename, pkg.uploadedAt);
  }

  upsertUpgradePackage(pkg: UpgradePackage): { previousSha256ToDelete: string | null } {
    return this.transaction(() => {
      const previous = this.getUpgradePackage(pkg.version, pkg.arch);
      this.saveUpgradePackage(pkg);
      if (!previous || previous.sha256 === pkg.sha256) {
        return { previousSha256ToDelete: null };
      }
      const plans = this.db.prepare('SELECT target_uid, target_machine, envelope FROM upgrade_plans WHERE arch = ?')
        .all(pkg.arch) as Record<string, unknown>[];
      for (const row of plans) {
        try {
          const parsed = JSON.parse(String(row.envelope)) as ClientUpgrade;
          if (parsed.version === pkg.version && parsed.sha256 === previous.sha256) {
            this.db.prepare('DELETE FROM upgrade_plans WHERE arch = ? AND target_uid = ? AND target_machine = ?')
              .run(pkg.arch, String(row.target_uid), String(row.target_machine));
          }
        } catch {
          // ignore malformed row
        }
      }
      const ref = this.db.prepare('SELECT 1 FROM upgrade_packages WHERE sha256 = ? LIMIT 1').get(previous.sha256);
      return { previousSha256ToDelete: ref ? null : previous.sha256 };
    });
  }

  listUpgradePackages(): UpgradePackage[] {
    const rows = this.db.prepare(
      'SELECT version, arch, sha256, size, filename, uploaded_at FROM upgrade_packages ORDER BY uploaded_at DESC, version DESC, arch ASC',
    ).all() as Record<string, unknown>[];
    return rows.map((r) => ({
      version: String(r.version),
      arch: String(r.arch) as UpgradeArch,
      sha256: String(r.sha256),
      size: Number(r.size),
      filename: String(r.filename),
      uploadedAt: Number(r.uploaded_at),
    }));
  }

  getUpgradePackage(version: string, arch: UpgradeArch): UpgradePackage | null {
    const r = this.db.prepare(
      'SELECT version, arch, sha256, size, filename, uploaded_at FROM upgrade_packages WHERE version = ? AND arch = ?',
    ).get(version, arch) as Record<string, unknown> | undefined;
    if (!r) return null;
    return {
      version: String(r.version),
      arch: String(r.arch) as UpgradeArch,
      sha256: String(r.sha256),
      size: Number(r.size),
      filename: String(r.filename),
      uploadedAt: Number(r.uploaded_at),
    };
  }

  listUpgradePackagesByVersion(version: string): UpgradePackage[] {
    const rows = this.db.prepare(
      'SELECT version, arch, sha256, size, filename, uploaded_at FROM upgrade_packages WHERE version = ? ORDER BY arch ASC',
    ).all(version) as Record<string, unknown>[];
    return rows.map((r) => ({
      version: String(r.version),
      arch: String(r.arch) as UpgradeArch,
      sha256: String(r.sha256),
      size: Number(r.size),
      filename: String(r.filename),
      uploadedAt: Number(r.uploaded_at),
    }));
  }

  findUpgradePackageBySha256(sha256: string): UpgradePackage | null {
    const r = this.db.prepare(
      'SELECT version, arch, sha256, size, filename, uploaded_at FROM upgrade_packages WHERE sha256 = ? LIMIT 1',
    ).get(sha256) as Record<string, unknown> | undefined;
    if (!r) return null;
    return {
      version: String(r.version),
      arch: String(r.arch) as UpgradeArch,
      sha256: String(r.sha256),
      size: Number(r.size),
      filename: String(r.filename),
      uploadedAt: Number(r.uploaded_at),
    };
  }

  deleteUpgradePackage(version: string, arch: UpgradeArch): { removed: UpgradePackage | null; stillReferencedSha256: boolean } {
    return this.transaction(() => {
      const removed = this.getUpgradePackage(version, arch);
      if (!removed) return { removed: null, stillReferencedSha256: false };
      this.db.prepare('DELETE FROM upgrade_packages WHERE version = ? AND arch = ?').run(version, arch);
      const plans = this.db.prepare('SELECT target_uid, target_machine, envelope FROM upgrade_plans WHERE arch = ?')
        .all(arch) as Record<string, unknown>[];
      for (const row of plans) {
        try {
          const parsed = JSON.parse(String(row.envelope)) as ClientUpgrade;
          if (parsed.version === version) {
            this.db.prepare('DELETE FROM upgrade_plans WHERE arch = ? AND target_uid = ? AND target_machine = ?')
              .run(arch, String(row.target_uid), String(row.target_machine));
          }
        } catch {
          // ignore malformed row
        }
      }
      const ref = this.db.prepare('SELECT 1 FROM upgrade_packages WHERE sha256 = ? LIMIT 1').get(removed.sha256);
      return { removed, stillReferencedSha256: Boolean(ref) };
    });
  }

  private upgradeFloor(): number {
    const floor = Number(this.getSetting('upgradeSequence') ?? 0);
    if (!Number.isSafeInteger(floor) || floor < 0) throw new Error('invalid stored upgrade floor');
    return floor;
  }

  publishUpgradePlan(make: (sequence: number) => ClientUpgrade, now: number): ClientUpgrade | null {
    const result = this.publishUpgradePlans([make], now);
    return result ? result[0] : null;
  }

  publishUpgradePlans(makers: Array<(sequence: number) => ClientUpgrade>, now: number): ClientUpgrade[] | null {
    if (!makers.length) return [];
    return this.transaction(() => {
      this.db.prepare('DELETE FROM upgrade_plans WHERE expires_at < ?').run(now - 7 * 86_400_000);
      let floor = this.upgradeFloor();
      const plans: ClientUpgrade[] = [];
      for (const make of makers) {
        const sequence = Math.max(now, floor + 1);
        if (!Number.isSafeInteger(sequence)) throw new Error('invalid next upgrade sequence');
        const plan = make(sequence);
        const existing = this.db.prepare(
          'SELECT 1 FROM upgrade_plans WHERE arch = ? AND target_uid = ? AND target_machine = ?',
        ).get(plan.arch, plan.targetUid, plan.targetMachine);
        if (!existing && Number(this.db.prepare('SELECT COUNT(*) AS n FROM upgrade_plans').get()?.n) >= 512) {
          throw new Error('UPGRADE_PLANS_FULL');
        }
        this.db.prepare(
          'INSERT INTO upgrade_plans (arch, target_uid, target_machine, sequence, expires_at, envelope) VALUES (?, ?, ?, ?, ?, ?) ' +
          'ON CONFLICT (arch, target_uid, target_machine) DO UPDATE SET sequence=excluded.sequence, expires_at=excluded.expires_at, envelope=excluded.envelope',
        ).run(plan.arch, plan.targetUid, plan.targetMachine, plan.sequence, plan.expiresAt, JSON.stringify(plan));
        floor = sequence;
        plans.push(plan);
      }
      this.setSetting('upgradeSequence', String(floor));
      return plans;
    });
  }

  activeUpgradePlans(now = Date.now()): ClientUpgrade[] {
    return this.db.prepare('SELECT envelope FROM upgrade_plans WHERE expires_at >= ? ORDER BY sequence DESC LIMIT 512')
      .all(now).map((row) => JSON.parse(String(row.envelope)) as ClientUpgrade);
  }

  cancelUpgradePlans(): number {
    const res = this.db.prepare('DELETE FROM upgrade_plans').run();
    return Number(res.changes);
  }

  nextUpgradePlan(uid: string, machine: string, arch: UpgradeArch, now = Date.now()): ClientUpgrade | null {
    const row = this.db.prepare(
      "SELECT expires_at, envelope FROM upgrade_plans WHERE arch = ? AND (target_uid = '' OR target_uid = ?) AND " +
      "(target_machine = '' OR target_machine = ?) ORDER BY sequence DESC LIMIT 1",
    ).get(arch, uid, machine);
    return row && Number(row.expires_at) >= now ? JSON.parse(String(row.envelope)) as ClientUpgrade : null;
  }

  recordUpgradeReport(sequence: number, username: string, machine: string, arch: string, version: string, status: UpgradeStatus, sha256 = ''): void {
    this.transaction(() => {
      this.db.prepare(
        'INSERT INTO upgrade_reports (sequence, username, machine, arch, version, sha256, status, at) VALUES (?, ?, ?, ?, ?, ?, ?, ?) ' +
        "ON CONFLICT (sequence, username, machine) DO UPDATE SET arch=excluded.arch, version=excluded.version, sha256=excluded.sha256, status=excluded.status, at=excluded.at WHERE upgrade_reports.status != 'applied'",
      ).run(sequence, username, machine, arch, version, sha256, status, Date.now());
      this.db.exec('DELETE FROM upgrade_reports WHERE rowid NOT IN (SELECT rowid FROM upgrade_reports ORDER BY at DESC, rowid DESC LIMIT 300)');
    });
  }

  confirmUpgradeRegistration(username: string, machine: string, arch: UpgradeArch, version: string, binarySha256 = ''): number {
    // A matching version (and template digest when available) confirms a prior handoff, even after plan expiry.
    if (!this.db.prepare(
      "SELECT 1 FROM upgrade_reports WHERE status='staged' AND username=? AND machine=? AND arch=? AND version=? AND (sha256='' OR ?='' OR sha256=?) LIMIT 1",
    ).get(username, machine, arch, version, binarySha256, binarySha256)) return 0;
    return Number(this.db.prepare(
      "UPDATE upgrade_reports SET status='applied', at=? WHERE status='staged' AND username=? AND machine=? AND arch=? AND version=? AND (sha256='' OR ?='' OR sha256=?)",
    ).run(Date.now(), username, machine, arch, version, binarySha256, binarySha256).changes);
  }

  recentUpgradeReports() {
    return this.db.prepare(
      'SELECT sequence, username, machine, arch, version, status, at FROM upgrade_reports ORDER BY at DESC, rowid DESC LIMIT 50',
    ).all();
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
                 ORDER BY created_at DESC, rowid DESC LIMIT ?`;
    const limit = opts.limit ?? 100;
    params.push(Number.isSafeInteger(limit) && limit > 0 ? Math.min(limit, 500) : 100);
    return this.db.prepare(sql).all(...(params as never[])) as Record<string, unknown>[];
  }

  /** 清理 retentionDays 天之前的推送记录，返回删除条数。 */
  cleanupHistory(retentionDays: number): number {
    if (!retentionDays || retentionDays <= 0) return 0;
    const cutoff = Date.now() - retentionDays * 86400_000;
    const res = this.db.prepare(`DELETE FROM message_history WHERE created_at < ? AND NOT EXISTS (SELECT 1 FROM messages WHERE messages.id = message_history.id)`).run(cutoff);
    return Number(res.changes);
  }

  getSetting(key: string): string | null {
    const row = this.db.prepare(`SELECT value FROM settings WHERE key = ?`).get(key) as { value: string } | undefined;
    return row ? row.value : null;
  }

  setSetting(key: string, value: string): void {
    this.db.prepare(`INSERT OR REPLACE INTO settings (key, value) VALUES (?, ?)`).run(key, value);
  }

  cleanupAudit(days = 90): number {
    return Number(this.db.prepare('DELETE FROM audit_log WHERE ts < ?').run(Date.now() - days * 86400_000).changes);
  }

  rejectOversize(id: string): void {
    this.transaction(() => {
      this.db.prepare('DELETE FROM messages WHERE id = ?').run(id);
      this.db.prepare("UPDATE message_history SET status = 'oversize' WHERE id = ?").run(id);
      this.audit('oversize', id);
    });
  }

  audit(event: string, detail: string): void {
    this.db.prepare(`INSERT INTO audit_log (ts, event, detail) VALUES (?, ?, ?)`).run(Date.now(), event, detail);
  }

  close(): void {
    this.db.close();
  }
}
