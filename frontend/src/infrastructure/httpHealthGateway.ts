import type { BackendHealth, HealthGateway } from '../domain/health';
import { parseHealthResponse } from './healthMapper';

export type FetchFn = (
  input: RequestInfo | URL,
  init?: RequestInit
) => Promise<Response>;

// Executes GET /healthz, fails fast on non-2xx HTTP status, and delegates JSON payload mapping to parseHealthResponse.
export function createHttpHealthGateway(fetchFn: FetchFn): HealthGateway {
  return {
    async checkHealth(): Promise<BackendHealth> {
      const response = await fetchFn('/healthz', {
        method: 'GET',
        headers: {
          Accept: 'application/json',
        },
      });

      if (!response.ok) {
        throw new Error(`Health check failed with HTTP ${response.status}`);
      }

      const payload: unknown = await response.json();
      return parseHealthResponse(payload);
    },
  };
}
