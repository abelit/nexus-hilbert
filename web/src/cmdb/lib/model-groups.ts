import type { CIType } from '../api/citype';
import type { ModelGroup } from '../api/preferences';

// Shared model groups → sections for the model list.
//
// THE GROUPS ARE A SEPARATE SNAPSHOT FROM THE MODELS. A group names model ids;
// the page owns the fresh model rows. Joining here (rather than rendering the
// `ci_types` objects embedded in the group response) keeps `enabled`, `order`
// and `alias` current after an inline edit or toggle.
//
// ONE MODEL BELONGS TO ONE GROUP, BUT THE WIRE DOES NOT ENFORCE IT. The normal
// write path removes a model from any other group, yet a direct database insert
// can leave two membership rows and the backend then returns the model in both
// groups. The first group in the API order wins here, so every visible model
// appears exactly once and the section counts add up.
//
// THE SERVER'S "OTHER" BUCKET IS NOT USED. `/preferences/model-groups` defaults
// `include_ungrouped` to false; if it were true, its bucket would be computed
// from the full model set rather than the page's filtered set. The page appends
// its own trailing bucket after applying search and the enabled filter.

export type ModelGroupLabels = {
  other: string;
  all: string;
  unnamed: string;
};

export type ModelGroupSection = {
  key: string;
  name: string;
  isOther?: boolean;
  rows: CIType[];
};

type Translate = (zh: string, en: string) => string;

/** Shared labels for the synthetic buckets so every surface names them alike. */
export function modelGroupLabels(tr: Translate): ModelGroupLabels {
  return {
    all: tr('全部模型', 'All models'),
    other: tr('未分组', 'Ungrouped'),
    unnamed: tr('未命名分组', 'Untitled group'),
  };
}

/** Display name for a stored group, including the ungrouped and unnamed cases. */
export function modelGroupTitle(
  name: string | null | undefined,
  isOther: boolean | undefined,
  tr: Translate,
): string {
  if (isOther) return tr('未分组', 'Ungrouped');
  return name?.trim() || tr('未命名分组', 'Untitled group');
}

/** The same order the flat list uses, so switching modes does not reorder rows. */
function compareModels(left: CIType, right: CIType): number {
  return left.order - right.order || left.name.localeCompare(right.name);
}

/**
 * Puts models in the operator's subscription order, then the schema's order.
 *
 * `type_ids` is what 我的订阅 arranges. A model the subscription does not name —
 * an unsubscribed model, or every model when the preference could not be read —
 * follows the arranged ones and keeps the catalogue's stable order, so the rail
 * still reaches every model.
 */
export function orderModelsBySubscription(models: CIType[], typeIDs: number[]): CIType[] {
  if (typeIDs.length === 0) return models;
  const rank = new Map<number, number>();
  typeIDs.forEach((id, index) => {
    if (!rank.has(id)) rank.set(id, index);
  });
  return [...models].sort((left, right) => {
    const leftRank = rank.get(left.id) ?? Number.MAX_SAFE_INTEGER;
    const rightRank = rank.get(right.id) ?? Number.MAX_SAFE_INTEGER;
    if (leftRank !== rightRank) return leftRank - rightRank;
    return compareModels(left, right);
  });
}

export function groupModels(
  models: CIType[],
  groups: ModelGroup[],
  labels: ModelGroupLabels,
): ModelGroupSection[] {
  if (models.length === 0) return [];

  const realGroups = groups.filter((group) => !group.is_other);
  if (realGroups.length === 0) {
    return [{ key: 'all', name: labels.all, rows: [...models].sort(compareModels) }];
  }

  const byID = new Map(models.map((model) => [model.id, model]));
  const claimed = new Set<number>();
  const sections: ModelGroupSection[] = [];

  realGroups.forEach((group, index) => {
    const rows: CIType[] = [];
    for (const member of group.ci_types ?? []) {
      const model = byID.get(member.id);
      if (!model || claimed.has(model.id)) continue;
      claimed.add(model.id);
      rows.push(model);
    }
    if (rows.length === 0) return;
    // THE API ORDER IS THE ARRANGEMENT. A group's `ci_types` comes back in the
    // membership order a drag stores; re-sorting by the model's global `order`
    // would discard it and make every drop snap back on the next read.
    sections.push({
      key: group.id != null ? `g:${group.id}` : `g-anon-${index}`,
      name: group.name?.trim() || labels.unnamed,
      rows,
    });
  });

  const rest = models.filter((model) => !claimed.has(model.id)).sort(compareModels);
  if (rest.length > 0) {
    sections.push({ key: 'other', name: labels.other, isOther: true, rows: rest });
  }

  return sections;
}
