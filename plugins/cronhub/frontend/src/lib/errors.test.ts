/// <reference types="vitest/globals" />
import { ApiError } from '@hieunyit/webkit-core';
import { describeCronHubError } from './errors';

const t = (k: string) => k;
const apiError = (status: number, code = 'x') =>
  new ApiError({ status, problem: { type: 'about:blank', title: 'x', status, code } as never });

describe('describeCronHubError', () => {
  it.each([
    [403, 'cronhub:errors.forbidden'],
    [404, 'cronhub:errors.notFound'],
    [409, 'cronhub:errors.conflict'],
    [412, 'cronhub:errors.stale'],
    [415, 'cronhub:errors.unsupportedMedia'],
    [428, 'cronhub:errors.preconditionRequired'],
    [422, 'cronhub:errors.validation'],
  ])('maps %i to its own message', (status, key) => {
    expect(describeCronHubError(apiError(status), t)).toBe(key);
  });

  it('separates a re-authentication 403 from a missing permission', () => {
    expect(describeCronHubError(apiError(403, 'reauthentication_required'), t)).toBe('cronhub:errors.reauthRequired');
  });

  it('explains a refusal for want of an independent approver', () => {
    expect(describeCronHubError(apiError(409, 'independent_approval_required'), t)).toBe('cronhub:errors.independentApproval');
  });

  it('gives self-approval and key reuse their own advice', () => {
    expect(describeCronHubError(apiError(409, 'self_action_forbidden'), t)).toBe('cronhub:errors.selfAction');
    expect(describeCronHubError(apiError(422, 'idempotency_key_reused'), t)).toBe('cronhub:errors.idempotencyReused');
  });

  it('falls back for non-API errors', () => {
    expect(describeCronHubError(new Error('boom'), t)).toBe('cronhub:errors.generic');
  });
});
