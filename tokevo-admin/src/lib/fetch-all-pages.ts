export interface OffsetPage<T> {
  data?: T[] | null;
  total?: number | null;
}

export async function fetchAllPages<T>(
  fetchPage: (offset: number, limit: number) => Promise<OffsetPage<T>>,
  { limit, maxPages, concurrency = 4 }: { limit: number; maxPages: number; concurrency?: number },
): Promise<T[]> {
  const first = await fetchPage(0, limit);
  const firstRows = first.data ?? [];
  const total = first.total ?? 0;
  if (firstRows.length === 0 || firstRows.length >= total) return firstRows;

  const pageCount = Math.min(Math.ceil(total / limit), maxPages);
  const pages: T[][] = new Array(pageCount);
  pages[0] = firstRows;
  let next = 1;
  async function worker() {
    while (next < pageCount) {
      const page = next++;
      pages[page] = (await fetchPage(page * limit, limit)).data ?? [];
    }
  }
  await Promise.all(Array.from({ length: Math.min(concurrency, pageCount - 1) }, worker));
  return pages.flat();
}
