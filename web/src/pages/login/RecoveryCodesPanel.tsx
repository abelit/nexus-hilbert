import { useState } from 'react';
import { Check, Copy, Download } from 'lucide-react';
import { Button, Checkbox, Label } from '@/components/ui';
import { useI18n } from '@/i18n/locale';

type Props = {
  codes: string[];
  /** When provided, the user must confirm they saved the codes before continuing. */
  onConfirmed?: () => void;
  confirmLabel?: string;
  pending?: boolean;
};

/** One-time recovery-code display: copy/download plus an explicit "I saved
 *  these" gate so a user cannot navigate away before noticing them. */
export function RecoveryCodesPanel({ codes, onConfirmed, confirmLabel, pending }: Props) {
  const { tr } = useI18n();
  const [copied, setCopied] = useState(false);
  const [confirmed, setConfirmed] = useState(false);

  async function copyAll() {
    try {
      await navigator.clipboard.writeText(codes.join('\n'));
      setCopied(true);
      window.setTimeout(() => setCopied(false), 1500);
    } catch {
      /* clipboard unavailable — download remains available */
    }
  }

  function download() {
    const blob = new Blob([codes.join('\n') + '\n'], { type: 'text/plain' });
    const url = URL.createObjectURL(blob);
    const a = document.createElement('a');
    a.href = url;
    a.download = 'nexus-hilbert-recovery-codes.txt';
    document.body.appendChild(a);
    a.click();
    a.remove();
    URL.revokeObjectURL(url);
  }

  return (
    <div className="space-y-3">
      <p role="status" className="rounded-lg border border-amber-500/30 bg-amber-500/10 px-3 py-2 text-xs leading-relaxed text-amber-200">
        {tr(
          '恢复码只显示这一次，请立即保存到安全位置。每枚恢复码只能使用一次。',
          'These recovery codes are shown only once. Save them somewhere safe — each code works a single time.',
        )}
      </p>
      <ul className="grid grid-cols-2 gap-1.5 rounded-lg border border-zinc-800 bg-zinc-950 p-3 font-mono text-xs text-zinc-200">
        {codes.map((code) => (
          <li key={code} className="select-all">{code}</li>
        ))}
      </ul>
      <div className="flex flex-wrap gap-2">
        <Button variant="outline" size="sm" onClick={() => void copyAll()}>
          {copied ? <Check size={12} className="mr-1" /> : <Copy size={12} className="mr-1" />}
          {copied ? tr('已复制', 'Copied') : tr('复制全部', 'Copy all')}
        </Button>
        <Button variant="outline" size="sm" onClick={download}>
          <Download size={12} className="mr-1" />
          {tr('下载', 'Download')}
        </Button>
      </div>
      {onConfirmed && (
        <>
          <div className="flex items-center gap-2">
            <Checkbox
              id="recovery-saved"
              checked={confirmed}
              onCheckedChange={(v) => setConfirmed(Boolean(v))}
            />
            <Label htmlFor="recovery-saved" className="text-xs text-zinc-300">
              {tr('我已保存这些恢复码', 'I have saved these recovery codes')}
            </Label>
          </div>
          <Button
            variant="primary"
            className="w-full justify-center"
            disabled={!confirmed || pending}
            onClick={onConfirmed}
          >
            {confirmLabel ?? tr('继续', 'Continue')}
          </Button>
        </>
      )}
    </div>
  );
}
