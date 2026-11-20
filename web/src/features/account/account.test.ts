import { expect, test } from 'bun:test';
import { ApiError, type ApiClient } from '../../lib/api/client';
import { changeAccountPassword, passwordFailure, readAPIKey, signOutAccount, validNewPassword } from './account';

test('validates a new password by Unicode code points and maps request failures', () => {
  expect(validNewPassword('😀😀😀😀')).toBe(false);
  expect(validNewPassword('😀😀😀😀😀😀😀😀')).toBe(true);
  expect(passwordFailure(new ApiError('forbidden', { status: 403 }))).toBe('Current password is incorrect.');
  expect(passwordFailure(new Error('details'))).toBe('The password could not be changed.');
});

test('uses separate methods to read and replace a key and preserves the account routes', async () => {
  const requests: Array<[string, string | undefined]> = [];
  const api: ApiClient = {
    async request<T>(path: string, init: RequestInit = {}): Promise<T> {
      requests.push([path.replace('/g0litellama/v1/', ''), init.method]);
      return { apiKey: 'fixture' } as T;
    },
  };
  expect(await readAPIKey(api)).toBe('fixture');
  expect(await readAPIKey(api, true)).toBe('fixture');
  await changeAccountPassword(api, 'fixture-old', 'fixture-new');
  await signOutAccount(api);
  expect(requests).toEqual([
    ['account/api-key', 'GET'], ['account/api-key', 'POST'], ['account/password', 'PATCH'], ['account/logout', 'POST'],
  ]);
});
