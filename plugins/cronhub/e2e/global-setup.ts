// Seeds the suite through Webkit's own APIs, as an operator would: invitations -> password -> MFA enrollment for three
// humans, then (as the elevated admin) a CronHub group (the scope), custom roles, role bindings and service accounts.
// Nothing here touches the database directly. Output: .state/fixtures.json (never committed).
import { rmSync } from 'node:fs';
import { ApiSession } from './lib/api';
import { required } from './lib/env';
import { STATE_DIR, writeFixtures, type Fixtures, type Person, type Who } from './lib/state';
import { totpBase32 } from './lib/totp';

const PASSWORD = 'E2e-Passw0rd-12345';
const SCOPE_KIND = 'cronhub_group';
// Only for re-running against a kept stack; scripts/e2e.sh always starts from an empty database.
const SFX = process.env.E2E_SUFFIX ? `-${process.env.E2E_SUFFIX}` : '';

async function enroll(who: Who, inviteUrl: string): Promise<{ person: Person; session: ApiSession }> {
  const token = inviteUrl.split('/').pop();
  if (!token) throw new Error(`E2E_INVITE_${who.toUpperCase()} is not an invitation URL`);
  const name = `E2E ${who}`;
  const s = new ApiSession();
  await s.ok('POST', '/auth/invitation-acceptances', { token, password: PASSWORD, name });
  const mfa = await s.ok('POST', '/auth/sessions/current:enrollMfa', {});
  const done = await s.ok('POST', '/auth/sessions/current:confirmMfa', { code: totpBase32(mfa.secret) });
  const me = await s.ok('GET', '/me');
  // The pages are asserted in English; the server-side preference wins over the browser cache after sign-in.
  await s.request('PATCH', '/me', { locale: 'en' }, { 'content-type': 'application/merge-patch+json', 'if-match': `"v${me.version}"` });
  return {
    session: s,
    person: { who, email: me.email, name, userId: me.id, password: PASSWORD, totpSecret: mfa.secret, recoveryCodes: done.recovery_codes },
  };
}

export default async function globalSetup(): Promise<void> {
  rmSync(STATE_DIR, { recursive: true, force: true });
  const admin = await enroll('admin', required('E2E_INVITE_ADMIN'));
  const reviewer = await enroll('reviewer', required('E2E_INVITE_REVIEWER'));
  const limited = await enroll('limited', required('E2E_INVITE_LIMITED'));

  // Step-up for the fixture session (15 minutes). A recovery code keeps TOTP steps free for the UI sign-in.
  const adminCode = admin.person.recoveryCodes.shift()!;
  await admin.session.ok('POST', '/auth/sessions/current:reauthenticate', { recovery_code: adminCode });

  const api = admin.session;
  const group = await api.ok('POST', '/groups', { name: `E2E CronHub group${SFX}` });
  const scope = { module: 'cronhub', type: SCOPE_KIND, id: group.id };
  const role = async (name: string, permissions: string[]) => (await api.ok('POST', '/roles', { name, permissions })).id as string;
  const bind = (subject_type: string, subject_id: string, role_id: string) =>
    api.ok('POST', '/role-bindings', { subject_type, subject_id, role_id, scope });

  // Super admin (the invited admin) can do everything; the other roles are deliberately narrow. Like real users of the
  // plugin, the two humans hold their narrow roles on the workspace group only (nothing system-wide), so every UI and
  // API case also proves that a workspace-bound role works. The runner identity must be scoped as well.
  const reviewerRole = await role(`E2E CronHub reviewer${SFX}`, ['cronhub:read', 'cronhub:approve', 'cronhub:publish']);
  const operatorRole = await role(`E2E CronHub operator${SFX}`, ['cronhub:read', 'cronhub:run']);
  // Can read logs but not download them: proves the two permissions are separate (tests/03).
  const logReaderRole = await role(`E2E CronHub log reader${SFX}`, ['cronhub:logs']);
  const runnerRole = await role(`E2E CronHub runner identity${SFX}`, ['cronhub:runner']);
  await bind('user', reviewer.person.userId, reviewerRole);
  await bind('user', reviewer.person.userId, logReaderRole);
  await bind('user', limited.person.userId, operatorRole);
  // `create-admin` makes every invited user a global Super admin. Only the admin stays one; the other two must hold
  // exactly the narrow role above or the permission assertions would be vacuous.
  const superAdmin = '01900000-0000-7000-8000-000000000001';
  for (const p of [reviewer.person, limited.person]) {
    const bindings = await api.ok('GET', `/role-bindings?subject_type=user&subject_id=${p.userId}`);
    for (const b of bindings.items.filter((x: { role_id: string }) => x.role_id === superAdmin)) {
      await api.ok('DELETE', `/role-bindings/${b.id}`, undefined, { 'if-match': `"v${b.version}"` });
    }
  }

  // The runner's identity is a service account owned by the human who enrolls it; core refuses anyone else's account.
  const sa = async (name: string, owner: Person) => {
    const created = await api.ok('POST', '/service-accounts', { name, owner_user_id: owner.userId });
    await bind('service_account', created.id, runnerRole);
    return { id: created.id as string, name };
  };
  const serviceAccounts = { admin: await sa(`e2e-runner-sa-admin${SFX}`, admin.person), reviewer: await sa(`e2e-runner-sa-reviewer${SFX}`, reviewer.person) };

  const fixtures: Fixtures = {
    people: { admin: admin.person, reviewer: reviewer.person, limited: limited.person },
    group: { id: group.id, name: group.name },
    serviceAccounts,
    adminSession: { cookie: api.cookie, csrf: api.csrf },
  };
  writeFixtures(fixtures);
}
