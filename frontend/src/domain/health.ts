export interface BackendHealth {
  readonly status: 'ok';
  readonly service: string;
}

export type ConnectionState =
  | { readonly status: 'checking' }
  | { readonly status: 'connected'; readonly service: string }
  | { readonly status: 'disconnected'; readonly message: string };

export interface HealthGateway {
  checkHealth(): Promise<BackendHealth>;
}

export interface CheckBackendHealthUseCase {
  execute(): Promise<Exclude<ConnectionState, { status: 'checking' }>>;
}
