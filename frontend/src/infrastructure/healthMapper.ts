import type { BackendHealth } from '../domain/health';

// Pure validation & mapping function without network I/O. Throws Error on contract mismatch (Fail-fast).
export function parseHealthResponse(payload: unknown): BackendHealth {
  if (typeof payload !== 'object' || payload === null) {
    throw new Error('Invalid health response: expected an object');
  }

  const record = payload as Record<string, unknown>;
  if (record.status !== 'ok') {
    throw new Error('Invalid health response: status must be "ok"');
  }

  if (typeof record.service !== 'string' || record.service.trim() === '') {
    throw new Error('Invalid health response: service must be a non-empty string');
  }

  return {
    status: 'ok',
    service: record.service,
  };
}
