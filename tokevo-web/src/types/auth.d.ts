
/**
 * OAuth 2.0 token response from the backend
 */
interface OAuthTokenResponse {
  access_token: string;
  refresh_token: string;
  token_type: string;
  expires_in: number;
}
