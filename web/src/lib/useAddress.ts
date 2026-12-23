import { useSearchParams } from 'react-router';
import { firstPage, parsePaging } from './addressParams';

/** Which part of a list is shown. */
interface View {
  page: number;
  pageSize: number;
  sort?: string | undefined;
}

/** Keeps in the address which part of a list is shown, so that it can be shared. */
export function useAddress() {
  const [params, setParams] = useSearchParams();
  /** Changes some parameters and removes those that are null. The list begins again. */
  const update = (changes: Record<string, string | null>) => {
    const next = new URLSearchParams(params);
    const all: Record<string, string | null> = { page: null, ...changes };
    for (const [name, value] of Object.entries(all)) {
      if (value === null || value === '') {
        next.delete(name);
      } else {
        next.set(name, value);
      }
    }
    // The back button leads to the page before the list, not through every filter.
    setParams(next, { replace: true, preventScrollReset: true });
  };
  const setView = ({ page, pageSize, sort }: View) => {
    update({
      page: page === firstPage.page ? null : String(page),
      pageSize: pageSize === firstPage.pageSize ? null : String(pageSize),
      sort: sort ?? null,
    });
  };
  return { params, view: parsePaging(params), update, setView };
}
