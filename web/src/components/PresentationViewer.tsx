import type { ReactNode } from 'react';
import { Download, Play } from 'lucide-react';
import { Button } from '@/components/ui';
import { useI18n } from '@/i18n/locale';

type Props = {
  html: string;
  title: string;
  previewId?: string;
  downloading?: boolean;
  onDownload?: () => void;
  children?: ReactNode;
};

// Rendered slide decks need inline scripts, unlike plain hosted pages, so the
// frame allows scripts inside an opaque origin: never add allow-same-origin,
// which would expose the SPA session to the artifact.
const sandbox = 'allow-scripts allow-modals allow-downloads';

export function PresentationViewer({ html, title, previewId, downloading, onDownload, children }: Props) {
  const { tr } = useI18n();

  const frame = (
    <iframe
      title={title}
      srcDoc={html}
      sandbox={sandbox}
      allow="fullscreen"
      allowFullScreen
      className={previewId
        ? 'aspect-video w-full rounded-md border border-border bg-black'
        : 'h-screen w-screen border-0 bg-black'}
    />
  );

  if (!previewId) return frame;

  return (
    <div className="space-y-2">
      <div className="flex flex-wrap items-center gap-2">
        <Button
          variant="subtle"
          size="sm"
          onClick={() => window.open(`/pages/${encodeURIComponent(previewId)}/view`, '_blank', 'noopener')}
        >
          <Play size={13} /> {tr('全屏放映', 'Present full screen')}
        </Button>
        <Button variant="subtle" size="sm" onClick={onDownload} disabled={downloading}>
          <Download size={13} /> {tr('下载 HTML', 'Download HTML')}
        </Button>
        {children}
      </div>
      {frame}
    </div>
  );
}
