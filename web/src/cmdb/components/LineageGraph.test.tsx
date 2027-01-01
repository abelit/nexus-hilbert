import { fireEvent, render, screen } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';

vi.mock('@xyflow/react', () => ({
  ReactFlow: () => <div data-testid="react-flow" />,
  Background: () => null,
  Controls: () => null,
  Handle: () => null,
  MarkerType: { ArrowClosed: 'arrow-closed' },
  Position: { Left: 'left', Right: 'right' },
}));

import { LineageGraph } from './LineageGraph';

function renderGraph(props: Partial<React.ComponentProps<typeof LineageGraph>> = {}) {
  const onExitFullscreen = vi.fn();
  render(
    <LineageGraph
      root={8}
      byID={new Map([[8, { id: 8, model: 'host', type_id: 1, alias: '主机', name: 'app-8' }]])}
      links={[]}
      highlight="all"
      focus={8}
      center={0}
      layout="direction"
      onEdge={() => {}}
      onNode={() => {}}
      onExitFullscreen={onExitFullscreen}
      {...props}
    />,
  );
  return { onExitFullscreen };
}

describe('LineageGraph fullscreen', () => {
  beforeEach(() => {
    // The exit control and its assertions use the Chinese label; pin the UI
    // language so a CI runner outside a CN timezone does not flip to English.
    localStorage.setItem('nexus-hilbert-locale', 'zh-CN');
  });

  it('marks the canvas fullscreen and exposes the exit control', () => {
    const { onExitFullscreen } = renderGraph({ fullscreen: true });

    expect(screen.getByTestId('lineage-graph')).toHaveClass('is-fullscreen');
    expect(screen.getByTestId('lineage-graph')).toHaveAttribute('data-fullscreen', 'true');
    fireEvent.click(screen.getByRole('button', { name: '关闭全屏' }));
    expect(onExitFullscreen).toHaveBeenCalledOnce();
  });

  it('keeps the inline canvas free of the exit control', () => {
    renderGraph();

    expect(screen.getByTestId('lineage-graph')).not.toHaveClass('is-fullscreen');
    expect(screen.getByTestId('lineage-graph')).toHaveAttribute('data-fullscreen', 'false');
    expect(screen.queryByRole('button', { name: '关闭全屏' })).not.toBeInTheDocument();
  });
});
