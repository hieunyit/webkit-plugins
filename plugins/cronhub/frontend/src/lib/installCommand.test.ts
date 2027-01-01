/// <reference types="vitest/globals" />
import fixture from '../testing/installCommands.json';
import { buildInstallCommand, resolveOrigin, type InstallCommandInput } from './installCommand';

const PIN = '4a7d'.repeat(16);
const base: InstallCommandInput = {
  downloader: 'curl',
  origin: 'https://cronhub.example.com',
  token: `wken_${'A'.repeat(43)}`,
  runnerId: '1b0e4f2a-1111-4222-8333-444455556666',
  groupId: '7c41aaaa-1111-4222-8333-444455556666',
  env: 'prod',
  reenroll: false,
};
const ARGS = `--token wken_${'A'.repeat(43)} --runner 1b0e4f2a-1111-4222-8333-444455556666 --group 7c41aaaa-1111-4222-8333-444455556666 --env prod`;
const CHECK = `[ "$(sed '/^-----/d' "$t" | base64 -d | sha256sum | cut -c1-64)" = ${PIN} ]`;

describe('buildInstallCommand exact strings', () => {
  it('curl, trusted certificate', () => {
    expect(buildInstallCommand(base)).toBe(`s=$(mktemp) && curl -fsSL https://cronhub.example.com/api/v1/cronhub/install.sh -o "$s" && sudo sh "$s" --url https://cronhub.example.com ${ARGS}`);
  });
  it('wget, trusted certificate', () => {
    expect(buildInstallCommand({ ...base, downloader: 'wget' })).toBe(`s=$(mktemp) && wget -q -O "$s" https://cronhub.example.com/api/v1/cronhub/install.sh && sudo sh "$s" --url https://cronhub.example.com ${ARGS}`);
  });
  it('curl, pinned: ca.pem with -k, inline check, then install.sh with --cacert, no rm', () => {
    const o = 'https://cronhub.example:8443';
    expect(buildInstallCommand({ ...base, origin: o, caSha256: PIN })).toBe(
      `t=$(mktemp) && s=$(mktemp) && curl -fsSLk ${o}/api/v1/cronhub/install/ca.pem -o "$t" && ${CHECK} && curl -fsSL --cacert "$t" ${o}/api/v1/cronhub/install.sh -o "$s" && sudo sh "$s" --url ${o} --ca-sha256 ${PIN} ${ARGS}`,
    );
  });
  it('wget, pinned', () => {
    const o = 'https://cronhub.example:8443';
    expect(buildInstallCommand({ ...base, origin: o, caSha256: PIN, downloader: 'wget' })).toBe(
      `t=$(mktemp) && s=$(mktemp) && wget -q --no-check-certificate -O "$t" ${o}/api/v1/cronhub/install/ca.pem && ${CHECK} && wget -q --ca-certificate="$t" -O "$s" ${o}/api/v1/cronhub/install.sh && sudo sh "$s" --url ${o} --ca-sha256 ${PIN} ${ARGS}`,
    );
  });
  it('adds --reenroll last, only when asked', () => {
    expect(buildInstallCommand({ ...base, reenroll: true })).toMatch(/ --env prod --reenroll$/);
    expect(buildInstallCommand(base)).not.toContain('--reenroll');
  });
  it('never has a trailing rm and fetches only ca.pem without verification', () => {
    for (const downloader of ['curl', 'wget'] as const) {
      const c = buildInstallCommand({ ...base, caSha256: PIN, downloader })!;
      expect(c).not.toMatch(/;|\brm\b|\| sudo/); // no pipe into sudo: a failed download must stop the chain
      expect(c.match(/-fsSLk|--no-check-certificate/g)).toHaveLength(1);
      expect(c.indexOf('ca.pem')).toBeLessThan(c.indexOf('install.sh'));
    }
  });
  it('uses the pin exactly as given and never a colon-separated one', () => {
    expect(buildInstallCommand({ ...base, caSha256: PIN })).toContain(`--ca-sha256 ${PIN}`);
    expect(buildInstallCommand({ ...base, caSha256: PIN.replace(/(..)/g, '$1:').slice(0, -1) })).toBeNull();
    expect(buildInstallCommand({ ...base, caSha256: PIN.toUpperCase() })).toBeNull();
  });
});

describe('buildInstallCommand quoting: a value that is not strictly valid gives no command', () => {
  const evil = ['x; rm -rf /', 'a b', "a'b", 'a"b', '$(id)', '`id`', 'a|b', 'a&b', 'a\nb', 'a>b', ''];
  it.each(evil)('refuses %j in every argument', (v) => {
    for (const k of ['token', 'runnerId', 'groupId', 'env', 'origin'] as const) expect(buildInstallCommand({ ...base, [k]: v })).toBeNull();
    expect(buildInstallCommand({ ...base, caSha256: v === '' ? 'z' : v })).toBeNull();
  });
  it('refuses origins that are not a bare https origin', () => {
    for (const o of ['http://h', 'https://h/path', 'https://u@h', 'https://h?x=1', 'https://h:99999999', 'https://[::1]', 'https://h h', 'https://h;id', 'https://-'.concat('\n')]) {
      expect(buildInstallCommand({ ...base, origin: o })).toBeNull();
    }
  });
  it('refuses a token of the wrong shape', () => {
    expect(buildInstallCommand({ ...base, token: 'wken_short' })).toBeNull();
    expect(buildInstallCommand({ ...base, token: `tok_${'A'.repeat(43)}` })).toBeNull();
  });
});

describe('resolveOrigin', () => {
  it('prefers the server origin, else the page origin only when it is https', () => {
    expect(resolveOrigin('https://a.example', 'https://page.example')).toBe('https://a.example');
    expect(resolveOrigin(undefined, 'https://page.example')).toBe('https://page.example');
    expect(resolveOrigin('', 'http://page.example')).toBe('');
    expect(resolveOrigin(undefined, undefined)).toBe('');
  });
  it('does not fall back to the page when the server origin is present but invalid', () => {
    expect(resolveOrigin('https://a.example/x', 'https://page.example')).toBe('');
  });
});

// The same strings are run by a real shell in backend/install_command_test.go (sh -n, and with stubbed curl/wget/sudo).
describe('the shared command fixture', () => {
  const input = { ...base, origin: fixture.origin, token: fixture.token, runnerId: fixture.runner, groupId: fixture.group, env: fixture.env };
  it.each([
    ['curl', 'curl', false],
    ['wget', 'wget', false],
    ['curlPinned', 'curl', true],
    ['wgetPinned', 'wget', true],
    ['curlPinnedReenroll', 'curl', true],
  ] as const)('%s', (name, downloader, pinned) => {
    expect(buildInstallCommand({ ...input, downloader, caSha256: pinned ? fixture.pin : undefined, reenroll: name.endsWith('Reenroll') })).toBe(fixture.commands[name]);
  });
});
