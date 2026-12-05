import '@testing-library/jest-dom/vitest';
import { cleanup, render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, describe, expect, it } from 'vitest';
import type { CheckBackendHealthUseCase } from '../domain/health';
import { PLAYGROUND_TABS } from '../domain/playground';
import { App } from './App';

afterEach(() => {
  cleanup();
});

describe('<App />', () => {
  it('displays connected status, renders all 4 tabs, and selects Register tab initially', async () => {
    const healthUseCase: CheckBackendHealthUseCase = {
      async execute() {
        return { status: 'connected', service: 'auth-server' };
      },
    };

    render(<App healthUseCase={healthUseCase} />);

    expect(
      await screen.findByText('Backend: Connected (auth-server)')
    ).toBeInTheDocument();

    for (const tabLabel of [
      'Register',
      'Authenticate',
      'Storage Inspector',
      'Protected App',
    ]) {
      expect(screen.getByRole('tab', { name: tabLabel })).toBeInTheDocument();
    }

    const registerTab = screen.getByRole('tab', { name: 'Register' });
    expect(registerTab).toHaveAttribute('aria-selected', 'true');

    const registerMeta = PLAYGROUND_TABS[0];
    expect(
      screen.getByRole('tabpanel', { name: 'Register' })
    ).toHaveTextContent(registerMeta.description);
  });

  it('switches active tab and section panel when user clicks other tabs', async () => {
    const user = userEvent.setup();
    const healthUseCase: CheckBackendHealthUseCase = {
      async execute() {
        return { status: 'connected', service: 'auth-server' };
      },
    };

    render(<App healthUseCase={healthUseCase} />);
    await screen.findByText('Backend: Connected (auth-server)');

    for (const tabMeta of PLAYGROUND_TABS.slice(1)) {
      const tabButton = screen.getByRole('tab', { name: tabMeta.label });
      await user.click(tabButton);

      expect(tabButton).toHaveAttribute('aria-selected', 'true');
      expect(
        screen.getByRole('tabpanel', { name: tabMeta.label })
      ).toHaveTextContent(tabMeta.description);
    }
  });

  it('displays disconnected status and error reason without crashing when health check fails', async () => {
    const healthUseCase: CheckBackendHealthUseCase = {
      async execute() {
        return {
          status: 'disconnected',
          message: '[TEST] connection refused',
        };
      },
    };

    render(<App healthUseCase={healthUseCase} />);

    expect(
      await screen.findByText(
        'Backend: Disconnected ([TEST] connection refused)'
      )
    ).toBeInTheDocument();
  });
});
