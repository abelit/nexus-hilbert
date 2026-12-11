import { request } from './client';

export interface AccessKey {
  public_id: string;
  name: string;
  scopes: string[];
  created_at: string;
  expires_at: string | null;
  last_used_at: string | null;
}
export interface AccessKeyList {
  items: AccessKey[];
  total: number;
  scopes: string[];
}
export interface CreateAccessKey {
  name: string;
  scopes: string[];
  expires_at: string | null;
}

// AK/SK management for the direct HTTP API. The secret key is returned by
// create only; list and update stay redacted.
export const listAccessKeys = (page = 0) =>
  request<AccessKeyList>('GET', `/iam/access-keys?limit=20&offset=${page * 20}`);
export const createAccessKey = (input: CreateAccessKey) =>
  request<{ item: AccessKey; access_key: string; secret_key: string }>(
    'POST',
    '/iam/access-keys',
    input,
  );
export const updateAccessKey = (id: string, input: CreateAccessKey) =>
  request<{ item: AccessKey }>('PUT', `/iam/access-keys/${encodeURIComponent(id)}`, input);
export const deleteAccessKey = (id: string) =>
  request<void>('DELETE', `/iam/access-keys/${encodeURIComponent(id)}`);
