import { Handle, Position, type Node, type NodeProps } from '@xyflow/react';
import { Loader2 } from 'lucide-react';

import { useI18n } from '@/i18n/locale';
import { cn } from '@/lib/cn';

import { NODE_HEIGHT, NODE_WIDTH, type ExpandDirection, type ViewGraphNode } from '../../lib/topology-view-graph';
import { CMDBIcon } from '../CMDBIcon';
import { LayerChip } from '../LayerChip';
import { useNodeFlags } from './canvasState';

export type ViewNodeBadge =
  | { kind: 'none' }
  | { kind: 'count'; count: number }
  | { kind: 'expanded' }
  | { kind: 'loading' };

export type ViewNodePayload = {
  node: ViewGraphNode;
  badges: Record<ExpandDirection, ViewNodeBadge>;
  onOpen(id: number): void;
  onToggle(id: number, direction: ExpandDirection): void;
  onFocusEnter(id: number): void;
  onFocusLeave(id: number): void;
};

const hiddenHandle = {
  opacity: 0,
  width: 1,
  height: 1,
  border: 'none',
  background: 'transparent',
} as const;

function badgeText(
  direction: ExpandDirection,
  badge: ViewNodeBadge,
  tr: (zh: string, en: string) => string,
): string {
  const sideZh = direction === 'children' ? '下游节点' : '上游节点';
  const sideEn = direction === 'children' ? 'downstream nodes' : 'upstream nodes';
  switch (badge.kind) {
    case 'count':
      return tr(`展开 ${badge.count} 个${sideZh}`, `Expand ${badge.count} ${sideEn}`);
    case 'expanded':
      return tr(`收起${sideZh}`, `Collapse ${sideEn}`);
    case 'loading':
      return tr(`正在加载${sideZh}`, `Loading ${sideEn}`);
    default:
      return '';
  }
}

export function ViewNodeCard({ data }: { data: ViewNodePayload }) {
  const { tr } = useI18n();
  const { node, badges } = data;
  const flags = useNodeFlags(node.id);
  const color = 'var(--cmdb-layer-color)';
  const directions: ExpandDirection[] = ['parents', 'children'];

  return (
    <div
      role="button"
      tabIndex={0}
      aria-label={`${node.name} · ${node.modelAlias}`}
      data-layer={node.layer}
      data-selected={flags.selected ? 'true' : undefined}
      data-focused={flags.focused ? 'true' : undefined}
      data-dimmed={flags.dimmed ? 'true' : 'false'}
      data-hit={flags.hit ? 'true' : undefined}
      className={cn(
        'cmdb-view-node cmdb-layer relative flex min-w-0 items-center gap-2 rounded-xl border px-2.5 text-left transition-opacity duration-150 focus-visible:outline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-indigo-500',
        flags.dimmed && 'is-dimmed',
      )}
      style={{
        width: NODE_WIDTH,
        height: NODE_HEIGHT,
        opacity: flags.dimmed ? 0.18 : 1,
        borderColor: color,
        boxShadow: flags.selected
          ? `0 0 0 2px ${color}`
          : flags.focused || flags.hit
            ? `0 0 0 2px color-mix(in srgb, ${color} 55%, transparent)`
            : undefined,
      }}
      onClick={() => data.onOpen(node.id)}
      onMouseEnter={() => data.onFocusEnter(node.id)}
      onMouseLeave={() => data.onFocusLeave(node.id)}
      onFocus={() => data.onFocusEnter(node.id)}
      onBlur={() => data.onFocusLeave(node.id)}
      onKeyDown={(event) => {
        if (event.target !== event.currentTarget) return;
        if (event.key === 'Enter' || event.key === ' ') {
          event.preventDefault();
          data.onOpen(node.id);
        }
      }}
    >
      <span
        aria-hidden="true"
        className="absolute inset-y-2 left-0 w-[3px] rounded-r"
        style={{ backgroundColor: color }}
      />
      <span
        className="flex size-7 shrink-0 items-center justify-center rounded-lg"
        style={{
          backgroundColor: `color-mix(in srgb, ${color} 14%, transparent)`,
          color,
        }}
      >
        <CMDBIcon value={node.icon} size={16} label={node.modelAlias} />
      </span>
      <span className="min-w-0 flex-1">
        <span className="block truncate text-xs font-semibold text-text" title={node.name}>
          {node.name}
        </span>
        <span className="flex min-w-0 items-center gap-1">
          <LayerChip layer={node.layer} />
          <span className="block truncate text-[10px] text-text-faint" title={node.modelAlias}>
            {node.modelAlias}
          </span>
        </span>
      </span>
      <span className="nodrag nopan absolute -right-1 -top-2 z-10 flex gap-1">
        {directions.map((direction) => {
          const badge = badges[direction];
          if (badge.kind === 'none') return null;
          const label = badgeText(direction, badge, tr);
          return (
            <button
              key={direction}
              type="button"
              data-direction={direction}
              aria-label={label}
              aria-expanded={badge.kind === 'expanded' ? 'true' : badge.kind === 'count' ? 'false' : undefined}
              title={label}
              disabled={badge.kind === 'loading'}
              className="inline-flex size-[18px] items-center justify-center rounded-full text-[10px] font-semibold text-white shadow-sm disabled:cursor-wait"
              style={{ backgroundColor: badge.kind === 'loading' ? 'var(--text-faint)' : color }}
              onClick={(event) => {
                event.stopPropagation();
                data.onToggle(node.id, direction);
              }}
            >
              {badge.kind === 'count' ? (
                `+${badge.count}`
              ) : badge.kind === 'expanded' ? (
                '−'
              ) : (
                <Loader2 size={10} className="animate-spin" aria-hidden="true" />
              )}
            </button>
          );
        })}
      </span>
    </div>
  );
}

export function TopologyViewNodeView({ data }: NodeProps<Node<ViewNodePayload>>) {
  return (
    <>
      {(['source', 'target'] as const).flatMap((type) =>
        [
          ['left', Position.Left],
          ['right', Position.Right],
          ['top', Position.Top],
          ['bottom', Position.Bottom],
        ].map(([side, position]) => (
          <Handle
            key={`${type}-${side}`}
            id={`${type}-${side}`}
            type={type}
            position={position as Position}
            style={hiddenHandle}
          />
        )),
      )}
      <ViewNodeCard data={data} />
    </>
  );
}
