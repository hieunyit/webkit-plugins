import { useEffect, useMemo, useRef, useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { Alert, Checkbox, FormDialog, FormErrorSummary, FormField, Input, Select, Textarea, useConflict412, useToast, useWebkitForm, versionIfMatch } from '@hieunyit/webkit-ui';
import { describeFieldError, isApiError } from '@hieunyit/webkit-core';
import { performAction, type CronHubAction } from '../api/actions';
import { CRONHUB_QUERY_ROOT, useCronHubApi, type Mutation } from '../api/client';
import { useCronHubMutation } from '../api/useCronHubMutation';
import { describeCronHubError } from '../lib/errors';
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
 * Create a script (scriptId === null) with its version 1, or add the next version of the script `scriptId`. Versions
 * are immutable, so editing always means adding one; the reason goes into the audit entry. The secret guard has two
 * tiers: a blocking finding is refused, a warning (password-style assignment) is sent again with an explicit
 * acknowledgement.
 *
 * The dialog reads the live script row itself and fixes its If-Match when it opens. A 412 (someone added a version)
 * keeps the user's text, opens the standard comparison with the latest row and, once the user accepts it, continues
 * with the new If-Match; the latest version is applied to the form once, only while the form is still pristine.
 */
type EditorProps = { open: boolean; scriptId: string | null; onClose: () => void; onSaved?: (result: Mutation | null | undefined) => void };

/** The body is mounted only while open, so every open starts from a clean state and never sees data cached by an earlier one. */
export function ScriptEditorDialog(props: EditorProps) {
  return props.open ? <ScriptEditorBody {...props} /> : null;
}

function ScriptEditorBody({ open, scriptId, onClose, onSaved }: EditorProps) {
  const { t } = useTranslation('cronhub');
  const api = useCronHubApi();
  const { toast } = useToast();
  const scopeId = useScopeId();
  const mode = scriptId ? 'version' : 'create';
  const [errors, setErrors] = useState<string[]>([]);
  const [failure, setFailure] = useState<Failure | null>(null);
  const [acknowledged, setAcknowledged] = useState(false);
  const [drafts, setDrafts] = useState<ParameterDraft[]>([]);
  const [initialDrafts, setInitialDrafts] = useState('[]');
  const [serverParamProblems, setServerParamProblems] = useState<Map<number, string>>(new Map());
  const [hiddenLines, setHiddenLines] = useState<number[]>([]);
  const [attempted, setAttempted] = useState(false);
  // The script row and its latest version number as the user first saw them (this open).
  const [base, setBase] = useState<{ number: number; sha256: string } | null>(null);
  const applied = useRef(false);
  const schema = useMemo(() => scriptFormSchema((k) => t(k), mode), [t, mode]);
  const form = useWebkitForm<ScriptFormValues>(schema, { defaultValues: EMPTY });
  const mutation = useCronHubMutation<CronHubAction, Mutation | null | undefined>({ mutationFn: (a, ctx, action) => performAction(a, ctx, action) });
  const { reset: resetMutation } = mutation;

  const row = useQuery({
    queryKey: [CRONHUB_QUERY_ROOT, 'script', scopeId, scriptId ?? ''],
    enabled: !!scopeId && open && !!scriptId,
    queryFn: () => api.GET('/cronhub/scripts/{id}', { path: { id: scriptId ?? '' }, query: { scope_id: scopeId } }),
  });
  const script = row.data;

  const conflict = useConflict412<{ latest_version: number; sha256: string }>({
    fieldLabels: { latest_version: t('script.conflictLatest'), sha256: t('script.sha256') },
    loadLatest: async () => {
      const latest = await api.GET('/cronhub/scripts/{id}', { path: { id: scriptId ?? '' }, query: { scope_id: scopeId } });
      return { values: { latest_version: latest.latest_version_number ?? 0, sha256: latest.latest_sha256 ?? '' }, etag: versionIfMatch(latest.version) };
    },
    // Keep what the user typed; accepting the latest row only moves the If-Match forward.
    onReloadLatest: (latest) => setBase({ number: latest.values.latest_version, sha256: latest.values.sha256 }),
  });
  const { begin } = conflict;

  useEffect(() => {
    if (!open) return;
    form.reset(EMPTY);
    setDrafts([]);
    setInitialDrafts('[]');
    setErrors([]);
    setFailure(null);
    setAcknowledged(false);
    setServerParamProblems(new Map());
    setHiddenLines([]);
    setAttempted(false);
    setBase(null);
    applied.current = false;
    begin(undefined);
    resetMutation();
  }, [open, scriptId, form, resetMutation, begin]);

  // The row is read once per open: its version is the If-Match of the first submit, its latest number picks the
  // version the new one starts from. Later refetches never touch either.
  useEffect(() => {
    if (!open || !scriptId || !script || base || row.isFetching) return;
    begin(versionIfMatch(script.version));
    setBase({ number: script.latest_version_number ?? 0, sha256: script.latest_sha256 ?? '' });
    form.reset({ ...EMPTY, slug: script.slug, name: script.name, description: script.description, interpreter: script.latest_interpreter ?? 'bash' });
  }, [open, scriptId, script, base, row.isFetching, begin, form]);

  // A new version starts from the latest one, which the author may read (write permission).
  const baseNumber = base?.number ?? 0;
  const latest = useQuery({
    queryKey: [CRONHUB_QUERY_ROOT, 'script-version', scopeId, scriptId ?? '', baseNumber],
    enabled: !!scopeId && open && !!scriptId && baseNumber > 0,
    gcTime: 0,
    queryFn: () => api.GET('/cronhub/scripts/{id}/versions/{version}', { path: { id: scriptId ?? '', version: baseNumber }, query: { scope_id: scopeId } }),
  });
  const latestData = latest.data;
  useEffect(() => {
    // Only the version this open started from (a cached older one must never land on the form).
    if (!open || !latestData || applied.current || latestData.version_number !== base?.number) return;
    applied.current = true;
    // Only a pristine form takes the latest source; anything the user already typed stays.
    if (form.formState.isDirty) return;
    form.reset({ ...form.getValues(), interpreter: latestData.interpreter, content: latestData.content ?? '' });
    const next = latestData.parameters.map(fromParameter);
    setDrafts(next);
    setInitialDrafts(JSON.stringify(next.map(toParameter)));
  }, [open, latestData, base, form]);

  const values = form.watch();
  const content = values.content ?? '';
  const size = byteLength(content);
  const spaces = spaceLikeLines(content);
  const problems = draftProblems(drafts);
  const draftsDirty = JSON.stringify(drafts.map(toParameter)) !== initialDrafts;
  const loadFailed = !!scriptId && (row.isError || latest.isError);
  const loading = !!scriptId && !loadFailed && (row.isLoading || latest.isLoading || !base);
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
    const action: CronHubAction = scriptId
      ? { kind: 'addScriptVersion', id: scriptId, version: script?.version, ifMatch: conflict.ifMatch, body: { interpreter: v.interpreter, content: v.content, parameters, reason: v.reason, ...ack } }
      : { kind: 'createScript', body: { slug: v.slug, name: v.name, description: v.description || undefined, interpreter: v.interpreter, content: v.content, parameters, reason: v.reason, ...ack } };
    try {
      const result = await mutation.mutateAsync(action);
      toast({ title: t('common.saved'), tone: 'success' });
      onSaved?.(result);
      onClose();
    } catch (err) {
      if (await conflict.handle(err, { latest_version: base?.number ?? 0, sha256: base?.sha256 ?? '' })) return;
      handleFailure(err);
    }
  });

  const changeDrafts = (next: ParameterDraft[]) => {
    setDrafts(next);
    setServerParamProblems(new Map());
    setFailure((f) => (f?.kind === 'blocking' && f.pointer?.startsWith('/parameters') ? null : f));
  };
  const pointerLabel = (pointer: string): string => {
    const m = /^\/parameters\/(\d+)\/(\w+)/.exec(pointer);
    return m ? t('script.paramPointer', { name: drafts[Number(m[1])]?.name || String(Number(m[1]) + 1), field: m[2] }) : pointer;
  };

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
      description={script ? t('script.versionHint', { number: baseNumber + 1 }) : t('script.createHint')}
      isSubmitting={form.formState.isSubmitting}
      isDirty={form.formState.isDirty || draftsDirty}
      submitLabel={scriptId ? t('script.versionSubmit') : t('script.createSubmit')}
      submitDisabled={(needsAck && !acknowledged) || loadFailed || loading}
      onSubmit={submit}
      conflict={conflict}
      size="xl"
    >
      <FormErrorSummary errors={[...errors, ...(mutationError ? [mutationError] : []), ...(loadFailed ? [t('script.loadFailed')] : [])]} />
      {!scriptId && (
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
            {shown.map((x) => <li key={x.line}>{t('script.lineExcerpt', { line: x.line })} <VisibleText text={x.text} hidden /></li>)}
          </ul>
        </Alert>
      )}
      {failure?.kind === 'blocking' && (
        <Alert variant="danger">
          <p>
            {failure.pointer
              ? t('script.secretBlockedPointer', { kind: secretKindLabel(failure.secretKind), pointer: pointerLabel(failure.pointer) })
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
      <ParametersEditor drafts={drafts} onChange={changeDrafts} problems={attempted ? problems : new Map()} serverProblems={serverParamProblems} />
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
