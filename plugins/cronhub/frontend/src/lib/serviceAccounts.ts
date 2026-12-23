export interface ServiceAccountLike {
  id: string;
  name: string;
  owner_user_id?: string;
  status?: string;
}

/**
 * Service accounts the caller may enroll a runner with: active and owned by the caller. Core enforces the owner check
 * (403 otherwise); this filter only keeps the picker honest. The list request also asks the server for the same
 * subset (`owner_user_id`, `status=active`), so this is a second line of defence.
 */
export function ownActiveServiceAccounts<T extends ServiceAccountLike>(items: readonly T[], userId: string | null | undefined): T[] {
  if (!userId) return [];
  return items.filter((sa) => sa.owner_user_id === userId && sa.status === 'active');
}
