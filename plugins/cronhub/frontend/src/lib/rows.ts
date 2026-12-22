import type { Run } from '../api/client';

/** DataTable rows need a unique `id`; one execution can have several attempts, so the attempt id is the row id. */
export type RunRow = Omit<Run, 'id'> & { id: string; execution_id: string };

export function toRunRows(items: readonly Run[]): RunRow[] {
  return items.map(({ id, ...rest }) => ({ ...rest, id: rest.attempt_id, execution_id: id }));
}
