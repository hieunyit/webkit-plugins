import type { ExecutionDetail, Run } from '../api/client';

/** DataTable rows need a unique `id`; one execution can have several attempts, so the attempt id is the row id. */
export type RunRow = Omit<Run, 'id'> & { id: string; execution_id: string };

export function toRunRows(items: readonly Run[]): RunRow[] {
  return items.map(({ id, ...rest }) => ({ ...rest, id: rest.attempt_id, execution_id: id }));
}

/** One attempt of an execution with the runner it ran on; the attempt id is the row id and carries the cancel version. */
export interface AttemptRow {
  id: string;
  runner_id: string;
  runner_name: string;
  attempt_no: number;
  status: string;
  version: number;
  started_at: string | null;
  finished_at: string | null;
  /** The runner's reason (kill_switch, draining, launcher_unavailable, config_refused); null when it gave none. */
  reason: string | null;
}

export function toAttemptRows(detail: ExecutionDetail): AttemptRow[] {
  return detail.targets.flatMap((target) =>
    target.attempts.map((a) => ({ id: a.id, runner_id: target.runner_id, runner_name: target.runner_name, attempt_no: a.attempt_no, status: a.status, version: a.version, started_at: a.started_at, finished_at: a.finished_at, reason: a.reason })),
  );
}
