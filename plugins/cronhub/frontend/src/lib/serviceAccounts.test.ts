/// <reference types="vitest/globals" />
import { ownActiveServiceAccounts } from './serviceAccounts';

const sa = (id: string, owner: string, status: string) => ({ id, name: id, owner_user_id: owner, status });

describe('ownActiveServiceAccounts', () => {
  it('keeps only active accounts owned by the caller', () => {
    const list = [sa('a', 'me', 'active'), sa('b', 'other', 'active'), sa('c', 'me', 'disabled')];
    expect(ownActiveServiceAccounts(list, 'me').map((x) => x.id)).toEqual(['a']);
  });
  it('offers nothing when the caller is unknown', () => {
    expect(ownActiveServiceAccounts([sa('a', 'me', 'active')], null)).toEqual([]);
  });
});
