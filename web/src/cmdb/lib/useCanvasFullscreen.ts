import { useCallback, useEffect, useRef, useState } from 'react';

// Fullscreen for the CMDB canvases is a fixed overlay over the same React Flow
// instance rather than the browser Fullscreen API: zoom, selection and drag
// state survive, and it can open inside the instance drawer's dialog stack.
export function useCanvasFullscreen() {
  const [fullscreen, setFullscreen] = useState(false);
  const toggleRef = useRef<HTMLButtonElement>(null);

  const close = useCallback(() => {
    setFullscreen(false);
    requestAnimationFrame(() => toggleRef.current?.focus());
  }, []);

  useEffect(() => {
    if (!fullscreen) return;
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === 'Escape' && !event.defaultPrevented) close();
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, [fullscreen, close]);

  return { fullscreen, setFullscreen, close, toggleRef };
}
