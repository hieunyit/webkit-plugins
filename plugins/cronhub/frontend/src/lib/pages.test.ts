/// <reference types="vitest/globals" />
import { collectAll, type Page } from './pages';

const pages: Record<string, Page<number>> = {
  '': { items: [1, 2], next_page_token: 'a' },
  a: { items: [3, 4], next_page_token: 'b' },
  b: { items: [5] },
};
const fetchPage = vi.fn(async (token?: string) => pages[token ?? '']!);

beforeEach(() => { fetchPage.mockClear(); });

describe('page helpers', () => {
  it('collects every page', async () => {
    expect(await collectAll(fetchPage)).toEqual([1, 2, 3, 4, 5]);
  });
});
