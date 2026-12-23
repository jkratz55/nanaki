const pageSizes = [25, 50, 100];
const maxPage = 1_000_000;
const uuid = /^[\da-f]{8}(-[\da-f]{4}){3}-[\da-f]{12}$/i;

/** Which part of a list to show if the address does not say it. */
export const firstPage = { page: 1, pageSize: 25 };

/** Reads which part of a list to show. What makes no sense is ignored. */
export function parsePaging(params: URLSearchParams): { page: number; pageSize: number } {
  const page = Number(params.get('page'));
  const pageSize = Number(params.get('pageSize'));
  return {
    page: Number.isSafeInteger(page) && page > 0 && page < maxPage ? page : firstPage.page,
    pageSize: pageSizes.includes(pageSize) ? pageSize : firstPage.pageSize,
  };
}

/** Returns an ID from the address, or null if it is none: the Portal would refuse the request. */
export function parseId(value: string | null): string | null {
  return value !== null && uuid.test(value) ? value : null;
}
