import { collectPages } from '@hieunyit/webkit-core';

/** Shape shared by the CronHub list responses (jobs, runs, runners, catalog). */
export interface Page<T> {
  items: T[];
  next_page_token?: string;
  total_size?: number;
}

/** Largest page the API serves. */
export const MAX_PAGE_SIZE = 200;

/** Every row of a list, for pickers that need the whole set (target runners, catalog). Bounded by `max`. */
export async function collectAll<T>(fetchPage: (pageToken?: string) => Promise<Page<T>>, max = 2000): Promise<T[]> {
  return (await collectPages(fetchPage, max)).rows;
}
