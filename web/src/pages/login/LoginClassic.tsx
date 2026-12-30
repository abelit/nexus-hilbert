import { NexusHilbertLogo } from '@/components/NexusHilbertLogo';
import { useI18n } from '@/i18n/locale';
import type { LoginConfig } from '@/api/auth';
import { LoginFlow } from './LoginFlow';

/** The original classic login page: dark card on a soft radial backdrop. */
export function LoginClassic({ config }: { config: LoginConfig }) {
  const { tr } = useI18n();
  return (
    <div className="relative flex min-h-screen items-start justify-center bg-zinc-950 px-4 pt-[16vh]">
      <div
        aria-hidden
        className="pointer-events-none absolute inset-0 overflow-hidden"
        style={{
          background:
            'radial-gradient(circle at 30% 20%, rgba(140,109,240,0.12), transparent 55%), radial-gradient(circle at 70% 80%, rgba(48,166,208,0.10), transparent 55%)',
        }}
      />
      <div className="relative w-full max-w-sm rounded-2xl border border-zinc-800 bg-zinc-900/80 p-7 shadow-xl backdrop-blur">
        <LoginFlow
          config={config}
          passwordHeader={
            <div className="mb-6 text-center">
              <div className="mx-auto mb-4 flex h-20 w-20 items-center justify-center">
                <NexusHilbertLogo size={72} />
              </div>
              <h1 className="text-xl font-semibold text-zinc-100">{tr('登录到 Nexus Hilbert', 'Sign in to Nexus Hilbert')}</h1>
              <p className="mt-1 text-xs text-zinc-500">{tr('AIOps 工作台', 'AIOps Workbench')}</p>
            </div>
          }
        />
      </div>
    </div>
  );
}
