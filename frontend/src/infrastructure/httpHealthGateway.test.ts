import { describe, expect, it, vi } from 'vitest';
import { createHttpHealthGateway, type FetchFn } from './httpHealthGateway';

describe('createHttpHealthGateway', () => {
  it('calls GET /healthz and resolves BackendHealth on HTTP 200 with valid JSON', async () => {
    const fetchMock = vi.fn<FetchFn>(async () =>
      new Response(JSON.stringify({ status: 'ok', service: 'auth-server' }), {
        status: 200,
        headers: { 'Content-Type': 'application/json; charset=utf-8' },
      })
    );

    const gateway = createHttpHealthGateway(fetchMock);
    const result = await gateway.checkHealth();

    expect(fetchMock).toHaveBeenCalledTimes(1);
    expect(fetchMock).toHaveBeenCalledWith(
      '/healthz',
      expect.objectContaining({ method: 'GET' })
    );
    expect(result).toEqual({
      status: 'ok',
      service: 'auth-server',
    });
  });

  it('rejects with Error when response status is non-2xx or network request fails', async () => {
    const non2xxGateway = createHttpHealthGateway(
      async () =>
        new Response(
          JSON.stringify({
            error: {
              code: 'service_unavailable',
              message: 'Service readiness check failed',
            },
          }),
          { status: 503 }
        )
    );

    await expect(non2xxGateway.checkHealth()).rejects.toThrow(Error);

    const networkErrorGateway = createHttpHealthGateway(async () => {
      throw new Error('[TEST] network failure');
    });

    await expect(networkErrorGateway.checkHealth()).rejects.toThrow(
      '[TEST] network failure'
    );
  });
});
