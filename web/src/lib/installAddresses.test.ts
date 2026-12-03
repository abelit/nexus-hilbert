import { describe, expect, it } from 'vitest';

import {
  addressFromBaseUrl,
  buildInstallAddresses,
  buildInstallCommands,
  currentInstallAddress,
  defaultInstallAddressKind,
  normalizeBaseUrl,
} from './installAddresses';

describe('normalizeBaseUrl', () => {
  it('accepts absolute http(s) URLs and strips a trailing slash', () => {
    expect(normalizeBaseUrl('https://nexus-hilbert.example.com')).toBe('https://nexus-hilbert.example.com');
    expect(normalizeBaseUrl('  https://nexus-hilbert.example.com/  ')).toBe('https://nexus-hilbert.example.com');
    expect(normalizeBaseUrl('http://10.0.0.10:8443')).toBe('http://10.0.0.10:8443');
  });

  it('rejects empty, relative, credential, query, fragment, and path values', () => {
    for (const value of [
      '',
      '   ',
      'nexus-hilbert.example.com',
      'ftp://nexus-hilbert.example.com',
      'https://user:pass@nexus-hilbert.example.com',
      'https://nexus-hilbert.example.com?x=1',
      'https://nexus-hilbert.example.com#x',
      'https://nexus-hilbert.example.com/nexus-hilbert',
    ]) {
      expect(normalizeBaseUrl(value)).toBeNull();
    }
  });
});

describe('addressFromBaseUrl', () => {
  it('derives host and tunnel address from the base URL', () => {
    expect(addressFromBaseUrl('internal', 'https://nexus-hilbert.internal:8443')).toEqual({
      kind: 'internal',
      baseUrl: 'https://nexus-hilbert.internal:8443',
      host: 'nexus-hilbert.internal:8443',
      edgeAddr: 'nexus-hilbert.internal:40012',
    });
  });

  it('brackets IPv6 literals before the tunnel port', () => {
    expect(addressFromBaseUrl('external', 'https://[fd00::1]:443')?.edgeAddr).toBe('[fd00::1]:40012');
  });

  it('returns null for an unusable value', () => {
    expect(addressFromBaseUrl('internal', 'not a url')).toBeNull();
  });
});

describe('buildInstallAddresses', () => {
  const location = { protocol: 'https:', host: 'nexus-hilbert.example.com', hostname: 'nexus-hilbert.example.com' };

  it('lists internal then external when both are configured', () => {
    const options = buildInstallAddresses('https://nexus-hilbert.intra', 'https://nexus-hilbert.example.com', location);
    expect(options.map((option) => option.kind)).toEqual(['internal', 'external']);
  });

  it('falls back to the current browser origin when nothing is configured', () => {
    const options = buildInstallAddresses(undefined, '', location);
    expect(options).toHaveLength(1);
    expect(options[0]).toMatchObject({
      kind: 'current',
      baseUrl: 'https://nexus-hilbert.example.com',
      host: 'nexus-hilbert.example.com',
    });
  });

  it('skips an invalid configured value', () => {
    const options = buildInstallAddresses('nope', 'https://nexus-hilbert.example.com', location);
    expect(options.map((option) => option.kind)).toEqual(['external']);
  });
});

describe('defaultInstallAddressKind', () => {
  const location = { protocol: 'https:', host: 'nexus-hilbert.intra', hostname: 'nexus-hilbert.intra' };

  it('prefers the option matching the current host', () => {
    const options = buildInstallAddresses('https://nexus-hilbert.intra', 'https://nexus-hilbert.example.com', location);
    expect(defaultInstallAddressKind(options, location)).toBe('internal');
  });

  it('falls back to the first option otherwise', () => {
    const options = buildInstallAddresses('https://other.intra', 'https://nexus-hilbert.example.com', location);
    expect(defaultInstallAddressKind(options, location)).toBe('internal');
  });
});

describe('buildInstallCommands', () => {
  const address = addressFromBaseUrl('internal', 'https://nexus-hilbert.intra:8443')!;

  it('uses the internal base URL everywhere in the single-device command', () => {
    const commands = buildInstallCommands(address, { accessKey: 'AK', secretKey: 'SK' });
    expect(commands.linux.command).toContain('curl -k -sSL https://nexus-hilbert.intra:8443/install.sh');
    expect(commands.linux.command).toContain('--server-http-addr=nexus-hilbert.intra:8443');
    expect(commands.linux.command).toContain('--server-edge-addr=nexus-hilbert.intra:40012');
    expect(commands.linux.command).not.toContain('--tls-insecure');
    expect(commands.windows.display).toContain("$u='https://nexus-hilbert.intra:8443/edge/windows/nexus-hilbert-edge-installer.exe'");
    expect(commands.windows.display).toContain("'--manager-url','https://nexus-hilbert.intra:8443'");
    expect(commands.windows.display).toContain("'--access-key','AK'");
    expect(commands.windows.display).toContain('& $f @a');
    expect(commands.windows.display).toContain('ServerCertificateValidationCallback');
    expect(commands.windows.command).not.toContain('\n');
  });

  it('keeps --tls-insecure for enrollment commands', () => {
    const commands = buildInstallCommands(address, { enrollmentToken: 'TOKEN' });
    expect(commands.linux.command).toContain('--enrollment-token=TOKEN');
    expect(commands.linux.command).toContain('--tls-insecure');
    expect(commands.linux.display).toContain('--server-edge-addr=nexus-hilbert.intra:40012');
    expect(commands.windows.display).toContain("'--manager-url','https://nexus-hilbert.intra:8443'");
    expect(commands.windows.display).toContain("'--enrollment-token','TOKEN'");
    expect(commands.windows.display).toContain('& $f @a');
  });
});

describe('currentInstallAddress', () => {
  it('normalizes the browser origin', () => {
    expect(
      currentInstallAddress({ protocol: 'http:', host: 'localhost:8080', hostname: 'localhost' }),
    ).toMatchObject({ kind: 'current', baseUrl: 'http://localhost:8080', host: 'localhost:8080' });
  });
});
