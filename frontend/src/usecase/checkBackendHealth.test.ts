import { describe, expect, it } from 'vitest';
import type { HealthGateway } from '../domain/health';
import { createCheckBackendHealthUseCase } from './checkBackendHealth';

describe('createCheckBackendHealthUseCase', () => {
  it('resolves connected state when HealthGateway succeeds', async () => {
    const gateway: HealthGateway = {
      async checkHealth() {
        return { status: 'ok', service: 'auth-server' };
      },
    };

    const useCase = createCheckBackendHealthUseCase(gateway);
    const state = await useCase.execute();

    expect(state).toEqual({
      status: 'connected',
      service: 'auth-server',
    });
  });

  it('resolves disconnected state with error message when HealthGateway rejects', async () => {
    const gateway: HealthGateway = {
      async checkHealth() {
        throw new Error('[TEST] backend unreachable');
      },
    };

    const useCase = createCheckBackendHealthUseCase(gateway);
    const state = await useCase.execute();

    expect(state).toEqual({
      status: 'disconnected',
      message: '[TEST] backend unreachable',
    });
  });
});
