export type NotificationSettings = { durationSec: number; sound: boolean };
export type NotificationPolicy = { revision: number; preferences: NotificationSettings | null };

export const EMPTY_NOTIFICATION_POLICY: NotificationPolicy = { revision: 1, preferences: null };
export const MAX_POLICY_REVISION = 2147483647;

export function parsePreferences(value: unknown): NotificationSettings | null | undefined {
  if (value === null) return null;
  if (!value || typeof value !== 'object' || Object.keys(value).length !== 2) return undefined;
  const { durationSec, sound } = value as Record<string, unknown>;
  if (typeof durationSec !== 'number' || !Number.isInteger(durationSec) || durationSec < 3 || durationSec > 60 ||
      typeof sound !== 'boolean') return undefined;
  return { durationSec, sound };
}

export function readNotificationPolicy(storageValue: string | null): NotificationPolicy {
  if (storageValue === null) return EMPTY_NOTIFICATION_POLICY;
  try {
    const { revision, preferences } = JSON.parse(storageValue);
    const settings = parsePreferences(preferences);
    if (settings !== undefined && Number.isInteger(revision) && revision > 0 && revision <= MAX_POLICY_REVISION)
      return { revision, preferences: settings };
  } catch { /* 无效的保存记录不在客户端上应用 */ }
  return EMPTY_NOTIFICATION_POLICY;
}
