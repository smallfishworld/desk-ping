import * as crypto from 'node:crypto';
import * as fs from 'node:fs';
import * as path from 'node:path';
import type { UpgradeArch } from './protocol';
import { isSha256Hex } from './signed-routing';

export const MAX_UPGRADE_BYTES = 32 * 1024 * 1024;
export const DEFAULT_SLOT_MARKER = Buffer.from(
  'DeskPingNative:OfflineDefaults:3:////////' + '.'.repeat(1024),
  'ascii',
);

export interface UpgradePackage {
  version: string;
  arch: UpgradeArch;
  sha256: string;
  size: number;
  filename: string;
  uploadedAt: number;
}

export type InspectUpgradeResult =
  | { ok: true; arch: UpgradeArch; sha256: string; size: number }
  | { ok: false; error: string };

/**
 * 验证上传的通用版 DeskPingNative.exe（PE 头、CPU 架构、未内嵌 Authenticode 签名、含唯一空白 v3 配置槽）。
 */
export function inspectUpgradeBinary(data: Buffer): InspectUpgradeResult {
  if (data.length < 64 || data.length > MAX_UPGRADE_BYTES) {
    return { ok: false, error: '文件大小不符合 DeskPing 客户端要求（须 ≤ 32 MiB）' };
  }
  if (data[0] !== 0x4d || data[1] !== 0x5a) {
    return { ok: false, error: '请选择有效的 Windows EXE 文件（缺少 MZ 头）' };
  }
  const offset = data.readUInt32LE(60);
  if (offset + 24 > data.length || !data.subarray(offset, offset + 4).equals(Buffer.from('PE\0\0', 'ascii'))) {
    return { ok: false, error: '文件不是有效的 PE 可执行程序' };
  }
  const machine = data.readUInt16LE(offset + 4);
  const optSize = data.readUInt16LE(offset + 20);
  const start = offset + 24;
  if (optSize < 2 || start + optSize > data.length) {
    return { ok: false, error: 'PE 可选头无效' };
  }
  const magic = data.readUInt16LE(start);
  let arch: UpgradeArch;
  let directories: number;
  if (machine === 0x014c && magic === 0x010b) {
    arch = '386';
    directories = 96;
  } else if (machine === 0x8664 && magic === 0x020b) {
    arch = 'amd64';
    directories = 112;
  } else {
    return { ok: false, error: '不支持的 CPU 架构（仅支持 Windows x64/amd64 或 x86/386）' };
  }
  if (optSize < directories + 40 || data.readUInt32LE(start + directories - 4) < 5) {
    return { ok: false, error: 'PE 数据目录不完整' };
  }
  if (!data.subarray(start + directories + 32, start + directories + 40).equals(Buffer.alloc(8))) {
    return { ok: false, error: '暂不支持已携带 Authenticode 签名的 EXE，请上传未配置的通用版 DeskPingNative.exe' };
  }
  const firstSlot = data.indexOf(DEFAULT_SLOT_MARKER);
  if (firstSlot < 0 || data.indexOf(DEFAULT_SLOT_MARKER, firstSlot + DEFAULT_SLOT_MARKER.length) >= 0) {
    return { ok: false, error: '未找到唯一的空白 v3 配置槽，请确认上传的是未配置的通用版 DeskPingNative.exe' };
  }
  const sha256 = crypto.createHash('sha256').update(data).digest('hex');
  return { ok: true, arch, sha256, size: data.length };
}

export class UpgradeStorage {
  private readonly dir: string;

  constructor(dataDir: string) {
    this.dir = path.join(dataDir, 'upgrades');
  }

  save(sha256: string, data: Buffer): string {
    if (!isSha256Hex(sha256)) throw new Error('invalid sha256');
    fs.mkdirSync(this.dir, { recursive: true });
    const target = path.join(this.dir, `${sha256}.exe`);
    if (fs.existsSync(target)) return target;
    const temp = path.join(this.dir, `.${sha256}.${crypto.randomUUID()}.tmp`);
    try {
      const fd = fs.openSync(temp, 'wx', 0o600);
      try {
        fs.writeFileSync(fd, data);
        fs.fsyncSync(fd);
      } finally {
        fs.closeSync(fd);
      }
      fs.renameSync(temp, target);
      return target;
    } finally {
      fs.rmSync(temp, { force: true });
    }
  }

  filePath(sha256: string): string | null {
    if (!isSha256Hex(sha256)) return null;
    const target = path.join(this.dir, `${sha256}.exe`);
    try {
      const stat = fs.lstatSync(target);
      return stat.isFile() ? target : null;
    } catch {
      return null;
    }
  }

  cleanupUnreferenced(referenced: ReadonlySet<string>, now = Date.now()): number {
    if (!fs.existsSync(this.dir)) return 0;
    let removed = 0;
    for (const name of fs.readdirSync(this.dir)) {
      const sha = name.match(/^([a-f0-9]{64})\.exe$/)?.[1];
      const temp = /^\.[a-f0-9]{64}\.[a-f0-9-]{36}\.tmp$/.test(name);
      if ((!sha && !temp) || (sha && referenced.has(sha))) continue;
      const file = path.join(this.dir, name);
      try {
        const stat = fs.lstatSync(file);
        // Grace period protects a newly staged file during an interrupted upload.
        if (!stat.isFile() || now - stat.mtimeMs < 3600_000) continue;
        fs.rmSync(file);
        removed++;
      } catch {
        // An open file on Windows can be retried on the next maintenance pass.
      }
    }
    return removed;
  }

  remove(sha256: string): void {
    if (!isSha256Hex(sha256)) return;
    fs.rmSync(path.join(this.dir, `${sha256}.exe`), { force: true });
  }
}
