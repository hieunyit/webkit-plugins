import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Button, downloadBlob, useToast } from '@hieunyit/webkit-ui';
import { useAuth } from '@hieunyit/webkit-core';
import { describeCronHubError } from '../lib/errors';
import { useScopeId } from '../lib/scope';

/**
 * Saves the stored (already redacted) output of one attempt through `GET /cronhub/attempts/{id}/logs/download`.
 * The caller shows it only with `cronhub:download` (and `cronhub:logs`); the API checks both again on every request
 * and audits the download. The file is fetched with the shell client (CSRF, session, problem+json errors) as a blob
 * and saved from an object URL: no log content or credential is ever placed in a URL.
 */
export function LogDownloadButton({ attemptId, unavailable }: { attemptId: string; unavailable?: boolean }) {
  const { t } = useTranslation('cronhub');
  const { api } = useAuth();
  const { toast } = useToast();
  const scopeId = useScopeId();
  const [busy, setBusy] = useState(false);
  const onClick = async () => {
    setBusy(true);
    try {
      const { blob, filename } = await api.downloadBlob(`/cronhub/attempts/${encodeURIComponent(attemptId)}/logs/download?scope_id=${encodeURIComponent(scopeId)}`, 'text/plain');
      downloadBlob(blob, filename ?? `attempt-${attemptId}.log`);
    } catch (error) {
      toast({ title: describeCronHubError(error, t), tone: 'danger' });
    } finally {
      setBusy(false);
    }
  };
  return (
    <Button variant="secondary" size="sm" disabled={busy} aria-busy={busy} disabledReason={unavailable ? t('run.downloadUnavailable') : undefined} onClick={() => void onClick()}>
      {t('run.download')}
    </Button>
  );
}
