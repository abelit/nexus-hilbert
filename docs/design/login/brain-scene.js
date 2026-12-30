/* Shared AI Brain canvas scene for the login-page prototypes.
 * Port of nexus-cantor's ai-brain-scene: floating topology nodes, streaming
 * data-flow labels, an AI brain core and the anomaly → beam → heal loop.
 * Reads theme from <html data-theme> and anchors the brain via data-anchor:
 *   data-anchor="logo"            → centre of .login-logo
 *   data-anchor="center"          → data-anchor-x / data-anchor-y ratios
 */
(function () {
  'use strict';

  var canvas = document.getElementById('brain-canvas');
  if (!canvas) return;
  var ctx = canvas.getContext('2d');
  if (!ctx) return;

  var root = document.documentElement;
  var DARK = {
    node: '#00f2fe', anomaly: '#ff3366', healing: '#ffd700',
    nodeLine: '0,242,254', anomalyLine: '255,51,102',
    flow: '0,242,254', flowError: '255,51,102',
    flowLabel: '120,220,255', flowLabelError: '255,100,120',
    brainStroke: '0,242,254', brainNode: '0,242,254', neuralLine: '157,80,187',
    chipGlow: '#00f2fe', chipGlowRgb: '0,242,254', chipFill: '10,20,38',
    chipStroke: '0,242,254', chipGradientA: '#00f2fe', chipGradientB: '#9d50bb',
    healWave: '0,255,170', healHex: '#00ffaa', metricWave: '0,242,254'
  };
  var LIGHT = {
    node: '#0e7490', anomaly: '#e11d48', healing: '#ca8a04',
    nodeLine: '14,116,144', anomalyLine: '225,29,72',
    flow: '14,116,144', flowError: '225,29,72',
    flowLabel: '2,132,199', flowLabelError: '225,90,110',
    brainStroke: '14,116,144', brainNode: '14,116,144', neuralLine: '147,51,234',
    chipGlow: '#0e7490', chipGlowRgb: '14,116,144', chipFill: '10,20,38',
    chipStroke: '14,116,144', chipGradientA: '#0e7490', chipGradientB: '#7c3aed',
    healWave: '5,150,105', healHex: '#059669', metricWave: '14,116,144'
  };
  function rgba(t, a) { return 'rgba(' + t + ', ' + a + ')'; }
  var P = root.dataset.theme === 'light' ? LIGHT : DARK;

  var UNITS_NORMAL = ['QPS', 'MB/s', 'ms', 'req/s', 'KB/s'];
  var UNITS_ANOMALY = ['500 Error', 'Latency Spike', 'Timeout', '499 Drop'];
  function randomUnit(isError) {
    if (isError) {
      var label = UNITS_ANOMALY[Math.floor(Math.random() * UNITS_ANOMALY.length)];
      if (label.includes('Error') || label.includes('Drop')) return label;
      return (Math.random() * 800 + 400).toFixed(0) + 'ms';
    }
    var type = UNITS_NORMAL[Math.floor(Math.random() * UNITS_NORMAL.length)];
    if (type === 'QPS' || type === 'req/s') return (Math.random() * 3 + 0.2).toFixed(1) + 'k ' + type;
    if (type === 'MB/s') return (Math.random() * 40 + 2).toFixed(1) + ' MB/s';
    if (type === 'KB/s') return (Math.random() * 500 + 50).toFixed(0) + ' KB/s';
    return (Math.random() * 15 + 2).toFixed(0) + 'ms';
  }

  var dpr = Math.min(window.devicePixelRatio || 1, 2);
  var W = 0, H = 0, time = 0;
  var nodes = [], brainNodes = [], flows = [], scans = [], beams = [];
  var bcx = 0, bcy = 0;
  var anchorMode = canvas.dataset.anchor || 'logo';

  function getBrainCenter() { return { x: bcx, y: bcy }; }
  function isInBrainArea(x, y, cx, cy, scale) {
    var dx = (x - cx) / (120 * scale);
    var dy = (y - cy) / (120 * scale);
    var dist = dx * dx + dy * dy;
    return dist < 0.8 && !(Math.abs(dx) < 0.1 && dy > 0.35);
  }

  function computeAnchor() {
    if (anchorMode === 'logo') {
      var logo = document.querySelector('.login-logo');
      if (logo) {
        var r = logo.getBoundingClientRect();
        if (r.width > 0 && r.height > 0) { bcx = r.left + r.width / 2; bcy = r.top + r.height / 2; return; }
      }
      bcx = Math.max(160, W * 0.18); bcy = H / 2; return;
    }
    bcx = W * (parseFloat(canvas.dataset.anchorX) || 0.5);
    bcy = H * (parseFloat(canvas.dataset.anchorY) || 0.5);
  }

  function initBrainNodes() {
    brainNodes = [];
    var cx = bcx, cy = bcy, scale = 0.65;
    for (var i = 0; i < 40; i++) {
      var x, y;
      do {
        x = cx + (Math.random() - 0.5) * 240 * scale;
        y = cy + (Math.random() - 0.5) * 240 * scale;
      } while (!isInBrainArea(x, y, cx, cy, scale));
      brainNodes.push({
        x: x, y: y,
        vx: (Math.random() - 0.5) * 0.4,
        vy: (Math.random() - 0.5) * 0.4,
        radius: Math.random() * 1.8 + 1.2
      });
    }
  }

  function ServiceNode() {
    this.x = Math.random() * W;
    this.y = Math.random() * H;
    this.vx = (Math.random() - 0.5) * 0.4;
    this.vy = (Math.random() - 0.5) * 0.4;
    this.baseRadius = Math.random() * 3 + 2;
    this.status = 'normal';
  }
  ServiceNode.prototype.update = function () {
    this.x += this.vx; this.y += this.vy;
    if (this.x < 50 || this.x > W - 50) this.vx *= -1;
    if (this.y < 50 || this.y > H - 50) this.vy *= -1;
    if (this.status === 'normal' && Math.random() < 0.0004) {
      this.status = 'anomaly';
      var self = this;
      setTimeout(function () { beams.push(new DecisionBeam(self)); }, 400);
    }
  };
  ServiceNode.prototype.draw = function () {
    ctx.beginPath();
    ctx.arc(this.x, this.y, this.baseRadius, 0, Math.PI * 2);
    var color = this.status === 'anomaly' ? P.anomaly : this.status === 'healing' ? P.healing : P.node;
    ctx.fillStyle = color;
    ctx.shadowBlur = this.status === 'anomaly' ? 20 : 10;
    ctx.shadowColor = color;
    ctx.fill();
    ctx.shadowBlur = 0;
    if (this.status === 'anomaly') {
      var pulseR = this.baseRadius + Math.sin(time * 0.1) * 6 + 6;
      ctx.beginPath();
      ctx.arc(this.x, this.y, pulseR, 0, Math.PI * 2);
      ctx.strokeStyle = rgba(P.anomalyLine, 0.4);
      ctx.lineWidth = 1.5;
      ctx.stroke();
    }
  };

  function DataFlow(startNode, endNode) {
    this.startNode = startNode; this.endNode = endNode;
    this.progress = 0;
    this.speed = Math.random() * 0.006 + 0.003;
    this.length = Math.random() * 0.2 + 0.12;
    this.isErrorFlow = startNode.status === 'anomaly' || endNode.status === 'anomaly';
    this.hasLabel = Math.random() < 0.35;
    this.unitLabel = this.hasLabel ? randomUnit(this.isErrorFlow) : '';
  }
  DataFlow.prototype.update = function () { this.progress += this.speed; };
  DataFlow.prototype.draw = function () {
    var sx = this.startNode.x + (this.endNode.x - this.startNode.x) * Math.max(0, this.progress - this.length);
    var sy = this.startNode.y + (this.endNode.y - this.startNode.y) * Math.max(0, this.progress - this.length);
    var ex = this.startNode.x + (this.endNode.x - this.startNode.x) * Math.min(1, this.progress);
    var ey = this.startNode.y + (this.endNode.y - this.startNode.y) * Math.min(1, this.progress);
    var color = this.isErrorFlow ? rgba(P.flowError, 0.85) : rgba(P.flow, 0.75);
    ctx.beginPath(); ctx.moveTo(sx, sy); ctx.lineTo(ex, ey);
    ctx.strokeStyle = color; ctx.lineWidth = 1.5;
    ctx.shadowBlur = 6; ctx.shadowColor = color; ctx.stroke(); ctx.shadowBlur = 0;
    if (this.hasLabel && this.progress > 0.1 && this.progress < 0.9) {
      var alpha = Math.sin(this.progress * Math.PI) * 0.6;
      ctx.font = '9px SF Mono, Monaco, Consolas, monospace';
      ctx.fillStyle = this.isErrorFlow ? rgba(P.flowLabelError, alpha) : rgba(P.flowLabel, alpha);
      ctx.fillText(this.unitLabel, (sx + ex) / 2, (sy + ey) / 2 - 6);
    }
  };

  function DecisionBeam(targetNode) {
    var bp = getBrainCenter();
    this.startX = bp.x; this.startY = bp.y;
    this.targetNode = targetNode;
    this.progress = 0; this.speed = 0.025; this.length = 0.25;
  }
  DecisionBeam.prototype.update = function () {
    this.progress += this.speed;
    if (this.progress >= 1 && this.targetNode.status === 'anomaly') {
      scans.push(new AIScanWave(this.targetNode.x, this.targetNode.y, this.targetNode));
    }
  };
  DecisionBeam.prototype.draw = function () {
    var ex = this.startX + (this.targetNode.x - this.startX) * Math.min(1, this.progress);
    var ey = this.startY + (this.targetNode.y - this.startY) * Math.min(1, this.progress);
    var sx = this.startX + (this.targetNode.x - this.startX) * Math.max(0, this.progress - this.length);
    var sy = this.startY + (this.targetNode.y - this.startY) * Math.max(0, this.progress - this.length);
    ctx.beginPath(); ctx.moveTo(sx, sy); ctx.lineTo(ex, ey);
    ctx.strokeStyle = P.healHex; ctx.lineWidth = 2.5;
    ctx.shadowBlur = 12; ctx.shadowColor = P.healHex; ctx.stroke(); ctx.shadowBlur = 0;
    if (this.progress > 0.2 && this.progress < 0.8) {
      ctx.font = 'bold 9px SF Mono, Consolas, monospace';
      ctx.fillStyle = rgba(P.healWave, 0.9);
      ctx.fillText('AI_HEAL_EXEC()', (sx + ex) / 2, (sy + ey) / 2 - 8);
    }
  };

  function AIScanWave(x, y, targetNode) {
    this.x = x; this.y = y; this.radius = 2; this.maxRadius = 70;
    this.targetNode = targetNode; this.opacity = 1;
  }
  AIScanWave.prototype.update = function () {
    this.radius += 2.5;
    this.opacity = 1 - this.radius / this.maxRadius;
    if (this.radius > this.maxRadius * 0.5 && this.targetNode.status === 'anomaly') {
      this.targetNode.status = 'healing';
      var node = this.targetNode;
      setTimeout(function () { node.status = 'normal'; }, 800);
    }
  };
  AIScanWave.prototype.draw = function () {
    if (this.opacity <= 0) return;
    ctx.beginPath();
    ctx.arc(this.x, this.y, this.radius, 0, Math.PI * 2);
    ctx.strokeStyle = rgba(P.healWave, this.opacity);
    ctx.lineWidth = 2; ctx.stroke();
  };

  function drawBrainCore() {
    var cx = bcx, cy = bcy, scale = 0.65;
    ctx.save();
    ctx.translate(cx, cy); ctx.scale(scale, scale);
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
    ctx.strokeStyle = rgba(P.brainStroke, 0.3);
    ctx.lineWidth = 1.5;
    ctx.setLineDash([5, 4]); ctx.stroke(); ctx.setLineDash([]);
    ctx.restore();

    for (var i = 0; i < brainNodes.length; i++) {
      var node = brainNodes[i];
      node.x += node.vx; node.y += node.vy;
      if (!isInBrainArea(node.x, node.y, cx, cy, scale)) { node.vx *= -1; node.vy *= -1; }
      ctx.beginPath();
      ctx.arc(node.x, node.y, node.radius, 0, Math.PI * 2);
      ctx.fillStyle = rgba(P.brainNode, 0.85);
      ctx.fill();
      for (var j = i + 1; j < brainNodes.length; j++) {
        var target = brainNodes[j];
        var dist = Math.hypot(node.x - target.x, node.y - target.y);
        if (dist < 45 * scale) {
          ctx.beginPath();
          ctx.moveTo(node.x, node.y); ctx.lineTo(target.x, target.y);
          ctx.strokeStyle = rgba(P.neuralLine, (1 - dist / (45 * scale)) * 0.6);
          ctx.lineWidth = 0.8; ctx.stroke();
        }
      }
    }

    ctx.save();
    ctx.translate(cx, cy);
    var pulse = Math.sin(time * 0.05) * 2;
    var halfS = 18 + pulse * 0.5;
    ctx.beginPath();
    ctx.arc(0, 0, halfS * 1.4, 0, Math.PI * 2);
    ctx.fillStyle = rgba(P.chipGlowRgb, 0.15);
    ctx.shadowBlur = 15; ctx.shadowColor = P.chipGlow; ctx.fill(); ctx.shadowBlur = 0;
    ctx.beginPath();
    if (ctx.roundRect) ctx.roundRect(-halfS, -halfS, halfS * 2, halfS * 2, 8);
    else ctx.rect(-halfS, -halfS, halfS * 2, halfS * 2);
    ctx.fillStyle = rgba(P.chipFill, 0.9);
    ctx.strokeStyle = rgba(P.chipStroke, 0.85);
    ctx.lineWidth = 1.2; ctx.fill(); ctx.stroke();
    ctx.font = '900 15px SF Pro Display, -apple-system, sans-serif';
    ctx.textAlign = 'center'; ctx.textBaseline = 'middle';
    var grad = ctx.createLinearGradient(-10, -10, 10, 10);
    grad.addColorStop(0, P.chipGradientA);
    grad.addColorStop(1, P.chipGradientB);
    ctx.fillStyle = grad;
    ctx.shadowBlur = 8; ctx.shadowColor = P.chipGlow;
    ctx.fillText('AI', 0, 1);
    ctx.restore();
  }

  function drawMetricWaves() {
    ctx.beginPath();
    ctx.lineWidth = 1;
    for (var x = 0; x < W; x += 5) {
      var y = H - 80 + Math.sin(x * 0.01 + time * 0.03) * 20 + Math.cos(x * 0.02) * 10;
      if (x === 0) ctx.moveTo(x, y); else ctx.lineTo(x, y);
    }
    ctx.strokeStyle = rgba(P.metricWave, 0.08);
    ctx.stroke();
  }

  function resize() {
    W = Math.max(1, window.innerWidth);
    H = Math.max(1, window.innerHeight);
    canvas.width = Math.round(W * dpr);
    canvas.height = Math.round(H * dpr);
    ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
    computeAnchor();
    initBrainNodes();
  }
  window.addEventListener('resize', resize);

  function renderFrame() {
    ctx.clearRect(0, 0, W, H);
    drawMetricWaves();
    drawBrainCore();

    for (var i = beams.length - 1; i >= 0; i--) {
      beams[i].update(); beams[i].draw();
      if (beams[i].progress >= 1) beams.splice(i, 1);
    }
    for (var n = 0; n < nodes.length; n++) {
      var a = nodes[n];
      a.update(); a.draw();
      for (var m = n + 1; m < nodes.length; m++) {
        var b = nodes[m];
        var dx = a.x - b.x, dy = a.y - b.y;
        var dist = Math.sqrt(dx * dx + dy * dy);
        if (dist < 140) {
          var alpha = (1 - dist / 140) * 0.15;
          ctx.beginPath(); ctx.moveTo(a.x, a.y); ctx.lineTo(b.x, b.y);
          ctx.strokeStyle = a.status === 'anomaly' || b.status === 'anomaly'
            ? rgba(P.anomalyLine, alpha * 1.5) : rgba(P.nodeLine, alpha);
          ctx.lineWidth = 0.8; ctx.stroke();
          if (Math.random() < 0.0018) flows.push(new DataFlow(a, b));
        }
      }
    }
    for (var f = flows.length - 1; f >= 0; f--) {
      flows[f].update(); flows[f].draw();
      if (flows[f].progress - flows[f].length >= 1) flows.splice(f, 1);
    }
    for (var s = scans.length - 1; s >= 0; s--) {
      scans[s].update(); scans[s].draw();
      if (scans[s].opacity <= 0) scans.splice(s, 1);
    }
  }

  function animate() {
    var t = root.dataset.theme === 'light' ? 'light' : 'dark';
    if ((t === 'light' && P !== LIGHT) || (t === 'dark' && P !== DARK)) {
      P = t === 'light' ? LIGHT : DARK;
    }
    time += 1;
    renderFrame();
    requestAnimationFrame(animate);
  }

  resize();
  for (var i = 0; i < 45; i++) nodes.push(new ServiceNode());
  animate();
})();
