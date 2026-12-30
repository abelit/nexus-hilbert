import { useEffect, useState } from 'react';
import { getLoginConfig, type LoginConfig } from '@/api/auth';
import { LoginAiBrain } from './login/LoginAiBrain';
import { LoginClassic } from './login/LoginClassic';

const DEFAULT_CONFIG: LoginConfig = {
  login_page: 'ai_brain',
  captcha_mode: 'off',
  totp_mode: 'off',
};

export default function LoginPage() {
  const [config, setConfig] = useState<LoginConfig>(DEFAULT_CONFIG);

  useEffect(() => {
    let cancelled = false;
    getLoginConfig()
      .then((next) => {
        if (!cancelled) setConfig({ ...DEFAULT_CONFIG, ...next });
      })
      .catch(() => {
        /* Unreachable config endpoint: keep built-in defaults; login still works. */
      });
    return () => { cancelled = true; };
  }, []);

  return config.login_page === 'classic'
    ? <LoginClassic config={config} />
    : <LoginAiBrain config={config} />;
}
