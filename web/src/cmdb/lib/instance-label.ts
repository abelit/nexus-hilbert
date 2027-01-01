import type { TypeAttribute } from '../api/citype';
import { displayValue } from './valuetype';

// The display-label fallback order shared by the topology root and its
// neighbouring nodes.
//
// THE SAME INSTANCE MUST READ THE SAME WAY wherever it appears on the canvas.
// The root reads instance-detail values while a neighbour reads a search row,
// so without one helper the two paths drift (for example one falling back to
// `name` while the other prints a UUID). Both callers pass the model's
// configured display attribute (`show_name`), never the relation's resolved
// `show_key`: that fallback already collapses to the unique attribute and would
// hide whether a display attribute was configured at all.

const FALLBACK_KEYS = ['name', 'alias'] as const;

export type InstanceLabelInput = {
  /** The model's configured display attribute NAME (`show_name`). */
  showName?: string;
  /** The model's identifying attribute NAME (`unique_key`). */
  uniqueKey?: string;
  /** Effective model attributes, supplying the remaining fallbacks in order. */
  attributes?: TypeAttribute[];
  /** Instance id printed when no attribute carries a value. */
  id?: number | string;
};

export function instanceDisplayLabel(
  values: Record<string, unknown>,
  { showName, uniqueKey, attributes = [], id }: InstanceLabelInput,
): string {
  const candidates = [
    showName,
    ...FALLBACK_KEYS,
    uniqueKey,
    ...attributes.map((attribute) => attribute.name),
  ];
  const seen = new Set<string>();
  for (const key of candidates) {
    if (!key || seen.has(key)) continue;
    seen.add(key);
    const text = displayValue(values[key]).trim();
    if (text) return text;
  }
  return id === undefined ? '' : `#${id}`;
}
