import type { paths } from './openapi-types';
import { apiFetch } from './apiClient';

type HttpVerb = 'get' | 'post' | 'put' | 'patch' | 'delete';
type AllowedMethod<P extends keyof paths> = {
  [M in HttpVerb]: [NonNullable<paths[P][M]>] extends [never] ? never : Uppercase<M>;
}[HttpVerb];

type JSONBody<P extends keyof paths, M extends AllowedMethod<P>> =
  NonNullable<paths[P][Extract<Lowercase<M>, HttpVerb>]> extends { requestBody?: infer Body }
    ? NonNullable<Body> extends { content: { 'application/json': infer Value } }
      ? [NonNullable<Body>] extends [never] ? never : Value
      : never
    : never;

type APIRequestInit<JSON> = Omit<RequestInit, 'body'> & {
  pathParams?: Record<string, string>;
  search?: string;
} & ({ body?: BodyInit | null; json?: never } | { body?: never; json: JSON });

export async function apiRequest<P extends keyof paths, M extends AllowedMethod<P> = AllowedMethod<P>>(
  method: M,
  path: P,
  init?: APIRequestInit<JSONBody<NoInfer<P>, NoInfer<M>>>,
): Promise<Response> {
  let pathname = String(path);
  for (const [key, value] of Object.entries(init?.pathParams ?? {})) {
    pathname = pathname.replaceAll(`{${key}}`, encodeURIComponent(value));
  }
  if (pathname.includes('{')) throw new Error(`接口路径参数未替换：${pathname}`);
  const search = init?.search ? (init.search.startsWith('?') ? init.search : `?${init.search}`) : '';
  const { json, ...requestInit } = init ?? {};
  delete requestInit.pathParams;
  delete requestInit.search;
  if (json !== undefined) {
    const headers = new Headers(init?.headers);
    if (!headers.has('Content-Type')) headers.set('Content-Type', 'application/json');
    return apiFetch(`${pathname}${search}`, { ...requestInit, method, headers, body: JSON.stringify(json) });
  }
  return apiFetch(`${pathname}${search}`, { ...requestInit, method });
}
