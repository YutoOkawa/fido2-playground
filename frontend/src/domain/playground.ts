export type PlaygroundTabId =
  | 'register'
  | 'authenticate'
  | 'inspector'
  | 'protected-app';

export interface PlaygroundTabMeta {
  readonly id: PlaygroundTabId;
  readonly label: string;
  readonly description: string;
}

export const PLAYGROUND_TABS: readonly PlaygroundTabMeta[] = [
  {
    id: 'register',
    label: 'Register',
    description:
      'Create users and register FIDO2 authenticators with configurable WebAuthn ceremony options.',
  },
  {
    id: 'authenticate',
    label: 'Authenticate',
    description:
      'Verify passkey (discoverable) and username-first FIDO2 assertion flows.',
  },
  {
    id: 'inspector',
    label: 'Storage Inspector',
    description:
      'Inspect stored users, COSE credentials, active challenges, sessions, and ceremony logs.',
  },
  {
    id: 'protected-app',
    label: 'Protected App',
    description:
      'Exercise JWT access tokens, RBAC endpoints, and UV=required step-up re-authentication.',
  },
];
