import { useEffect, useMemo, useState } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { Alert, Checkbox, FormDialog, FormErrorSummary, FormField, Input, Select, Textarea, useToast, useWebkitForm } from '@hieunyit/webkit-ui';
import { describeFieldError, isApiError } from '@hieunyit/webkit-core';
import { performAction, type CronHubAction } from '../api/actions';
import { CRONHUB_QUERY_ROOT, useCronHubApi, type Mutation, type Script } from '../api/client';
import { useCronHubMutation } from '../api/useCronHubMutation';
import { describeCronHubError, errorStatus } from '../lib/errors';
import { draftProblems, fromParameter, toParameter, type ParameterDraft } from '../lib/scriptParams';
import { INTERPRETERS, MAX_SCRIPT_BYTES, byteLength, excerpt, secretProblem, scriptFieldProblems, spaceLikeLines, type SecretBlock, type SecretWarning } from '../lib/scripts';
import { useScopeId } from '../lib/scope';
import { scriptFormSchema, type ScriptFormValues } from '../lib/validation';
import { ParametersEditor } from './ParametersEditor';
import { VisibleText } from './VisibleText';

const EMPTY: ScriptFormValues = { slug: '', name: '', description: '', interpreter: 'bash', content: '', reason: '' };
const FIELDS = ['slug', 'name', 'description', 'interpreter', 'content', 'reason'] as const;

type Failure = { kind: 'warning'; lines: number[] } | { kind: 'blocking'; line?: number; secretKind?: string; pointer?: string };

/**
 * Create a script (script === null) with its version 1, or add the next version of `script`. Versions are immutable,
 * so editing always means adding one; the reason goes into the audit entry. The secret guard has two tiers: a blocking
 * finding is refused, a warning (password-style assignment) is sent again with an explicit acknowledgement.
 */
export function ScriptEditorDialog({ open, script, onClose, onSaved }: { open: boolean; script: Script | null; onClose: () => void; onSaved?: (result: Mutation | null | undefined) => void }) {
  const { t } = useTranslation('cronhub');
  const api = useCronHubApi();
  const qc = useQueryClient();
  const { toast } = useToast();
  const scopeId = useScopeId();
  const mode = script ? 'version' : 'create';
  const scriptId = script?.id ?? '';
  const latestNumber = script?.latest_version_number ?? 0;
  const [errors, setErrors] = useState<string[]>([]);
  const [failure, setFailure] = useState<Failure | null>(null);
  const [acknowledged, setAcknowledged] = useState(false);
  const [drafts, setDrafts] = useState<ParameterDraft[]>([]);
  const [serverParamProblems, setServerParamProblems] = useState<Map<number, string>>(new Map());
  const [hiddenLines, setHiddenLines] = useState<number[]>([]);
  const [attempted, setAttempted] = useState(false);
  const schema = useMemo(() => scriptFormSchema((k) => t(k), mode), [t, mode]);
  const form = useWebkitForm<ScriptFormValues>(schema, { defaultValues: EMPTY });
  const mutation = useCronHubMutation<CronHubAction, Mutation | null | undefined>({ mutationFn: (a, ctx, action) => performAction(a, ctx, action) });
  const { reset: resetMutation } = mutation;

  // A new version starts from the latest one, which the author may read (write permission), as the base to change.
  const latest = useQuery({
    queryKey: [CRONHUB_QUERY_ROOT, 'script-version', scopeId, scriptId, latestNumber],
    enabled: !!scopeId && open && !!script && latestNumber > 0,
    gcTime: 0,
    queryFn: () => api.GET('/cronhub/scripts/{id}/versions/{version}', { path: { id: scriptId, version: latestNumber }, query: { scope_id: scopeId } }),
  });
  const latestData = latest.data;

  useEffect(() => {
    if (!open) return;
    form.reset(script ? { ...EMPTY, slug: script.slug, name: script.name, description: script.description, interpreter: script.latest_interpreter ?? 'bash' } : EMPTY);
    setDrafts([]);
    setErrors([]);
    setFailure(null);
    setAcknowledged(false);
    setServerParamProblems(new Map());
    setHiddenLines([]);
    setAttempted(false);
    resetMutation();
    // Reset only when the dialog opens for another target, never because a refetch handed it a fresher script row.
  }, [open, scriptId, form, resetMutation]);

  useEffect(() => {
    if (!open || !latestData) return;
    form.reset({ ...form.getValues(), interpreter: latestData.interpreter, content: latestData.content ?? '' });
    setDrafts(latestData.parameters.map(fromParameter));
  }, [open, latestData, form]);

  const values = form.watch();
  const content = values.content ?? '';
  const size = byteLength(content);
  const spaces = spaceLikeLines(content);
  const problems = draftProblems(drafts);
  const needsAck = failure?.kind === 'warning';

  // A finding refers to the text that was sent; once the text changes, the warning and its acknowledgement are void.
  useEffect(() => {
    setFailure(null);
    setAcknowledged(false);
    setHiddenLines([]);
  }, [content]);

  const submit = form.handleSubmit(async (v) => {
    setAttempted(true);
    setErrors([]);
    setServerParamProblems(new Map());
    setHiddenLines([]);
    if (problems.size > 0) {
      setErrors([t('script.param.fixFirst')]);
      return;
    }
    const parameters = drafts.map(toParameter);
    const ack = needsAck && acknowledged ? { acknowledge_secret_warning: true as const } : {};
    const action: CronHubAction = script
      ? { kind: 'addScriptVersion', id: script.id, version: script.version, body: { interpreter: v.interpreter, content: v.content, parameters, reason: v.reason, ...ack } }
      : { kind: 'createScript', body: { slug: v.slug, name: v.name, description: v.description || undefined, interpreter: v.interpreter, content: v.content, parameters, reason: v.reason, ...ack } };
    try {
      const result = await mutation.mutateAsync(action);
      toast({ title: t('common.saved'), tone: 'success' });
      onSaved?.(result);
      onClose();
    } catch (err) {
      handleFailure(err);
    }
  });

  function handleFailure(err: unknown) {
    const secret = secretProblem(err);
    if (secret?.tier === 'warning') {
      setFailure({ kind: 'warning', lines: (secret as SecretWarning).lines });
      setAcknowledged(false);
      return;
    }
    if (secret) {
      const b = secret as SecretBlock;
      setFailure({ kind: 'blocking', line: b.line, secretKind: b.kind, pointer: b.pointer });
      return;
    }
    const fields = scriptFieldProblems(err);
    if (fields.length) {
      const general: string[] = [];
      const paramProblems = new Map<number, string>();
      const lines: number[] = [];
      for (const f of fields) {
        const text = f.line ? t('script.hiddenCharacter', { line: f.line }) : describeFieldError({ pointer: f.pointer, code: f.code as never, message: f.message });
        if (f.line && f.pointer === '/content') lines.push(f.line);
        const param = /^\/parameters\/(\d+)\//.exec(f.pointer);
        const name = FIELDS.find((x) => f.pointer === `/${x}`);
        if (name) form.setError(name, { message: text });
        else if (param) paramProblems.set(Number(param[1]), text);
        else general.push(text);
        if (name) general.push(text);
      }
      setHiddenLines(lines);
      setServerParamProblems(paramProblems);
      setErrors(general);
      return;
    }
    if (errorStatus(err) === 412) void qc.invalidateQueries({ queryKey: [CRONHUB_QUERY_ROOT] });
    setErrors([describeCronHubError(err, t)]);
  }

  const secretKindLabel = (kind?: string): string => {
    switch (kind) {
      case 'authorization_token': return t('script.secretKind.authorization_token');
      case 'webkit_token': return t('script.secretKind.webkit_token');
      case 'private_key': return t('script.secretKind.private_key');
      case 'aws_access_key': return t('script.secretKind.aws_access_key');
      default: return t('script.secretKind.other');
    }
  };
  const flagged = failure?.kind === 'warning' ? failure.lines : failure?.kind === 'blocking' && failure.line ? [failure.line] : hiddenLines;
  const shown = excerpt(content, flagged);
  const mutationError = isApiError(mutation.error) ? null : mutation.errorMessage;

  return (
    <FormDialog
      open={open}
      onClose={onClose}
      title={script ? t('script.versionTitle', { slug: script.slug }) : t('script.createTitle')}
      description={script ? t('script.versionHint', { number: latestNumber + 1 }) : t('script.createHint')}
      isSubmitting={form.formState.isSubmitting}
      isDirty={form.formState.isDirty || drafts.length > 0}
      submitLabel={script ? t('script.versionSubmit') : t('script.createSubmit')}
      submitDisabled={(needsAck && !acknowledged) || (!!script && latest.isLoading)}
      onSubmit={submit}
      size="xl"
    >
      <FormErrorSummary errors={[...errors, ...(mutationError ? [mutationError] : [])]} />
      {!script && (
        <div className="grid gap-3 sm:grid-cols-2">
          <FormField label={t('script.slug')} description={t('script.slugHint')} error={form.formState.errors.slug?.message} required>
            <Input autoComplete="off" {...form.register('slug')} />
          </FormField>
          <FormField label={t('script.name')} error={form.formState.errors.name?.message} required>
            <Input autoComplete="off" {...form.register('name')} />
          </FormField>
          <div className="sm:col-span-2">
            <FormField label={t('script.description')} error={form.formState.errors.description?.message}>
              <Input autoComplete="off" {...form.register('description')} />
            </FormField>
          </div>
        </div>
      )}
      <FormField label={t('script.interpreter')} description={t('script.interpreterHint')} error={form.formState.errors.interpreter?.message}>
        <Select {...form.register('interpreter')}>
          {INTERPRETERS.map((i) => <option key={i} value={i}>{interpreterLabel(t, i)}</option>)}
        </Select>
      </FormField>
      <FormField label={t('script.content')} description={t('script.contentHint')} error={form.formState.errors.content?.message} required>
        <Textarea
          rows={16}
          spellCheck={false}
          autoCapitalize="off"
          autoComplete="off"
          wrap="off"
          className="font-mono text-xs"
          aria-describedby="script-content-size"
          {...form.register('content')}
        />
      </FormField>
      <p id="script-content-size" className={`text-xs ${size > MAX_SCRIPT_BYTES ? 'text-[var(--wk-danger)]' : 'text-[var(--wk-muted-fg)]'}`}>
        {t('script.size', { size, max: MAX_SCRIPT_BYTES })}
      </p>
      {spaces.length > 0 && (
        <Alert variant="info">
          <p>{t('script.spaceLikeNotice', { count: spaces.length })}</p>
          <ul className="mt-1 font-mono text-xs">
            {excerpt(content, spaces, 3).map((x) => <li key={x.line}>{t('script.lineExcerpt', { line: x.line })} <VisibleText text={x.text} /></li>)}
          </ul>
        </Alert>
      )}
      {hiddenLines.length > 0 && (
        <Alert variant="danger">
          <p>{t('script.hiddenCharacterAction')}</p>
          <ul className="mt-1 font-mono text-xs">
            {shown.map((x) => <li key={x.line}>{t('script.lineExcerpt', { line: x.line })} <VisibleText text={x.text} /></li>)}
          </ul>
        </Alert>
      )}
      {failure?.kind === 'blocking' && (
        <Alert variant="danger">
          <p>
            {failure.pointer
              ? t('script.secretBlockedPointer', { kind: secretKindLabel(failure.secretKind), pointer: failure.pointer })
              : t('script.secretBlockedLine', { kind: secretKindLabel(failure.secretKind), line: failure.line ?? 0 })}
          </p>
          <p className="mt-1">{t('script.secretBlockedHint')}</p>
        </Alert>
      )}
      {failure?.kind === 'warning' && (
        <Alert variant="warning">
          <p>{t('script.secretWarning', { lines: failure.lines.join(', ') })}</p>
          <ul className="mt-1 font-mono text-xs">
            {shown.map((x) => <li key={x.line}>{t('script.lineExcerpt', { line: x.line })} <VisibleText text={x.text} /></li>)}
          </ul>
          <label className="mt-2 flex items-start gap-2">
            <Checkbox checked={acknowledged} onChange={(e) => setAcknowledged(e.target.checked)} />
            <span>{t('script.secretAcknowledge')}</span>
          </label>
        </Alert>
      )}
      <ParametersEditor drafts={drafts} onChange={setDrafts} problems={attempted ? problems : new Map()} serverProblems={serverParamProblems} />
      <FormField label={t('common.reason')} description={t('common.reasonHint')} error={form.formState.errors.reason?.message} required>
        <Input autoComplete="off" {...form.register('reason')} />
      </FormField>
    </FormDialog>
  );
}

export function interpreterLabel(t: (k: string) => string, i: string): string {
  switch (i) {
    case 'bash': return t('script.interpreters.bash');
    case 'sh': return t('script.interpreters.sh');
    case 'python3': return t('script.interpreters.python3');
    default: return i;
  }
}
