import { useEffect, useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Alert, Button, Dialog, Input, useToast } from '@hieunyit/webkit-ui';
import { useInstallInfo } from '../hooks/useInstallInfo';
import type { EnrollmentContext } from '../hooks/useEnrollmentToken';
import { buildInstallCommand, resolveOrigin, type Downloader } from '../lib/installCommand';
import { useScopeId } from '../lib/scope';

/** The clock of the countdown: re-read every second while a token with an expiry is shown. */
function useNow(active: boolean): number {
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    if (!active) return undefined;
    setNow(Date.now());
    const id = setInterval(() => setNow(Date.now()), 1000);
    return () => clearInterval(id);
  }, [active]);
  return now;
}

const clock = (ms: number): string => {
  const s = Math.max(0, Math.ceil(ms / 1000));
  return `${String(Math.floor(s / 60)).padStart(2, '0')}:${String(s % 60).padStart(2, '0')}`;
};

/**
 * Shows an enrollment token exactly once, with the one-line install command built from it. It can only be dismissed
 * explicitly (no click-away loss without the warning being seen first) and the caller clears the token on close, which
 * removes the token and the command from the DOM. When the server replayed the request without a token (`replayed`),
 * it only explains that the token was already shown once; it never opens with an empty value and never builds a command.
 */
export function EnrollmentTokenDialog({ token, replayed = false, context, onClose }: { token: string; replayed?: boolean; context?: EnrollmentContext; onClose: () => void }) {
  const { t } = useTranslation('cronhub');
  const { toast } = useToast();
  const scopeId = useScopeId();
  const [copied, setCopied] = useState(false);
  const [downloader, setDownloader] = useState<Downloader>('curl');
  useEffect(() => setCopied(false), [token]);
  const info = useInstallInfo(scopeId, token !== '');
  const i = info.data?.available ? info.data : undefined;

  const expiresMs = context?.expiresAt ? Date.parse(context.expiresAt) : NaN;
  const now = useNow(token !== '' && !Number.isNaN(expiresMs));
  const remaining = Number.isNaN(expiresMs) ? null : expiresMs - now;
  const expired = remaining !== null && remaining <= 0;

  const pageOrigin = typeof window === 'undefined' ? undefined : window.location.origin;
  const origin = i ? resolveOrigin(i.origin, pageOrigin) : '';
  const command = useMemo(() => {
    if (!i || !context || !token || !origin) return null;
    return buildInstallCommand({ downloader, origin, caSha256: i.ca_sha256, token, runnerId: context.runnerId, groupId: scopeId, env: context.env, reenroll: context.reenroll });
  }, [i, context, token, origin, downloader, scopeId]);

  const copy = async (value: string, ok: string, fail: string) => {
    try {
      await navigator.clipboard.writeText(value);
      toast({ title: t(ok), tone: 'success' });
      return true;
    } catch {
      toast({ title: t(fail), tone: 'danger' });
      return false;
    }
  };
  const showCommand = command !== null && !expired;
  return (
    <Dialog
      open={token !== '' || replayed}
      onClose={onClose}
      title={t('runner.oneTimeToken')}
      footer={<Button onClick={onClose}>{token === '' ? t('common.close') : t('runner.tokenDone')}</Button>}
    >
      {token === '' ? (
        <Alert variant="info" role="status">{t('runner.tokenReplayed')}</Alert>
      ) : (
      <div className="space-y-3">
        <Alert variant="warning" role="alert">{t('runner.tokenWarning')}</Alert>
        {remaining !== null && (
          expired
            ? <Alert variant="danger" role="status" data-testid="install-expired">{t('runner.installExpired')}</Alert>
            : <p className="text-sm" data-testid="install-countdown">{t('runner.installExpiresIn')} <time>{clock(remaining)}</time></p>
        )}
        {info.data && !info.data.available && <Alert variant="info" role="status" data-testid="install-unavailable">{t('runner.installUnavailable')}</Alert>}
        {i && !i.public && <Alert variant="warning" role="status" data-testid="install-disabled">{t('runner.installDisabled')}</Alert>}
        {i?.ca_invalid && <Alert variant="warning" role="status" data-testid="install-ca-invalid">{t('runner.installCaInvalid')}</Alert>}
        {i?.origin_invalid && <Alert variant="warning" role="status" data-testid="install-origin-invalid">{t('runner.installOriginInvalid')}</Alert>}
        {i && !origin && <Alert variant="warning" role="status" data-testid="install-no-origin">{t('runner.installNoOrigin')}</Alert>}
        {i && origin && context && !command && <Alert variant="warning" role="status" data-testid="install-invalid">{t('runner.installInvalid')}</Alert>}
        {showCommand && (
          <section className="space-y-2" aria-label={t('runner.installCommand')}>
            <h3 className="text-sm font-medium">{t('runner.installCommand')}</h3>
            <div className="flex items-center gap-2" role="group" aria-label={t('runner.installDownloader')}>
              {(['curl', 'wget'] as const).map((d) => (
                <Button key={d} size="sm" variant={downloader === d ? 'primary' : 'outline'} aria-pressed={downloader === d} onClick={() => setDownloader(d)}>{d}</Button>
              ))}
            </div>
            <pre className="overflow-x-auto whitespace-pre-wrap break-all rounded border p-2 text-xs" data-testid="install-command">{command}</pre>
            <Button variant="outline" onClick={() => void copy(command, 'runner.commandCopied', 'runner.tokenCopyFailed')}>{t('runner.copyCommand')}</Button>
            <Alert variant="warning" role="status">{t('runner.installWarning')}</Alert>
            {i?.ca_sha256 && (
              <>
                <p className="text-sm">{t('runner.installFingerprint')}: <code className="break-all" data-testid="install-fingerprint">{i.ca_sha256}</code></p>
                <p className="text-sm" data-testid="install-wrong-pin">{t('runner.installWrongPin')}</p>
              </>
            )}
          </section>
        )}
        <h3 className="text-sm font-medium">{t('runner.installManual')}</h3>
        <div className="flex gap-2">
          <Input readOnly autoComplete="off" spellCheck={false} aria-label={t('runner.oneTimeToken')} value={token} onFocus={(e) => e.currentTarget.select()} />
          <Button variant="outline" onClick={() => void copy(token, 'runner.tokenCopied', 'runner.tokenCopyFailed').then((ok) => setCopied(ok))}>{copied ? t('runner.tokenCopied') : t('runner.copyToken')}</Button>
        </div>
      </div>
      )}
    </Dialog>
  );
}
