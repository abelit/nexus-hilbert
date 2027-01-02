import { fireEvent, render, screen } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import { PresentationViewer } from './PresentationViewer';

describe('PresentationViewer', () => {
  it('sandboxes scripts without same-origin and lets parent use the toolbar', () => {
    const open = vi.spyOn(window, 'open').mockImplementation(() => null);
    const onDownload = vi.fn();
    render(<PresentationViewer html="<html></html>" title="Deck" previewId="abc" onDownload={onDownload}><span>share</span></PresentationViewer>);
    const frame = screen.getByTitle('Deck');
    expect(frame).toHaveAttribute('sandbox', 'allow-scripts allow-modals allow-downloads');
    expect(frame.getAttribute('sandbox')).not.toContain('allow-same-origin');
    expect(frame.getAttribute('allow')).toContain('fullscreen');
    expect(frame).toHaveAttribute('allowfullscreen');
    fireEvent.click(screen.getByRole('button', { name: /全屏放映|Present full screen/ }));
    expect(open).toHaveBeenCalledWith('/pages/abc/view', '_blank', 'noopener');
    fireEvent.click(screen.getByRole('button', { name: /下载 HTML|Download HTML/ }));
    expect(onDownload).toHaveBeenCalled();
    expect(screen.getByText('share')).toBeInTheDocument();
  });

  it('renders only the sandboxed iframe in full-screen mode', () => {
    render(<PresentationViewer html="<html></html>" title="Deck" />);
    expect(screen.queryByRole('button')).toBeNull();
    const frame = screen.getByTitle('Deck');
    expect(frame).toHaveAttribute('sandbox', 'allow-scripts allow-modals allow-downloads');
    expect(frame.getAttribute('sandbox')).not.toContain('allow-same-origin');
    expect(frame.className).toContain('h-screen');
    expect(frame.className).toContain('w-screen');
  });

  it('disables download while a download is in progress', () => {
    const { rerender } = render(<PresentationViewer html="<html></html>" title="Deck" previewId="abc" downloading />);
    expect(screen.getByRole('button', { name: /下载 HTML|Download HTML/ })).toBeDisabled();
    rerender(<PresentationViewer html="<html></html>" title="Deck" previewId="abc" />);
    expect(screen.getByRole('button', { name: /下载 HTML|Download HTML/ })).toBeEnabled();
  });
});
