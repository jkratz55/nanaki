import { useSearchParams } from 'react-router';
import { formatView, parseView, type ListView } from './listView';

/** Returns what the list shows, and a function that changes some of it. */
export function useListView(): [ListView, (change: Partial<ListView>) => void] {
  const [params, setParams] = useSearchParams();
  const view = parseView(params);
  const update = (change: Partial<ListView>) => {
    // The back button leads to the page before the list, not through every filter.
    setParams(formatView({ ...view, page: 1, ...change }), { replace: true });
  };
  return [view, update];
}
