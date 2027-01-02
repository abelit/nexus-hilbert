import { afterEach, describe, expect, it, vi } from 'vitest';

import { artifactDownloadFilename, downloadHTML } from './artifactDownload';

afterEach(() => {
  vi.useRealTimers();
  vi.restoreAllMocks();
});

describe('artifactDownloadFilename', () => {
  it('sanitizes filenames and falls back to id', () => {
    expect(artifactDownloadFilename('季度/运维:报告', 'abc')).toBe('季度_运维_报告.html');
    expect(artifactDownloadFilename('   ', 'abc')).toBe('abc.html');
    expect(artifactDownloadFilename('.hidden.', 'abc')).toBe('hidden.html');
  });

  it('replaces reserved and control characters and caps the stem length', () => {
    expect(artifactDownloadFilename('a\\b*c?d"e<f>g|h\x01i', 'abc')).toBe('a_b_c_d_e_f_g_h_i.html');
    expect(artifactDownloadFilename('', 'abc')).toBe('abc.html');
    expect(artifactDownloadFilename('..', 'abc')).toBe('abc.html');
    expect(artifactDownloadFilename('x'.repeat(120), 'abc')).toBe(`${'x'.repeat(80)}.html`);
  });

  it('truncates by code points without splitting astral characters', () => {
    const title = `a${'😀'.repeat(90)}`;
    const stem = artifactDownloadFilename(title, 'abc').replace(/\.html$/, '');
    expect(Array.from(stem)).toHaveLength(80);
    expect(stem).toBe(`a${'😀'.repeat(79)}`);
    expect(stem).not.toMatch(/[\uD800-\uDBFF](?![\uDC00-\uDFFF])|(?<![\uD800-\uDBFF])[\uDC00-\uDFFF]/);
  });
});

describe('downloadHTML', () => {
  it('downloads a UTF-8 HTML blob through a temporary anchor and revokes the URL', () => {
    const createObjectURL = vi.fn((_blob: Blob) => 'blob:deck');
    const revokeObjectURL = vi.fn();
    Object.defineProperty(URL, 'createObjectURL', { configurable: true, value: createObjectURL });
    Object.defineProperty(URL, 'revokeObjectURL', { configurable: true, value: revokeObjectURL });
    const click = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(() => {});
    vi.useFakeTimers();

    downloadHTML('deck.html', '<!doctype html><h1>Deck</h1>');

    expect(createObjectURL).toHaveBeenCalledTimes(1);
    const blob = createObjectURL.mock.calls[0]?.[0];
    expect(blob?.type).toBe('text/html;charset=utf-8');
    expect(click).toHaveBeenCalledTimes(1);
    const anchor = click.mock.instances[0] as unknown as HTMLAnchorElement;
    expect(anchor.download).toBe('deck.html');
    expect(anchor.getAttribute('href')).toBe('blob:deck');
    expect(document.body.contains(anchor)).toBe(false);

    vi.runAllTimers();
    expect(revokeObjectURL).toHaveBeenCalledWith('blob:deck');
  });

  it('removes the temporary anchor and revokes the URL even when click throws', () => {
    const createObjectURL = vi.fn((_blob: Blob) => 'blob:broken');
    const revokeObjectURL = vi.fn();
    Object.defineProperty(URL, 'createObjectURL', { configurable: true, value: createObjectURL });
    Object.defineProperty(URL, 'revokeObjectURL', { configurable: true, value: revokeObjectURL });
    const click = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(() => {
      throw new Error('download blocked');
    });
    vi.useFakeTimers();

    expect(() => downloadHTML('deck.html', '<h1>Deck</h1>')).toThrow('download blocked');
    const anchor = click.mock.instances[0] as unknown as HTMLAnchorElement;
    expect(document.body.contains(anchor)).toBe(false);
    vi.runAllTimers();
    expect(revokeObjectURL).toHaveBeenCalledWith('blob:broken');
  });
});
