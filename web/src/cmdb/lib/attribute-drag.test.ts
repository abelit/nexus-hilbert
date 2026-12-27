import { describe, expect, it } from 'vitest';

import { editableGroupIDs, planAttributeDrop, reorderedAttributeGroupIDs } from './attribute-drag';

describe('attribute drag plans', () => {
  it('reorders own sections while keeping empty sections in their slots', () => {
    const all = [
      { id: 1 },
      { id: 2 },
      { id: 3 },
    ];
    const nextSections = [
      { groupID: 3, inherited: false },
      { groupID: 1, inherited: false },
    ];
    // Group 2 is empty and hidden from the attributes view; it keeps its slot.
    expect(reorderedAttributeGroupIDs(all, nextSections)).toEqual([3, 2, 1]);
  });

  it('ignores inherited and catch-all sections in the writable order', () => {
    const all = [
      { id: 1 },
      { id: 2, inherited: true },
      { id: 3, is_other: true },
      { id: 4 },
    ];
    expect(editableGroupIDs(all)).toEqual([1, 4]);
    expect(
      reorderedAttributeGroupIDs(all, [
        { groupID: 4, inherited: false },
        { groupID: 1, inherited: false },
        { groupID: 2, inherited: true },
      ]),
    ).toEqual([4, 1]);
  });

  it('transfers between grouped sections with the target index', () => {
    expect(planAttributeDrop(10, 11, [{ id: 1 }, { id: 2 }], 2)).toEqual({
      kind: 'transfer',
      fromGroupID: 10,
      toGroupID: 11,
      order: 1,
    });
  });

  it('reorders the ungrouped section through binding order', () => {
    expect(planAttributeDrop(null, null, [{ id: 1 }, { id: 2 }], 1)).toEqual({
      kind: 'bindings',
      rows: [1, 2],
    });
  });

  it('returns null when the dropped item is not in the target rows', () => {
    expect(planAttributeDrop(10, 11, [{ id: 1 }], 99)).toBeNull();
  });
});
