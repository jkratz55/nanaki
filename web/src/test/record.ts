import { http, HttpResponse, type DefaultBodyType } from 'msw';
import { server } from './server';

/** Answers the requests that change something, and records what they contain. */
export function record(
  method: 'post' | 'put' | 'patch' | 'delete',
  path: string,
  answer: DefaultBodyType | Response = {},
) {
  const sent: { path: string; body: unknown }[] = [];
  server.use(
    http[method](`/api/v1${path}`, async ({ request }) => {
      const text = await request.text();
      const body: unknown = text === '' ? undefined : JSON.parse(text);
      sent.push({ path: new URL(request.url).pathname.replace('/api/v1', ''), body });
      return answer instanceof Response ? answer.clone() : HttpResponse.json(answer);
    }),
  );
  return sent;
}
