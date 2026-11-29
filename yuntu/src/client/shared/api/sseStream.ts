import { httpConfig } from '@client/shared/config/http';

async function readChunk(reader: ReadableStreamDefaultReader<Uint8Array>, signal: AbortSignal) {
  const timeout = AbortSignal.timeout(httpConfig.streamIdleTimeoutMs);
  const budget = AbortSignal.any([signal, timeout]);
  const stop = () => { void reader.cancel().catch(() => undefined); };
  budget.throwIfAborted();
  budget.addEventListener('abort', stop, { once: true });
  try {
    const chunk = await reader.read();
    budget.throwIfAborted();
    return chunk;
  } finally {
    budget.removeEventListener('abort', stop);
  }
}

/** Decode SSE records across arbitrary UTF-8 chunks, including the last record at EOF. */
export async function* readSseEvents<T extends { type: string } = { type: string; [key: string]: unknown }>(
  body: ReadableStream<Uint8Array>,
  signal: AbortSignal,
): AsyncGenerator<T> {
  const reader = body.getReader();
  const decoder = new TextDecoder();
  let buffer = '';
  let data: string[] = [];
  try {
    while (true) {
      const { done, value } = await readChunk(reader, signal);
      buffer += done ? decoder.decode() + '\n\n' : decoder.decode(value, { stream: true });
      const lines = buffer.split('\n');
      buffer = lines.pop() || '';
      for (const raw of lines) {
        const line = raw.endsWith('\r') ? raw.slice(0, -1) : raw;
        if (line.startsWith('data:')) data.push(line.slice(5).replace(/^ /, ''));
        if (line || !data.length) continue;
        const payload = data.join('\n');
        data = [];
        if (payload === '[DONE]') {
          yield { type: 'done' } as T;
          continue;
        }
        let event: unknown;
        try {
          event = JSON.parse(payload);
        } catch {
          throw new Error('事件格式异常，请稍后重试。');
        }
        if (!event || typeof event !== 'object' || !('type' in event) || typeof event.type !== 'string') continue;
        yield event as T;
      }
      if (done) break;
    }
  } finally {
    await reader.cancel().catch(() => undefined);
    reader.releaseLock();
  }
}
