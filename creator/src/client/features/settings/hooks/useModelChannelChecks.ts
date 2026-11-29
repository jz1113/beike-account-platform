import { useEffect, useRef, useState } from 'react';
import { describeServiceError, type ServiceMessage } from '@client/shared/i18n/serviceError';
import { bindVerifiedModelChannel, verifyModelChannel } from '../api/modelChannelSetup';
import type { ApiProvider } from '../model/apiProviders';
import type { ModalityKind } from '../model/modalityMeta';

type VerifiedChannel = NonNullable<Awaited<ReturnType<typeof verifyModelChannel>>>;
type ChannelCheck =
  | { status: 'checking' | 'absent' }
  | { status: 'verified'; channel: VerifiedChannel }
  | { status: 'error'; message: ServiceMessage };

const CATALOG_CHECK_CONCURRENCY = 3;

export function useModelChannelChecks(modelId: string, kind: ModalityKind, onBound: (added: boolean) => void) {
  const requestRef = useRef<AbortController | null>(null);
  const [checks, setChecks] = useState<ReadonlyMap<string, ChannelCheck>>(new Map());
  const [checking, setChecking] = useState(false);

  useEffect(() => () => {
    requestRef.current?.abort();
    requestRef.current = null;
  }, []);

  function setResult(id: string, result: ChannelCheck) {
    setChecks(previous => new Map(previous).set(id, result));
  }

  async function checkChannels(providers: readonly ApiProvider[]) {
    if (!providers.length || requestRef.current) return;
    const request = new AbortController();
    requestRef.current = request;
    setChecking(true);
    setChecks(previous => {
      const next = new Map(previous);
      for (const provider of providers) next.set(provider.id, { status: 'checking' });
      return next;
    });

    async function check(provider: ApiProvider) {
      try {
        const channel = await verifyModelChannel(provider, modelId, kind, request.signal);
        if (!request.signal.aborted) setResult(provider.id, channel ? { status: 'verified', channel } : { status: 'absent' });
      } catch (error) {
        if (!request.signal.aborted) setResult(provider.id, { status: 'error', message: describeServiceError(error, 'serviceErrors.catalogUnavailable') });
      }
    }

    try {
      for (let start = 0; start < providers.length && !request.signal.aborted; start += CATALOG_CHECK_CONCURRENCY) {
        await Promise.all(providers.slice(start, start + CATALOG_CHECK_CONCURRENCY).map(check));
      }
    } finally {
      if (requestRef.current === request) {
        requestRef.current = null;
        setChecking(false);
      }
    }
  }

  function bind(providerId: string) {
    const result = checks.get(providerId);
    if (result?.status !== 'verified') return;
    try {
      const added = bindVerifiedModelChannel(result.channel);
      setChecks(previous => {
        const next = new Map(previous);
        next.delete(providerId);
        return next;
      });
      onBound(added);
    } catch (error) {
      setResult(providerId, { status: 'error', message: describeServiceError(error, 'serviceErrors.saveConfig') });
    }
  }

  return { checks, checking, checkChannels, bind };
}
