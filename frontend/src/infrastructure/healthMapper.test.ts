import { describe, expect, it } from 'vitest';
import { parseHealthResponse } from './healthMapper';

describe('parseHealthResponse', () => {
  it('returns BackendHealth when payload matches contract', () => {
    const result = parseHealthResponse({
      status: 'ok',
      service: 'auth-server',
    });

    expect(result).toEqual({
      status: 'ok',
      service: 'auth-server',
    });
  });

  it('throws Error when payload is null, primitive, or fails contract fields', () => {
    const invalidPayloads: readonly unknown[] = [
      null,
      '[TEST] primitive-string',
      42,
      { status: 'degraded', service: 'auth-server' },
      { status: 'ok', service: '   ' },
      { status: 'ok', service: 123 },
    ];

    for (const payload of invalidPayloads) {
      expect(() => parseHealthResponse(payload)).toThrow(Error);
    }
  });
});
