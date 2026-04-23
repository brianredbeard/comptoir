import { render, screen } from '@testing-library/react';
import { describe, it, expect, vi } from 'vitest';
import { HealthBanner } from './HealthBanner';
import * as CapabilitiesProvider from '../contexts/CapabilitiesProvider';

describe('HealthBanner', () => {
  it('shows no banner when all components are healthy', () => {
    vi.spyOn(CapabilitiesProvider, 'useCapabilities').mockReturnValue({
      capabilities: { Collaboration: true } as any,
      loading: false,
      error: null,
    });

    const { container } = render(<HealthBanner db="ok" spicedb="ok" providers="ok" />);
    expect(container.firstChild).toBeNull();
  });

  it('shows danger banner when providers unavailable', () => {
    vi.spyOn(CapabilitiesProvider, 'useCapabilities').mockReturnValue({
      capabilities: { Collaboration: true } as any,
      loading: false,
      error: null,
    });

    render(<HealthBanner db="ok" spicedb="ok" providers="unavailable" />);
    expect(screen.getByText(/AI models unavailable/i)).toBeInTheDocument();
  });

  it('shows warning banner when spicedb has error in STANDARD mode', () => {
    vi.spyOn(CapabilitiesProvider, 'useCapabilities').mockReturnValue({
      capabilities: { Collaboration: true } as any,
      loading: false,
      error: null,
    });

    render(<HealthBanner db="ok" spicedb="error" providers="ok" />);
    expect(screen.getByText(/Authorization service degraded/i)).toBeInTheDocument();
  });

  it('hides spicedb banner in LOCAL mode', () => {
    vi.spyOn(CapabilitiesProvider, 'useCapabilities').mockReturnValue({
      capabilities: { Collaboration: false } as any,
      loading: false,
      error: null,
    });

    const { container } = render(<HealthBanner db="ok" spicedb="unavailable" providers="ok" />);
    expect(container.firstChild).toBeNull();
  });

  it('shows danger banner when db has error', () => {
    vi.spyOn(CapabilitiesProvider, 'useCapabilities').mockReturnValue({
      capabilities: { Collaboration: true } as any,
      loading: false,
      error: null,
    });

    render(<HealthBanner db="error" spicedb="ok" providers="ok" />);
    expect(screen.getByText(/Database unavailable/i)).toBeInTheDocument();
  });
});
