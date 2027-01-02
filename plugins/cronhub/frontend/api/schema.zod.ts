// Sinh tự động bởi web/scripts/gen-api.mjs từ cronhub.openapi.yaml. KHÔNG sửa tay: chạy `npm run gen:api`.
// zod v4, mỗi schema một export (bọc /* @__PURE__ */ để tree-shake). Chỉ form nên import file này.
import { z } from 'zod';

export const InstallInfoSchema = /* @__PURE__ */ (() =>
  z.object({
    available: z.boolean(),
    public: z.boolean(),
    runner_version: z.string().optional(),
    origin: z.string().optional(),
    ca_sha256: z.string().regex(new RegExp('^[0-9a-f]{64}$')).optional(),
    origin_invalid: z.boolean().optional(),
    ca_invalid: z.boolean().optional(),
  }))();

export const FieldErrorSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    pointer: z.string().optional(),
    parameter: z.string().optional(),
    code: z.enum(['required', 'invalid_format', 'too_short', 'too_long', 'out_of_range', 'not_in_enum', 'unknown_field', 'read_only_field', 'duplicate', 'not_found_reference']),
    message: z.string(),
  }))();

export const ProblemSchema = /* @__PURE__ */ (() =>
  z.looseObject({
    type: z.url(),
    title: z.string(),
    status: z.int().min(400).max(599),
    detail: z.string().optional(),
    instance: z.string().optional(),
    code: z.string(),
    request_id: z.string(),
    errors: z.array(FieldErrorSchema).optional(),
    required_permission: z.string().optional(),
    tier: z.enum(['blocking', 'warning']).optional(),
    line: z.int().optional(),
    lines: z.array(z.int()).optional(),
    kind: z.string().optional(),
    pointer: z.string().optional(),
  }))();

export const RunnerProfileSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    slots: z.int().min(1).max(16).optional(),
    max_run_seconds: z.int().min(60).max(21600).optional(),
    accounts: z.array(z.string().regex(new RegExp('^[a-z_][a-z0-9_-]{0,31}$'))).max(32).optional(),
    root: z.boolean().optional(),
    interpreters: z.array(z.enum(['bash', 'sh', 'python3'])).max(3).optional(),
    managed_scripts: z.boolean().optional(),
    launcher: z.boolean().optional(),
    root_withheld: z.enum(['memory_cap_unknown', 'deny_root', 'root_dir_refused']).optional(),
    root_withheld_tasks: z.array(z.strictObject({
      task_id: z.string(),
      task_version: z.string(),
      policy_id: z.string(),
      policy_version: z.string(),
    })).max(128).optional(),
  }))();

export const RunnerSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    id: z.uuid(),
    scope_id: z.uuid(),
    env: z.string(),
    name: z.string(),
    last_seen_at: z.iso.datetime({ offset: true }).nullable(),
    version: z.int().nullable(),
    enrolled_by: z.uuid().nullable(),
    enrolled_by_name: z.string().nullable(),
    revoked_at: z.iso.datetime({ offset: true }).nullable(),
    disabled_at: z.iso.datetime({ offset: true }).nullable(),
    enabled: z.boolean(),
    capabilities: z.array(z.string()),
    profile: RunnerProfileSchema,
  }))();

export const IncidentSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    id: z.uuid(),
    scope_id: z.uuid(),
    env: z.string().nullable(),
    kind: z.enum(['attempt_failed', 'attempt_unknown', 'tick_missed', 'runner_offline', 'runner_reenroll_required', 'local_offline_expired', 'pause_unacknowledged', 'root_new_digest', 'runner_launcher_unavailable', 'runner_root_withheld']),
    severity: z.enum(['critical', 'warning']),
    status: z.enum(['open', 'acknowledged', 'resolved']),
    subject_type: z.enum(['job', 'runner', 'assignment']),
    job_id: z.uuid().nullable(),
    runner_id: z.uuid().nullable(),
    subject_label: z.string(),
    first_seen_at: z.iso.datetime({ offset: true }),
    last_seen_at: z.iso.datetime({ offset: true }),
    occurrences: z.int().min(1),
    version: z.int(),
    acknowledged_at: z.iso.datetime({ offset: true }).nullable(),
    resolved_at: z.iso.datetime({ offset: true }).nullable(),
    resolution: z.enum(['auto', 'manual']).nullable(),
    detail: z.strictObject({
      execution_id: z.uuid().optional(),
      attempt_id: z.uuid().optional(),
      runner_name: z.string().optional(),
      cause: z.enum(['memory_cap_unknown', 'deny_root', 'root_dir_refused', 'root_off']).optional(),
    }),
  }))();

export const IncidentListSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    items: z.array(IncidentSchema),
    next_page_token: z.string().optional(),
    total_size: z.int().min(0).optional(),
  }))();

export const OverviewSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    generated_at: z.iso.datetime({ offset: true }),
    incidents: z.strictObject({
      open_critical: z.int().min(0),
      open_warning: z.int().min(0),
      acknowledged: z.int().min(0),
    }),
    latest_incidents: z.array(IncidentSchema),
    runners: z.strictObject({
      online: z.int().min(0),
      offline: z.int().min(0),
      unknown: z.int().min(0),
      disabled: z.int().min(0),
    }),
    recent_failures: z.array(z.strictObject({
      execution_id: z.uuid(),
      attempt_id: z.uuid(),
      job_id: z.uuid(),
      slug: z.string(),
      runner_name: z.string(),
      status: z.enum(['failed', 'timed_out']),
      finished_at: z.iso.datetime({ offset: true }),
    })),
  }))();

export const ArgumentValuesSchema = /* @__PURE__ */ (() =>
  z.record(z.string(), z.union([z.string(), z.int(), z.boolean()])).refine((o) => Object.keys(o).length <= 32))();

export const JobSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    id: z.uuid(),
    scope_id: z.uuid(),
    env: z.string(),
    slug: z.string(),
    version: z.int(),
    active_revision_id: z.uuid().nullable(),
    paused_at: z.iso.datetime({ offset: true }).nullable(),
    latest_revision_id: z.uuid(),
    latest_state: z.string(),
    latest_approval_kind: z.enum(['independent', 'self']).nullable().optional(),
    catalog_id: z.string().nullable(),
    catalog_version: z.string().nullable(),
    policy_id: z.string(),
    policy_version: z.string(),
    mode: z.string(),
    target_ids: z.array(z.uuid()),
    schedule: z.string().nullable(),
    timezone: z.string().nullable(),
    offline_ttl_seconds: z.int().nullable(),
    max_run_seconds: z.int(),
    memory_max: z.int().nullable(),
    concurrency_policy: z.enum(['skip', 'queue', 'parallel']),
    max_parallel: z.int().min(1).max(8),
    task_kind: z.enum(['catalog', 'script']),
    script_version_id: z.uuid().nullable(),
    script_digest: z.string().nullable(),
    run_as: z.string(),
    arguments: ArgumentValuesSchema,
  }))();

export const JobDetailSchema = /* @__PURE__ */ (() =>
  JobSchema.extend({
    created_at: z.iso.datetime({ offset: true }),
    pause_reason: z.string().nullable(),
  }))();

export const ExecutionDetailSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    id: z.uuid(),
    scope_id: z.uuid(),
    env: z.string(),
    job_id: z.uuid(),
    slug: z.string(),
    revision_id: z.uuid(),
    revision_number: z.int().min(1),
    trigger_kind: z.enum(['schedule', 'manual', 'rerun']),
    scheduled_for_utc: z.iso.datetime({ offset: true }).nullable(),
    parent_id: z.uuid().nullable(),
    created_at: z.iso.datetime({ offset: true }),
    task_kind: z.enum(['catalog', 'script']),
    script: z.strictObject({
        script_id: z.uuid(),
        slug: z.string(),
        name: z.string(),
        script_version_id: z.uuid(),
        version_number: z.int(),
        sha256: z.string(),
        interpreter: z.enum(['bash', 'sh', 'python3']),
        run_as: z.string(),
      }).nullable(),
    arguments: ArgumentValuesSchema.nullable(),
    effective_args_digest: z.string().nullable(),
    targets: z.array(z.strictObject({
      id: z.uuid(),
      runner_id: z.uuid(),
      runner_name: z.string(),
      revision_id: z.uuid(),
      attempts: z.array(z.strictObject({
        id: z.uuid(),
        attempt_no: z.int(),
        status: z.string(),
        version: z.int(),
        started_at: z.iso.datetime({ offset: true }).nullable(),
        finished_at: z.iso.datetime({ offset: true }).nullable(),
        reason: z.enum(['kill_switch', 'draining', 'launcher_unavailable', 'config_refused']).nullable(),
      })),
    })),
  }))();

export const RunSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    id: z.uuid(),
    job_id: z.uuid(),
    slug: z.string(),
    revision_id: z.uuid(),
    runner_id: z.uuid(),
    runner_name: z.string(),
    attempt_id: z.uuid(),
    version: z.int(),
    status: z.string(),
    trigger_kind: z.string(),
    created_at: z.iso.datetime({ offset: true }),
    started_at: z.iso.datetime({ offset: true }).nullable(),
    finished_at: z.iso.datetime({ offset: true }).nullable(),
  }))();

export const ScriptParameterSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    name: z.string().regex(new RegExp('^[a-z][a-z0-9_]{0,31}$')),
    type: z.enum(['string', 'integer', 'boolean', 'enum']),
    required: z.boolean().optional(),
    manual: z.boolean().optional(),
    default: z.unknown().optional(),
    description: z.string().max(512).optional(),
    max_length: z.int().min(1).max(1024).optional(),
    pattern: z.string().max(512).optional(),
    min: z.int().optional(),
    max: z.int().optional(),
    values: z.array(z.string().max(128)).min(1).max(64).optional(),
  }))();

export const RevisionScriptSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    script_id: z.uuid(),
    slug: z.string(),
    name: z.string(),
    version_number: z.int().min(1),
    version_created_by: z.uuid().optional(),
    interpreter: z.enum(['bash', 'sh', 'python3']),
    parameters: z.array(ScriptParameterSchema),
    archived: z.boolean(),
    revoked: z.boolean(),
  }))();

export const JobRevisionSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    id: z.uuid(),
    job_id: z.uuid(),
    revision_number: z.int().min(1),
    state: z.enum(['draft', 'submitted', 'approved', 'rejected', 'published']),
    active: z.boolean(),
    rollback_of_id: z.uuid().nullable(),
    catalog_id: z.string().nullable(),
    catalog_version: z.string().nullable(),
    policy_id: z.string(),
    policy_version: z.string(),
    mode: z.enum(['manual', 'central', 'local']),
    target_mode: z.enum(['pinned', 'fan_out']),
    target_ids: z.array(z.uuid()),
    schedule: z.string().nullable(),
    timezone: z.string().nullable(),
    offline_ttl_seconds: z.int().nullable(),
    max_run_seconds: z.int(),
    memory_max: z.int().nullable(),
    concurrency_policy: z.enum(['skip', 'queue', 'parallel']),
    max_parallel: z.int().min(1).max(8),
    created_by: z.uuid(),
    created_at: z.iso.datetime({ offset: true }),
    submitted_at: z.iso.datetime({ offset: true }).nullable(),
    decided_at: z.iso.datetime({ offset: true }).nullable(),
    published_at: z.iso.datetime({ offset: true }).nullable(),
    approval_kind: z.enum(['independent', 'self']).nullable().optional(),
    script_author_approved: z.boolean().nullable().optional(),
    task_kind: z.enum(['catalog', 'script']),
    script_version_id: z.uuid().nullable(),
    script_digest: z.string().nullable(),
    run_as: z.string(),
    arguments: ArgumentValuesSchema,
    script: RevisionScriptSchema.nullable(),
    root_target_ids: z.array(z.uuid()).nullable().optional(),
  }))();

export const JobRevisionListSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    items: z.array(JobRevisionSchema),
    next_page_token: z.string().optional(),
    total_size: z.int().min(0).optional(),
  }))();

export const RunnerListSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    items: z.array(RunnerSchema),
    next_page_token: z.string().optional(),
    total_size: z.int().min(0).optional(),
  }))();

export const JobListSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    items: z.array(JobSchema),
    next_page_token: z.string().optional(),
    total_size: z.int().min(0).optional(),
  }))();

export const RunListSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    items: z.array(RunSchema),
    next_page_token: z.string().optional(),
    total_size: z.int().min(0).optional(),
  }))();

export const DashboardSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    jobs: z.int(),
    runners: z.int(),
    queued: z.int(),
    running: z.int(),
    failed: z.int(),
    succeeded: z.int(),
    scheduler_checked_at: z.iso.datetime({ offset: true }).nullable(),
  }))();

export const SettingsSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    version: z.int(),
    offline_max_seconds: z.int(),
    max_run_cap_seconds: z.int(),
    self_approval: z.enum(['allowed', 'forbidden_privileged', 'forbidden']),
    catalog_id: z.string().nullable(),
    catalog_version: z.string().nullable(),
    policy_id: z.string().nullable(),
    policy_version: z.string().nullable(),
  }))();

export const UpdateSettingsSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    catalog_id: z.string(),
    catalog_version: z.string(),
    policy_id: z.string(),
    policy_version: z.string(),
    offline_max_seconds: z.int().min(0).max(14400).optional(),
    max_run_cap_seconds: z.int().min(60).max(21600).optional(),
    self_approval: z.enum(['allowed', 'forbidden_privileged', 'forbidden']).optional(),
    reason: z.string(),
  }))();

export const CreateJobSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    env: z.string(),
    slug: z.string(),
    catalog_id: z.string().optional(),
    catalog_version: z.string().optional(),
    policy_id: z.string(),
    policy_version: z.string(),
    mode: z.string(),
    target_ids: z.array(z.uuid()),
    schedule: z.string().optional(),
    timezone: z.string().optional(),
    offline_ttl_seconds: z.int().min(300).max(14400).optional(),
    max_run_seconds: z.int().min(60).max(21600).optional(),
    memory_max: z.int().min(67108864).max(1099511627776).nullable().optional(),
    concurrency_policy: z.enum(['skip', 'queue', 'parallel']).optional(),
    max_parallel: z.int().min(1).max(8).optional(),
    task_kind: z.enum(['catalog', 'script']).optional(),
    script_version_id: z.uuid().optional(),
    run_as: z.string().regex(new RegExp('^[a-z_][a-z0-9_-]{0,31}$')).optional(),
    arguments: z.record(z.string(), z.union([z.string(), z.int(), z.boolean()])).refine((o) => Object.keys(o).length <= 32).optional(),
    reason: z.string(),
  }))();

export const CreateRevisionSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    catalog_id: z.string().optional(),
    catalog_version: z.string().optional(),
    policy_id: z.string(),
    policy_version: z.string(),
    mode: z.string(),
    target_ids: z.array(z.uuid()),
    schedule: z.string().optional(),
    timezone: z.string().optional(),
    offline_ttl_seconds: z.int().min(300).max(14400).optional(),
    max_run_seconds: z.int().min(60).max(21600).optional(),
    memory_max: z.int().min(67108864).max(1099511627776).nullable().optional(),
    concurrency_policy: z.enum(['skip', 'queue', 'parallel']).optional(),
    max_parallel: z.int().min(1).max(8).optional(),
    task_kind: z.enum(['catalog', 'script']).optional(),
    script_version_id: z.uuid().optional(),
    run_as: z.string().regex(new RegExp('^[a-z_][a-z0-9_-]{0,31}$')).optional(),
    arguments: z.record(z.string(), z.union([z.string(), z.int(), z.boolean()])).refine((o) => Object.keys(o).length <= 32).optional(),
    reason: z.string(),
  }))();

export const CreateRunnerSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    env: z.string(),
    name: z.string(),
    reason: z.string(),
  }))();

export const ReasonSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    reason: z.string(),
  }))();

export const RunRequestSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    reason: z.string(),
    arguments: z.record(z.string(), z.union([z.string(), z.int(), z.boolean()])).refine((o) => Object.keys(o).length <= 32).optional(),
  }))();

export const ReconcileRequestSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    outcome: z.enum(['succeeded', 'failed', 'timed_out', 'cancelled']),
    reason: z.string(),
  }))();

export const MutationSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    id: z.uuid(),
    version: z.int(),
    outcome: z.enum(['succeeded', 'failed', 'timed_out', 'cancelled']).optional(),
    revision_id: z.uuid().optional(),
    approval_kind: z.enum(['independent', 'self']).optional(),
    script_author_approved: z.boolean().optional(),
    enrollment_token: z.string().optional(),
    expires_at: z.iso.datetime({ offset: true }).optional(),
    script_version_id: z.uuid().optional(),
    version_number: z.int().min(1).optional(),
    sha256: z.string().optional(),
  }))();

export const HeartbeatTaskSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    task_id: z.string(),
    task_version: z.string(),
    policy_id: z.string(),
    policy_version: z.string(),
    root: z.boolean().optional(),
    sha256: z.string().regex(new RegExp('^[0-9a-f]{64}$')).optional(),
  }))();

export const CatalogItemSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    runner_id: z.uuid(),
    task_id: z.string(),
    task_version: z.string(),
    policy_id: z.string(),
    policy_version: z.string(),
    root: z.boolean(),
    sha256: z.string().regex(new RegExp('^[0-9a-f]{64}$')).optional(),
  }))();

/** CatalogItem phía request (bỏ trường readOnly). */
export const CatalogItemInputSchema = /* @__PURE__ */ (() =>
  CatalogItemSchema.omit({
    sha256: true,
  }))();

export const CalendarJobSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    id: z.uuid(),
    slug: z.string(),
    mode: z.enum(['central', 'local']),
    schedule: z.string(),
    timezone: z.string(),
    paused: z.boolean(),
    invalid: z.boolean(),
  }))();

export const CalendarItemSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    job_id: z.uuid(),
    scheduled_for: z.iso.datetime({ offset: true }),
    local_time: z.string(),
  }))();

export const CalendarSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    from: z.iso.datetime({ offset: true }),
    until: z.iso.datetime({ offset: true }),
    jobs: z.array(CalendarJobSchema),
    jobs_truncated: z.boolean(),
    items: z.array(CalendarItemSchema),
    has_more: z.boolean(),
    next_from: z.iso.datetime({ offset: true }).optional(),
  }))();

export const ScopeListSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    items: z.array(z.strictObject({
      id: z.uuid(),
      name: z.string(),
    })),
    has_more: z.boolean(),
  }))();

export const CatalogSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    items: z.array(CatalogItemSchema),
    next_page_token: z.string().optional(),
    total_size: z.int().min(0).optional(),
  }))();

export const LogChunkSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    seq: z.int(),
    output: z.string(),
  }))();

export const AttemptLogsSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    attempt_id: z.uuid(),
    output: z.string(),
    truncated: z.boolean(),
    exit_code: z.int().nullable(),
    chunks: z.array(LogChunkSchema),
  }))();

export const MachineIdentitySchema = /* @__PURE__ */ (() =>
  z.strictObject({
    protocol_version: z.int(),
    runner_id: z.uuid(),
    scope_id: z.uuid(),
    environment: z.string(),
  }))();

export const HeartbeatSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    protocol_version: z.int(),
    runner_id: z.uuid(),
    scope_id: z.uuid(),
    environment: z.string(),
    tasks: z.array(HeartbeatTaskSchema).optional(),
    capabilities: z.array(z.string().regex(new RegExp('^[a-z][a-z0-9_]{0,31}/[0-9]{1,3}$'))).max(16).optional(),
    profile: z.strictObject({
      slots: z.int().min(1).max(16).optional(),
      max_run_seconds: z.int().min(60).max(21600).optional(),
      accounts: z.array(z.string().regex(new RegExp('^[a-z_][a-z0-9_-]{0,31}$'))).max(32).optional(),
      root: z.boolean().optional(),
      interpreters: z.array(z.enum(['bash', 'sh', 'python3'])).max(3).optional(),
      managed_scripts: z.boolean().optional(),
      launcher: z.boolean().optional(),
      root_withheld: z.enum(['memory_cap_unknown', 'deny_root', 'root_dir_refused']).optional(),
      root_withheld_tasks: z.array(z.strictObject({
        task_id: z.string(),
        task_version: z.string(),
        policy_id: z.string(),
        policy_version: z.string(),
      })).max(128).optional(),
    }).optional(),
  }))();

export const ClaimRequestSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    protocol_version: z.int(),
    runner_id: z.uuid(),
    scope_id: z.uuid(),
    environment: z.string(),
    held_attempt_ids: z.array(z.uuid()).max(16).optional(),
  }))();

export const AttemptsCheckSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    protocol_version: z.int(),
    runner_id: z.uuid(),
    scope_id: z.uuid(),
    environment: z.string(),
    attempts: z.array(z.strictObject({
      attempt_id: z.uuid(),
      execution_id: z.uuid(),
      target_id: z.uuid(),
      revision_id: z.uuid(),
    })).min(1).max(16),
  }))();

export const AttemptsCheckReplySchema = /* @__PURE__ */ (() =>
  z.strictObject({
    protocol_version: z.int(),
    attempts: z.array(z.strictObject({
      attempt_id: z.uuid(),
      canceled: z.boolean(),
      expires_at: z.iso.datetime({ offset: true }).optional(),
      cancel_requested: z.boolean().optional(),
      ceiling_remaining_seconds: z.int().optional(),
      code: z.string().optional(),
    })),
  }))();

export const AttemptBindingSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    protocol_version: z.int(),
    runner_id: z.uuid(),
    scope_id: z.uuid(),
    environment: z.string(),
    execution_id: z.uuid(),
    target_id: z.uuid(),
    attempt_id: z.uuid(),
    revision_id: z.uuid(),
  }))();

export const StartAttemptSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    protocol_version: z.int(),
    runner_id: z.uuid(),
    scope_id: z.uuid(),
    environment: z.string(),
    execution_id: z.uuid(),
    target_id: z.uuid(),
    attempt_id: z.uuid(),
    revision_id: z.uuid(),
    event_id: z.uuid(),
  }))();

export const ReportResultSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    protocol_version: z.int(),
    runner_id: z.uuid(),
    scope_id: z.uuid(),
    environment: z.string(),
    execution_id: z.uuid(),
    target_id: z.uuid(),
    attempt_id: z.uuid(),
    revision_id: z.uuid(),
    event_id: z.uuid(),
    status: z.string(),
    exit_code: z.int().optional(),
    log: z.string().optional(),
    log_truncated: z.boolean().optional(),
    reason: z.enum(['kill_switch', 'draining', 'launcher_unavailable', 'config_refused']).optional(),
  }))();

export const AppendLogSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    protocol_version: z.int(),
    runner_id: z.uuid(),
    scope_id: z.uuid(),
    environment: z.string(),
    execution_id: z.uuid(),
    target_id: z.uuid(),
    attempt_id: z.uuid(),
    revision_id: z.uuid(),
    event_id: z.uuid(),
    seq: z.int(),
    log: z.string(),
  }))();

export const ScriptRefSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    version_id: z.uuid(),
    sha256: z.string().regex(new RegExp('^[0-9a-f]{64}$')),
    interpreter: z.enum(['bash', 'sh', 'python3']),
    size: z.int().min(1).max(262144),
  }))();

export const ClaimSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    protocol_version: z.int(),
    runner_id: z.uuid(),
    scope_id: z.uuid(),
    environment: z.string(),
    execution_id: z.uuid(),
    target_id: z.uuid(),
    attempt_id: z.uuid(),
    revision_id: z.uuid(),
    task_id: z.string().optional(),
    task_version: z.string().optional(),
    policy_id: z.string(),
    policy_version: z.string(),
    expires_at: z.iso.datetime({ offset: true }),
    max_run_seconds: z.int().optional(),
    memory_max: z.int().min(67108864).max(1099511627776).optional(),
    ceiling_remaining_seconds: z.int().optional(),
    job_id: z.uuid().optional(),
    scheduled_for: z.iso.datetime({ offset: true }).optional(),
    task_kind: z.enum(['script']).optional(),
    script: ScriptRefSchema.optional(),
    run_as: z.string().optional(),
    arguments: ArgumentValuesSchema.optional(),
  }))();

export const RenewLeaseSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    protocol_version: z.int(),
    runner_id: z.uuid(),
    scope_id: z.uuid(),
    environment: z.string(),
    execution_id: z.uuid(),
    target_id: z.uuid(),
    attempt_id: z.uuid(),
    revision_id: z.uuid(),
    event_id: z.uuid(),
    renewal_no: z.int().min(1),
  }))();

export const LeaseRenewalSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    expires_at: z.iso.datetime({ offset: true }),
    remaining_seconds: z.int(),
    renewal_no: z.int(),
  }))();

export const LocalHoldingSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    job_id: z.uuid(),
    revision_id: z.uuid(),
    digest: z.string().min(64).max(64),
    status: z.enum(['active', 'paused', 'stopped', 'expired', 'suspended']),
    last_fired_tick: z.iso.datetime({ offset: true }).optional(),
  }))();

export const LocalSyncSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    protocol_version: z.int(),
    runner_id: z.uuid(),
    scope_id: z.uuid(),
    environment: z.string(),
    holdings: z.array(LocalHoldingSchema).max(256),
  }))();

export const LocalGrantSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    job_id: z.uuid(),
    revision_id: z.uuid().optional(),
    state: z.enum(['offer', 'run', 'pause', 'hold', 'stop']),
    digest: z.string().optional(),
    schedule: z.string().optional(),
    timezone: z.string().optional(),
    dialect: z.string().optional(),
    rules_version: z.int().optional(),
    tz_data_version: z.string().optional(),
    task_id: z.string().optional(),
    task_version: z.string().optional(),
    policy_id: z.string().optional(),
    policy_version: z.string().optional(),
    offline_ttl_seconds: z.int().optional(),
    task_kind: z.enum(['script']).optional(),
    script: ScriptRefSchema.optional(),
    run_as: z.string().optional(),
    arguments: ArgumentValuesSchema.optional(),
    max_run_seconds: z.int().optional(),
    memory_max: z.int().min(67108864).max(1099511627776).optional(),
    concurrency_policy: z.enum(['skip', 'queue', 'parallel']).optional(),
    max_parallel: z.int().min(1).max(8).optional(),
    effective_from: z.iso.datetime({ offset: true }).optional(),
    valid_for_seconds: z.int().optional(),
  }))();

export const LocalSyncReplySchema = /* @__PURE__ */ (() =>
  z.strictObject({
    protocol_version: z.int(),
    server_time: z.iso.datetime({ offset: true }),
    grants: z.array(LocalGrantSchema),
  }))();

export const LocalReportSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    protocol_version: z.int(),
    runner_id: z.uuid(),
    scope_id: z.uuid(),
    environment: z.string(),
    job_id: z.uuid(),
    revision_id: z.uuid(),
    event_id: z.uuid(),
    scheduled_for: z.iso.datetime({ offset: true }),
    started_at: z.iso.datetime({ offset: true }).optional(),
    finished_at: z.iso.datetime({ offset: true }).optional(),
    status: z.enum(['succeeded', 'failed', 'timed_out', 'unknown', 'missed', 'skipped_overlap', 'policy_denied']),
    exit_code: z.int().optional(),
    log: z.string().max(65536).optional(),
    log_truncated: z.boolean().optional(),
    reason: z.enum(['kill_switch', 'draining', 'launcher_unavailable', 'config_refused']).optional(),
    run_as: z.enum(['root', 'catalog']).optional(),
  }))();

export const LocalReportReplySchema = /* @__PURE__ */ (() =>
  z.strictObject({
    status: z.enum(['recorded', 'duplicate']),
    execution_id: z.uuid().optional(),
    attempt_id: z.uuid().optional(),
  }))();

export const LocalOwnerSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    runner_id: z.uuid(),
    runner_name: z.string(),
    revision_id: z.uuid().nullable(),
    state: z.enum(['pending_handover', 'active', 'paused_pending', 'paused', 'expired', 'releasing']),
    effective_from: z.iso.datetime({ offset: true }).nullable(),
    valid_until: z.iso.datetime({ offset: true }).nullable(),
    confirmed_at: z.iso.datetime({ offset: true }).nullable(),
    pause_acked_at: z.iso.datetime({ offset: true }).nullable(),
  }))();

export const LocalOwnersSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    job_id: z.uuid(),
    mode: z.string().nullable(),
    offline_ttl_seconds: z.int().nullable(),
    now: z.iso.datetime({ offset: true }),
    items: z.array(LocalOwnerSchema),
  }))();

export const LeaseSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    canceled: z.boolean(),
    expires_at: z.iso.datetime({ offset: true }),
    cancel_requested: z.boolean().optional(),
    ceiling_remaining_seconds: z.int().optional(),
  }))();

export const ScriptFetchSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    protocol_version: z.int(),
    script_version_id: z.uuid(),
    sha256: z.string().regex(new RegExp('^[0-9a-f]{64}$')),
    interpreter: z.enum(['bash', 'sh', 'python3']),
    size: z.int().min(1).max(262144),
    parameters: z.array(ScriptParameterSchema),
    content: z.string(),
  }))();

export const ScriptCreateSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    slug: z.string(),
    name: z.string().min(1).max(128),
    description: z.string().max(1024).optional(),
    interpreter: z.enum(['bash', 'sh', 'python3']),
    content: z.string(),
    parameters: z.array(ScriptParameterSchema).max(32).optional(),
    acknowledge_secret_warning: z.boolean().optional(),
    reason: z.string(),
  }))();

export const ScriptVersionCreateSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    interpreter: z.enum(['bash', 'sh', 'python3']),
    content: z.string(),
    parameters: z.array(ScriptParameterSchema).max(32).optional(),
    acknowledge_secret_warning: z.boolean().optional(),
    reason: z.string(),
  }))();

export const ScriptSchema = /* @__PURE__ */ (() =>
  z.object({
    id: z.uuid(),
    scope_id: z.uuid(),
    slug: z.string(),
    name: z.string(),
    description: z.string(),
    version: z.int(),
    created_at: z.iso.datetime({ offset: true }),
    created_by: z.uuid(),
    archived_at: z.iso.datetime({ offset: true }).nullable().optional(),
    latest_version_id: z.uuid().nullable().optional(),
    latest_version_number: z.int().nullable().optional(),
    latest_sha256: z.string().nullable().optional(),
    latest_interpreter: z.enum(['bash', 'sh', 'python3']).nullable().optional(),
    latest_size_bytes: z.int().nullable().optional(),
  }))();

export const ScriptDetailSchema = /* @__PURE__ */ (() =>
  ScriptSchema.extend({
    create_reason: z.string(),
    archived_by: z.uuid().nullable().optional(),
    archive_reason: z.string().nullable().optional(),
  }))();

export const ScriptListSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    items: z.array(ScriptSchema),
    next_page_token: z.string().optional(),
    total_size: z.int().min(0).optional(),
  }))();

export const ScriptVersionMetaSchema = /* @__PURE__ */ (() =>
  z.object({
    id: z.uuid(),
    script_id: z.uuid(),
    version_number: z.int().min(1),
    sha256: z.string(),
    size_bytes: z.int().min(1).max(262144),
    interpreter: z.enum(['bash', 'sh', 'python3']),
    parameters: z.array(ScriptParameterSchema),
    parent_version_id: z.uuid().nullable().optional(),
    created_by: z.uuid(),
    created_at: z.iso.datetime({ offset: true }),
    reason: z.string(),
    revoked: z.boolean(),
    revoked_at: z.iso.datetime({ offset: true }).nullable().optional(),
    revoke_reason: z.string().nullable().optional(),
  }))();

export const ScriptVersionSchema = /* @__PURE__ */ (() =>
  ScriptVersionMetaSchema.extend({
    content: z.string().optional(),
  }))();

export const ScriptVersionListSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    items: z.array(ScriptVersionMetaSchema),
    next_page_token: z.string().optional(),
    total_size: z.int().min(0).optional(),
  }))();

export const ScriptDiffSchema = /* @__PURE__ */ (() =>
  z.object({
    script_id: z.uuid(),
    from_version: z.int(),
    to_version: z.int(),
    from_sha256: z.string(),
    to_sha256: z.string(),
    identical: z.boolean(),
    additions: z.int().min(0),
    deletions: z.int().min(0),
    diff: z.string(),
  }))();
