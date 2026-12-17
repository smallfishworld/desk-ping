import { EventEmitter } from 'node:events';
import * as fs from 'node:fs';
import * as path from 'node:path';

export interface LogEntry {
  ts: number;
  level: 'info' | 'warn' | 'error';
  text: string;
}

/** 网关日志：按天写文件持久化 + 内存环形缓冲 + 事件流（供管理界面 SSE 实时查看）。 */
export class Logger extends EventEmitter {
  private logDir: string;
  private buffer: LogEntry[] = [];
  private readonly maxBuffer = 500;

  constructor(dataDir: string) {
    super();
    this.logDir = path.join(dataDir, 'logs');
    fs.mkdirSync(this.logDir, { recursive: true });
  }

  private fileFor(date: Date): string {
    const d = date.toISOString().slice(0, 10);
    return path.join(this.logDir, `gateway-${d}.log`);
  }

  log(level: LogEntry['level'], text: string): void {
    const entry: LogEntry = { ts: Date.now(), level, text };
    this.buffer.push(entry);
    if (this.buffer.length > this.maxBuffer) this.buffer.shift();
    const line = `${new Date(entry.ts).toISOString()} [${level.toUpperCase()}] ${text}\n`;
    try {
      fs.appendFileSync(this.fileFor(new Date(entry.ts)), line);
    } catch {
      /* 日志写失败不影响主流程 */
    }
    if (level === 'error') console.error(line.trimEnd());
    else console.log(line.trimEnd());
    this.emit('entry', entry);
  }

  info(text: string): void {
    this.log('info', text);
  }
  warn(text: string): void {
    this.log('warn', text);
  }
  error(text: string): void {
    this.log('error', text);
  }

  recent(limit = 200): LogEntry[] {
    return this.buffer.slice(-limit);
  }

  /** 清理 retentionDays 天之前的日志文件，返回删除文件数。 */
  cleanup(retentionDays: number): number {
    if (!retentionDays || retentionDays <= 0) return 0;
    const cutoff = Date.now() - retentionDays * 86400_000;
    let removed = 0;
    for (const name of fs.readdirSync(this.logDir)) {
      const m = name.match(/^gateway-(\d{4}-\d{2}-\d{2})\.log$/);
      if (!m) continue;
      if (new Date(m[1] + 'T00:00:00Z').getTime() < cutoff) {
        try {
          fs.unlinkSync(path.join(this.logDir, name));
          removed++;
        } catch {
          /* ignore */
        }
      }
    }
    return removed;
  }
}
