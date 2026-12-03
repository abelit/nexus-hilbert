import { beforeEach, describe, expect, it } from 'vitest';

import { migrateLegacyStorage } from './storage';

describe('migrateLegacyStorage', () => {
  beforeEach(() => localStorage.clear());

  it('copies legacy keys to new keys and removes the old value', () => {
    localStorage.setItem('ongrid-locale', 'en-US');
    localStorage.setItem('ongrid.auth', '{"state":1}');

    migrateLegacyStorage();

    expect(localStorage.getItem('nexus-hilbert-locale')).toBe('en-US');
    expect(localStorage.getItem('nexus-hilbert.auth')).toBe('{"state":1}');
    expect(localStorage.getItem('ongrid-locale')).toBeNull();
  });

  it('does not overwrite an existing new key', () => {
    localStorage.setItem('ongrid-locale', 'en-US');
    localStorage.setItem('nexus-hilbert-locale', 'zh-CN');

    migrateLegacyStorage();

    expect(localStorage.getItem('nexus-hilbert-locale')).toBe('zh-CN');
    expect(localStorage.getItem('ongrid-locale')).toBeNull();
  });

  it('is a no-op when no legacy keys exist', () => {
    migrateLegacyStorage();
    expect(localStorage.length).toBe(0);
  });
});
