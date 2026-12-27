import {
  BaseEdge,
  EdgeLabelRenderer,
  getBezierPath,
  getSimpleBezierPath,
  getSmoothStepPath,
  getStraightPath,
  type EdgeProps,
} from '@xyflow/react';

import { RelationEdgeChip } from '../RelationEdgeChip';

// A relation-view edge. The layout picks the path shape; the label is the same
// shared chip the model-config topology uses, so the cardinality shows on the
// chip's top border here too.

export type RelationGraphEdgeData = {
  /** The relation type name. */
  name: string;
  /** Compact cardinality, e.g. `1:N`; absent for an unknown code. */
  cardinality?: string;
  color?: string;
  showLabel: boolean;
  pathType: 'smoothstep' | 'straight' | 'simplebezier' | 'bezier';
  /** Layered layout supplies an orthogonal route that avoids every card. */
  points?: Array<{ x: number; y: number }>;
  labelPoint?: { x: number; y: number };
};

const FALLBACK_COLOR = '#94a3b8';

function roundedOrthogonalPath(points: Array<{ x: number; y: number }>, radius = 10): string {
  if (points.length < 2) return '';
  let path = `M ${points[0].x} ${points[0].y}`;
  for (let index = 1; index < points.length - 1; index += 1) {
    const prev = points[index - 1];
    const current = points[index];
    const next = points[index + 1];
    const inX = current.x - prev.x;
    const inY = current.y - prev.y;
    const outX = next.x - current.x;
    const outY = next.y - current.y;
    const inLength = Math.hypot(inX, inY);
    const outLength = Math.hypot(outX, outY);
    if (inLength < 0.01 || outLength < 0.01) continue;
    const cut = Math.min(radius, inLength / 2, outLength / 2);
    const before = {
      x: current.x - (inX / inLength) * cut,
      y: current.y - (inY / inLength) * cut,
    };
    const after = {
      x: current.x + (outX / outLength) * cut,
      y: current.y + (outY / outLength) * cut,
    };
    path += ` L ${before.x} ${before.y} Q ${current.x} ${current.y} ${after.x} ${after.y}`;
  }
  const last = points[points.length - 1];
  path += ` L ${last.x} ${last.y}`;
  return path;
}

export function RelationGraphEdge(props: EdgeProps) {
  const data = (props.data ?? {}) as Partial<RelationGraphEdgeData>;
  const color = data.color ?? FALLBACK_COLOR;
  const showLabel = data.showLabel ?? false;
  const ends = {
    sourceX: props.sourceX,
    sourceY: props.sourceY,
    sourcePosition: props.sourcePosition,
    targetX: props.targetX,
    targetY: props.targetY,
    targetPosition: props.targetPosition,
  };

  let path: string;
  let labelX: number;
  let labelY: number;
  if (data.points && data.points.length >= 2) {
    path = roundedOrthogonalPath(data.points);
    if (data.labelPoint) {
      labelX = data.labelPoint.x;
      labelY = data.labelPoint.y;
    } else {
      const a = data.points[0];
      const b = data.points[data.points.length - 1];
      labelX = (a.x + b.x) / 2;
      labelY = (a.y + b.y) / 2;
    }
  } else {
    switch (data.pathType) {
      case 'straight':
        [path, labelX, labelY] = getStraightPath(ends);
        break;
      case 'simplebezier':
        [path, labelX, labelY] = getSimpleBezierPath(ends);
        break;
      case 'smoothstep':
        [path, labelX, labelY] = getSmoothStepPath(ends);
        break;
      default:
        [path, labelX, labelY] = getBezierPath(ends);
    }
  }

  return (
    <>
      <BaseEdge id={props.id} path={path} markerEnd={props.markerEnd} style={props.style} />
      {showLabel && data.name ? (
        <EdgeLabelRenderer>
          <RelationEdgeChip
            name={data.name}
            cardinality={data.cardinality}
            color={color}
            x={labelX}
            y={labelY}
          />
        </EdgeLabelRenderer>
      ) : null}
    </>
  );
}
