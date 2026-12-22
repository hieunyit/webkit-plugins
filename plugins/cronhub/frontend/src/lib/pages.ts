import { collectPages } from '@hieunyit/webkit-core';

/** Shape shared by the CronHub list responses (jobs, runs, runners, catalog). */
export interface Page<T> {
  items: T[];
  next_page_token?: string;
  total_size?: number;
}

/** Largest page the API serves. */
export const MAX_PAGE_SIZE = 200;
const MAX_PAGES = 50;

/** Every row of a list, for pickers that need the whole set (target runners, catalog). Bounded by `max`. */
export async function collectAll<T>(fetchPage: (pageToken?: string) => Promise<Page<T>>, max = 2000): Promise<T[]> {
  return (await collectPages(fetchPage, max)).rows;
}

/** First row matching `match`, scanning pages in order. There is no single-record endpoint for jobs/runs yet. */
export async function findInPages<T>(fetchPage: (pageToken?: string) => Promise<Page<T>>, match: (row: T) => boolean): Promise<T | undefined> {
  let token: string | undefined;
  for (let i = 0; i < MAX_PAGES; i += 1) {
    const page = await fetchPage(token);
    const hit = page.items.find(match);
    if (hit) return hit;
    token = page.next_page_token || undefined;
    if (!token) return undefined;
  }
  return undefined;
}
