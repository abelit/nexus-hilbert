import { Activity, Brain, Database, Monitor, Moon, Sun, Workflow } from 'lucide-react';
import { NexusHilbertLogo } from '@/components/NexusHilbertLogo';
import type { LoginConfig } from '@/api/auth';
import { useI18n } from '@/i18n/locale';
import { useThemeMode, type ThemePreference } from '@/store/mode';
import { AiBrainScene } from './AiBrainScene';
import { LocaleFlag } from './LocaleFlag';
import { LoginFlow } from './LoginFlow';
import './login.css';

const THEME_OPTIONS: Record<ThemePreference, { icon: typeof Sun; zh: string; en: string }> = {
  system: { icon: Monitor, zh: '跟随系统', en: 'System' },
  light: { icon: Sun, zh: '浅色', en: 'Light' },
  dark: { icon: Moon, zh: '深色', en: 'Dark' },
};

const CAPABILITIES = [
  { key: 'cmdb', icon: Database, zh: 'CMDB 资产', en: 'CMDB' },
  { key: 'observability', icon: Activity, zh: '可观测性', en: 'Observability' },
  { key: 'aiops', icon: Brain, zh: 'AIOps 智能运维', en: 'AIOps' },
  { key: 'automation', icon: Workflow, zh: '自动化工作流', en: 'Automation' },
] as const;

/** AI Brain login style (design variant A): brand narrative on the left, a
 *  glass sign-in panel on the right, backed by the animated brain scene. */
export function LoginAiBrain({ config }: { config: LoginConfig }) {
  const { tr, toggleLocale, locale } = useI18n();
  const { preference, cycle } = useThemeMode();
  const currentTheme = THEME_OPTIONS[preference];
  const ThemeIcon = currentTheme.icon;
  const themeLabel = tr(currentTheme.zh, currentTheme.en);
  const langLabel = locale === 'zh-CN' ? tr('当前中文，切换到英文', 'Current: Chinese, switch to English') : tr('当前英文，切换到中文', 'Current: English, switch to Chinese');

  return (
    <div className="login-ai-page">
      <AiBrainScene />
      <div className="la-grid" aria-hidden="true" />
      <div className="la-glow la-glow-1" aria-hidden="true" />
      <div className="la-glow la-glow-2" aria-hidden="true" />
      <div className="la-glow la-glow-3" aria-hidden="true" />

      <div className="la-switches">
        <button
          className="la-sw la-sw-icon"
          type="button"
          onClick={toggleLocale}
          aria-label={tr(`切换语言（${langLabel}）`, `Switch language (${langLabel})`)}
          title={tr(`切换语言（${langLabel}）`, `Switch language (${langLabel})`)}
        >
          <LocaleFlag locale={locale} />
        </button>
        <button
          className="la-sw la-sw-icon"
          type="button"
          onClick={cycle}
          aria-label={tr(`切换主题（当前：${themeLabel}）`, `Switch theme (current: ${themeLabel})`)}
          title={tr(`切换主题（当前：${themeLabel}）`, `Switch theme (current: ${themeLabel})`)}
        >
          <ThemeIcon size={16} aria-hidden="true" />
        </button>
      </div>

      <main className="la-layout">
        <section className="la-brand">
          <div className="la-brand-row">
            <div className="login-logo">
              <NexusHilbertLogo size={52} />
            </div>
            <div>
              <div className="la-brand-name">Nexus Hilbert</div>
              <div className="la-brand-cap">{tr('AIOps 工作台', 'AIOps Workbench')}</div>
            </div>
          </div>

          <div className="la-hero">
            <div className="la-eyebrow">
              <span className="la-dot" aria-hidden="true" />
              <span>{tr('AI 驱动 · 自愈运维闭环', 'AI-driven · Self-healing ops loop')}</span>
            </div>
            <h1 className="la-title">
              {tr('让 AI 接管', 'Let AI own')}
              <br />
              <span className="la-grad">{tr('复杂运维', 'complex ops')}</span>
            </h1>
            <p className="la-lede">
              {tr(
                '从告警感知、根因分析到自愈执行，Nexus Hilbert 把可观测数据、CMDB 拓扑与智能体编排在同一个工作台里。',
                'From alert sensing and root-cause analysis to self-healing execution, Nexus Hilbert unifies observability data, CMDB topology and agent orchestration in one workbench.',
              )}
            </p>
            <div className="la-chips">
              {CAPABILITIES.map(({ key, icon: Icon, zh, en }) => (
                <div key={key} className="la-chip">
                  <i><Icon size={13} /></i>
                  <span>{tr(zh, en)}</span>
                </div>
              ))}
            </div>
          </div>
        </section>

        <section className="la-panel" aria-label={tr('登录', 'Sign in')}>
          <LoginFlow
            config={config}
            passwordHeader={
              <header>
                <h2 className="la-panel-title">{tr('欢迎回来', 'Welcome back')}</h2>
                <p className="la-panel-sub">{tr('登录以继续使用 Nexus Hilbert', 'Sign in to continue to Nexus Hilbert')}</p>
              </header>
            }
            footer={
              <div className="la-footer">
                {tr('继续即表示你同意平台使用条款与隐私政策', 'By continuing you agree to the terms of service and privacy policy')}
              </div>
            }
          />
        </section>
      </main>
    </div>
  );
}
