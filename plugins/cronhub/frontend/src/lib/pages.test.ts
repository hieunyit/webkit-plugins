/// <reference types="vitest/globals" />
import { collectAll, findInPages, type Page } from './pages';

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
  it('stops scanning once the record is found', async () => {
    expect(await findInPages(fetchPage, (n) => n === 3)).toBe(3);
    expect(fetchPage).toHaveBeenCalledTimes(2);
  });
  it('returns undefined after the last page', async () => {
    expect(await findInPages(fetchPage, (n) => n === 9)).toBeUndefined();
    expect(fetchPage).toHaveBeenCalledTimes(3);
  });
});
