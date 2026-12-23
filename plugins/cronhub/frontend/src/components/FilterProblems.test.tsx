/// <reference types="vitest/globals" />
import { ApiError } from '@hieunyit/webkit-core';
import { filterProblems } from '../lib/filters';
import { mount } from '../testing/harness';
import { FilterProblems } from './FilterProblems';

vi.mock('react-i18next', () => ({
  useTranslation: () => ({ t: (key: string, o?: Record<string, string>) => (o ? `${key}:${o.filter ?? ''}:${o.message ?? ''}` : key), i18n: { language: 'en' } }),
}));

beforeEach(() => { document.body.replaceChildren(); });

const err = (status: number, errors: unknown[]) =>
  new ApiError({ status, problem: { type: 'about:blank', title: 't', status, code: 'validation_failed', errors } as never });

describe('filterProblems', () => {
  it('keeps only 422 field errors that name a query parameter', () => {
    const e = err(422, [{ parameter: 'created_at_after', code: 'invalid_format', message: 'bad time' }, { pointer: '/x', code: 'required', message: 'body' }]);
    expect(filterProblems(e)).toEqual([{ parameter: 'created_at_after', message: 'bad time' }]);
  });
  it('ignores other statuses and non-API errors', () => {
    expect(filterProblems(err(400, [{ parameter: 'q', code: 'too_short', message: 'm' }]))).toEqual([]);
    expect(filterProblems(new Error('x'))).toEqual([]);
  });
});

describe('FilterProblems', () => {
  it('names the filter that the server rejected, falling back to the parameter name', async () => {
    await mount(<FilterProblems id="p" problems={[{ parameter: 'latest_state', message: 'not allowed' }, { parameter: 'zzz', message: 'odd' }]} labels={{ latest_state: 'Revision state' }} />);
    const items = [...document.body.querySelectorAll('li')].map((l) => l.textContent);
    expect(items).toEqual(['filters.problem:Revision state:not allowed', 'filters.problem:zzz:odd']);
    expect(document.body.querySelector('[role="alert"]')?.id).toBe('p');
  });
  it('renders nothing without problems', async () => {
    await mount(<FilterProblems id="p" problems={[]} labels={{}} />);
    expect(document.body.querySelector('[role="alert"]')).toBeNull();
  });
});
