import { ApiError, type ApiClient } from '../../lib/api/client';

export const passwordHint = 'Use at least 8 characters.';

export function validNewPassword(password: string): boolean {
  return [...password].length >= 8;
}

export function passwordFailure(cause: unknown): string {
  return cause instanceof ApiError && cause.status === 403
    ? 'Current password is incorrect.'
    : 'The password could not be changed.';
}

export function changeAccountPassword(api: ApiClient, currentPassword: string, newPassword: string) {
  return api.request<void>('/g0litellama/v1/account/password', {
    method: 'PATCH',
    headers: { 'content-type': 'application/json' },
    body: JSON.stringify({ currentPassword, newPassword }),
  });
}

export async function readAPIKey(api: ApiClient, replace = false): Promise<string> {
  const result = await api.request<{ apiKey: string }>('/g0litellama/v1/account/api-key', {
    method: replace ? 'POST' : 'GET',
  });
  return result.apiKey;
}

export function signOutAccount(api: ApiClient) {
  return api.request<void>('/g0litellama/v1/account/logout', { method: 'POST' });
}
