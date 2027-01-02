// Helpers for saving a hosted artifact's HTML as a standalone file.
// Titles are user/agent-derived, so sanitize before they become filenames.

const MAX_STEM_LENGTH = 80;

export function artifactDownloadFilename(title: string, id: string): string {
  const sanitized = Array.from((title ?? '').trim())
    // Reserved filename characters and control characters become underscores.
    .map((ch) => {
      const code = ch.charCodeAt(0);
      if (code < 0x20 || code === 0x7f) return '_';
      return /[\\/:*?"<>|]/.test(ch) ? '_' : ch;
    })
    .join('')
    // Leading/trailing dots are hidden or traversal-like on some platforms.
    .replace(/^\.+|\.+$/g, '')
    .trim();
  // Truncate by code points before joining so astral characters are not split.
  const stem = Array.from(sanitized || (id ?? '').trim() || 'artifact')
    .slice(0, MAX_STEM_LENGTH)
    .join('');
  return `${stem}.html`;
}

/**
 * Starts a browser download for a UTF-8 HTML document.
 *
 * The caller owns the filename (use artifactDownloadFilename) and catches
 * thrown errors so a failed download is not silent. The object URL is revoked
 * on the next task, after the browser has had a chance to start the download.
 */
export function downloadHTML(filename: string, html: string): void {
  const blob = new Blob([html], { type: 'text/html;charset=utf-8' });
  const url = URL.createObjectURL(blob);
  let anchor: HTMLAnchorElement | null = null;
  try {
    anchor = document.createElement('a');
    anchor.href = url;
    anchor.download = filename;
    document.body.appendChild(anchor);
    anchor.click();
  } finally {
    anchor?.remove();
    window.setTimeout(() => URL.revokeObjectURL(url), 0);
  }
}
