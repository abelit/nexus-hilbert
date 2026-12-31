import type { Locale } from '@/i18n/locale';

/** Inline SVG locale flags for the login language switch. Inline drawings are
 *  used instead of emoji flags because Windows/Chrome renders flag emoji as
 *  letter pairs rather than an image. */
export function LocaleFlag({ locale }: { locale: Locale }) {
  if (locale === 'en-US') {
    return (
      <svg data-flag="en-US" viewBox="0 0 24 16" width="18" height="12" aria-hidden="true">
        <rect width="24" height="16" fill="#fff" />
        {[0, 2, 4, 6, 8, 10, 12].map((i) => (
          <rect key={i} y={i * (16 / 13)} width="24" height={16 / 13} fill="#B22234" />
        ))}
        <rect width="10.5" height={7 * (16 / 13)} fill="#3C3B6E" />
        {[0, 1, 2, 3].map((row) => (
          [0, 1, 2, 3, 4].map((col) => (
            <circle key={`${row}-${col}`} cx={1.4 + col * 1.9} cy={1.0 + row * 1.9} r="0.42" fill="#fff" />
          ))
        ))}
      </svg>
    );
  }
  return (
    <svg data-flag="zh-CN" viewBox="0 0 24 16" width="18" height="12" aria-hidden="true">
      <rect width="24" height="16" fill="#DE2910" />
      <polygon points={starPoints(5, 4.8, 2.8)} fill="#FFDE00" />
      <polygon points={starPoints(10, 2, 0.95)} fill="#FFDE00" />
      <polygon points={starPoints(12, 4.4, 0.95)} fill="#FFDE00" />
      <polygon points={starPoints(12, 7.4, 0.95)} fill="#FFDE00" />
      <polygon points={starPoints(10, 9.8, 0.95)} fill="#FFDE00" />
    </svg>
  );
}

function starPoints(cx: number, cy: number, outer: number): string {
  const inner = outer * 0.4;
  const points: string[] = [];
  for (let i = 0; i < 10; i++) {
    const radius = i % 2 === 0 ? outer : inner;
    const angle = (-Math.PI / 2) + (i * Math.PI) / 5;
    points.push(`${(cx + Math.cos(angle) * radius).toFixed(2)},${(cy + Math.sin(angle) * radius).toFixed(2)}`);
  }
  return points.join(' ');
}
