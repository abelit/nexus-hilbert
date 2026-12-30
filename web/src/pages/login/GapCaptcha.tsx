import { useCallback, useEffect, useRef, useState } from 'react';
import { Loader2, RefreshCw } from 'lucide-react';
import { getCaptchaChallenge, verifyCaptcha, type CaptchaChallenge } from '@/api/auth';
import { ApiError } from '@/api/client';
import { Button } from '@/components/ui';
import { useI18n } from '@/i18n/locale';

export type CaptchaAttempt = { ticket: string };

type Props = {
  /** Called with the one-time ticket once the puzzle is solved. Never called
   *  with null (the parent only cares about answers). */
  onChange: (attempt: CaptchaAttempt | null) => void;
};

const CANVAS_WIDTH = 320;
const CANVAS_HEIGHT = 160;
const HANDLE_PX = 36;

/** Slider puzzle: drag the piece into the gap, release to submit to the
 *  backend for real verification. The answer lives only on the server. */
export function GapCaptcha({ onChange }: Props) {
  const { tr } = useI18n();
  const [reloadKey, setReloadKey] = useState(0);
  const [challenge, setChallenge] = useState<CaptchaChallenge | null>(null);
  const [bgImg, setBgImg] = useState<HTMLImageElement | null>(null);
  const [pieceImg, setPieceImg] = useState<HTMLImageElement | null>(null);
  const [loading, setLoading] = useState(true);
  const [loadError, setLoadError] = useState('');
  const [notice, setNotice] = useState('');
  const [dragX, setDragX] = useState(0);
  const [phase, setPhase] = useState<'idle' | 'verifying' | 'passed'>('idle');

  const canvasRef = useRef<HTMLCanvasElement>(null);
  const pieceX0 = challenge?.piece_x ?? 8;
  const pieceSize = challenge?.piece_size ?? 50;
  const pieceY = challenge?.piece_y ?? 0;
  const maxDrag = Math.max(1, (challenge?.width ?? CANVAS_WIDTH) - pieceSize - pieceX0);

  useEffect(() => {
    let cancelled = false;
    setLoading(true);
    setLoadError('');
    setNotice('');
    setPhase('idle');
    setDragX(0);
    setChallenge(null);
    setBgImg(null);
    setPieceImg(null);
    getCaptchaChallenge()
      .then((res) => {
        if (cancelled) return;
        if (!res.enabled || !res.token || !res.background || !res.piece) {
          setChallenge(res);
          return;
        }
        const bg = new Image();
        bg.onload = () => {
          const piece = new Image();
          piece.onload = () => {
            if (cancelled) return;
            setChallenge(res);
            setBgImg(bg);
            setPieceImg(piece);
            setLoading(false);
          };
          piece.onerror = () => { if (!cancelled) { setLoading(false); setLoadError(tr('验证码加载失败', 'Failed to load the challenge')); } };
          piece.src = res.piece!;
        };
        bg.onerror = () => { if (!cancelled) { setLoading(false); setLoadError(tr('验证码加载失败', 'Failed to load the challenge')); } };
        bg.src = res.background!;
      })
      .catch((err: unknown) => {
        if (cancelled) return;
        setLoading(false);
        const code = err instanceof ApiError ? err.code : undefined;
        setLoadError(
          code === 'challenge_rate_limited'
            ? tr('验证请求过于频繁，请稍后再试', 'Too many requests; please try again later')
            : tr('验证码加载失败', 'Failed to load the challenge'),
        );
      });
    return () => { cancelled = true; };
    // tr is stable per locale; refetching on locale change is unnecessary.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [reloadKey]);

  useEffect(() => {
    const canvas = canvasRef.current;
    const ctx = canvas?.getContext('2d');
    if (!canvas || !ctx || !challenge || !bgImg || !pieceImg) return;
    ctx.clearRect(0, 0, CANVAS_WIDTH, CANVAS_HEIGHT);
    ctx.drawImage(bgImg, 0, 0, CANVAS_WIDTH, CANVAS_HEIGHT);
    ctx.drawImage(pieceImg, pieceX0 + dragX, pieceY, pieceSize, pieceSize);
  }, [challenge, bgImg, pieceImg, dragX, pieceX0, pieceY, pieceSize]);

  const submit = useCallback(async (x: number) => {
    if (!challenge?.token || phase !== 'idle' || x <= 0) return;
    setPhase('verifying');
    setNotice('');
    try {
      const res = await verifyCaptcha(challenge.token, Math.round(x));
      setPhase('passed');
      onChange({ ticket: res.ticket });
    } catch (err) {
      const code = err instanceof ApiError ? err.code : undefined;
      if (code === 'challenge_rate_limited') {
        setLoadError(tr('验证请求过于频繁，请稍后再试', 'Too many requests; please try again later'));
        setPhase('idle');
        return;
      }
      setNotice(
        code === 'captcha_expired'
          ? tr('验证已过期，请重试', 'Verification expired, try again')
          : tr('验证失败，请重试', 'Verification failed, try again'),
      );
      setPhase('idle');
      setDragX(0);
      window.setTimeout(() => setReloadKey((k) => k + 1), 900);
    }
  }, [challenge, onChange, phase, tr]);

  const onPointerDown = (e: React.PointerEvent<HTMLButtonElement>) => {
    if (phase !== 'idle' || !challenge) return;
    e.preventDefault();
    const canvasWidth = canvasRef.current?.clientWidth || CANVAS_WIDTH;
    const scale = canvasWidth / CANVAS_WIDTH;
    const startClientX = e.clientX;
    let current = dragX;
    const onMove = (ev: PointerEvent) => {
      const delta = (ev.clientX - startClientX) / scale;
      current = Math.max(0, Math.min(maxDrag, delta));
      setDragX(current);
    };
    const onUp = () => {
      window.removeEventListener('pointermove', onMove);
      window.removeEventListener('pointerup', onUp);
      window.removeEventListener('pointercancel', onUp);
      if (current > 0) void submit(current);
    };
    window.addEventListener('pointermove', onMove);
    window.addEventListener('pointerup', onUp);
    window.addEventListener('pointercancel', onUp);
  };

  // Disabled captcha (mode flipped off) renders nothing, matching cantor.
  if (!loading && !loadError && challenge && !challenge.enabled) return null;

  if (loading) {
    return (
      <div className="flex h-40 items-center justify-center text-xs text-zinc-500" role="status">
        <Loader2 size={16} className="mr-2 animate-spin" />
        {tr('加载验证码…', 'Loading challenge…')}
      </div>
    );
  }

  if (loadError) {
    return (
      <div className="space-y-2 py-4 text-center">
        <p role="alert" className="text-xs text-red-400">{loadError}</p>
        <Button variant="outline" size="sm" onClick={() => setReloadKey((k) => k + 1)}>
          {tr('重试', 'Retry')}
        </Button>
      </div>
    );
  }

  const pct = Math.min(100, (dragX / maxDrag) * 100);

  return (
    <div className="space-y-3">
      <div className="overflow-hidden rounded-lg border border-zinc-800 bg-zinc-950">
        <canvas
          ref={canvasRef}
          width={CANVAS_WIDTH}
          height={CANVAS_HEIGHT}
          className="block h-auto w-full select-none"
          aria-label={tr('滑块拼图验证码', 'Slider puzzle captcha')}
          role="img"
        />
      </div>
      <div className="relative h-9 rounded-lg border border-zinc-800 bg-zinc-950" aria-hidden="true">
        <div className="absolute inset-y-0 left-0 rounded-lg bg-amber-400/15" style={{ width: `${pct}%` }} />
        <div className="absolute inset-0 flex items-center justify-center text-[11px] text-zinc-500">
          {phase === 'passed' ? tr('验证成功', 'Verified') : notice || tr('拖动滑块完成拼图', 'Drag the slider to fit the piece')}
        </div>
        <button
          type="button"
          role="slider"
          aria-label={tr('拖动滑块完成拼图', 'Drag the slider to fit the piece')}
          aria-valuemin={0}
          aria-valuemax={Math.round(maxDrag)}
          aria-valuenow={Math.round(dragX)}
          onPointerDown={onPointerDown}
          onKeyDown={(e) => {
            if (e.key === 'ArrowRight') { e.preventDefault(); setDragX((x) => Math.min(maxDrag, x + 5)); }
            if (e.key === 'ArrowLeft') { e.preventDefault(); setDragX((x) => Math.max(0, x - 5)); }
            if (e.key === 'Enter' && dragX > 0) { e.preventDefault(); void submit(dragX); }
          }}
          disabled={phase !== 'idle'}
          className="absolute top-0 flex h-9 w-9 cursor-grab items-center justify-center rounded-lg border border-amber-400/70 bg-amber-400/90 text-zinc-950 shadow active:cursor-grabbing disabled:cursor-default disabled:opacity-70"
          style={{ left: `calc(${pct}% - ${(pct / 100) * HANDLE_PX}px)` }}
        >
          {phase === 'verifying' ? <Loader2 size={14} className="animate-spin" /> : <span aria-hidden="true">➜</span>}
        </button>
      </div>
      <div className="flex items-center justify-between gap-2">
        <span className={notice ? 'text-[11px] text-red-400' : 'text-[11px] text-zinc-500'} role={notice ? 'alert' : undefined}>
          {phase === 'passed' ? tr('验证通过', 'Verification passed') : notice}
        </span>
        <Button variant="subtle" size="sm" onClick={() => setReloadKey((k) => k + 1)} disabled={phase === 'verifying'}>
          <RefreshCw size={12} className="mr-1" />
          {tr('换一张', 'New puzzle')}
        </Button>
      </div>
    </div>
  );
}
