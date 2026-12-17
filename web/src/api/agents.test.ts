import { describe, expect, it } from 'vitest';

import { agentLabel, localizedAgent, type AgentSummary } from './agents';

function summary(name: string): AgentSummary {
  return { name, description: 'backend description', source: 'disk' };
}

describe('built-in assistant labels', () => {
  it('returns Chinese short labels for domain experts and CMDB presets', () => {
    localStorage.setItem('nexus-hilbert-locale', 'zh-CN');
    expect(agentLabel('specialist-database')).toBe('数据库专家');
    expect(agentLabel('specialist-kubernetes')).toBe('Kubernetes 专家');
    expect(agentLabel('specialist-cmdb')).toBe('CMDB 专家');
    expect(agentLabel('specialist-devops')).toBe('DevOps 专家');
    expect(agentLabel('model-steward')).toBe('CMDB 模型专家');
    expect(agentLabel('change-auditor')).toBe('CMDB 变更审计');
    expect(agentLabel('ci-investigator')).toBe('CMDB 资源排查');
    expect(agentLabel('reporter')).toBe('运维报告');
  });

  it('returns English short labels', () => {
    localStorage.setItem('nexus-hilbert-locale', 'en-US');
    expect(agentLabel('specialist-database')).toBe('Database specialist');
    expect(agentLabel('specialist-kubernetes')).toBe('Kubernetes specialist');
    expect(agentLabel('specialist-cmdb')).toBe('CMDB specialist');
    expect(agentLabel('specialist-devops')).toBe('DevOps specialist');
    expect(agentLabel('model-steward')).toBe('CMDB model specialist');
    expect(agentLabel('change-auditor')).toBe('CMDB change auditor');
    expect(agentLabel('ci-investigator')).toBe('CMDB resource investigator');
    expect(agentLabel('reporter')).toBe('Ops reporter');
  });

  it('falls back to the raw name for unknown personas', () => {
    localStorage.setItem('nexus-hilbert-locale', 'zh-CN');
    expect(agentLabel('custom-analyst')).toBe('custom-analyst');
  });

  it('localizes descriptions for new presets and existing CMDB presets', () => {
    localStorage.setItem('nexus-hilbert-locale', 'zh-CN');
    expect(localizedAgent(summary('specialist-database')).description).toContain('MySQL / PostgreSQL / Redis / MongoDB');
    expect(localizedAgent(summary('specialist-kubernetes')).description).toContain('云原生');
    expect(localizedAgent(summary('specialist-cmdb')).description).toContain('CMDB');
    expect(localizedAgent(summary('specialist-devops')).description).toContain('代码仓库');
    expect(localizedAgent(summary('model-steward')).description).toContain('模型定义');
    expect(localizedAgent(summary('reporter')).description).toContain('定时运维报告');

    localStorage.setItem('nexus-hilbert-locale', 'en-US');
    expect(localizedAgent(summary('specialist-database')).description).toContain('Database specialist');
    expect(localizedAgent(summary('specialist-kubernetes')).description).toContain('cloud-native');
    expect(localizedAgent(summary('specialist-cmdb')).description).toContain('configuration items');
    expect(localizedAgent(summary('specialist-devops')).description).toContain('source repositories');
    expect(localizedAgent(summary('change-auditor')).description).toContain('audit trail');
  });
});
