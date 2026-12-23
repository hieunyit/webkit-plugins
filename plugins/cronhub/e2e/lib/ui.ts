import { expect, type Browser, type BrowserContext, type Page } from '@playwright/test';
import { readFixtures, returnRecoveryCode, storagePath, takeRecoveryCode, type Who } from './state';
import { totpBase32 } from './totp';
import { existsSync } from 'node:fs';

export async function newContext(browser: Browser, who?: Who): Promise<BrowserContext> {
  const context = await browser.newContext({
    ignoreHTTPSErrors: true,
    locale: 'en-US',
    storageState: who && existsSync(storagePath(who)) ? storagePath(who) : undefined,
  });
  // The shell caches the locale locally; the user preference (set in setup) is the server-side source of truth.
  await context.addInitScript(() => window.localStorage.setItem('wk.locale', 'en'));
  return context;
}

/** Password + MFA through the real sign-in screens. `recovery` uses a one-use recovery code instead of TOTP. */
export async function signIn(page: Page, who: Who, mfa: 'totp' | 'recovery'): Promise<void> {
  const person = readFixtures().people[who];
  await page.goto('/cronhub');
  await expect(page).toHaveURL(/\/login/);
  await page.getByLabel('Email').fill(person.email);
  await page.getByLabel('Password').first().fill(person.password);
  await page.getByRole('button', { name: 'Continue' }).click();
  await expect(page).toHaveURL(/\/login\/mfa/);
  if (mfa === 'recovery') {
    await page.getByRole('button', { name: 'Use recovery code' }).click();
    await page.getByRole('textbox').first().fill(takeRecoveryCode(who));
  } else {
    // Enrollment confirmed the current 30 s step during setup; the next step's code is accepted (window +-1) and is
    // never a replay of it.
    await page.getByLabel('Digit 1 of 6').click();
    await page.keyboard.type(totpBase32(person.totpSecret, Date.now(), 1));
  }
  await page.getByRole('button', { name: 'Verify', exact: true }).click();
  await expect(page).toHaveURL(/^[^?]*\/cronhub/);
}

/**
 * Makes sure the page's session is elevated for at least a few more minutes, which CronHub writes require (human_tx).
 * An elevated session is only opened when needed, with a one-use recovery code instead of a TOTP code, so no 30 s step
 * is ever waited for and the re-authentication rate limit (5 per 15 minutes) is not burnt. The app would also open its
 * re-verification dialog on a 403; doing this up front keeps each test's assertions about the product's answer.
 */
export async function elevate(page: Page, who: Who): Promise<void> {
  const code = takeRecoveryCode(who);
  const status = await page.evaluate(async (recovery) => {
    const session = (await (await fetch('/api/v1/auth/sessions/current')).json()) as { csrf_token: string; elevated_until?: string };
    if (session.elevated_until && Date.parse(session.elevated_until) - Date.now() > 4 * 60_000) return 0;
    const r = await fetch('/api/v1/auth/sessions/current:reauthenticate', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', 'Csrf-Token': session.csrf_token },
      body: JSON.stringify({ recovery_code: recovery }),
    });
    return r.status;
  }, code);
  // Status 0 means the session was still elevated and the code was not sent: hand it back.
  if (status === 0) returnRecoveryCode(who, code);
  else expect(status).toBe(200);
}

/** Selects the CronHub workspace (the group scope); every CronHub list and write is scoped to it. */
export async function selectWorkspace(page: Page, name: string): Promise<void> {
  const picker = page.getByLabel('Workspace');
  await expect(picker).toBeVisible();
  await picker.selectOption({ label: name });
}
