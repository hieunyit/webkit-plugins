import type { DataTableProps } from '@hieunyit/webkit-ui';

/** Column definitions of a DataTable row type, without importing the table library directly. */
export type Columns<T extends { id: string }> = DataTableProps<T>['columns'];
export type CellContext<T> = { row: { original: T }; getValue: () => unknown };
