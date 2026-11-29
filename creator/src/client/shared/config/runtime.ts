export type BrowserStorage = {
  getItem(key: string): string | null;
  setItem(key: string, value: string): void;
  removeItem(key: string): void;
};

export type BrowserRuntime = {
  env?: Record<string, string | undefined>;
  storage?: BrowserStorage | null;
  fetch?: typeof fetch;
};

let runtime: BrowserRuntime = {};

export function configureBrowserRuntime(next: BrowserRuntime): void {
  runtime = { ...runtime, ...next };
}

export function browserEnv(name: string): string | undefined {
  return runtime.env?.[name];
}

export function browserStorage(): BrowserStorage | null | undefined {
  return runtime.storage;
}

export function browserFetch(input: RequestInfo | URL, init?: RequestInit): Promise<Response> {
  const fetchImpl = runtime.fetch;
  if (!fetchImpl) return Promise.reject(new Error('fetch is not configured'));
  return fetchImpl(input, init);
}
