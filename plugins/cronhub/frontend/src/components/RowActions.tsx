import { Button } from '@hieunyit/webkit-ui';

export interface RowAction {
  id: string;
  label: string;
  danger?: boolean;
  /** Names the record so screen readers can tell identical buttons in different rows apart. */
  ariaLabel?: string;
  /** Pending: the action is still being prepared. */
  disabled?: boolean;
}

/** Buttons for one table row. Clicks never reach the row's own open handler. */
export function RowActions({ actions, onAction }: { actions: RowAction[]; onAction: (id: string) => void }) {
  if (!actions.length) return null;
  return (
    <div className="flex flex-wrap gap-2">
      {actions.map((a) => (
        <Button
          key={a.id}
          size="sm"
          variant={a.danger ? 'danger' : 'outline'}
          aria-label={a.ariaLabel}
          disabled={a.disabled}
          onClick={(e: React.MouseEvent) => {
            e.stopPropagation();
            onAction(a.id);
          }}
        >
          {a.label}
        </Button>
      ))}
    </div>
  );
}
