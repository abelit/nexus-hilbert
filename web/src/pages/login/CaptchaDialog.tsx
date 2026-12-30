import { useState } from 'react';
import { Modal } from '@/components/Modal';
import { useI18n } from '@/i18n/locale';
import { GapCaptcha, type CaptchaAttempt } from './GapCaptcha';

type Props = {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  onSolved: (attempt: CaptchaAttempt) => void;
};

/** The slider puzzle as a dialog over the sign-in form. Each open mounts a
 *  fresh puzzle keyed by generation, so a reopen that lands inside the exit
 *  animation can never reuse a spent challenge. */
export function CaptchaDialog({ open, onOpenChange, onSolved }: Props) {
  const { tr } = useI18n();
  const [generation, setGeneration] = useState(0);
  const [wasOpen, setWasOpen] = useState(open);
  if (open !== wasOpen) {
    setWasOpen(open);
    if (open) setGeneration((g) => g + 1);
  }
  return (
    <Modal
      open={open}
      onClose={() => onOpenChange(false)}
      title={tr('安全验证', 'Security check')}
      size="sm"
    >
      <p className="mb-3 text-xs leading-relaxed text-zinc-400">
        {tr(
          '完成下方拼图，验证通过后将自动继续登录。',
          'Complete the puzzle below — sign-in continues automatically.',
        )}
      </p>
      <GapCaptcha
        key={generation}
        onChange={(attempt) => {
          if (attempt) onSolved(attempt);
        }}
      />
    </Modal>
  );
}
