import { promisify } from 'node:util';
import * as crypto from 'node:crypto';
import * as fs from 'node:fs';
import * as path from 'node:path';

const derive = promisify(crypto.scrypt);

interface AdminRecord {
  salt: string;
  hash: string;
  mustChange: boolean;
}

export const INITIAL_PASSWORD_FILE = '管理员初始密码.txt';

/**
 * 管理员密码管理：
 * - 首次启动随机生成密码，写入 data/管理员初始密码.txt，标记 mustChange
 * - 登录后强制修改，修改成功自动删除 txt
 * - 密码以 scrypt 哈希存储于 data/admin.json，不存明文
 */
export class AdminAuth {
  private file: string;
  private txtPath: string;
  private record: AdminRecord;
  private sessions = new Map<string, number>();
  readonly generatedInitialPassword: boolean;

  constructor(dataDir: string) {
    fs.mkdirSync(dataDir, { recursive: true });
    this.file = path.join(dataDir, 'admin.json');
    this.txtPath = path.join(dataDir, INITIAL_PASSWORD_FILE);
    if (fs.existsSync(this.file)) {
      this.record = JSON.parse(fs.readFileSync(this.file, 'utf8')) as AdminRecord;
      this.generatedInitialPassword = false;
    } else {
      const password = crypto.randomBytes(12).toString('base64url');
      this.record = { ...hashPassword(password), mustChange: true };
      this.save();
      fs.writeFileSync(
        this.txtPath,
        `DeskPing 网关管理员初始密码：${password}\n\n` +
          `请打开网关管理界面 /admin 登录，系统会强制要求修改密码，\n` +
          `修改成功后本文件会自动删除。\n`,
        { encoding: 'utf8', mode: 0o600 },
      );
      this.generatedInitialPassword = true;
    }
  }

  get mustChange(): boolean {
    return this.record.mustChange;
  }

  get initialPasswordPath(): string {
    return this.txtPath;
  }

  private save(record = this.record): void {
    fs.writeFileSync(this.file, JSON.stringify(record, null, 2), { encoding: 'utf8', mode: 0o600 });
  }

  private async matches(password: string, record: AdminRecord): Promise<boolean> {
    const hash = await derive(password, record.salt, 64) as Buffer;
    const expected = Buffer.from(record.hash, 'hex');
    return hash.length === expected.length && crypto.timingSafeEqual(hash, expected);
  }

  async login(password: string): Promise<{ token: string; mustChange: boolean } | null> {
    const record = this.record;
    if (!await this.matches(password, record) || record !== this.record) return null;
    for (const [key, expiry] of this.sessions) if (expiry <= Date.now()) this.sessions.delete(key);
    const token = crypto.randomBytes(32).toString('base64url');
    this.sessions.set(token, Date.now() + 12 * 3600_000);
    return { token, mustChange: this.record.mustChange };
  }

  checkToken(token: string | undefined): boolean {
    if (!token) return false;
    const exp = this.sessions.get(token);
    if (!exp || exp < Date.now()) {
      this.sessions.delete(token);
      return false;
    }
    return true;
  }

  logout(token: string): void {
    this.sessions.delete(token);
  }

  async changePassword(newPassword: string, activeToken?: string): Promise<'same' | 'stale' | 'ok'> {
    const record = this.record;
    if (await this.matches(newPassword, record)) return 'same';
    const salt = crypto.randomBytes(16).toString('hex');
    const hash = (await derive(newPassword, salt, 64) as Buffer).toString('hex');
    if (record !== this.record || (activeToken !== undefined && !this.checkToken(activeToken))) return 'stale';
    const next = { salt, hash, mustChange: false };
    this.save(next);
    this.record = next;
    for (const token of this.sessions.keys()) {
      if (token !== activeToken) this.sessions.delete(token);
    }
    try {
      if (fs.existsSync(this.txtPath)) fs.unlinkSync(this.txtPath);
    } catch {
      /* 删除失败不阻塞改密，日志由调用方记录 */
    }
    return 'ok';
  }
}

function hashPassword(password: string, salt = crypto.randomBytes(16).toString('hex')): { salt: string; hash: string } {
  const hash = crypto.scryptSync(password, salt, 64).toString('hex');
  return { salt, hash };
}
