export interface User {
  id: string;
  name: string;
  email: string;
  organization_id?: number;
  avatar?: string;
  pro?: boolean;
}

/** What every sign-in and refresh route answers with. */
export interface OAuthTokenResponse {
  access_token: string;
  refresh_token: string;
  token_type: string;
  expires_in: number;
}
