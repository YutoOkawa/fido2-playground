import { useEffect, useState, type JSX } from 'react';
import type { CheckBackendHealthUseCase, ConnectionState } from '../domain/health';
import {
  PLAYGROUND_TABS,
  type PlaygroundTabId,
  type PlaygroundTabMeta,
} from '../domain/playground';
import './App.css';

export interface AppProps {
  readonly healthUseCase: CheckBackendHealthUseCase;
}

function formatConnectionLabel(state: ConnectionState): string {
  switch (state.status) {
    case 'checking':
      return 'Backend: Checking...';
    case 'connected':
      return `Backend: Connected (${state.service})`;
    case 'disconnected':
      return `Backend: Disconnected (${state.message})`;
  }
}

function findActiveTab(tabId: PlaygroundTabId): PlaygroundTabMeta {
  const matched = PLAYGROUND_TABS.find((tab) => tab.id === tabId);
  if (matched === undefined) {
    throw new Error(`Unknown playground tab: ${tabId}`);
  }
  return matched;
}

export function App({ healthUseCase }: AppProps): JSX.Element {
  const [activeTabId, setActiveTabId] = useState<PlaygroundTabId>('register');
  const [connectionState, setConnectionState] = useState<ConnectionState>({
    status: 'checking',
  });

  useEffect(() => {
    let cancelled = false;
    void healthUseCase.execute().then((nextState) => {
      if (!cancelled) {
        setConnectionState(nextState);
      }
    });
    return () => {
      cancelled = true;
    };
  }, [healthUseCase]);

  const activeTab = findActiveTab(activeTabId);

  return (
    <div className="playground-shell">
      <header className="playground-header">
        <div>
          <h1 className="playground-title">FIDO2 / WebAuthn Playground</h1>
          <p className="playground-subtitle">
            Interactive ceremony verification &amp; credential storage inspector
          </p>
        </div>
        <div
          role="status"
          aria-live="polite"
          className={`connection-badge connection-badge--${connectionState.status}`}
        >
          {formatConnectionLabel(connectionState)}
        </div>
      </header>

      <nav className="playground-tabs" role="tablist" aria-label="Playground sections">
        {PLAYGROUND_TABS.map((tab) => {
          const isSelected = tab.id === activeTabId;
          return (
            <button
              key={tab.id}
              id={`tab-${tab.id}`}
              type="button"
              role="tab"
              aria-selected={isSelected}
              aria-controls={`panel-${tab.id}`}
              className={`playground-tab${isSelected ? ' playground-tab--active' : ''}`}
              onClick={() => setActiveTabId(tab.id)}
            >
              {tab.label}
            </button>
          );
        })}
      </nav>

      <main
        id={`panel-${activeTab.id}`}
        role="tabpanel"
        aria-labelledby={`tab-${activeTab.id}`}
        className="playground-panel"
      >
        <h2 className="playground-panel-title">{activeTab.label}</h2>
        <p className="playground-panel-description">{activeTab.description}</p>
      </main>
    </div>
  );
}
