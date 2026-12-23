/** What an application adds to the shared session. */
export interface SessionConfig {
  /** Drops every cache that belongs to the signed-in person; runs when the person changes. */
  onIdentityChange: () => void;
  /** Runs after someone signed in on this device. */
  onSignIn?: (userId: string) => void;
  /**
   * This application's own callback address. Without it the deployment's
   * `oauth_redirect_uri` applies, which is the customer app's.
   */
  callbackUri?: () => string;
}

let config: SessionConfig = { onIdentityChange: () => {} };

/** Called once, by the module through which the application imports `useAuth`. */
export function configureSession(next: SessionConfig): void {
  config = next;
}

export const sessionConfig = (): SessionConfig => config;
