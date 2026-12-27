import { BaseEdge, EdgeLabelRenderer, getBezierPath, type Edge, type EdgeProps } from '@xyflow/react';

import { RelationEdgeChip } from '../RelationEdgeChip';
import { useEdgeFlags, useEdgeLabelsVisible } from './canvasState';

export type ViewEdgePayload = {
  label: string;
  color: string;
  from: number;
  to: number;
  offset: number;
  showLabel: boolean;
};

export function TopologyViewEdge(props: EdgeProps<Edge<ViewEdgePayload>>) {
  const data = props.data as ViewEdgePayload | undefined;
  const from = data?.from ?? 0;
  const to = data?.to ?? 0;
  const flags = useEdgeFlags(from, to);
  const labelsVisible = useEdgeLabelsVisible();
  if (!data) return null;
  const offset = data.offset ?? 0;
  const opacity = flags.dimmed ? 0.18 : 1;
  const [path, labelX, labelY] = getBezierPath({
    sourceX: props.sourceX,
    sourceY: props.sourceY,
    sourcePosition: props.sourcePosition,
    targetX: props.targetX,
    targetY: props.targetY,
    targetPosition: props.targetPosition,
    curvature: 0.32,
  });
  return (
    <>
      <g transform={`translate(0, ${offset * 12})`}>
        {data.label ? <title>{data.label}</title> : null}
        <BaseEdge
          id={props.id}
          path={path}
          markerEnd={props.markerEnd}
          style={{ ...props.style, stroke: data.color, opacity, strokeWidth: flags.connected ? 2.2 : 1.5 }}
        />
      </g>
      {data.showLabel && data.label && (flags.connected || (!flags.dimmed && labelsVisible)) ? (
        <EdgeLabelRenderer>
          <RelationEdgeChip
            name={data.label}
            color={data.color}
            x={labelX}
            y={labelY}
            offsetY={offset * 12}
            opacity={opacity}
            connected={flags.connected}
            className="cmdb-view-edge-label"
          />
        </EdgeLabelRenderer>
      ) : null}
    </>
  );
}
