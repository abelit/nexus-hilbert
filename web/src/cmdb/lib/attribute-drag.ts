// Pure plans for the two attribute-configuration drag surfaces.
//
// The component owns the optimistic section list while a drag is in flight;
// these helpers turn the final drop into the exact backend writes so list and
// grid modes cannot disagree about what a move means.

export type GroupOrderSlot = {
  id: number;
  inherited?: boolean;
  is_other?: boolean;
};

export type SectionOrderSlot = {
  groupID: number | null;
  inherited: boolean;
};

/** The complete own-group order after a section drag, keeping empty groups in place. */
export function reorderedAttributeGroupIDs(
  allGroups: GroupOrderSlot[],
  nextSections: SectionOrderSlot[],
): number[] {
  const ownIDs = allGroups
    .filter((group) => !group.is_other && !group.inherited)
    .map((group) => group.id);
  const visibleNext = nextSections
    .filter((section) => section.groupID != null && !section.inherited)
    .map((section) => section.groupID as number);
  const visible = new Set(visibleNext);
  const slots = [...ownIDs];
  const positions = ownIDs
    .map((id, index) => (visible.has(id) ? index : -1))
    .filter((index) => index >= 0);
  positions.forEach((position, index) => {
    slots[position] = visibleNext[index];
  });
  return slots;
}

export type AttributeDropPlan =
  | { kind: 'bindings'; rows: number[] }
  | {
      kind: 'transfer';
      fromGroupID: number | null;
      toGroupID: number | null;
      order: number;
    };

/**
 * Turns an attribute drop into either a group transfer or a binding-order
 * rewrite for the ungrouped catch-all section.
 */
export function planAttributeDrop(
  sourceGroupID: number | null,
  targetGroupID: number | null,
  targetRows: Array<{ id: number }>,
  itemID: number,
): AttributeDropPlan | null {
  const order = targetRows.findIndex((row) => row.id === itemID);
  if (order < 0) return null;
  if (sourceGroupID == null && targetGroupID == null) {
    return { kind: 'bindings', rows: targetRows.map((row) => row.id) };
  }
  return { kind: 'transfer', fromGroupID: sourceGroupID, toGroupID: targetGroupID, order };
}

/** The group ids a section-level drop may write, in order. */
export function editableGroupIDs(groups: GroupOrderSlot[]): number[] {
  return groups.filter((group) => !group.is_other && !group.inherited).map((group) => group.id);
}
