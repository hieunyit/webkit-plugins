/// <reference types="vitest/globals" />
import { isLegacyScope, scopeIdOf, scopeRef, SCOPE_REF_PREFIX } from './scope';

const ID = '3f2c1d4e-8a7b-4c6d-9e0f-1a2b3c4d5e6f';

describe('workspace scope reference', () => {
  it('builds the core reference core expects for /me/permissions', () => {
    expect(SCOPE_REF_PREFIX).toBe('cronhub.cronhub_group:');
    expect(scopeRef(ID)).toBe(`cronhub.cronhub_group:${ID}`);
    expect(scopeRef('')).toBe('');
  });

  it('extracts the plain workspace id the API takes as scope_id', () => {
    expect(scopeIdOf(`cronhub.cronhub_group:${ID}`)).toBe(ID);
    expect(scopeIdOf(ID.toUpperCase())).toBe(ID);
  });

  it('treats null, junk and other plugins scopes as no workspace', () => {
    expect(scopeIdOf(null)).toBe('');
    expect(scopeIdOf('')).toBe('');
    expect(scopeIdOf('inventory.customer:acme')).toBe('');
    expect(scopeIdOf('cronhub.cronhub_group:not-a-uuid')).toBe('');
    expect(scopeIdOf('global')).toBe('');
  });

  it('recognises a bare uuid from an old link as needing conversion', () => {
    expect(isLegacyScope(ID)).toBe(true);
    expect(isLegacyScope(`cronhub.cronhub_group:${ID}`)).toBe(false);
    expect(isLegacyScope('inventory.customer:acme')).toBe(false);
    expect(isLegacyScope(null)).toBe(false);
  });
});
