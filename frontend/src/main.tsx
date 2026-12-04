import { StrictMode } from 'react';
import { createRoot } from 'react-dom/client';
import { createHttpHealthGateway } from './infrastructure/httpHealthGateway';
import { App } from './presentation/App';
import { createCheckBackendHealthUseCase } from './usecase/checkBackendHealth';

const rootElement = document.getElementById('root');
if (rootElement === null) {
  throw new Error('Root element #root not found');
}

const healthGateway = createHttpHealthGateway(window.fetch.bind(window));
const healthUseCase = createCheckBackendHealthUseCase(healthGateway);

createRoot(rootElement).render(
  <StrictMode>
    <App healthUseCase={healthUseCase} />
  </StrictMode>
);
