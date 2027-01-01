/// <reference types="vitest/globals" />
import en from '../i18n/en.json';
import vi_ from '../i18n/vi.json';

const keys = (o: unknown, prefix = ''): string[] =>
  Object.entries(o as Record<string, unknown>).flatMap(([k, v]) => (v && typeof v === 'object' ? keys(v, `${prefix}${k}.`) : [`${prefix}${k}`]));
const placeholders = (s: string) => [...s.matchAll(/{{\s*(\w+)\s*}}/g)].map((m) => m[1]!).sort();
const flat = (o: unknown, prefix = ''): Record<string, string> =>
  Object.fromEntries(Object.entries(o as Record<string, unknown>).flatMap(([k, v]) => (v && typeof v === 'object' ? Object.entries(flat(v, `${prefix}${k}.`)) : [[`${prefix}${k}`, String(v)]])));

describe('cronhub i18n bundles', () => {
  it('have the same keys in vi and en, scripts included', () => {
    expect(keys(vi_).sort()).toEqual(keys(en).sort());
    expect(keys(en).filter((k) => k.startsWith('script.')).length).toBeGreaterThan(60);
  });
  it('use the same interpolation variables in both languages', () => {
    const a = flat(en);
    const b = flat(vi_);
    for (const k of Object.keys(a)) expect([k, placeholders(b[k] ?? '')]).toEqual([k, placeholders(a[k]!)]);
  });
  it('carry every install dialog string in both languages', () => {
    for (const k of ['installCommand', 'copyCommand', 'commandCopied', 'installExpiresIn', 'installExpired', 'installWarning', 'installFingerprint', 'installDownloader', 'installDisabled', 'installUnavailable', 'installManual', 'installCaInvalid', 'installOriginInvalid', 'installNoOrigin', 'installInvalid', 'installNoContext', 'installWrongPin'] as const) {
      expect([k, en.runner[k].length > 0]).toEqual([k, true]);
      expect([k, vi_.runner[k].length > 0]).toEqual([k, true]);
    }
  });
  it('have no empty text', () => {
    for (const bundle of [en, vi_]) for (const [k, v] of Object.entries(flat(bundle))) expect([k, v.trim().length > 0]).toEqual([k, true]);
  });
  it('label the root_new_digest incident in both languages', () => {
    expect(vi_.incident.kind.root_new_digest).toBe('Mã mới chạy với quyền root');
    expect(en.incident.kind.root_new_digest).toBe('New code started as root');
  });
  it('label the runner_launcher_unavailable incident in both languages', () => {
    expect(vi_.incident.kind.runner_launcher_unavailable).toBe('Runner thiếu trình khởi chạy tác vụ');
    expect(en.incident.kind.runner_launcher_unavailable).toBe('Runner task launcher unavailable');
  });
  it('label the runner_root_withheld incident and every cause in both languages', () => {
    expect(vi_.incident.kind.runner_root_withheld).toBe('Runner không nhận việc chạy với quyền root');
    expect(en.incident.kind.runner_root_withheld).toBe('Runner withholds root work');
    for (const k of ['memory_cap_unknown', 'deny_root', 'root_dir_refused', 'root_off'] as const) {
      expect(en.incident.cause[k].length).toBeGreaterThan(0);
      expect(vi_.incident.cause[k].length).toBeGreaterThan(0);
    }
    expect(en.incident.fields.cause).toBe('Cause');
    expect(vi_.incident.fields.cause).toBe('Nguyên nhân');
  });
  it('label every attempt reason, config_refused included, in both languages', () => {
    for (const k of ['kill_switch', 'draining', 'launcher_unavailable', 'config_refused'] as const) {
      expect(en.reason[k].length).toBeGreaterThan(0);
      expect(vi_.reason[k].length).toBeGreaterThan(0);
    }
    expect(en.reason.config_refused).toBe("Refused by the machine's account and directory checks");
    expect(vi_.reason.config_refused).toBe('Bị kiểm tra tài khoản và thư mục của máy từ chối');
  });
});
