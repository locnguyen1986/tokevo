export interface SessionConfig {
  onIdentityChange: () => void;
  onSignIn?: (userId: string) => void;
  callbackUri?: () => string;
}

let config: SessionConfig = { onIdentityChange: () => {} };

export function configureSession(next: SessionConfig): void {
  config = next;
}

export const sessionConfig = (): SessionConfig => config;
