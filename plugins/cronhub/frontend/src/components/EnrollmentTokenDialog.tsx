import { useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Alert, Button, Dialog, Input, useToast } from '@hieunyit/webkit-ui';

/**
 * Shows an enrollment token exactly once. It can only be dismissed explicitly (no click-away loss without the
 * warning being seen first) and the caller clears the token on close. When the server replayed the request without a
 * token (`replayed`), it only explains that the token was already shown once; it never opens with an empty value.
 */
export function EnrollmentTokenDialog({ token, replayed = false, onClose }: { token: string; replayed?: boolean; onClose: () => void }) {
  const { t } = useTranslation('cronhub');
  const { toast } = useToast();
  const [copied, setCopied] = useState(false);
  useEffect(() => setCopied(false), [token]);
  const copy = async () => {
    try {
      await navigator.clipboard.writeText(token);
      setCopied(true);
      toast({ title: t('runner.tokenCopied'), tone: 'success' });
    } catch {
      toast({ title: t('runner.tokenCopyFailed'), tone: 'danger' });
    }
  };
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
        <div className="flex gap-2">
          <Input readOnly autoComplete="off" spellCheck={false} aria-label={t('runner.oneTimeToken')} value={token} onFocus={(e) => e.currentTarget.select()} />
          <Button variant="outline" onClick={() => void copy()}>{copied ? t('runner.tokenCopied') : t('runner.copyToken')}</Button>
        </div>
      </div>
      )}
    </Dialog>
  );
}
