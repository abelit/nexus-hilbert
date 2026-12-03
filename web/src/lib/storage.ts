/**
 * Legacy localStorage keys copied to their rebranded names at boot.
 * The old entries are removed after migration; they are never read afterwards.
 */
export const LEGACY_STORAGE_KEYS: Record<string, string> = {
  'ongrid-locale': 'nexus-hilbert-locale',
  'ongrid-theme-preference': 'nexus-hilbert-theme-preference',
  'ongrid.theme': 'nexus-hilbert.theme',
  'ongrid.auth': 'nexus-hilbert.auth',
  'ongrid.model-selection': 'nexus-hilbert.model-selection',
  'ongrid.ui': 'nexus-hilbert.ui',
  'ongrid.observability': 'nexus-hilbert.observability',
  'ongrid.assistant.position': 'nexus-hilbert.assistant.position',
  'ongrid-daily-tools-runs-v1': 'nexus-hilbert-daily-tools-runs-v1',
};

/**
 * Copies legacy keys to their new names without overwriting a value the
 * new key already owns. Safe in private mode and when storage is disabled.
 */
export function migrateLegacyStorage(): void {
  if (typeof localStorage === 'undefined') return;
  try {
    for (const [legacyKey, newKey] of Object.entries(LEGACY_STORAGE_KEYS)) {
      const value = localStorage.getItem(legacyKey);
      if (value === null) continue;
      if (localStorage.getItem(newKey) === null) {
        localStorage.setItem(newKey, value);
      }
      localStorage.removeItem(legacyKey);
    }
  } catch {
    // Storage unavailable: the app falls back to in-memory defaults.
  }
}
