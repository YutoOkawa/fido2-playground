import type {
  CheckBackendHealthUseCase,
  ConnectionState,
  HealthGateway,
} from '../domain/health';

export function createCheckBackendHealthUseCase(
  gateway: HealthGateway
): CheckBackendHealthUseCase {
  return {
    async execute(): Promise<Exclude<ConnectionState, { status: 'checking' }>> {
      try {
        const health = await gateway.checkHealth();
        return {
          status: 'connected',
          service: health.service,
        };
      } catch (error: unknown) {
        const message =
          error instanceof Error ? error.message : 'Unknown health check error';
        return {
          status: 'disconnected',
          message,
        };
      }
    },
  };
}
