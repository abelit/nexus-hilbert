import { useEffect, useRef } from 'react';
import { cn } from '@/lib/cn';

/**
 * Animated AI-Brain ops background for the AI Brain login style.
 *
 * Port of nexus-cantor's ai-brain-scene: floating service-topology nodes with
 * streaming data-flow labels, an AI brain core anchored to the `.login-logo`
 * element, and the anomaly → decision beam → healing wave loop. Colors follow
 * the `.dark` class on <html>. Honours prefers-reduced-motion by rendering a
 * single static frame instead of animating.
 */
type BrainPalette = {
  node: string;
  anomaly: string;
  healing: string;
  nodeLine: string;
  anomalyLine: string;
  flow: string;
  flowError: string;
  flowLabel: string;
  flowLabelError: string;
  brainStroke: string;
  brainNode: string;
  neuralLine: string;
  chipGlow: string;
  chipGlowRgb: string;
  chipFill: string;
  chipStroke: string;
  chipGradientA: string;
  chipGradientB: string;
  healWave: string;
  healHex: string;
  metricWave: string;
};

const DARK_PALETTE: BrainPalette = {
  node: '#00f2fe', anomaly: '#ff3366', healing: '#ffd700',
  nodeLine: '0,242,254', anomalyLine: '255,51,102',
  flow: '0,242,254', flowError: '255,51,102',
  flowLabel: '120,220,255', flowLabelError: '255,100,120',
  brainStroke: '0,242,254', brainNode: '0,242,254', neuralLine: '157,80,187',
  chipGlow: '#00f2fe', chipGlowRgb: '0,242,254', chipFill: '10,20,38',
  chipStroke: '0,242,254', chipGradientA: '#00f2fe', chipGradientB: '#9d50bb',
  healWave: '0,255,170', healHex: '#00ffaa', metricWave: '0,242,254',
};

const LIGHT_PALETTE: BrainPalette = {
  node: '#0e7490', anomaly: '#e11d48', healing: '#ca8a04',
  nodeLine: '14,116,144', anomalyLine: '225,29,72',
  flow: '14,116,144', flowError: '225,29,72',
  flowLabel: '2,132,199', flowLabelError: '225,90,110',
  brainStroke: '14,116,144', brainNode: '14,116,144', neuralLine: '147,51,234',
  chipGlow: '#0e7490', chipGlowRgb: '14,116,144', chipFill: '10,20,38',
  chipStroke: '14,116,144', chipGradientA: '#0e7490', chipGradientB: '#7c3aed',
  healWave: '5,150,105', healHex: '#059669', metricWave: '14,116,144',
};

const rgba = (triplet: string, alpha: number) => `rgba(${triplet}, ${alpha})`;

const UNITS_NORMAL = ['QPS', 'MB/s', 'ms', 'req/s', 'KB/s'];
const UNITS_ANOMALY = ['500 Error', 'Latency Spike', 'Timeout', '499 Drop'];

function randomUnit(isError: boolean): string {
  if (isError) {
    const label = UNITS_ANOMALY[Math.floor(Math.random() * UNITS_ANOMALY.length)];
    if (label.includes('Error') || label.includes('Drop')) return label;
    return `${(Math.random() * 800 + 400).toFixed(0)}ms`;
  }
  const type = UNITS_NORMAL[Math.floor(Math.random() * UNITS_NORMAL.length)];
  if (type === 'QPS' || type === 'req/s') return `${(Math.random() * 3 + 0.2).toFixed(1)}k ${type}`;
  if (type === 'MB/s') return `${(Math.random() * 40 + 2).toFixed(1)} MB/s`;
  if (type === 'KB/s') return `${(Math.random() * 500 + 50).toFixed(0)} KB/s`;
  return `${(Math.random() * 15 + 2).toFixed(0)}ms`;
}

type NodeStatus = 'normal' | 'anomaly' | 'healing';

type ServiceNode = {
  x: number; y: number; vx: number; vy: number;
  baseRadius: number; status: NodeStatus;
};
type DataFlow = {
  startNode: ServiceNode; endNode: ServiceNode;
  progress: number; speed: number; length: number;
  isErrorFlow: boolean; hasLabel: boolean; unitLabel: string;
};
type Beam = {
  startX: number; startY: number; targetNode: ServiceNode;
  progress: number; speed: number; length: number;
};
type ScanWave = {
  x: number; y: number; radius: number; maxRadius: number;
  targetNode: ServiceNode; opacity: number;
};
type BrainPoint = { x: number; y: number; vx: number; vy: number; radius: number };

export function AiBrainScene({ className }: { className?: string }) {
  const containerRef = useRef<HTMLDivElement>(null);

  useEffect(() => {
    const container = containerRef.current;
    if (!container) return;
    return buildScene(container);
  }, []);

  return <div ref={containerRef} className={cn('ai-brain-scene', className)} aria-hidden="true" />;
}

function buildScene(container: HTMLDivElement): () => void {
  const canvas = document.createElement('canvas');
  canvas.style.position = 'absolute';
  canvas.style.inset = '0';
  canvas.style.display = 'block';
  container.appendChild(canvas);
  const maybeCtx = canvas.getContext('2d');
  if (!maybeCtx) {
    canvas.remove();
    return () => {};
  }
  const ctx: CanvasRenderingContext2D = maybeCtx;

  const root = document.documentElement;
  let palette: BrainPalette = root.classList.contains('dark') ? DARK_PALETTE : LIGHT_PALETTE;

  const dpr = Math.min(window.devicePixelRatio || 1, 2);
  let width = 0;
  let height = 0;
  let time = 0;

  const nodes: ServiceNode[] = [];
  let brainNodes: BrainPoint[] = [];
  const flows: DataFlow[] = [];
  const scans: ScanWave[] = [];
  const beams: Beam[] = [];
  let brainCenterX = 0;
  let brainCenterY = 0;

  const getBrainCenter = () => ({ x: brainCenterX, y: brainCenterY });

  const isInBrainArea = (x: number, y: number, cx: number, cy: number, scale: number) => {
    const dx = (x - cx) / (120 * scale);
    const dy = (y - cy) / (120 * scale);
    const dist = dx * dx + dy * dy;
    return dist < 0.8 && !(Math.abs(dx) < 0.1 && dy > 0.35);
  };

  const makeNode = (): ServiceNode => ({
    x: Math.random() * width,
    y: Math.random() * height,
    vx: (Math.random() - 0.5) * 0.4,
    vy: (Math.random() - 0.5) * 0.4,
    baseRadius: Math.random() * 3 + 2,
    status: 'normal',
  });

  const initBrainNodes = () => {
    brainNodes = [];
    const cx = brainCenterX;
    const cy = brainCenterY;
    const scale = 0.65;
    for (let i = 0; i < 40; i++) {
      let x = 0;
      let y = 0;
      let guard = 0;
      do {
        x = cx + (Math.random() - 0.5) * 240 * scale;
        y = cy + (Math.random() - 0.5) * 240 * scale;
        guard++;
      } while (!isInBrainArea(x, y, cx, cy, scale) && guard < 100);
      brainNodes.push({
        x, y,
        vx: (Math.random() - 0.5) * 0.4,
        vy: (Math.random() - 0.5) * 0.4,
        radius: Math.random() * 1.8 + 1.2,
      });
    }
  };

  const updateBrainAnchor = () => {
    const logo = document.querySelector<HTMLElement>('.login-logo');
    const rect = logo?.getBoundingClientRect();
    if (rect && rect.width > 0 && rect.height > 0) {
      brainCenterX = rect.left + rect.width / 2;
      brainCenterY = rect.top + rect.height / 2;
    } else {
      brainCenterX = Math.max(160, width * 0.18);
      brainCenterY = height / 2;
    }
  };

  const resize = () => {
    const rect = container.getBoundingClientRect();
    width = Math.max(1, rect.width);
    height = Math.max(1, rect.height);
    canvas.width = Math.round(width * dpr);
    canvas.height = Math.round(height * dpr);
    ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
    updateBrainAnchor();
    initBrainNodes();
  };

  const updateNode = (node: ServiceNode) => {
    node.x += node.vx;
    node.y += node.vy;
    if (node.x < 50 || node.x > width - 50) node.vx *= -1;
    if (node.y < 50 || node.y > height - 50) node.vy *= -1;
    if (node.status === 'normal' && Math.random() < 0.0004) {
      node.status = 'anomaly';
      const brain = getBrainCenter();
      beams.push({ startX: brain.x, startY: brain.y, targetNode: node, progress: 0, speed: 0.025, length: 0.25 });
    }
  };

  const drawNode = (node: ServiceNode) => {
    ctx.beginPath();
    ctx.arc(node.x, node.y, node.baseRadius, 0, Math.PI * 2);
    const color = node.status === 'anomaly' ? palette.anomaly : node.status === 'healing' ? palette.healing : palette.node;
    ctx.fillStyle = color;
    ctx.shadowBlur = node.status === 'anomaly' ? 20 : 10;
    ctx.shadowColor = color;
    ctx.fill();
    ctx.shadowBlur = 0;
    if (node.status === 'anomaly') {
      const pulseR = node.baseRadius + Math.sin(time * 0.1) * 6 + 6;
      ctx.beginPath();
      ctx.arc(node.x, node.y, pulseR, 0, Math.PI * 2);
      ctx.strokeStyle = rgba(palette.anomalyLine, 0.4);
      ctx.lineWidth = 1.5;
      ctx.stroke();
    }
  };

  const drawFlow = (flow: DataFlow) => {
    const sx = flow.startNode.x + (flow.endNode.x - flow.startNode.x) * Math.max(0, flow.progress - flow.length);
    const sy = flow.startNode.y + (flow.endNode.y - flow.startNode.y) * Math.max(0, flow.progress - flow.length);
    const ex = flow.startNode.x + (flow.endNode.x - flow.startNode.x) * Math.min(1, flow.progress);
    const ey = flow.startNode.y + (flow.endNode.y - flow.startNode.y) * Math.min(1, flow.progress);
    const color = flow.isErrorFlow ? rgba(palette.flowError, 0.85) : rgba(palette.flow, 0.75);
    ctx.beginPath();
    ctx.moveTo(sx, sy);
    ctx.lineTo(ex, ey);
    ctx.strokeStyle = color;
    ctx.lineWidth = 1.5;
    ctx.shadowBlur = 6;
    ctx.shadowColor = color;
    ctx.stroke();
    ctx.shadowBlur = 0;
    if (flow.hasLabel && flow.progress > 0.1 && flow.progress < 0.9) {
      const alpha = Math.sin(flow.progress * Math.PI) * 0.6;
      ctx.font = '9px SF Mono, Monaco, Consolas, monospace';
      ctx.fillStyle = flow.isErrorFlow ? rgba(palette.flowLabelError, alpha) : rgba(palette.flowLabel, alpha);
      ctx.fillText(flow.unitLabel, (sx + ex) / 2, (sy + ey) / 2 - 6);
    }
  };

  const drawBeam = (beam: Beam) => {
    const ex = beam.startX + (beam.targetNode.x - beam.startX) * Math.min(1, beam.progress);
    const ey = beam.startY + (beam.targetNode.y - beam.startY) * Math.min(1, beam.progress);
    const sx = beam.startX + (beam.targetNode.x - beam.startX) * Math.max(0, beam.progress - beam.length);
    const sy = beam.startY + (beam.targetNode.y - beam.startY) * Math.max(0, beam.progress - beam.length);
    ctx.beginPath();
    ctx.moveTo(sx, sy);
    ctx.lineTo(ex, ey);
    ctx.strokeStyle = palette.healHex;
    ctx.lineWidth = 2.5;
    ctx.shadowBlur = 12;
    ctx.shadowColor = palette.healHex;
    ctx.stroke();
    ctx.shadowBlur = 0;
    if (beam.progress > 0.2 && beam.progress < 0.8) {
      ctx.font = 'bold 9px SF Mono, Consolas, monospace';
      ctx.fillStyle = rgba(palette.healWave, 0.9);
      ctx.fillText('AI_HEAL_EXEC()', (sx + ex) / 2, (sy + ey) / 2 - 8);
    }
  };

  const drawScan = (scan: ScanWave) => {
    if (scan.opacity <= 0) return;
    ctx.beginPath();
    ctx.arc(scan.x, scan.y, scan.radius, 0, Math.PI * 2);
    ctx.strokeStyle = rgba(palette.healWave, scan.opacity);
    ctx.lineWidth = 2;
    ctx.stroke();
  };

  const drawBrainCore = () => {
    const cx = brainCenterX;
    const cy = brainCenterY;
    const scale = 0.65;
    ctx.save();
    ctx.translate(cx, cy);
    ctx.scale(scale, scale);
    ctx.beginPath();
    ctx.moveTo(0, -100);
    ctx.bezierCurveTo(-55, -100, -110, -60, -110, 10);
    ctx.bezierCurveTo(-110, 60, -70, 100, -15, 100);
    ctx.bezierCurveTo(-8, 100, -4, 85, -4, 70);
    ctx.bezierCurveTo(-4, 20, -8, -40, 0, -100);
    ctx.moveTo(0, -100);
    ctx.bezierCurveTo(55, -100, 110, -60, 110, 10);
    ctx.bezierCurveTo(110, 60, 70, 100, 15, 100);
    ctx.bezierCurveTo(8, 100, 4, 85, 4, 70);
    ctx.bezierCurveTo(4, 20, 8, -40, 0, -100);
    ctx.strokeStyle = rgba(palette.brainStroke, 0.3);
    ctx.lineWidth = 1.5;
    ctx.setLineDash([5, 4]);
    ctx.stroke();
    ctx.setLineDash([]);
    ctx.restore();

    for (let i = 0; i < brainNodes.length; i++) {
      const node = brainNodes[i];
      node.x += node.vx;
      node.y += node.vy;
      if (!isInBrainArea(node.x, node.y, cx, cy, scale)) {
        node.vx *= -1;
        node.vy *= -1;
      }
      ctx.beginPath();
      ctx.arc(node.x, node.y, node.radius, 0, Math.PI * 2);
      ctx.fillStyle = rgba(palette.brainNode, 0.85);
      ctx.fill();
      for (let j = i + 1; j < brainNodes.length; j++) {
        const target = brainNodes[j];
        const dist = Math.hypot(node.x - target.x, node.y - target.y);
        if (dist < 45 * scale) {
          ctx.beginPath();
          ctx.moveTo(node.x, node.y);
          ctx.lineTo(target.x, target.y);
          ctx.strokeStyle = rgba(palette.neuralLine, (1 - dist / (45 * scale)) * 0.6);
          ctx.lineWidth = 0.8;
          ctx.stroke();
        }
      }
    }

    ctx.save();
    ctx.translate(cx, cy);
    const pulse = Math.sin(time * 0.05) * 2;
    const halfS = 18 + pulse * 0.5;
    ctx.beginPath();
    ctx.arc(0, 0, halfS * 1.4, 0, Math.PI * 2);
    ctx.fillStyle = rgba(palette.chipGlowRgb, 0.15);
    ctx.shadowBlur = 15;
    ctx.shadowColor = palette.chipGlow;
    ctx.fill();
    ctx.shadowBlur = 0;
    ctx.beginPath();
    if (typeof ctx.roundRect === 'function') ctx.roundRect(-halfS, -halfS, halfS * 2, halfS * 2, 8);
    else ctx.rect(-halfS, -halfS, halfS * 2, halfS * 2);
    ctx.fillStyle = rgba(palette.chipFill, 0.9);
    ctx.strokeStyle = rgba(palette.chipStroke, 0.85);
    ctx.lineWidth = 1.2;
    ctx.fill();
    ctx.stroke();
    ctx.font = '900 15px SF Pro Display, -apple-system, sans-serif';
    ctx.textAlign = 'center';
    ctx.textBaseline = 'middle';
    const grad = ctx.createLinearGradient(-10, -10, 10, 10);
    grad.addColorStop(0, palette.chipGradientA);
    grad.addColorStop(1, palette.chipGradientB);
    ctx.fillStyle = grad;
    ctx.shadowBlur = 8;
    ctx.shadowColor = palette.chipGlow;
    ctx.fillText('AI', 0, 1);
    ctx.restore();
  };

  const drawMetricWaves = () => {
    ctx.beginPath();
    ctx.lineWidth = 1;
    for (let x = 0; x < width; x += 5) {
      const y = height - 80 + Math.sin(x * 0.01 + time * 0.03) * 20 + Math.cos(x * 0.02) * 10;
      if (x === 0) ctx.moveTo(x, y);
      else ctx.lineTo(x, y);
    }
    ctx.strokeStyle = rgba(palette.metricWave, 0.08);
    ctx.stroke();
  };

  const renderFrame = () => {
    ctx.clearRect(0, 0, width, height);
    drawMetricWaves();
    drawBrainCore();

    for (let i = beams.length - 1; i >= 0; i--) {
      const beam = beams[i];
      beam.progress += beam.speed;
      drawBeam(beam);
      if (beam.progress >= 1) {
        if (beam.targetNode.status === 'anomaly') {
          scans.push({
            x: beam.targetNode.x, y: beam.targetNode.y, radius: 2, maxRadius: 70,
            targetNode: beam.targetNode, opacity: 1,
          });
        }
        beams.splice(i, 1);
      }
    }

    for (let i = 0; i < nodes.length; i++) {
      const a = nodes[i];
      updateNode(a);
      drawNode(a);
      for (let j = i + 1; j < nodes.length; j++) {
        const b = nodes[j];
        const dx = a.x - b.x;
        const dy = a.y - b.y;
        const dist = Math.sqrt(dx * dx + dy * dy);
        if (dist < 140) {
          const alpha = (1 - dist / 140) * 0.15;
          ctx.beginPath();
          ctx.moveTo(a.x, a.y);
          ctx.lineTo(b.x, b.y);
          ctx.strokeStyle = a.status === 'anomaly' || b.status === 'anomaly'
            ? rgba(palette.anomalyLine, alpha * 1.5)
            : rgba(palette.nodeLine, alpha);
          ctx.lineWidth = 0.8;
          ctx.stroke();
          if (Math.random() < 0.0018) {
            const isErrorFlow = a.status === 'anomaly' || b.status === 'anomaly';
            const hasLabel = Math.random() < 0.35;
            flows.push({
              startNode: a, endNode: b, progress: 0,
              speed: Math.random() * 0.006 + 0.003,
              length: Math.random() * 0.2 + 0.12,
              isErrorFlow, hasLabel,
              unitLabel: hasLabel ? randomUnit(isErrorFlow) : '',
            });
          }
        }
      }
    }
    for (let i = flows.length - 1; i >= 0; i--) {
      const flow = flows[i];
      flow.progress += flow.speed;
      drawFlow(flow);
      if (flow.progress - flow.length >= 1) flows.splice(i, 1);
    }
    for (let i = scans.length - 1; i >= 0; i--) {
      const scan = scans[i];
      scan.radius += 2.5;
      scan.opacity = 1 - scan.radius / scan.maxRadius;
      if (scan.radius > scan.maxRadius * 0.5 && scan.targetNode.status === 'anomaly') {
        scan.targetNode.status = 'healing';
        const target = scan.targetNode;
        window.setTimeout(() => { target.status = 'normal'; }, 800);
      }
      drawScan(scan);
      if (scan.opacity <= 0) scans.splice(i, 1);
    }
  };

  const reducedMotion = window.matchMedia?.('(prefers-reduced-motion: reduce)').matches ?? false;
  let rafId = 0;

  const animate = () => {
    time += 1;
    renderFrame();
    if (!reducedMotion) rafId = requestAnimationFrame(animate);
  };

  resize();
  for (let i = 0; i < 45; i++) nodes.push(makeNode());
  animate();

  const onResize = () => {
    resize();
    if (reducedMotion) {
      time += 1;
      renderFrame();
    }
  };
  const resizeObserver = typeof ResizeObserver !== 'undefined' ? new ResizeObserver(onResize) : null;
  resizeObserver?.observe(container);
  window.addEventListener('resize', onResize);

  const observer = new MutationObserver(() => {
    const next = root.classList.contains('dark') ? DARK_PALETTE : LIGHT_PALETTE;
    if (next !== palette) {
      palette = next;
      if (reducedMotion) renderFrame();
    }
  });
  observer.observe(root, { attributes: true, attributeFilter: ['class'] });

  return () => {
    cancelAnimationFrame(rafId);
    resizeObserver?.disconnect();
    window.removeEventListener('resize', onResize);
    observer.disconnect();
    canvas.remove();
  };
}
